//go:build integration || bench

package testenv

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/diagnostics"
)

const (
	setupTimeout = 8 * time.Minute
	readyTimeout = 30 * time.Second
	stopTimeout  = 8 * time.Second
)

// Only the supervisor owns service processes and private files.
type serviceStack struct {
	APIURL      string
	Stores      *Stores
	Context     context.Context
	cancel      context.CancelCauseFunc
	dir         string
	rpc, api    *service
	observation *Observation
	load        func(context.Context, string, string) (time.Time, error)
}

func newServiceStack(parent context.Context) *serviceStack {
	s := new(serviceStack)
	s.Context, s.cancel = context.WithCancelCause(parent)
	return s
}

func (s *serviceStack) start() error {
	return s.startWith(nil)
}

func (s *serviceStack) startWith(prepare func(context.Context, *Stores, *fixtures) error) error {
	ctx, cancel := context.WithTimeout(s.Context, setupTimeout)
	defer cancel()
	var err error
	s.dir, err = os.MkdirTemp("", "zero-link-integration-*")
	if err != nil {
		return err
	}
	for _, name := range []string{"link-rpc", "link-api"} {
		cmd := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(s.dir, name), "./services/"+name)
		cmd.Stderr = os.Stderr
		cmd.Env = append(os.Environ(), "GOTMPDIR="+s.dir)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		// The Go driver may have spawned compiler or linker processes.
		cmd.Cancel = func() error {
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		cmd.WaitDelay = 2 * time.Second
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build %s: %w", name, err)
		}
	}
	s.Stores, err = Start(ctx, os.DirFS("migrations"))
	if err != nil {
		return err
	}
	p, err := allocatePorts()
	if err != nil {
		return err
	}
	f := newFixtures(s.Stores, p)
	if prepare != nil {
		if err := prepare(ctx, s.Stores, &f); err != nil {
			return err
		}
	}
	if err := f.write(s.dir, s.Stores, p); err != nil {
		return err
	}
	s.APIURL = "http://" + address(p.api)
	s.rpc, err = s.launch(ctx, "link-rpc")
	if err != nil {
		return err
	}
	if err := waitReady(ctx, "RPC listener", tcpProbe(address(p.rpc))); err != nil {
		return err
	}
	s.api, err = s.launch(ctx, "link-api")
	if err != nil {
		return err
	}
	if err := waitReady(ctx, "API /readyz", httpProbe(s.APIURL+"/readyz", nil)); err != nil {
		return err
	}
	// A foreign listener can also answer /readyz. Both of our processes
	// must have observed the actual health request before we send credentials.
	if err := waitReady(ctx, "RPC metrics", metricsProbe(f.rpc.Prometheus, rpcHealthCounter)); err != nil {
		return err
	}
	if err := waitReady(ctx, "API metrics", metricsProbe(f.api.Prometheus, apiHealthCounter)); err != nil {
		return err
	}
	if prepare != nil {
		s.observation = &Observation{
			API: endpoint(f.api.Prometheus, s.api), RPC: endpoint(f.rpc.Prometheus, s.rpc),
			Docker: s.Stores.Docker, RunID: s.Stores.RunID, RedirectQuota: f.api.RateLimit.RedirectPerIPPerSecond,
			MySQLImage: s.Stores.MySQLImageID, RedisImage: s.Stores.RedisImageID,
			MySQLVersion: s.Stores.MySQLVersion, RedisVersion: s.Stores.RedisVersion,
		}
	}
	return nil
}

// Close stops traffic before releasing the services' backing stores.
func (s *serviceStack) Close() error {
	s.cancel(context.Canceled)
	var errs []error
	for _, child := range []*service{s.api, s.rpc} {
		if child != nil {
			errs = append(errs, child.stop(stopTimeout))
		}
	}
	if s.dir != "" {
		errs = append(errs, os.RemoveAll(s.dir))
	}
	if s.Stores != nil {
		errs = append(errs, s.Stores.Close())
	}
	return errors.Join(errs...)
}

