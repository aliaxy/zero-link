//go:build integration

package testenv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const startupArg = "--zero-link-startup-validation"

// Keep the positive controls, bad-config children and stores under one owner.
func init() {
	if len(os.Args) == 2 && os.Args[1] == startupArg {
		runSupervisor(checkStartup)
	}
}

func TestServiceStartupValidation(t *testing.T) {
	stack, err := startStack(t.Context(), "../../..", startupArg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stack.Close(); err != nil {
			t.Error(err)
		}
	})
}

type rejectionCase struct {
	name, binary, field string
	mutate              func(*fixtures)
}

// Both the fixture writer and the binaries must independently reject these inputs.
var startupRejections = []rejectionCase{
	{"secret", "link-api", "Auth.Secret", func(f *fixtures) { f.api.Auth.Secret = f.api.Auth.Secret[:27] }},
	{"zero-ttl", "link-api", "Auth.TokenTTLSeconds", func(f *fixtures) { f.api.Auth.TokenTTLSeconds = 0 }},
	{"negative-ttl", "link-api", "Auth.TokenTTLSeconds", func(f *fixtures) { f.api.Auth.TokenTTLSeconds = -1 }},
	{"zero-redirect", "link-api", "RateLimit.RedirectPerIPPerSecond", func(f *fixtures) {
		f.api.RateLimit.RedirectPerIPPerSecond = 0
	}},
	{"negative-redirect", "link-api", "RateLimit.RedirectPerIPPerSecond", func(f *fixtures) {
		f.api.RateLimit.RedirectPerIPPerSecond = -1
	}},
	{"zero-login", "link-api", "RateLimit.LoginPerIPPerMinute", func(f *fixtures) {
		f.api.RateLimit.LoginPerIPPerMinute = 0
	}},
	{"negative-login", "link-api", "RateLimit.LoginPerIPPerMinute", func(f *fixtures) {
		f.api.RateLimit.LoginPerIPPerMinute = -1
	}},
	{"cookie-path", "link-api", "Auth.CookiePath", func(f *fixtures) { f.api.Auth.CookiePath = "/" }},
	{"null-origin", "link-api", "Auth.PublicOrigin", func(f *fixtures) { f.api.Auth.PublicOrigin = "null" }},
	{"insecure-origin", "link-api", "Auth.PublicOrigin", func(f *fixtures) {
		f.api.Auth.PublicOrigin = "http://example.org"
	}},
	{"idle", "link-rpc", "Session.IdleSeconds", func(f *fixtures) { f.rpc.Session.IdleSeconds = 0 }},
	{"absolute", "link-rpc", "Session.AbsoluteSeconds", func(f *fixtures) { f.rpc.Session.AbsoluteSeconds = 1 }},
	{"empty-salt", "link-rpc", "Analytics.IPSalt", func(f *fixtures) { f.rpc.Analytics.IPSalt = "" }},
}

func checkStartup(s *serviceStack) error {
	// The positive controls must pass the normal fixture checks, /readyz and both
	// health counters. Keep RPC running so a bad API cannot fail for lack of an upstream.
	var valid fixtures
	err := s.startWith(func(_ context.Context, _ *Stores, f *fixtures) error {
		f.api.Auth.Secret = f.api.Auth.Secret[:32]
		f.api.Auth.TokenTTLSeconds = 1
		f.api.RateLimit.RedirectPerIPPerSecond = 1
		f.api.RateLimit.LoginPerIPPerMinute = 1
		valid = *f
		return nil
	})
	if err != nil {
		return err
	}

	// Mutate private copies only. Never add a bypass to the shared fixture writer.
	p, err := allocatePorts()
	if err != nil {
		return err
	}
	valid.api.Auth.PublicOrigin = "http://" + address(p.api)
	valid.api.Port, valid.api.Prometheus.Port = p.api, p.apiMetrics
	valid.rpc.ListenOn, valid.rpc.Prometheus.Port = address(p.rpc), p.rpcMetrics
	var failures []error
	for _, tc := range startupRejections {
		if err := s.checkRejection(tc, valid); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", tc.name, err))
		}
	}
	return errors.Join(failures...)
}

func (s *serviceStack) checkRejection(tc rejectionCase, f fixtures) error {
	tc.mutate(&f)
	var config any = f.api
	listeners := [2]string{address(f.api.Port), address(f.api.Prometheus.Port)}
	if tc.binary == "link-rpc" {
		config = f.rpc
		listeners = [2]string{f.rpc.ListenOn, address(f.rpc.Prometheus.Port)}
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "invalid.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(s.Context, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(s.dir, tc.binary), "-f", path)
	cmd.Dir = s.dir
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, target := range listeners {
			conn, err := net.DialTimeout("tcp4", target, 20*time.Millisecond)
			if errors.Is(err, syscall.ECONNREFUSED) {
				continue
			}
			cancel()
			if err == nil {
				err = errors.Join(errors.New("opened a listener with invalid configuration"), conn.Close())
			}
			return errors.Join(err, <-done)
		}
		select {
		case err := <-done:
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			exit, ok := errors.AsType[*exec.ExitError](err)
			if !ok || exit.ExitCode() != 1 {
				return errors.New("expected validation exit code 1")
			}
			// Before server setup logx uses its default JSON console writer.
			// Never echo raw output in a test failure, even when redaction regresses.
			var entry map[string]string
			if stdout.Len() != 0 || json.Unmarshal(stderr.Bytes(), &entry) != nil ||
				len(entry) != 4 || entry["@timestamp"] == "" || entry["caller"] == "" ||
				entry["level"] != "error" || entry["content"] != "invalid config: "+tc.field {
				return errors.New("expected one sanitized logx error on stderr")
			}
			return nil
		case <-ticker.C:
		}
	}
}
