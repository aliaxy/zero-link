package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func stream(t *testing.T, events []event) string {
	t.Helper()
	var b strings.Builder
	enc := json.NewEncoder(&b)
	for _, e := range events {
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func httpEvents() []event {
	auth := "TestAuth_Required"
	password := auth + "/PATCH_/admin/password"
	events := []event{
		{Action: "start", Package: httpSuite},
		{Action: "run", Package: httpSuite, Test: lifecycle},
	}
	for _, step := range []string{
		"login status=200 cookie=true", "refresh status=200 rotated=true",
		"create status=200", "details status=200 destination_match=true",
		"redirect_1 status=302 destination_match=true", "redirect_2 status=302 destination_match=true",
		"stats status=200 day=2026-03-31 pv=1 uv=1", "stats status=200 day=2026-04-01 pv=1 uv=1",
		"disable status=200", "blocked status=403", "observe status=200 unchanged_ms=8001 samples=28 max_gap_ms=301",
		"logout status=200 deleted=true", "revoked status=401",
	} {
		events = append(events, event{
			Action: "output", Package: httpSuite, Test: lifecycle,
			Output: "file: lifecycle " + step + "\n",
		})
	}
	return append(events,
		event{Action: "pass", Package: httpSuite, Test: lifecycle},
		event{Action: "run", Package: httpSuite, Test: auth},
		event{Action: "run", Package: httpSuite, Test: password},
		event{Action: "pass", Package: httpSuite, Test: password},
		event{Action: "pass", Package: httpSuite, Test: auth},
		event{Action: "pass", Package: httpSuite},
	)
}

func TestVerifiedReport(t *testing.T) {
	events := httpEvents()
	events = slices.Insert(events, 3,
		event{Action: "output", Package: httpSuite, Test: lifecycle, Output: "lookup (cached) body: secret-marker"},
		event{Action: "start", Package: "uncovered"},
		event{Action: "output", Package: "uncovered", Output: "\tuncovered\t\tcoverage: 0.0% of statements\n"},
		event{Action: "pass", Package: "uncovered"},
		event{Action: "start", Package: "empty"},
		event{Action: "output", Package: "empty", Output: "?   \tempty\t[no test files]\n"},
		event{Action: "skip", Package: "empty"})
	r, err := verify(strings.NewReader(stream(t, events)), &progress{}, "e2e", []string{httpSuite})
	if err != nil {
		t.Fatal(err)
	}
	summary := r.summary()
	if !strings.Contains(summary, "packages=1 tests=2 subtests=1") || !strings.Contains(summary, lifecycle) ||
		!strings.Contains(summary, "lifecycle login status=200") || strings.Contains(summary, "secret-marker") {
		t.Fatal("incorrect totals, names or transcript filtering")
	}
}

func TestRejectInvalidReport(t *testing.T) {
	ok := httpEvents()
	first := stream(t, ok[:1])
	split := len(ok) - 5
	scenario := stream(t, ok[1:split])
	auth := stream(t, ok[split:len(ok)-1])
	end := stream(t, ok[len(ok)-1:])
	extra := stream(t, []event{
		{Action: "start", Package: "extra"},
		{Action: "run", Package: "extra", Test: "TestExtra"},
		{Action: "pass", Package: "extra", Test: "TestExtra"},
		{Action: "pass", Package: "extra"},
	})
	orphan := stream(t, []event{{Action: "output", Package: httpSuite, Test: "TestHealth", Output: "health"}})
	cached := stream(t, []event{{Action: "output", Package: httpSuite, Output: "ok  \t" + httpSuite + "\t(cached)\n"}})
	for name, input := range map[string]string{
		"unexpected-package": first + scenario + auth + end + extra,
		"orphan-output":      first + scenario + orphan + auth + end,
		"missing samples":    first + strings.Replace(scenario, "samples=28", "samples=2", 1) + auth + end,
		"long gap":           first + strings.Replace(scenario, "max_gap_ms=301", "max_gap_ms=920", 1) + auth + end,
		"short-window":       first + strings.Replace(scenario, "8001", "7999", 1) + auth + end,
		"no-rotation":        first + strings.Replace(scenario, "rotated=true", "rotated=false", 1) + auth + end,
		"no-revocation":      first + strings.Replace(scenario, "revoked status=401", "revoked status=200", 1) + auth + end,
		"unexpected-output":  first + strings.Replace(scenario, "login", "login secret-marker", 1) + auth + end,
		"empty":              "",
		"truncated-json":     first + "{",
		"truncated-package":  first + scenario + auth,
		"empty-package":      first + end,
		"no-lifecycle":       first + auth + end,
		"no-password":        first + scenario + end,
		"skipped":            first + strings.Replace(scenario, "pass", "skip", 1) + auth + end,
		"failed":             first + strings.Replace(scenario, "pass", "fail", 1) + auth + end,
		"failed-teardown":    first + scenario + auth + strings.Replace(end, "pass", "fail", 1),
		"cached":             first + scenario + auth + cached + end,
		"missing-completion": first + stream(t, ok[1:split-1]) + auth + end,
		"missing-run":        first + stream(t, ok[2:split]) + auth + end,
		"duplicate-run":      first + scenario + scenario + auth + end,
		"orphan-subtest":     first + scenario + stream(t, ok[split+1:split+3]) + end,
		"after-package":      first + scenario + auth + end + scenario,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := verify(strings.NewReader(input), &progress{}, "e2e", []string{httpSuite}); err == nil {
				t.Fatal("invalid report accepted")
			}
		})
	}
	if _, err := verify(strings.NewReader(stream(t, ok)), &progress{}, "e2e", []string{httpSuite, "missing"}); err == nil {
		t.Fatal("missing package accepted")
	}
}