type service struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (s *serviceStack) launch(ctx context.Context, name string) (*service, error) {
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(s.dir, name), "-f", filepath.Join(s.dir, name+".json"))
	cmd.Dir = s.dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// os/exec serializes writes to a shared writer and drains it before Wait returns.
	diagnostic := startupDiagnostic{name: name, cancel: s.cancel}
	cmd.Stdout, cmd.Stderr = &diagnostic, &diagnostic
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	child := &service{cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(child.done)
		err := cmd.Wait()
		if s.Context.Err() == nil {
			s.cancel(fmt.Errorf("%s exited early (%v): %s", name, err, diagnostic.reason()))
		}
	}()
	return child, nil
}

// Retain only an allowlisted category. Never write raw service output to disk.
type startupDiagnostic struct {
	name, category string
	cancel         context.CancelCauseFunc
}

func (d *startupDiagnostic) Write(data []byte) (int, error) {
	out := strings.ToLower(string(data))
	// go-zero's metrics listener logs bind failures without exiting.
	if strings.Contains(out, "listen tcp") && strings.Contains(out, "address already in use") {
		d.cancel(fmt.Errorf("%s: address already in use", d.name))
	}
	if d.category != "" {
		return len(data), nil
	}
	d.category = diagnostics.Category(out)
	if d.category != "" && os.Getenv("CI") != "" {
		_, _ = fmt.Fprintf(os.Stderr, "service %s: %s\n", d.name, d.category)
	}
	return len(data), nil
}

func (d *startupDiagnostic) reason() string {
	if d.category != "" {
		return d.category
	}
	return "no recognized startup diagnostic"
}

func (s *service) stop(grace time.Duration) error {
	select {
	case <-s.done:
		return nil
	default:
	}
	err := s.cmd.Process.Signal(syscall.SIGTERM)
	if errors.Is(err, os.ErrProcessDone) {
		err = nil
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-s.done:
		return err
	case <-timer.C:
		killErr := s.cmd.Process.Kill()
		if errors.Is(killErr, os.ErrProcessDone) {
			killErr = nil
		}
		deadline := fmt.Errorf("%s (pid %d) exceeded shutdown deadline", filepath.Base(s.cmd.Path), s.cmd.Process.Pid)
		select {
		case <-s.done:
		case <-time.After(2 * time.Second):
			deadline = fmt.Errorf("%w and did not exit after kill", deadline)
		}
		return errors.Join(err, killErr, deadline)
	}
}

type probe func(context.Context) error

func tcpProbe(addr string) probe {
	return func(ctx context.Context) error {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return conn.Close()
	}
}

// LocalHTTPClient bypasses environment proxies and never follows redirects.
func LocalHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// go-zero v1.10 emits these counters with labels in Prometheus text order.
const (
	rpcHealthCounter = `rpc_server_requests_code_total{code="0",method="/link.v1.HealthService/Check"}`
	apiHealthCounter = `http_server_requests_code_total{code="200",method="GET",path="/readyz"}`
)

func metricsProbe(m metricsConfig, counter string) probe {
	return httpProbe("http://"+address(m.Port)+m.Path, func(r io.Reader) error {
		lines := bufio.NewScanner(io.LimitReader(r, 1<<20))
		for lines.Scan() {
			if value, ok := strings.CutPrefix(lines.Text(), counter+" "); ok {
				if n, err := strconv.ParseFloat(value, 64); err == nil && n >= 1 {
					return nil
				}
			}
		}
		return errors.Join(lines.Err(), errors.New("service has not recorded a successful readiness request"))
	})
}

func httpProbe(url string, check func(io.Reader) error) probe {
	client := LocalHTTPClient(time.Second)
	return func(ctx context.Context) (err error) {
		defer client.CloseIdleConnections()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, resp.Body.Close()) }()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("HTTP status %d", resp.StatusCode)
		}
		if check != nil {
			return check(resp.Body)
		}
		return nil
	}
}

func waitReady(ctx context.Context, name string, check probe) error {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		attempt, stop := context.WithTimeout(ctx, time.Second)
		err := check(attempt)
		stop()
		if err == nil && ctx.Err() == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w (last probe: %v)", name, context.Cause(ctx), err)
		case <-ticker.C:
		}
	}
}
