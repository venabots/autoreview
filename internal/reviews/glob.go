package reviews

import (
	"errors"
	"path"
	"strings"
)

// doubleStar is the segment that stands for any number of whole segments.
const doubleStar = "**"

// matchGlob says the glob matches the path, one segment at a time, as
// path.Match matches one segment. ** stands for any number of whole
// segments, none included, so **/*.md matches README.md at the top too.
//
// It fills a table of which glob suffix matches which path suffix, so a
// glob with many ** segments costs the product of the two lengths. A
// backtracking match costs the path length to the power of the ** count,
// and a repository's glob could hold the look for minutes.
func matchGlob(glob, name string) bool {
	g, n := strings.Split(glob, "/"), strings.Split(name, "/")
	next := make([]bool, len(n)+1)
	next[len(n)] = true
	for gi := len(g) - 1; gi >= 0; gi-- {
		row := make([]bool, len(n)+1)
		for ni := len(n); ni >= 0; ni-- {
			row[ni] = segmentStep(g[gi], n, ni, row, next)
		}
		next = row
	}
	return next[0]
}

// segmentStep says glob segment seg, then the rest of the glob (next),
// matches the path from segment ni on. row holds the answers for this
// segment from ni+1 on.
func segmentStep(seg string, n []string, ni int, row, next []bool) bool {
	if seg == doubleStar {
		return next[ni] || ni < len(n) && row[ni+1]
	}
	if ni == len(n) {
		return false
	}
	ok, err := path.Match(seg, n[ni])
	return err == nil && ok && next[ni+1]
}

// checkGlob refuses a glob that no changed path could match as the person
// meant it: an empty one, an absolute one, one with a bad pattern, or one
// with an empty, . or .. segment. GitHub names a changed path from the
// repository root with none of those.
func checkGlob(glob string) error {
	body := strings.TrimPrefix(glob, "!")
	if body == "" || strings.HasPrefix(body, "/") {
		return errors.New("a glob is a path from the repository root, such as docs/adr/**")
	}
	for _, segment := range strings.Split(body, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return errors.New("a glob has no empty, . or .. segment")
		}
		if _, err := path.Match(segment, ""); err != nil {
			return err
		}
	}
	return nil
}
