//go:build integration || bench

package testenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

const supervisorArg = "--zero-link-stack-supervisor"

// Stack exposes only the connections needed by the HTTP suite. Never log MySQLDSN.
type Stack struct {
	APIURL, MySQLDSN string
	Observation      *Observation
	Context          context.Context `json:"-"`
	cmd              *exec.Cmd
	input            io.WriteCloser
	loadDone         chan LoadResult
}

// StartStack delegates ownership to a separate process. Closing its stdin (even
// on panic, os.Exit or SIGKILL) releases the services, directory and stores.
func StartStack(parent context.Context, root string) (*Stack, error) {
	return startStack(parent, root, supervisorArg)
}

func startStack(parent context.Context, root, mode string) (*Stack, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, mode)
	cmd.Dir, cmd.Stderr = root, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Use a private descriptor for credentials. If the parent disappears
	// during startup, writing to fd 3 returns EPIPE instead of fatal SIGPIPE.
	report, output, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{output}
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.Join(err, report.Close(), output.Close())
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, report.Close(), output.Close())
	}
	_ = output.Close()

	s := &Stack{cmd: cmd, input: input}
	setup, cancelSetup := context.WithTimeout(parent, setupTimeout)
	defer cancelSetup()
	stop := context.AfterFunc(setup, func() { _ = report.Close() })
	decoder := json.NewDecoder(report)
	err = decoder.Decode(s)
	if !stop() || err != nil || setup.Err() != nil {
		_ = report.Close()
		return nil, errors.Join(errors.New("stack supervisor did not become ready"),
			context.Cause(setup), err, s.Close())
	}
	ctx, cancel := context.WithCancelCause(parent)
	s.Context = ctx
	s.loadDone = make(chan LoadResult, 1)
	go func() {
		// Only a benchmark can send a second message. EOF interrupts all suites.
		var result LoadResult
		if decoder.Decode(&result) == nil {
			s.loadDone <- result
		}
		// EOF before Close means a service died. Do not wait for Docker cleanup.
		_, _ = io.Copy(io.Discard, report)
		_ = report.Close()
		cancel(errors.New("stack supervisor stopped"))
	}()
	return s, nil
}

// LoadResult timestamps generator exit in the supervisor, independent of sampling.
type LoadResult struct {
	Stopped time.Time
	Failed  bool
}

// Close waits for the supervisor to finish teardown and propagates failures.
func (s *Stack) Close() error {
	err := s.input.Close()
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	// Two services, a five-minute debug hold and the store cleanup budget.
	// Leave the supervisor running on timeout so it can finish cleanup.
	select {
	case waitErr := <-done:
		return errors.Join(err, waitErr)
	case <-time.After(8 * time.Minute):
		return errors.Join(err, fmt.Errorf("supervisor pid %d exceeded cleanup deadline", s.cmd.Process.Pid))
	}
}

func init() {
	if len(os.Args) == 2 && os.Args[1] == supervisorArg {
		runSupervisor((*serviceStack).start)
	}
}

func runSupervisor(start func(*serviceStack) error) {
	// The test process may take the stderr reader with it. A failed
	// diagnostic write must never prevent the supervisor from cleaning up.
	signal.Ignore(syscall.SIGPIPE)
	// Builds and service children must not inherit the readiness pipe.
	syscall.CloseOnExec(3)
	report := os.NewFile(3, "stack-ready")
	if err := supervise(os.Stdin, report, os.Stderr, start); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func supervise(
	owner io.Reader, report io.WriteCloser, diagnostics io.Writer, start func(*serviceStack) error,
) (err error) {
	services := newServiceStack(context.Background())
	request := make(chan string, 1)
	go func() {
		// The owner may request one workload after the initial snapshot. Keep
		// watching the pipe for owner death while the generator is running.
		var dir string
		if json.NewDecoder(owner).Decode(&dir) == nil {
			request <- dir
		}
		_, _ = io.Copy(io.Discard, owner)
		services.cancel(context.Canceled)
	}()
	defer func() {
		// Notify the suite and report the cause before any debug hold or cleanup.
		pipeErr := report.Close()
		if err != nil {
			_, _ = fmt.Fprintln(diagnostics, "stack supervisor:", err)
		}
		cleanupErr := errors.Join(pipeErr, services.Close())
		if cleanupErr != nil {
			_, _ = fmt.Fprintln(diagnostics, "stack cleanup:", cleanupErr)
		}
		err = errors.Join(err, cleanupErr)
	}()
	if err := start(services); err != nil {
		return err
	}
	ready := Stack{
		APIURL: services.APIURL, MySQLDSN: services.Stores.MySQL.FormatDSN(),
		Observation: services.observation,
	}
	if err := json.NewEncoder(report).Encode(&ready); err != nil {
		return err
	}
	if services.load != nil {
		select {
		case <-services.Context.Done():
		case dir := <-request:
			// Reap the generator before the deferred service teardown releases ports.
			stopped, loadErr := services.load(services.Context, dir, services.APIURL)
			if services.Context.Err() == nil {
				result := LoadResult{Stopped: stopped, Failed: loadErr != nil}
				if err := json.NewEncoder(report).Encode(result); err != nil {
					return err
				}
			}
		}
	}
	<-services.Context.Done()
	if cause := context.Cause(services.Context); !errors.Is(cause, context.Canceled) {
		return cause
	}
	return nil
}
