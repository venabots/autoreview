package tui

import (
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// spanStyle is a lipgloss style cut down to what a span needs. Copying a full
// layout style into each word costs more than the rest of the frame.
type spanStyle struct {
	prefix string
	bold   bool
}

func (s spanStyle) Render(text string) string {
	if s.prefix == "" || text == "" {
		return text
	}
	return s.prefix + text + ansi.ResetStyle
}

func foreground(c ansi.BasicColor) spanStyle {
	return spanStyle{prefix: ansi.NewStyle().ForegroundColor(c).String()}
}

func boldForeground(c ansi.BasicColor) spanStyle {
	return spanStyle{prefix: ansi.NewStyle().Bold().ForegroundColor(c).String(), bold: true}
}

// The view uses the terminal's own sixteen colors, so it follows the
// person's theme and stays readable on a light background.
var (
	plainStyle        = spanStyle{}
	boldStyle         = spanStyle{prefix: ansi.NewStyle().Bold().String(), bold: true}
	dimStyle          = foreground(ansi.BrightBlack)
	greenStyle        = foreground(ansi.Green)
	yellowStyle       = foreground(ansi.Yellow)
	redStyle          = foreground(ansi.Red)
	cyanStyle         = foreground(ansi.Cyan)
	numberStyle       = boldForeground(ansi.Cyan)
	brandStyle        = boldForeground(ansi.Magenta)
	headingStyle      = boldForeground(ansi.BrightBlack)
	boldReversedStyle = spanStyle{prefix: ansi.NewStyle().Bold().Reverse(true).String(), bold: true}
	reversedStyle     = spanStyle{prefix: ansi.NewStyle().Reverse(true).String()}
	spinnerStyle      = foreground(ansi.Magenta)
	// selectedStyle marks the text a drag in the right pane selects, as a
	// terminal marks its own selection.
	selectedStyle = lipgloss.NewStyle().Reverse(true)
)
