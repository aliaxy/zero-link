//go:build integration || bench

package testenv

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Testcontainers looks up Ryuk with context.Background while holding a global
// lock. Re-exec the caller so cancellation can stop even that request.
// The worker owns the handles until the parent closes its input pipe.
const (
	workerArg     = "--zero-link-store-worker"
	storeUser     = "zerolink"
	storeDatabase = "zero_link"
	mysqlPort     = "3306"
	redisPort     = "6379"
	startTimeout  = 5 * time.Minute
)

type storeWorker struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	ids   []string
}

// Send passwords only on the private input pipe, never in arguments or logs.
type workerRequest struct {
	RunID, MySQLPassword, RedisPassword string
}

type workerResult struct {
	RunID                      string
	MySQLAddr, RedisAddr       string
	MySQLImageID, RedisImageID string
	Docker                     DockerInfo
	IDs                        []string
	Error                      string
	containers                 []*tc.DockerContainer
}

func init() {
	if len(os.Args) == 2 && os.Args[1] == workerArg {
		if err := serveWorker(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func (s *Stores) startWorker(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, workerArg)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return errors.Join(err, in.Close())
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	s.worker = &storeWorker{cmd: cmd, input: in}
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
	s.MySQL.Passwd, s.Redis.Password = rand.Text(), rand.Text()
	req := workerRequest{RunID: s.RunID, MySQLPassword: s.MySQL.Passwd, RedisPassword: s.Redis.Password}
	var result workerResult
	if err = json.NewEncoder(in).Encode(req); err == nil {
		err = json.NewDecoder(out).Decode(&result)
	}
	if !stop() || ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("communicate with store worker: %w", err)
	}
	if result.RunID != s.RunID {
		return errors.New("unexpected store worker run ID")
	}
	s.worker.ids = result.IDs
	if result.Error != "" {
		return errors.New(result.Error)
	}
	if len(result.IDs) != 2 || result.MySQLAddr == "" || result.RedisAddr == "" ||
		result.MySQLImageID == "" || result.RedisImageID == "" {
		return errors.New("incomplete store worker response")
	}
	s.Docker = result.Docker
	s.MySQL.Addr, s.Redis.Addr = result.MySQLAddr, result.RedisAddr
	s.MySQLImageID, s.RedisImageID = result.MySQLImageID, result.RedisImageID
	return nil
}

func (w *storeWorker) close(runID string) error {
	err := w.input.Close()
	// Allow each container its own 30-second teardown budget.
	timer := time.AfterFunc(65*time.Second, func() { _ = w.cmd.Process.Kill() })
	defer timer.Stop()
	if waitErr := w.cmd.Wait(); waitErr != nil {
		// A killed worker cannot run its deferred cleanup. Check both names.
		return errors.Join(err, waitErr, removeUnclaimed(containerName(runID, mysqlPort), runID),
			removeUnclaimed(containerName(runID, redisPort), runID))
	}
	return err
}

func serveWorker() (err error) {
	// Also bound startup if the parent exits while Docker is unresponsive.
	timer := time.AfterFunc(startTimeout, func() { os.Exit(1) })
	var req workerRequest
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()
	result := workerResult{RunID: req.RunID}
	defer func() {
		for _, c := range result.containers {
			err = errors.Join(err, terminate(c))
		}
	}()
	if err := result.start(ctx, req); err != nil {
		result.Error = err.Error()
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return err
	}
	timer.Stop()
	_, err = io.Copy(io.Discard, os.Stdin)
	return err
}

func containerName(runID, port string) string {
	return "zero-link-" + runID + "-" + port
}

func (s *workerResult) start(ctx context.Context, req workerRequest) (err error) {
	if err := checkDocker(ctx, &s.Docker); err != nil {
		return err
	}
	s.MySQLAddr, s.MySQLImageID, err = s.launch(ctx, "mysql:8.4", mysqlPort+"/tcp",
		tc.WithEnv(map[string]string{
			"MYSQL_DATABASE": storeDatabase, "MYSQL_USER": storeUser,
			"MYSQL_PASSWORD": req.MySQLPassword, "MYSQL_ROOT_PASSWORD": rand.Text(),
		}),
		tc.WithWaitStrategy(wait.ForLog(`port: 3306\b`).AsRegexp().WithStartupTimeout(90*time.Second)),
	)
	if err != nil {
		return fmt.Errorf("start MySQL: %w", err)
	}

	s.RedisAddr, s.RedisImageID, err = s.launch(ctx, "redis:7.4", redisPort+"/tcp",
		tc.WithCmd("redis-server", "--requirepass", req.RedisPassword),
		tc.WithWaitStrategy(wait.ForLog("Ready to accept connections")),
	)
	if err != nil {
		return fmt.Errorf("start Redis: %w", err)
	}

	return nil
}

func (s *workerResult) launch(
	ctx context.Context, image, port string, opts ...tc.ContainerCustomizer,
) (string, string, error) {
	p := network.MustParsePort(port)
	local := netip.MustParseAddr("127.0.0.1")
	opts = append(opts, tc.WithExposedPorts(port), tc.WithLabels(map[string]string{RunLabel: s.RunID}),
		tc.WithHostConfigModifier(func(h *container.HostConfig) {
			h.PortBindings = network.PortMap{p: {{HostIP: local}}}
		}))
	name := containerName(s.RunID, p.Port())
	opts = append(opts, tc.WithName(name))
	c, err := tc.Run(ctx, image, opts...)
	// A failed wait strategy may still return a created container.
	if c != nil {
		s.containers = append(s.containers, c)
		s.IDs = append(s.IDs, c.GetContainerID())
	} else if err != nil {
		return "", "", errors.Join(err, removeUnclaimed(name, s.RunID))
	}
	if err != nil {
		return "", "", err
	}
	host, err := c.Host(ctx)
	if err != nil {
		return "", "", err
	}
	if !loopback(host) {
		return "", "", errors.New("isolated stores require a local Docker daemon")
	}
	info, err := c.Inspect(ctx)
	if err != nil {
		return "", "", err
	}
	if info.Config == nil || info.Config.Labels[RunLabel] != s.RunID || info.NetworkSettings == nil {
		return "", "", errors.New("container ownership or port information missing")
	}
	bindings := info.NetworkSettings.Ports[p]
	if len(bindings) != 1 || bindings[0].HostIP != local || bindings[0].HostPort == "" || bindings[0].HostPort == "0" {
		return "", "", fmt.Errorf("expected a single loopback mapping for %s", port)
	}
	return net.JoinHostPort(local.String(), bindings[0].HostPort), info.Image, nil
}