func TestRejectMixedUnitReport(t *testing.T) {
	const middleware = module + "services/link-api/internal/middleware"
	const test = "TestAnalyticsMiddleware_403NoRecordVisit"
	unit := stream(t, []event{
		{Action: "start", Package: middleware},
		{Action: "run", Package: middleware, Test: test},
		{Action: "pass", Package: middleware, Test: test},
		{Action: "pass", Package: middleware},
	})
	mixed := unit + strings.Replace(stream(t, httpEvents()), "login", "secret-marker", 1)
	for _, suite := range []string{"unit", "race"} {
		t.Run(suite, func(t *testing.T) {
			_, err := verify(strings.NewReader(mixed), &progress{}, suite, []string{middleware, httpSuite})
			if err == nil {
				t.Fatal("HTTP transcript accepted for unit tests")
			}
		})
	}
}

func TestQuotaReport(t *testing.T) {
	const pkg = module + "tests/benchmark"
	for _, tc := range []struct {
		name, action string
		valid        bool
	}{
		{"TestRedirectQuota", "pass", true},
		{"TestRenamed", "pass", false},
		{"TestRedirectQuota", "skip", false},
		{"", "", false},
	} {
		events := []event{{Action: "start", Package: pkg}}
		if tc.name != "" {
			events = append(events, event{Action: "run", Package: pkg, Test: tc.name},
				event{Action: tc.action, Package: pkg, Test: tc.name})
		}
		events = append(events, event{Action: "pass", Package: pkg})
		_, err := verify(strings.NewReader(stream(t, events)), &progress{}, "bench-quota", []string{pkg})
		if (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestRejectSessionTransactionsInUnitReport(t *testing.T) {
	events := stream(t, []event{
		{Action: "start", Package: sessionSuite},
		{Action: "run", Package: sessionSuite, Test: "TestSessionTransactions"},
		{Action: "pass", Package: sessionSuite, Test: "TestSessionTransactions"},
		{Action: "pass", Package: sessionSuite},
	})
	for _, suite := range []string{"unit", "race"} {
		_, err := verify(strings.NewReader(events), &progress{}, suite, []string{sessionSuite})
		if err == nil || !strings.Contains(err.Error(), "integration package in unit run") {
			t.Fatalf("%s did not reject Docker-only suite: %v", suite, err)
		}
	}
}
