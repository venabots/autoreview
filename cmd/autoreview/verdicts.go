package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/cli"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/review"
	"github.com/venabots/autoreview/internal/sanitize"
	"github.com/venabots/autoreview/internal/session"
	"github.com/venabots/autoreview/internal/skills"
	"github.com/venabots/autoreview/internal/task"
)

// verdictSkills are the skills that submit a verdict, and so read
// --verdicts.
var verdictSkills = []string{"auto-review", "recheck-pr"}

// verdictCopies refuses a verdict level that a skill the agent will run
// does not know. An older auto-review hands its options on to
// panel-review.sh, which stops on one it does not know, or it ignores the
// option and approves. Found at the first review, that is a review that
// posted the verdict the person turned off.
//
// The bundled copies know every option of this build. The copy that runs
// is the agent's installed one when there is one: Claude Code reads it
// before the staged copies, and codex reads only its own.
func verdictCopies(cfg cli.Config, o review.Orchestrator, source skills.Source, repoRoot string) error {
	// Under --no-post the review runs panel-review, which submits no
	// verdict and is given no --verdicts.
	levels, ceiling := runLevels(cfg)
	if len(levels) == 0 && ceiling == review.RiskNone || cfg.NoPost {
		return nil
	}
	roots := task.SkillRoots(o, os.Getenv("HOME"), os.Getenv("CODEX_HOME"), session.ConfigDir(os.Getenv), repoRoot)
	for _, name := range verdictSkills {
		path, ok := copyThatRuns(o, name, roots, source)
		if !ok {
			continue
		}
		if err := knowsLevels(cfg, path, name, levels); err != nil {
			return err
		}
		if ceiling != review.RiskNone && !mentions(path, review.MaxRiskFlag) {
			return fmt.Errorf("review.approve_others_up_to is %s, but %s does not know %s; update that copy of %s, or remove it so the bundled one runs",
				ceiling, path, review.MaxRiskFlag, name)
		}
	}
	return nil
}

// knowsLevels refuses a copy at path that does not know --verdicts, or one
// of the levels, when the run carries any.
func knowsLevels(cfg cli.Config, path, name string, levels []review.Verdicts) error {
	if len(levels) == 0 {
		return nil
	}
	if !mentions(path, review.VerdictsFlag) {
		return fmt.Errorf("review.verdicts is %s, but %s does not know %s; update that copy of %s, or remove it so the bundled one runs",
			cfg.Verdicts, path, review.VerdictsFlag, name)
	}
	for _, level := range levels {
		if !mentions(path, level.String()) {
			return fmt.Errorf("%s does not know %s %s, which the settings need; update that copy of %s, or remove it so the bundled one runs",
				path, review.VerdictsFlag, level, name)
		}
	}
	return nil
}

// runLevels is every verdict level other than the default that a review
// in this run can carry, and the risk ceiling it can carry, or RiskNone.
// They are the levels of a named author's PR and of anyone else's, and,
// under a ceiling, the level without the approval that the risk script
// gives a PR it holds. A copy that knew --verdicts and not the level would
// ignore it, and one that did not know --max-risk would approve a
// migration: either one approves a PR the person means to check first.
func runLevels(cfg cli.Config) ([]review.Verdicts, review.Risk) {
	var out []review.Verdicts
	ceiling := review.RiskNone
	add := func(level review.Verdicts) {
		if level != review.VerdictsAll && !slices.Contains(out, level) {
			out = append(out, level)
		}
	}
	level, _ := review.LevelFor(true, cfg.Verdicts, cfg.ApproveOthersUpTo)
	add(level)
	if len(cfg.ApproveAuthors) > 0 {
		level, ceiling = review.LevelFor(false, cfg.Verdicts, cfg.ApproveOthersUpTo)
		add(level)
	}
	if ceiling != review.RiskNone {
		add(cfg.Verdicts.WithoutApproval())
	}
	return out, ceiling
}

// reviewFileCopies refuses a copy of a skill that reviews and does not know
// --review-file, when the repository defines reviews. It would review an
// ADR as code. Under --no-post the review runs panel-review alone.
func reviewFileCopies(cfg cli.Config, o review.Orchestrator, source skills.Source, repoRoot string) error {
	names := []string{"auto-review", "recheck-pr", "panel-review"}
	if cfg.NoPost {
		names = []string{"panel-review"}
	}
	roots := task.SkillRoots(o, os.Getenv("HOME"), os.Getenv("CODEX_HOME"), session.ConfigDir(os.Getenv), repoRoot)
	for _, name := range names {
		path, ok := copyThatRuns(o, name, roots, source)
		if !ok {
			continue
		}
		if word, known := knowsReviews(path, name); !known {
			return staleCopyError{fmt.Errorf("the repository says how to review its PRs, but %s does not know %s; update that copy of %s, or remove it so the bundled one runs",
				path, word, name)}
		}
	}
	return nil
}

