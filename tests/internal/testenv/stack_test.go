//go:build integration

package testenv

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestStackFixtures(t *testing.T) {
	cfg := mysql.NewConfig()
	cfg.Net, cfg.Addr, cfg.User, cfg.Passwd, cfg.DBName = "tcp", "127.0.0.1:4001", "test", "mysql-marker", "db"
	s := &Stores{RunID: "fixture", MySQL: cfg}
	s.Redis.Addr, s.Redis.Password = "127.0.0.1:4002", "redis-marker"
	p := ports{4003, 4004, 4005, 4006}
	f := newFixtures(s, p)
	dir := t.TempDir()
	if err := f.write(dir, s, p); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link-api.json", "link-rpc.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has permissions %v", name, info.Mode())
		}
	}
	if f.api.Auth.Secret == newFixtures(s, p).api.Auth.Secret || f.api.Auth.Secret == f.rpc.Analytics.IPSalt {
		t.Fatal("secrets must be unique")
	}
	otherStores := *s
	otherStores.RunID = "other"
	other := newFixtures(&otherStores, p)
	if f.rpc.Prometheus.Path == other.rpc.Prometheus.Path || f.api.Prometheus.Path == other.api.Prometheus.Path ||
		f.api.Prometheus.Path == f.rpc.Prometheus.Path {
		t.Error("metrics paths must identify a single service instance")
	}
	invalid := map[string]func(*fixtures){
		"http-log":           func(f *fixtures) { f.api.Middlewares.Log = true },
		"rpc-log":            func(f *fixtures) { f.rpc.Middlewares.Stat = true },
		"client-log":         func(f *fixtures) { f.api.LinkRPC.Middlewares.Duration = true },
		"mysql-ready":        func(f *fixtures) { f.rpc.Dependencies.MySQL.Endpoint = "127.0.0.1:3306" },
		"mysql-dsn":          func(f *fixtures) { f.rpc.Dependencies.MySQL.DataSource = "mysql-marker" },
		"redis-ready":        func(f *fixtures) { f.rpc.Dependencies.Redis.Endpoint = "127.0.0.1:6379" },
		"cache-subscription": func(f *fixtures) { f.rpc.CacheRedis[0].Host = "127.0.0.1:6379" },
		"limiter":            func(f *fixtures) { f.api.Redis.Host = "127.0.0.1:6379" },
		"rpc-target":         func(f *fixtures) { f.api.LinkRPC.Target = "127.0.0.1:9090" },
		"metrics-path":       func(f *fixtures) { f.api.Prometheus.Path = "/metrics" },
		"metrics":            func(f *fixtures) { f.api.Prometheus = f.rpc.Prometheus },
		"short-multibyte":    func(f *fixtures) { f.api.Auth.Secret = strings.Repeat("界", 31) },
		"proxies":            func(f *fixtures) { f.api.RateLimit.TrustedProxies = nil },
		"retention":          func(f *fixtures) { f.rpc.Retention.CleanupBatchSize = 0 },
		"filter":             func(f *fixtures) { f.rpc.Cuckoo.Capacity = 0 },
	}
	for _, tc := range startupRejections {
		invalid[tc.name] = tc.mutate
	}
	for name, mutate := range invalid {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			f := newFixtures(s, p)
			mutate(&f)
			if err := f.write(dir, s, p); err == nil || strings.Contains(err.Error(), "marker") {
				t.Fatal("expected sanitized rejection before writing either file")
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatal("invalid pair wrote configuration")
			}
		})
	}
}

func launchScript(t *testing.T, s *serviceStack, name, script string) *serviceStack {
	t.Helper()
	s.dir = t.TempDir()
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	child, err := s.launch(s.Context, name)
	if err != nil {
		t.Fatal(err)
	}
	if name == "link-rpc" {
		s.rpc = child
	} else {
		s.api = child
	}
	return s
}

func TestStackRPCExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	// Simulate a config loader that logs sensitive material and exits immediately.
	const script = "#!/bin/sh\necho 'config file: secret-marker' >&2\nexit 1\n"
	s := launchScript(t, newServiceStack(ctx), "link-rpc", script)
	err := waitReady(s.Context, "RPC", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	if err == nil || !strings.Contains(err.Error(), "link-rpc exited early") ||
		!strings.Contains(err.Error(), "config file") || strings.Contains(err.Error(), "secret-marker") {
		t.Fatal("child exit must interrupt the probe without leaking logs")
	}
	if _, err := os.Stat(filepath.Join(s.dir, "link-rpc.log")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("service output with a credential was persisted")
	}
}

func TestStackCancelReadiness(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}))
	defer server.Close()
	if err := waitReady(ctx, "API", httpProbe(server.URL, nil)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled probe, got %v", err)
	}
}

