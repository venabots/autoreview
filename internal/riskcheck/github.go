package riskcheck

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/venabots/autoreview/internal/trustedref"
)

var (
	// namesLine is any line that starts to name a script, and scriptLine
	// one that names it as the file says: a path in backticks, alone.
	namesLine  = regexp.MustCompile(`(?m)^Risk script:`)
	scriptLine = regexp.MustCompile("(?m)^Risk script:[ \t]*`([^`\n]+)`[ \t]*$")
	// plainPath is a path inside the repository, with no leading slash.
	plainPath = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`)
)

// scriptPath is the script that REVIEW.md at the trusted commit names, or
// false when the commit has no REVIEW.md or the file names no script. A
// line that tries to name one and does not is an error, not "no script":
// read as none, a typo would drop the check without a word.
func (c Checker) scriptPath(ctx context.Context, at trustedref.Ref) (string, bool, error) {
	raw, err := c.reader().Fetch(ctx, "REVIEW.md", at.Commit)
	if trustedref.NotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading REVIEW.md from %s: %w", at, err)
	}
	return namedScript(string(raw))
}

func namedScript(text string) (string, bool, error) {
	switch named := len(namesLine.FindAllStringIndex(text, -1)); {
	case named == 0:
		return "", false, nil
	case named > 1:
		return "", false, errors.New("REVIEW.md names more than one risk script")
	}
	m := scriptLine.FindStringSubmatch(text)
	if m == nil || !plainPath.MatchString(m[1]) || dotSegment(m[1]) {
		return "", false, errors.New("REVIEW.md names a risk script that is not a plain path in backticks, such as `bin/pr-risk`")
	}
	return m[1], true, nil
}

func dotSegment(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}
