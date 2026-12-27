package tui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/sanitize"
)

// reviewText is the text of the selected review, read once and drawn once
// for each width. The view is redrawn after every message, and a review is
// long: reading and rendering it for every frame would make each key slow.
type reviewText struct {
	path string
	// found is false while the file is missing. It is looked for again
	// then, because a review's file appears a moment after its result.
	found    bool
	raw      string
	width    int
	dark     bool
	rendered string
}

// reviewPath is where a finished review's text is.
func reviewPath(job engine.Job) string {
	return filepath.Join(job.PassDir, fmt.Sprintf("pr-%d.review.md", job.PR))
}

// loaded is the text for the review at path, drawn for a pane of the given
// width. It reads the file only when the path is new or the file was
// missing, and renders only when the text, the width or the theme changed.
func (t reviewText) loaded(path string, width int, dark bool) reviewText {
	if path != t.path || !t.found {
		raw, err := os.ReadFile(path)
		t = reviewText{path: path, found: err == nil, raw: sanitize.Block(string(raw))}
	}
	if !t.found || (t.rendered != "" && t.width == width && t.dark == dark) {
		return t
	}
	t.width, t.dark = width, dark
	t.rendered = markdown(t.raw, width, dark)
	return t
}

// logTail is the end of the run's own log, re-read only when the file has
// grown.
type logTail struct {
	path string
	size int64 // -1 when the file could not be read
	text string
}

// logKeep is how much of the log's end the pane holds.
const logKeep = 64 << 10

// loaded is the tail of the log at path as it is now.
func (l logTail) loaded(path string) logTail {
	info, err := os.Stat(path)
	if err != nil {
		return logTail{path: path, size: -1, text: "the run log is not there yet"}
	}
	if path == l.path && info.Size() == l.size {
		return l
	}
	file, err := os.Open(path)
	if err != nil {
		return logTail{path: path, size: -1, text: "the run log could not be read"}
	}
	start := max(info.Size()-logKeep, 0)
	raw := make([]byte, info.Size()-start)
	_, readErr := file.ReadAt(raw, start)
	if closeErr := file.Close(); readErr != nil || closeErr != nil {
		return logTail{path: path, size: -1, text: "the run log could not be read"}
	}
	if start > 0 {
		// The cut can fall inside a line. A line with no start is noise.
		if _, rest, ok := bytes.Cut(raw, []byte("\n")); ok {
			raw = rest
		}
	}
	text := strings.ReplaceAll(sanitize.Block(string(raw)), "\t", "    ")
	return logTail{path: path, size: info.Size(), text: text}
}