func TestStackForceStop(t *testing.T) {
	// exec preserves the ignored SIGTERM disposition and the direct child PID.
	const script = "#!/bin/sh\ntrap '' TERM\ntouch ready\nexec sleep 20\n"
	s := launchScript(t, newServiceStack(t.Context()), "link-api", script)
	ctx, cancel := context.WithTimeout(s.Context, 3*time.Second)
	defer cancel()
	if err := waitReady(ctx, "test process", func(context.Context) error {
		_, err := os.Stat(filepath.Join(s.dir, "ready"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.cancel(context.Canceled)
	if err := s.api.stop(100 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "shutdown deadline") {
		t.Fatalf("expected forced shutdown, got %v", err)
	}
	if s.api.cmd.ProcessState == nil {
		t.Fatal("forced child was not reaped")
	}
}

func TestStackMetricsOwnership(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics/rpc-this", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(rpcHealthCounter + " 1\n"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("go_goroutines 4\n" + rpcHealthCounter + " 0\n" + apiHealthCounter + " 1\n"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	if err := httpProbe(server.URL+"/readyz", nil)(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A 200 from another HTTP service must not open the login gate.
	checkAPI := metricsProbe(metricsConfig{localHost, port, "/metrics/rpc-this"}, apiHealthCounter)
	if err := checkAPI(t.Context()); err == nil {
		t.Fatal("accepted readiness without an API health counter")
	}
	for _, path := range []string{"/metrics", "/metrics/rpc-another", "/metrics/rpc-this"} {
		err := metricsProbe(metricsConfig{localHost, port, path}, rpcHealthCounter)(t.Context())
		if (err == nil) != (path == "/metrics/rpc-this") {
			t.Errorf("unexpected probe for %s: %v", path, err)
		}
	}
}

// The supervisor must reap its child even when the test process cannot run defer.
func TestStackOwnerDeath(t *testing.T) {
	switch os.Args[len(os.Args)-1] {
	case "--owner-panic":
		panic("simulated test panic")
	case "--owner-exit":
		os.Exit(7)
	case "--owner-kill":
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		t.Fatal("expected SIGKILL")
	}
	for _, mode := range []string{"panic", "exit", "kill"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			owner := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStackOwnerDeath$", "--", "--owner-"+mode)
			input, err := owner.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			report, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			var s *serviceStack
			err = supervise(input, report, os.Stderr, func(services *serviceStack) error {
				s = launchScript(t, services, "link-api", "#!/bin/sh\nexec sleep 20\n")
				s.Stores = &Stores{MySQL: mysql.NewConfig()}
				return owner.Start()
			})
			if err != nil {
				t.Fatal(err)
			}
			var exit *exec.ExitError
			if !errors.As(owner.Wait(), &exit) || ctx.Err() != nil {
				t.Fatal("owner did not exit as expected")
			}
			want := map[string]int{"panic": 2, "exit": 7, "kill": -1}[mode]
			if exit.ExitCode() != want {
				t.Fatalf("owner exit code %d, want %d", exit.ExitCode(), want)
			}
			if s.api.cmd.ProcessState == nil {
				t.Fatal("service was not reaped")
			}
			if _, err := os.Stat(s.dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("private directory survived owner exit")
			}
		})
	}
}

func TestStackFailedMetricsBind(t *testing.T) {
	// go-zero can log a bind failure and keep the main service running.
	const script = "#!/bin/sh\necho 'listen tcp 127.0.0.1:1234: bind: address already in use' >&2\nexec sleep 20\n"
	s := launchScript(t, newServiceStack(t.Context()), "link-api", script)
	select {
	case <-s.Context.Done():
		if !strings.Contains(context.Cause(s.Context).Error(), "address already in use") {
			t.Fatal(context.Cause(s.Context))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("metrics bind failure did not interrupt startup")
	}
}

func TestStackMissingWaitNotification(t *testing.T) {
	s := launchScript(t, newServiceStack(t.Context()), "link-api", "#!/bin/sh\nexec sleep 20\n")
	// Lose only the notification, keeping the actual reaper in place.
	stalled := service{cmd: s.api.cmd, done: make(chan struct{})}
	finished := make(chan error, 1)
	go func() { finished <- stalled.stop(time.Millisecond) }()
	select {
	case err := <-finished:
		if err == nil || !strings.Contains(err.Error(), "did not exit after kill") {
			t.Fatalf("missing final deadline: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("unbounded wait after forced shutdown")
	}
}

// A dead owner cannot cancel its own context. The supervisor must reap the
// generator on pipe EOF while the API still owns its listener.
func TestGeneratorOwnerDeath(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	owner := exec.CommandContext(ctx, "sh", "-c", `echo '"output"'; exec sleep 15`)
	input, err := owner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	report, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var generator *exec.Cmd
	err = supervise(input, report, os.Stderr, func(s *serviceStack) error {
		launchScript(t, s, "link-api", "#!/bin/sh\nexec sleep 15\n")
		s.Stores = &Stores{MySQL: mysql.NewConfig()}
		s.load = func(parent context.Context, dir, _ string) (time.Time, error) {
			if dir != "output" {
				t.Errorf("unexpected directory %q", dir)
			}
			childCtx, stop := context.WithTimeout(parent, 3*time.Second)
			defer stop()
			generator = exec.CommandContext(childCtx, "sleep", "15")
			if err := generator.Start(); err != nil {
				t.Error(err)
				return time.Time{}, err
			}
			if err := owner.Process.Kill(); err != nil {
				t.Error(err)
			}
			waitErr := generator.Wait()
			if waitErr == nil || !errors.Is(parent.Err(), context.Canceled) {
				t.Error("generator survived owner death")
			}
			select {
			case <-s.api.done:
				t.Error("API exited before generator was reaped")
			default:
			}
			return time.Now(), waitErr
		}
		return owner.Start()
	})
	if err != nil {
		t.Fatal(err)
	}
	if owner.Wait() == nil || ctx.Err() != nil || generator == nil || generator.ProcessState == nil {
		t.Fatal("owner death did not reap the generator")
	}
}
