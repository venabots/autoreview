//go:build !compact

package tui

import (
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	glamourstyles "charm.land/glamour/v2/styles"

	"github.com/venabots/autoreview/internal/sanitize"
)

// markdown draws a review. A text Glamour cannot draw is shown as written:
// a review a person cannot read at all is worse than one without styling.
func markdown(text string, width int, dark bool) string {
	renderer, err := glamour.NewTermRenderer(glamour.WithStyles(reviewStyle(dark)), glamour.WithWordWrap(max(width, 20)))
	if err != nil {
		return text
	}
	out, err := renderer.Render(text)
	if err != nil {
		return text
	}
	// Filtered again after the render: Glamour decodes an entity such as
	// `&#x1b;` into the character itself, so clean text can come out with
	// an escape or a bidi override in it.
	return strings.Trim(sanitize.Styled(out), "\n")
}

// reviewStyle is Glamour's own style without its page margin. The pane
// already has its edge, and two columns matter in a narrow one.
func reviewStyle(dark bool) ansi.StyleConfig {
	style := glamourstyles.LightStyleConfig
	if dark {
		style = glamourstyles.DarkStyleConfig
	}
	none := uint(0)
	style.Document.Margin = &none
	style.Document.BlockPrefix = ""
	style.Document.BlockSuffix = ""
	return style
}
