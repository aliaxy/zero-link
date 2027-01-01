package main

import (
	"slices"
	"strings"
	"testing"
)

func TestPublicEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
	}{{"success", false}, {"failed test", true}} {
		t.Run(tc.name, func(t *testing.T) {
			events := httpEvents()
			events = slices.Insert(events, 2, event{
				Action: "output", Package: httpSuite, Test: lifecycle,
				Output: "secret-marker https://example.org/path 192.0.2.1",
			})
			if tc.fail {
				events[2].Action = "fail"
				events[2].Test = "TestName/secret-marker"
			}
			events = slices.Insert(events, len(events)-1,
				event{Action: "output", Package: httpSuite, Output: "service link-rpc: connection refused"},
				event{Action: "output", Package: httpSuite, Output: "service link-api: panic: secret-marker"},
			)
			p := new(progress)
			r, err := verify(strings.NewReader(stream(t, events)), p, "e2e", []string{httpSuite})
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected verification result: %v", err)
			}
			got := string(p.evidence(r))
			for _, private := range []string{"secret-marker", "192.0.2.1", "https://", "TestName"} {
				if strings.Contains(got, private) {
					t.Fatal("private data in CI evidence")
				}
			}
			if !strings.Contains(got, "tests=2 subtests=1") || !strings.Contains(got, "service link-rpc: connection refused") {
				t.Fatal("missing counts or service diagnostics")
			}
			if strings.Contains(got, "verified=true") == tc.fail || strings.Contains(got, "lifecycle ") == tc.fail {
				t.Fatal("only complete verified transcripts may be published")
			}
		})
	}
}
