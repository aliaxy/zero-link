package main

import (
	"fmt"
	"io"
	"regexp"
	"strings"
)

// This is the only raw line we forward. Validate the run ID, duration and
// container IDs before exposing the locally requested cleanup command.
var hold = regexp.MustCompile(`^test stores [A-Z2-7]{26}: automatic cleanup in [0-9.hmsµn]+\. ` +
	`To remove now, run docker rm -fv [a-f0-9]{64}( [a-f0-9]{64})?$`)

func diagnostic(e event) string {
	if e.Action != "output" || (e.Package != httpSuite && e.Package != storeSuite) {
		return ""
	}
	line := strings.TrimSpace(e.Output)
	switch {
	case hold.MatchString(line):
		return line
	case strings.Contains(line, "local Docker daemon"), strings.Contains(line, "Docker endpoint"):
		return "Local Docker unavailable. Start Docker and check docker info and DOCKER_HOST."
	case strings.HasPrefix(line, "stack cleanup:"), strings.HasPrefix(line, "integration: teardown:"):
		return "Test cleanup failed. Check local processes and Docker containers."
	case strings.HasPrefix(line, "stack supervisor:"):
		for _, reason := range []string{
			"address already in use", "link-rpc exited early", "link-api exited early",
			"start MySQL", "start Redis", "apply migrations", "build link-api", "build link-rpc", "deadline exceeded",
		} {
			if strings.Contains(line, reason) {
				return "Test stack failure: " + reason
			}
		}
		return "Test stack failed. Inspect the private event stream."
	}
	return ""
}

func writeDiagnostic(w io.Writer, e event) {
	if message := diagnostic(e); message != "" {
		_, _ = fmt.Fprintln(w, message)
	}
}
