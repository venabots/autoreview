package reviews

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/gh"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/review"
	"github.com/venabots/autoreview/internal/sanitize"
	"github.com/venabots/autoreview/internal/trustedref"
)

// readme is the one file in Dir that is not a review: a note for people.
const readme = "README.md"

// maxReviews is the most reviews a repository may define. Each one is a
// call to GitHub for each head of each PR.
const maxReviews = 20

// Picker picks the review of each PR of one repository.
type Picker struct {
	GH   gh.Runner
	Repo repo.Context
	// Dir is where each picked review's prompt is written: a directory of
	// the run.
	Dir string
}

// Pick reads the repository's reviews at the default branch's commit and
// picks the one that covers every path the PR changes. The reviewers also
// get each REVIEW.md that covers a changed path, whichever review it picks.
// Each failure on the way fails the read, which holds the approval.
func (p Picker) Pick(ctx context.Context, pr prs.PR) review.RepoReview {
	r := trustedref.Reader{GH: p.GH, Repo: p.Repo}
	at, err := r.Ref(ctx)
	if err != nil {
		return failed(err.Error())
	}
	set, err := p.read(ctx, r, at)
	if err != nil {
		return failed(fmt.Sprintf("reading %s from %s: %v", Dir, at, err))
	}
	changed, err := r.Changed(ctx, pr.Number)
	if err != nil {
		return failed(err.Error())
	}
	chosen, found, err := Pick(set, changed)
	if err != nil {
		return failed(err.Error())
	}
	guide, err := guidance(ctx, r, changed, at)
	if err != nil {
		return failed(err.Error())
	}
	file, err := p.write(chosen, guide)
	if err != nil {
		return failed(fmt.Sprintf("writing the review's prompt: %v", err))
	}
	level, narrowedBy := Narrowing(set, changed)
	return review.RepoReview{Standard: !found, Name: chosen.Name, File: file, Verdicts: level, NarrowedBy: narrowedBy}
}

// read is every review in Dir at the commit, or none when there is no Dir.
func (p Picker) read(ctx context.Context, r trustedref.Reader, at trustedref.Ref) ([]Review, error) {
	entries, err := r.List(ctx, Dir, at.Commit)
	if trustedref.NotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var set []Review
	for _, entry := range entries {
		if entry.Name == readme {
			continue
		}
		if entry.Type != "file" {
			return nil, fmt.Errorf("%s holds %s, which is not a review file", Dir, entry.Name)
		}
		if len(set) == maxReviews {
			return nil, fmt.Errorf("%s holds more than %d reviews", Dir, maxReviews)
		}
		raw, err := r.Fetch(ctx, Dir+"/"+entry.Name, at.Commit)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name, err)
		}
		one, err := Parse(entry.Name, raw)
		if err != nil {
			return nil, err
		}
		set = append(set, one)
	}
	return set, nil
}

// write puts the review's prompt and the guidance in a file of the run's
// own, which the reviewers read, or gives "" when there is neither. The
// checkout's copy may be on any branch, so it is never the one they read.
func (p Picker) write(chosen Review, guide string) (string, error) {
	text, name := chosen.Prompt, cmp.Or(chosen.Name, "standard")
	switch {
	case text == "" && guide == "":
		return "", nil
	case text == "":
		text = guide
	case guide != "":
		text = strings.TrimRight(text, "\n") + "\n\n" + guide
	}
	f, err := os.CreateTemp(p.Dir, "review-"+name+"-*.md")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return f.Name(), err
}

func failed(why string) review.RepoReview {
	return review.RepoReview{Why: sanitize.Line(why)}
}

// Defined says the default branch defines at least one review, or has a
// REVIEW.md at its root, which covers every PR. The run asks once, before
// it starts, to refuse a copy of a skill that would ignore them. A
// REVIEW.md in a directory covers only some PRs, and is found with them.
func Defined(ctx context.Context, run gh.Runner, rc repo.Context) (bool, error) {
	r := trustedref.Reader{GH: run, Repo: rc}
	at, err := r.Ref(ctx)
	if err != nil {
		return false, err
	}
	entries, err := r.List(ctx, Dir, at.Commit)
	if err != nil && !trustedref.NotFound(err) {
		return false, fmt.Errorf("reading %s from %s: %w", Dir, at, err)
	}
	// Any entry but the README counts, a stray file too: read fails on it,
	// and the run must not start with copies that the fix would then need.
	if slices.ContainsFunc(entries, func(e trustedref.Entry) bool { return e.Name != readme }) {
		return true, nil
	}
	root, err := guidance(ctx, r, []string{guidanceFile}, at)
	return root != "", err
}
