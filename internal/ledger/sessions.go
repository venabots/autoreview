package ledger

import (
	"cmp"
	"slices"
)

// Sessions is the session of each review of PR pr in repo ("owner/name"),
// newest first. A person who asks about a PR wants its last review, and
// the file is in the order written, which two runs can interleave.
//
// A panel run is not a review of the PR, so its session is left out.
func Sessions(records []Record, repo string, pr int) []string {
	mine := slices.DeleteFunc(slices.Clone(records), func(r Record) bool {
		return r.Source != sourceReview || r.Repo == nil || *r.Repo != repo ||
			r.PR == nil || *r.PR != uint64(pr) || r.Session == nil || *r.Session == ""
	})
	slices.SortStableFunc(mine, func(a, b Record) int { return cmp.Compare(b.At, a.At) })
	ids := make([]string, len(mine))
	for i, r := range mine {
		ids[i] = *r.Session
	}
	return ids
}
