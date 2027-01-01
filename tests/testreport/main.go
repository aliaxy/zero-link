// Command testreport verifies a fresh go test -json stream before publishing its summary.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

const (
	module       = "github.com/aliaxy/zero-link/"
	sessionSuite = module + "services/link-rpc/internal/server/adminservice"
	storeSuite   = module + "tests/internal/testenv"
	httpSuite    = module + "tests/integration"
	lifecycle    = "TestLinkLifecycle"
)

type event struct {
	Action, Package, Test, Output string
}

type packageRun struct {
	finished, noFiles, coverageOnly bool
	passed                          map[string]bool
}

type report struct {
	packages   map[string]*packageRun
	transcript []string
}

func (r *report) record(e event) error {
	if e.Action == "build-output" {
		return nil
	}
	if e.Action == "build-fail" {
		return errors.New("build failed")
	}
	if e.Package == "" {
		return errors.New("missing package")
	}
	p := r.packages[e.Package]
	if e.Action == "start" && p == nil && e.Test == "" {
		r.packages[e.Package] = &packageRun{passed: make(map[string]bool)}
		return nil
	}
	if p == nil || p.finished {
		return errors.New("event outside package run")
	}
	if e.Action == "output" {
		if e.Test != "" {
			if done, seen := p.passed[e.Test]; !seen || done {
				return errors.New("output outside test run")
			}
		}
		if e.Test == "" && strings.HasPrefix(e.Output, "ok  \t"+e.Package+"\t(cached)") {
			return errors.New("cached result")
		}
		if e.Test == "" && strings.HasSuffix(strings.TrimSpace(e.Output), "[no test files]") {
			p.noFiles = true
		}
		// With -coverprofile Go emits a package pass for untested code.
		// The go list manifest still requires named runs for every package with tests.
		if e.Test == "" && strings.HasPrefix(e.Output, "\t"+e.Package+"\t\tcoverage: ") {
			p.coverageOnly = true
		}
		if e.Package == httpSuite && e.Test == lifecycle {
			if _, line, ok := strings.Cut(strings.TrimSpace(e.Output), ": lifecycle "); ok {
				r.transcript = append(r.transcript, line)
			}
		}
		return nil
	}
	if e.Test == "" {
		switch {
		case e.Action == "skip" && p.noFiles && len(p.passed) == 0:
		case e.Action == "pass" && !p.noFiles && (len(p.passed) > 0 || p.coverageOnly):
		default:
			return errors.New("empty, skipped, failed or invalid package")
		}
		p.finished = true
		return nil
	}
	done, seen := p.passed[e.Test]
	switch e.Action {
	case "run":
		if seen {
			return errors.New("duplicate run")
		}
		if top, _, sub := strings.Cut(e.Test, "/"); sub {
			if complete, exists := p.passed[top]; !exists || complete {
				return errors.New("subtest without running parent")
			}
		}
		p.passed[e.Test] = false
	case "pause", "cont", "pass":
		if !seen || done {
			return errors.New("missing run or duplicate completion")
		}
		if e.Action == "pass" {
			p.passed[e.Test] = true
		}
	default:
		return errors.New("failed, skipped or invalid test")
	}
	return nil
}

func verify(input io.Reader, progress *progress, suite string, expected []string) (*report, error) {
	// Drain failed jobs too. Closing the pipe early could interrupt Go and lose teardown evidence.
	var firstErr error
	r := &report{packages: make(map[string]*packageRun)}
	decoder := json.NewDecoder(input)
	for {
		var e event
		err := decoder.Decode(&e)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_, _ = io.Copy(io.Discard, input)
			return nil, errors.New("malformed or truncated Go test JSON")
		}
		progress.observe(e)
		if firstErr == nil {
			if err := r.record(e); err != nil {
				firstErr = fmt.Errorf("%s %s: %w", e.Package, e.Test, err)
			}
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	if len(expected) == 0 {
		return nil, errors.New("no test packages selected")
	}
	for _, pkg := range expected {
		if p := r.packages[pkg]; p == nil || len(p.passed) == 0 {
			return nil, fmt.Errorf("no named tests for %s", pkg)
		}
	}
	for pkg, p := range r.packages {
		if len(p.passed) > 0 && !slices.Contains(expected, pkg) {
			return nil, fmt.Errorf("unexpected test package %s", pkg)
		}
		if !p.finished {
			return nil, fmt.Errorf("unfinished package %s", pkg)
		}
		for name, passed := range p.passed {
			if !passed {
				return nil, fmt.Errorf("unfinished test %s %s", pkg, name)
			}
		}
	}
	switch suite {
	case "unit", "race":
		if r.packages[httpSuite] != nil || r.packages[storeSuite] != nil ||
			r.has(sessionSuite, "TestSessionTransactions") {
			return nil, errors.New("integration package in unit run")
		}
		if !r.has(module+"services/link-api/internal/middleware", "TestAnalyticsMiddleware_403NoRecordVisit") {
			return nil, errors.New("missing middleware 403 test")
		}
	case "bench-quota":
		if !r.has(module+"tests/benchmark", "TestRedirectQuota") {
			return nil, errors.New("missing redirect quota test")
		}
	case "integration", "e2e":
		if !r.has(httpSuite, lifecycle) || !r.has(httpSuite, "TestAuth_Required/PATCH_/admin/password") {
			return nil, errors.New("missing HTTP lifecycle or password authentication test")
		}
		if err := validateTranscript(r.transcript); err != nil {
			return nil, err
		}
		if suite == "integration" && !r.has(storeSuite, "TestStoresStartWithRepositorySchema") {
			return nil, errors.New("missing store suite")
		}
		if suite == "integration" && !r.has(sessionSuite, "TestSessionTransactions") {
			return nil, errors.New("missing session transaction suite")
		}
	default:
		return nil, errors.New("unknown suite")
	}
	return r, nil
}

func (r *report) has(pkg, name string) bool {
	p := r.packages[pkg]
	return p != nil && p.passed[name]
}

func (r *report) summary() string {
	var b strings.Builder
	var packages, top, sub int
	for _, pkg := range slices.Sorted(maps.Keys(r.packages)) {
		p := r.packages[pkg]
		if len(p.passed) == 0 {
			continue
		}
		packages++
		fmt.Fprintln(&b, pkg)
		for _, name := range slices.Sorted(maps.Keys(p.passed)) {
			if strings.Contains(name, "/") {
				sub++
			} else {
				top++
			}
			fmt.Fprintln(&b, "  PASS", name)
		}
	}
	for _, line := range r.transcript {
		fmt.Fprintln(&b, "lifecycle", line)
	}
	fmt.Fprintf(&b, "packages=%d tests=%d subtests=%d\n", packages, top, sub)
	return b.String()
}

func main() {
	suite := flag.String("suite", "", "unit, race, integration, e2e or bench-quota")
	public := flag.Bool("public", false, "emit only allowlisted CI evidence from verified events")
	manifest := flag.String("packages", "", "go list output with packages containing tests")
	flag.Parse()
	data, err := os.ReadFile(*manifest)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	progress := new(progress)
	if !*public {
		progress.live = os.Stderr
	}
	r, err := verify(os.Stdin, progress, *suite, strings.Fields(string(data)))
	if *public {
		// Never print an error containing package names, test names or raw events.
		if _, writeErr := os.Stdout.Write(progress.evidence(r)); err != nil || writeErr != nil {
			os.Exit(1)
		}
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "testreport:", err)
		os.Exit(1)
	}
	if _, err := os.Stdout.WriteString(r.summary()); err != nil {
		os.Exit(1)
	}
}
