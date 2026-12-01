package reviews

import (
	"fmt"
	"strings"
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
// beside it. Two reviews that both cover the PR are an error. Picked by
// name order, the one passed over might be the one that holds the approval.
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