// staleCopyError is a copy that cannot read the repository's reviews. The
// run says more about it when it could not ask GitHub for the reviews, and
// says nothing more about an error the settings file caused.
type staleCopyError struct{ error }

func (e staleCopyError) Unwrap() error { return e.error }

// knowsReviews says the copy at path knows what a repository's review can
// send it, or the first word it does not know. A review's verdicts can
// narrow a PR to any level, and a copy that ignored the level would post
// the verdict the review holds back. panel-review gives no verdict.
func knowsReviews(path, name string) (string, bool) {
	words := []string{review.ReviewFileFlag}
	if name != "panel-review" {
		words = append(words, review.VerdictsFlag, review.VerdictsApproveOnly.String(),
			review.VerdictsCommentOnly.String(), review.VerdictsRequestChangesOnly.String())
	}
	for _, word := range words {
		if !mentions(path, word) {
			return word, false
		}
	}
	return "", true
}

// staleReviewCopy is why a copy that the orchestrator or the fallback runs
// cannot read the repository's reviews, or "". A repository that defines
// none at the start can add one while the run watches.
func staleReviewCopy(p prepared, cfg cli.Config, source skills.Source, repoRoot string) string {
	for _, o := range append([]review.Orchestrator{cfg.Orchestrator}, fallbackOf(p)...) {
		if err := reviewFileCopies(cfg, o, source, repoRoot); err != nil {
			return err.Error()
		}
	}
	return ""
}

func fallbackOf(p prepared) []review.Orchestrator {
	if p.fallback == nil {
		return nil
	}
	return []review.Orchestrator{*p.fallback}
}

// heldForStaleCopy holds the approval of a PR whose repository review a
// copy that runs cannot read. The copy would review an ADR as code, ignore
// the level the review narrows to, or stop on the file that holds each
// REVIEW.md.
func heldForStaleCopy(pick func(context.Context, prs.PR) review.RepoReview, stale string) func(context.Context, prs.PR) review.RepoReview {
	if stale == "" {
		return pick
	}
	return func(ctx context.Context, pr prs.PR) review.RepoReview {
		got := pick(ctx, pr)
		if got.File == "" && got.Name == "" && got.Verdicts == nil {
			return got
		}
		return review.RepoReview{Why: sanitize.Line(stale)}
	}
}

// copyThatRuns is the SKILL.md the agent reads for name. It is false for
// the bundled copy, and for a skill that is not there at all, which the
// check for missing skills reports.
func copyThatRuns(o review.Orchestrator, name string, roots []string, source skills.Source) (string, bool) {
	for _, root := range roots {
		if path := filepath.Join(root, name, "SKILL.md"); exists(path) {
			return path, true
		}
	}
	if path := filepath.Join(source.Dir, name, "SKILL.md"); o.DiscoversStagedSkills() && source.Kind == skills.FromDir && exists(path) {
		return path, true
	}
	return "", false
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func mentions(path, word string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(raw), word)
}

// withVerdictCopies checks the copies the orchestrator and the fallback
// will run. A fallback the person named must know the option, as the
// orchestrator must. An automatic one that does not is dropped with the
// reason, as one that lacks the skills is.
func withVerdictCopies(p prepared, cfg cli.Config, source skills.Source, repoRoot string, repoReviews bool) (prepared, error) {
	copies := func(o review.Orchestrator) error {
		if err := verdictCopies(cfg, o, source, repoRoot); err != nil {
			return err
		}
		if !repoReviews {
			return nil
		}
		return reviewFileCopies(cfg, o, source, repoRoot)
	}
	if err := copies(cfg.Orchestrator); err != nil {
		return prepared{}, err
	}
	if p.fallback == nil {
		return p, nil
	}
	err := copies(*p.fallback)
	switch {
	case err == nil:
		return p, nil
	case cfg.Fallback.Kind == review.FallbackSpec:
		return prepared{}, fmt.Errorf("--fallback %s: %w", p.fallback.Label(), err)
	}
	p.fallback, p.fallbackLine = nil, "none ("+err.Error()+")"
	return p, nil
}
