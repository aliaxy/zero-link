//go:build integration

package testenv_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
	"go.uber.org/goleak"
)

func TestRemoteDaemonCannotMasqueradeAsLocal(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://remote.invalid:2375")
	t.Setenv("TESTCONTAINERS_HOST_OVERRIDE", "127.0.0.1")
	stores, err := testenv.Start(t.Context(), os.DirFS("../../../migrations"))
	if stores != nil {
		closeResource(t, stores)
	}
	if err == nil || !strings.Contains(err.Error(), "local Docker") {
		t.Fatalf("expected rejection before Docker discovery, got %v", err)
	}
}

// Testcontainers caches discovery and the reaper process-wide. Use a fresh
// child process per daemon fault, with a hard deadline around the test itself.
func TestDockerStartupFailures(t *testing.T) {
	if fault := os.Getenv("ZERO_LINK_TEST_PROBE_CHILD"); fault != "" {
		if fault == "reaper" {
			defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		stores, err := testenv.Start(ctx, os.DirFS("../../../migrations"))
		if stores != nil {
			closeResource(t, stores)
		}
		if fault == "lost-response" || fault == "foreign" || fault == "limit" {
			if err == nil || !strings.Contains(err.Error(), "container create") {
				t.Fatalf("expected creation error, got %v", err)
			}
		} else if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected bounded startup, got %v", err)
		}
		return
	}

	for _, fault := range []string{"discovery", "lost-response", "reaper", "foreign", "limit"} {
		t.Run(fault, func(t *testing.T) {
			var reached, removed atomic.Bool
			var owner, createdName atomic.Value
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("API-Version", "1.54")
				path := r.URL.Path
				switch {
				case fault == "discovery", strings.HasSuffix(path, "/containers/json"):
					reached.Store(true)
					<-r.Context().Done()
				case strings.HasSuffix(path, "/_ping"):
					w.WriteHeader(http.StatusOK)
				case strings.HasSuffix(path, "/info"), strings.Contains(path, "/images/"):
					_, _ = fmt.Fprint(w, "{}")
				case strings.HasSuffix(path, "/networks"):
					_, _ = fmt.Fprint(w, `[{"Name":"bridge"}]`)
				case strings.HasSuffix(path, "/containers/create"):
					var req struct{ Labels map[string]string }
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
						return
					}
					if fault == "limit" {
						reached.Store(true)
						w.WriteHeader(http.StatusTooManyRequests)
						_, _ = fmt.Fprint(w, `{"message":"toomanyrequests"}`)
						return
					}
					name := r.URL.Query().Get("name")
					if name == "" {
						t.Error("missing container name")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					owner.Store(req.Labels[testenv.RunLabel])
					createdName.Store(name)
					w.WriteHeader(http.StatusCreated)
					if fault == "lost-response" || fault == "foreign" {
						reached.Store(true)
						return // The daemon created the container but the body was lost.
					}
					_, _ = fmt.Fprint(w, `{"Id":"owned"}`)
				case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
					name, _ := createdName.Load().(string)
					if name == "" || removed.Load() || !strings.HasSuffix(path, "/containers/"+name+"/json") {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					if fault == "foreign" {
						owner.Store("unrelated-run")
					}
					_, _ = fmt.Fprintf(w, `{"Id":"owned","Config":{"Labels":{"%s":"%s"}}}`, testenv.RunLabel, owner.Load())
				case r.Method == http.MethodDelete && strings.HasSuffix(path, "/containers/owned"):
					removed.Store(true)
					if r.URL.Query().Get("v") != "1" {
						t.Error("removal did not include anonymous volumes")
					}
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected Docker API call %s %s", r.Method, path)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDockerStartupFailures$")
			cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "ZERO_LINK_TEST_PROBE_CHILD="+fault,
				"DOCKER_TLS_VERIFY=", "DOCKER_CERT_PATH=", "TESTCONTAINERS_RYUK_DISABLED=false",
				`DOCKER_AUTH_CONFIG={"auths":{"example.invalid":{"password":"synthetic-test-marker"}}}`,
				"TESTCONTAINERS_HOST_OVERRIDE=127.0.0.1", "DOCKER_HOST=tcp://"+server.Listener.Addr().String())
			out, err := cmd.CombinedOutput()
			if strings.Contains(string(out), "synthetic-test-marker") {
				t.Fatal("Docker configuration exposed in test output")
			}
			if err != nil {
				t.Fatalf("startup subprocess: %v (%v)\n%s", err, ctx.Err(), out)
			}
			wantRemoval := fault == "lost-response" || fault == "reaper"
			if !reached.Load() || removed.Load() != wantRemoval {
				t.Fatalf("injected fault reached=%t, orphan and volume removed=%t", reached.Load(), removed.Load())
			}
		})
	}
}

func TestInvalidReaperPort(t *testing.T) {
	t.Setenv("RYUK_PORT", "invalid")
	stores, err := testenv.Start(t.Context(), os.DirFS("../../../migrations"))
	if stores != nil {
		closeResource(t, stores)
	}
	if err == nil || !strings.Contains(err.Error(), "RYUK_PORT") {
		t.Fatalf("expected reaper configuration error, got %v", err)
	}
}
