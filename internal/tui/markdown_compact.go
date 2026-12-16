//go:build compact

package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// The compact build shows the sanitized source. Wrap long lines so the
// viewport does not cut off the end of a finding.
func markdown(text string, width int, _ bool) string {
	return lipgloss.Wrap(strings.ReplaceAll(text, "\t", "    "), max(width, 1), "")
}
