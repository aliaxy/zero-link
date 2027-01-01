package main

import (
	"fmt"
	"io"
	"strings"
)

// Keep counting after a failure, while the suite drains and tears down.
// Test names and raw service output never enter the CI artifact.
type progress struct {
	live                     io.Writer
	top, sub, passed, failed int
	diagnostics              []string
}

func (p *progress) observe(e event) {
	if e.Test != "" {
		switch e.Action {
		case "run":
			if strings.Contains(e.Test, "/") {
				p.sub++
			} else {
				p.top++
			}
		case "pass":
			p.passed++
		case "fail":
			p.failed++
		}
	}
	if msg := diagnostic(e); msg != "" {
		if p.live != nil {
			_, _ = fmt.Fprintln(p.live, msg)
		}
		if !hold.MatchString(msg) && len(p.diagnostics) < 20 {
			p.diagnostics = append(p.diagnostics, msg)
		}
	}
}

func (p *progress) evidence(verified *report) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "tests=%d subtests=%d passed=%d failed=%d\n", p.top, p.sub, p.passed, p.failed)
	for _, msg := range p.diagnostics {
		fmt.Fprintln(&b, msg)
	}
	if verified != nil {
		for _, line := range verified.transcript {
			fmt.Fprintln(&b, "lifecycle", line)
		}
		fmt.Fprintln(&b, "verified=true")
	}
	return []byte(b.String())
}
