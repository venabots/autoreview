package reviews

import (
	"context"
	"fmt"
	"os"
	"slices"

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
// picks the one that covers every path the PR changes. Each failure on the
// way fails the read, which holds the approval.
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
	if len(set) == 0 {
		return review.RepoReview{Standard: true}
	}
	changed, err := r.Changed(ctx, pr.Number)
	if err != nil {
		return failed(err.Error())
	}
	chosen, found, err := Pick(set, changed)
	level, narrowedBy := Narrowing(set, changed)
	switch {
	case err != nil:
		return failed(err.Error())
	case !found:
		return review.RepoReview{Standard: true, Verdicts: level, NarrowedBy: narrowedBy}
	}
	file, err := p.write(chosen)
	if err != nil {
		return failed(fmt.Sprintf("writing the prompt of %s: %v", chosen.Name, err))
	}
	return review.RepoReview{Name: chosen.Name, File: file, Verdicts: level, NarrowedBy: narrowedBy}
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

// write puts the review's prompt in a file of the run's own, which the
// reviewers read. The checkout's copy may be on any branch, so it is never
// the one they read.
func (p Picker) write(chosen Review) (string, error) {
	f, err := os.CreateTemp(p.Dir, "review-"+chosen.Name+"-*.md")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(chosen.Prompt)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return f.Name(), err
}

func failed(why string) review.RepoReview {
	return review.RepoReview{Why: sanitize.Line(why)}
}

// Defined says the default branch defines at least one review. The run
// asks once, before it starts, to refuse a copy of a skill that would
// ignore the reviews.
func Defined(ctx context.Context, run gh.Runner, rc repo.Context) (bool, error) {
	r := trustedref.Reader{GH: run, Repo: rc}
	at, err := r.Ref(ctx)
	if err != nil {
		return false, err
	}
	entries, err := r.List(ctx, Dir, at.Commit)
	if trustedref.NotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s from %s: %w", Dir, at, err)
	}
	// Any entry but the README counts, a stray file too: read fails on it,
	// and the run must not start with copies that the fix would then need.
	return slices.ContainsFunc(entries, func(e trustedref.Entry) bool { return e.Name != readme }), nil
}
