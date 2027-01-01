package diagnostics

import "testing"

func TestServiceLines(t *testing.T) {
	for _, category := range categories {
		t.Run(category, func(t *testing.T) {
			got := Category("private: " + category + " secret-marker")
			line := "service link-api: " + got
			if got != category || !IsServiceLine(line) || !IsServiceLine("service link-rpc: "+got) ||
				IsServiceLine(line+" secret-marker") || IsServiceLine("service other: "+got) {
				t.Fatal("inconsistent service diagnostic")
			}
		})
	}
}
