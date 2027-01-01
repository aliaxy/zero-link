// Package diagnostics defines the service log categories safe for test reports.
package diagnostics

import (
	"slices"
	"strings"
)

var categories = []string{
	"address already in use", "connection refused", "access denied",
	"invalid config", "config file", "is not set", "type mismatch", "panic:",
}

// Category extracts a fixed reason from a lowercase log fragment.
func Category(fragment string) string {
	for _, category := range categories {
		if strings.Contains(fragment, category) {
			return category
		}
	}
	return ""
}

// IsServiceLine accepts only an exact service name and one complete category.
func IsServiceLine(line string) bool {
	service, reason, ok := strings.Cut(line, ": ")
	return ok && (service == "service link-api" || service == "service link-rpc") && slices.Contains(categories, reason)
}
