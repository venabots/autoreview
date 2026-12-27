package reviews

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/sanitize"
	"github.com/venabots/autoreview/internal/trustedref"
)

// guidanceFile is the file that says what matters in the directory that
// holds it, and in every directory below.
const guidanceFile = "REVIEW.md"

// maxGuidanceBytes is the most that all the guidance for one PR may hold.
// Every panelist reads it, and more would crowd out the change.
const maxGuidanceBytes = 2 * MaxBytes

// riskScriptLine names the script that internal/riskcheck runs. It is for
// autoreview and tells a reviewer nothing.
var riskScriptLine = regexp.MustCompile(`(?m)^Risk script:.*\n?`)

// guidance is the text of every REVIEW.md that covers a path the PR
// changes, as the commit has them, or "" when there is none.
func guidance(ctx context.Context, r trustedref.Reader, changed []string, at trustedref.Ref) (string, error) {
	texts, err := r.Texts(ctx, guidancePaths(changed), at.Commit)
	if err != nil {
		return "", fmt.Errorf("reading each %s from %s: %w", guidanceFile, at, err)
	}
	return renderGuidance(texts)
}

// guidancePaths is every place a REVIEW.md that covers one of the paths can
// be: the directory of each path, and each directory above it to the root.
// A directory sorts before the ones inside it, so the root comes first.
func guidancePaths(changed []string) []string {
	seen := map[string]bool{}
	for _, name := range changed {
		for dir := path.Dir(name); !seen[dir]; dir = path.Dir(dir) {
			seen[dir] = true
		}
	}
	dirs := make([]string, 0, len(seen))
	for dir := range seen {
		dirs = append(dirs, path.Join(dir, guidanceFile))
	}
	slices.SortFunc(dirs, func(a, b string) int { return strings.Compare(scope(a), scope(b)) })
	return dirs
}

// scope is the directory a REVIEW.md covers, with a slash at its end, or ""
// for the root.
func scope(file string) string { return strings.TrimSuffix(file, guidanceFile) }

// renderGuidance puts the files in one text, each under a heading that says
// which paths it covers, so the rules of one directory are not used on the
// code of another. Guidance over a limit is an error and is never cut: the
// part left out might be the one that matters.
func renderGuidance(texts []trustedref.Text) (string, error) {
	var sections []string
	total := 0
	for _, text := range texts {
		if len(text.Body) > MaxBytes {
			return "", fmt.Errorf("%s holds %d bytes; it can hold %d at most", text.Path, len(text.Body), MaxBytes)
		}
		body := strings.TrimSpace(riskScriptLine.ReplaceAllString(strings.ReplaceAll(text.Body, "\r\n", "\n"), ""))
		if body == "" {
			continue
		}
		total += len(body)
		sections = append(sections, "# "+heading(text.Path)+"\n\n"+body+"\n")
	}
	switch {
	case total > maxGuidanceBytes:
		return "", fmt.Errorf("the %d %s files that cover this PR hold %d bytes; they can hold %d at most", len(sections), guidanceFile, total, maxGuidanceBytes)
	case len(sections) == 0:
		return "", nil
	}
	return "Each section below covers only the paths it names. Where two sections cover\n" +
		"one path, both apply.\n\n" + strings.Join(sections, "\n"), nil
}

func heading(file string) string {
	if scope(file) == "" {
		return file + ": covers every path"
	}
	return sanitize.Line(file) + ": covers paths under " + sanitize.Line(scope(file))
}
