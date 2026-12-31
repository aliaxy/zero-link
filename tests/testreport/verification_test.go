package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRejectDamagedTranscript(t *testing.T) {
	for name, change := range map[string]func(string) string{
		"missing day":    func(string) string { return "" },
		"duplicate date": func(s string) string { return strings.Replace(s, "2026-03-31", "2026-04-01", 1) },
		"invalid date":   func(s string) string { return strings.Replace(s, "2026-03-31", "2026-02-30", 1) },
		"excess pv":      func(s string) string { return strings.Replace(s, "pv=1", "pv=2", 1) },
		"uv exceeds pv":  func(s string) string { return strings.Replace(s, "uv=1", "uv=2", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			events := httpEvents()
			i := slices.IndexFunc(events, func(e event) bool { return strings.Contains(e.Output, "2026-03-31") })
			events[i].Output = change(events[i].Output)
			if _, err := verify(strings.NewReader(stream(t, events)), io.Discard, "e2e", []string{httpSuite}); err == nil {
				t.Fatal("damaged daily counts accepted")
			}
		})
	}
}

// Run the real wrapper with a stand-in for Go. No Docker daemon is needed.
func TestVerificationEnvironment(t *testing.T) {
	script, err := filepath.Abs("../verify.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "go-probe")
	const probe = `#!/bin/sh
case "$GOFLAGS" in
    *-run*|*-skip*|*-tags=integration*) exit 91 ;;
esac
case "$1" in
    list) echo example ;;
    test) echo '{}'; exit 23 ;;
    run) cat >/dev/null; exit 1 ;;
    *) exit 92 ;;
esac
`
	if err := os.WriteFile(fake, []byte(probe), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "sh", script, "unit", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GO="+fake, "GOFLAGS=-tags=integration -run=TestLinkLifecycle -skip=TestHealth")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("expected unfiltered test status 23, got %v: %s", err, out)
	}
}

func TestLiveDiagnostics(t *testing.T) {
	run := strings.Repeat("A", 26)
	holdLine := "test stores " + run + ": automatic cleanup in 2s. " +
		"To remove now, run docker rm -fv " + strings.Repeat("a", 64)
	for _, tc := range []struct{ name, raw, want string }{
		{"docker", "stack supervisor: test stores " + run + ": discover local Docker daemon: secret-marker", "docker info"},
		{"bind", "stack supervisor: address already in use: secret-marker", "address already in use"},
		{"cleanup", "stack cleanup: secret-marker", "cleanup failed"},
		{"hold", holdLine, holdLine},
		{"untrusted hold", holdLine + " secret-marker", ""},
		{"unknown", "password: secret-marker", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := diagnostic(event{Package: httpSuite, Action: "output", Output: tc.raw})
			if strings.Contains(line, "secret-marker") || !strings.Contains(line, tc.want) || (tc.want == "" && line != "") {
				t.Fatal("missing or unsafe diagnostic")
			}
		})
	}
}
