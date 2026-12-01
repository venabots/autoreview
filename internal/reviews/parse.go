// Package reviews reads the reviews a repository defines for its own PRs.
//
// A plain code review asks the wrong questions of an architecture decision
// record or a migration. A repository puts one file for each kind of PR it
// reviews differently in .autoreview/reviews on its default branch:
//
//	+++
//	paths = ["docs/adr/**"]
//	verdicts = "comment-only"
//	+++
//
//	Judge the decision, not the prose. ...
//
// The name of the file is the name of the review. The header says which
// paths the review covers, and may narrow the verdicts the review can give.
// The body is what the reviewers are told to look for.
package reviews

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/venabots/autoreview/internal/review"
)

// Dir is where a repository keeps its reviews.
const Dir = ".autoreview/reviews"

// MaxBytes is the most one review file may hold. The prompt goes to every
// panelist; a file the size of a book would crowd out the diff.
const MaxBytes = 32 * 1024

// fence is the line before and after the header.
const fence = "+++"

// fileName is a review's file: a lower-case name and .md.
var fileName = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*)\.md$`)

// Review is one review a repository defines.
type Review struct {
	Name string
	// Paths is the globs the review covers, as the file writes them. A
	// glob that starts with ! takes paths out.
	Paths []string
	// Verdicts is the level the review allows, or nil to keep the level
	// the run gives the PR.
	Verdicts *review.Verdicts
	// Prompt is what the reviewers are told to look for.
	Prompt string
}

// header is the part of the file between the fences.
type header struct {
	Paths    []string `toml:"paths"`
	Verdicts *string  `toml:"verdicts"`
}

// Parse reads one review file. Every mistake is an error, so a typo never
// reads as a review that covers nothing.
func Parse(file string, raw []byte) (Review, error) {
	m := fileName.FindStringSubmatch(file)
	if m == nil {
		return Review{}, fmt.Errorf("%s: a review file is a lower-case name and .md, such as adr.md", file)
	}
	if len(raw) > MaxBytes {
		return Review{}, fmt.Errorf("%s holds %d bytes; a review holds %d at most", file, len(raw), MaxBytes)
	}
	text := bytes.TrimPrefix(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\uFEFF"))
	head, body, err := split(string(text))
	if err != nil {
		return Review{}, fmt.Errorf("%s: %w", file, err)
	}
	var h header
	md, err := toml.Decode(head, &h)
	if err != nil {
		return Review{}, fmt.Errorf("%s: %w", file, err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		return Review{}, fmt.Errorf("%s sets %s; a review sets paths and verdicts", file, unknown[0])
	}
	r := Review{Name: m[1], Paths: h.Paths, Prompt: strings.TrimLeft(body, "\n")}
	if err := checkPaths(h.Paths); err != nil {
		return Review{}, fmt.Errorf("%s: paths: %w", file, err)
	}
	if h.Verdicts != nil {
		level, err := review.ParseVerdicts(*h.Verdicts)
		if err != nil {
			return Review{}, fmt.Errorf("%s: verdicts %w", file, err)
		}
		r.Verdicts = &level
	}
	if strings.TrimSpace(r.Prompt) == "" {
		return Review{}, fmt.Errorf("%s has no prompt after the header", file)
	}
	return r, nil
}

// split cuts the file into the header between the fences and the body.
func split(text string) (string, string, error) {
	rest, found := strings.CutPrefix(text, fence+"\n")
	if !found {
		return "", "", errors.New("a review starts with a +++ line, then its header, then +++")
	}
	head, body, found := strings.Cut(rest, "\n"+fence+"\n")
	if !found {
		head, found = strings.CutSuffix(rest, "\n"+fence)
		if !found {
			return "", "", errors.New("the header has no +++ line after it")
		}
	}
	return head, body, nil
}

func checkPaths(globs []string) error {
	covers := false
	for _, glob := range globs {
		if err := checkGlob(glob); err != nil {
			return fmt.Errorf("%q: %w", glob, err)
		}
		covers = covers || !strings.HasPrefix(glob, "!")
	}
	if !covers {
		return errors.New("name at least one glob that the review covers, such as docs/adr/**")
	}
	return nil
}
