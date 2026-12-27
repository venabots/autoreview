package reviews

import (
	"fmt"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/review"
)

// Covers says the review covers the path: a glob matches it and no ! glob
// takes it out.
func (r Review) Covers(name string) bool {
	in := false
	for _, glob := range r.Paths {
		if out, found := strings.CutPrefix(glob, "!"); found {
			if matchGlob(out, name) {
				return false
			}
			continue
		}
		in = in || matchGlob(glob, name)
	}
	return in
}

// coversAll says the review covers every changed path, and there is one.
func (r Review) coversAll(changed []string) bool {
	if len(changed) == 0 {
		return false
	}
	for _, name := range changed {
		if !r.Covers(name) {
			return false
		}
	}
	return true
}

// Pick is the review that covers every path the PR changes, or false when
// none does. A PR that changes paths of a review and paths outside it gets
// the standard review: one ADR file must not soften the review of the code
// beside it. Two reviews that both cover the PR are an error: neither can
// be dropped in silence, as the one dropped might be the one the
// repository meant.
func Pick(set []Review, changed []string) (Review, bool, error) {
	var found []Review
	for _, r := range set {
		if r.coversAll(changed) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return Review{}, false, nil
	case 1:
		return found[0], true, nil
	}
	names := make([]string, len(found))
	for i, r := range found {
		names[i] = r.Name
	}
	return Review{}, false, fmt.Errorf("the reviews %s all cover this PR; add a ! glob so only one does", strings.Join(names, ", "))
}

// Narrowing is the level that every review covering at least one changed
// path allows, and the names of the reviews that narrow it, or nil when no
// such review sets verdicts. A migration that ships with its model code
// gets the standard prompt, and the migration review's hold on the
// approval still applies: the code beside a migration must not release it.
func Narrowing(set []Review, changed []string) (*review.Verdicts, []string) {
	var level *review.Verdicts
	var names []string
	for _, r := range set {
		if r.Verdicts == nil || !slices.ContainsFunc(changed, r.Covers) {
			continue
		}
		next := *r.Verdicts
		if level != nil {
			next = level.Narrowed(next)
		}
		level, names = &next, append(names, r.Name)
	}
	return level, names
}
