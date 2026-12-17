//go:build compact

package tui

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var trailingSpaces = regexp.MustCompile(`(?m) +$`)

// The compact build shows the sanitized source. Wrap long lines so the
// viewport does not cut off the end of a finding. The word wrap can leave a
// dash past the edge, so a hard wrap follows it. A space left past the edge
// would become a blank line there, so it goes first.
func markdown(text string, width int, _ bool) string {
	width = max(width, 1)
	wrapped := lipgloss.Wrap(strings.ReplaceAll(text, "\t", "    "), width, "")
	return ansi.Hardwrap(trailingSpaces.ReplaceAllString(wrapped, ""), width, true)
}
