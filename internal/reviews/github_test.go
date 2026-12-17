package reviews

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/review"
)

const (
	trustedCommit = "0123456789abcdef0123456789abcdef01234567"
	contentsAt    = "repos/acme/widgets/contents/"
	filesAt       = "repos/acme/widgets/pulls/9/files?per_page=100"
	lookup        = "default branch"
	files         = "files"
	texts         = "texts"
)

type answer struct {
	out string
	err error
}

func ok(out string) answer { return answer{out: out} }

func fails(msg string) answer { return answer{err: errors.New(msg)} }

func at(path, ref string) string { return path + "@" + ref }

// github answers each call by what it asks for: a path at a ref, the
// default branch, or the PR's files. A call with no answer is a 404, as
// GitHub gives for a path that is not there.
type github map[string]answer

func (g github) run(_ context.Context, args ...string) ([]byte, error) {
	if strings.Contains(args[len(args)-1], "... on Blob") {
		return g.texts(args)
	}
	a, found := g[callOf(args)]
	if !found {
		return nil, errors.New("gh api: gh: Not Found (HTTP 404)")
	}
	return []byte(a.out), a.err
}

// texts answers the one query that asks for many files: a null for each
// path with no answer.
func (g github) texts(args []string) ([]byte, error) {
	if a, found := g[texts]; found {
		return []byte(a.out), a.err
	}
	found := map[string]any{}
	for _, arg := range args {
		if alias, name, isPath := strings.Cut(arg, "="+trustedCommit+":"); isPath {
			found[alias] = nil
			if a, there := g[at(name, trustedCommit)]; there {
				found[alias] = map[string]any{"text": a.out}
			}
		}
	}
	return json.Marshal(map[string]any{"data": map[string]any{"repository": found}})
}

func (g github) with(key string, a answer) github {
	next := maps.Clone(g)
	next[key] = a
	return next
}

func callOf(args []string) string {
	var path, ref string
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "query="):
			return lookup
		case arg == filesAt:
			return files
		case strings.HasPrefix(arg, contentsAt):
			path = strings.TrimPrefix(arg, contentsAt)
		case strings.HasPrefix(arg, "ref="):
			ref = strings.TrimPrefix(arg, "ref=")
		}
	}
	return at(path, ref)
}

// withADR is a repository whose default branch defines the adr review, and
// a PR that changes one ADR.
func withADR() github {
	return github{
		lookup:                           ok(`{"data":{"repository":{"defaultBranchRef":{"name":"main","target":{"oid":"` + trustedCommit + `"}}}}}`),
		at(Dir, trustedCommit):           ok("adr.md\tfile\nREADME.md\tfile\n"),
		at(Dir+"/adr.md", trustedCommit): ok(adrFile),
		files:                            ok("docs/adr/0001.md\t\n"),
	}
}

func picker(t *testing.T, g github) Picker {
	return Picker{GH: g.run, Repo: repo.Context{Owner: "acme", Name: "widgets", Root: "/repo"}, Dir: t.TempDir()}
}

func pr9() prs.PR { return prs.PR{Number: 9, Base: "main", Head: "abc123"} }

func TestThePRGetsTheReviewOfTheDefaultBranchAndItsPromptIsWrittenForTheReviewers(t *testing.T) {
	p := picker(t, withADR())
	got := p.Pick(context.Background(), pr9())
	if got.Failed() || got.Name != "adr" || got.Verdicts == nil || *got.Verdicts != review.VerdictsCommentOnly {
		t.Fatalf("Pick = %+v, want the adr review at comment-only", got)
	}
	if filepath.Dir(got.File) != p.Dir {
		t.Errorf("the prompt is at %s, outside the run's directory %s", got.File, p.Dir)
	}
	body, err := os.ReadFile(got.File)
	if err != nil || !strings.HasPrefix(string(body), "## ADR review") {
		t.Errorf("the prompt file holds %q, %v", body, err)
	}
}

// A repository with no reviews, and a PR that no review covers, get the
// standard review. Nothing is written for them.
func TestAPRNoReviewCoversGetsTheStandardReview(t *testing.T) {
	cases := []struct {
		name string
		g    github
	}{
		{"no directory of reviews", withADR().with(at(Dir, trustedCommit), fails("gh api: Not Found (HTTP 404)"))},
		{"a PR that changes code too", withADR().with(files, ok("docs/adr/0001.md\t\nmain.go\t\n"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := picker(t, c.g)
			got := p.Pick(context.Background(), pr9())
			if !got.Standard || got.Name != "" || got.File != "" {
				t.Errorf("Pick = %+v, want the standard review", got)
			}
			if entries, _ := os.ReadDir(p.Dir); len(entries) > 0 {
				t.Errorf("wrote %d files for the standard review", len(entries))
			}
		})
	}
}

// A PR that changes an ADR and code gets the standard prompt, and the ADR
// review's level still narrows it.
func TestAMixedPRGetsTheStandardPromptAtTheNarrowerLevel(t *testing.T) {
	got := picker(t, withADR().with(files, ok("docs/adr/0001.md\t\nmain.go\t\n"))).Pick(context.Background(), pr9())
	if !got.Standard || got.File != "" || got.Verdicts == nil || *got.Verdicts != review.VerdictsCommentOnly || !slices.Equal(got.NarrowedBy, []string{"adr"}) {
		t.Errorf("Pick = %+v, want the standard review at comment-only, narrowed by adr", got)
	}
}

// A directory that holds only a README defines no review. Anything else in
// it counts: a stray file fails each PR's read, so the run asks for copies
// that know --review-file as it would for a real review.
func TestAnythingButAReadmeDefinesAReview(t *testing.T) {
	for listing, want := range map[string]bool{
		"README.md\tfile\n":               false,
		"old\tdir\nnotes.txt\tfile\n":     true,
		"README.md\tfile\nadr.md\tfile\n": true,
	} {
		g := withADR().with(at(Dir, trustedCommit), ok(listing))
		got, err := Defined(context.Background(), g.run, repo.Context{Owner: "acme", Name: "widgets"})
		if err != nil || got != want {
			t.Errorf("Defined(%q) = %v %v, want %v", listing, got, err, want)
		}
	}
}

// Every failure on the way fails the read, and a failed read holds the
// approval: a GitHub that answers 503 must not read as a repository with no
// reviews.
func TestAReadThatFailsSaysWhy(t *testing.T) {
	cases := []struct {
		name string
		g    github
		why  string
	}{
		{"no default branch", withADR().with(lookup, fails("HTTP 502")), "default branch"},
		{"the directory does not answer", withADR().with(at(Dir, trustedCommit), fails("gh: HTTP 503")), "503"},
		{"a review does not answer", withADR().with(at(Dir+"/adr.md", trustedCommit), fails("gh: HTTP 503")), "adr.md"},
		{"a review with a mistake", withADR().with(at(Dir+"/adr.md", trustedCommit), ok("no header\n")), "+++"},
		{"a directory inside", withADR().with(at(Dir, trustedCommit), ok("adr.md\tfile\nold\tdir\n")), "old"},
		{"the PR's files do not answer", withADR().with(files, fails("gh: HTTP 503")), "PR's files"},
		{"the guidance does not answer", withADR().with(texts, fails("gh: HTTP 503")), "REVIEW.md"},
		{"two reviews cover the PR", withADR().
			with(at(Dir, trustedCommit), ok("adr.md\tfile\ndocs.md\tfile\n")).
			with(at(Dir+"/docs.md", trustedCommit), ok("+++\npaths = [\"docs/**\"]\n+++\nCheck the docs.\n")), "adr, docs"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := picker(t, c.g).Pick(context.Background(), pr9())
			if !got.Failed() || !strings.Contains(got.Why, c.why) {
				t.Errorf("Pick = %+v, want a failed read that names %q", got, c.why)
			}
		})
	}
}

// The reviews are read at the default branch's commit whatever the PR's
// base: anyone who can push to a base branch could rewrite the review the
// PR is judged by.
func TestTheReviewsAreReadAtTheDefaultBranchsCommit(t *testing.T) {
	var refs []string
	g := withADR()
	run := func(ctx context.Context, args ...string) ([]byte, error) {
		for _, arg := range args {
			if ref, found := strings.CutPrefix(arg, "ref="); found {
				refs = append(refs, ref)
			}
		}
		return g.run(ctx, args...)
	}
	p := Picker{GH: run, Repo: repo.Context{Owner: "acme", Name: "widgets"}, Dir: t.TempDir()}
	stacked := prs.PR{Number: 9, Base: "feature/base", Head: "abc123"}
	if got := p.Pick(context.Background(), stacked); got.Name != "adr" {
		t.Fatalf("Pick = %+v", got)
	}
	for _, ref := range refs {
		if ref != trustedCommit {
			t.Errorf("read at %q, want only %s", ref, trustedCommit)
		}
	}
	if len(refs) == 0 {
		t.Error("nothing was read")
	}
}

// A REVIEW.md at the root covers every PR, so the run asks for copies that
// can read it before it starts. One that only names a risk script gives the
// reviewers nothing.
func TestARootREVIEWmdCountsAsAReviewWhenItSaysSomethingToReviewers(t *testing.T) {
	for body, want := range map[string]bool{
		"Check the money.\n":           true,
		"Risk script: `bin/pr-risk`\n": false,
	} {
		g := github{lookup: withADR()[lookup], at("REVIEW.md", trustedCommit): ok(body)}
		got, err := Defined(context.Background(), g.run, repo.Context{Owner: "acme", Name: "widgets"})
		if err != nil || got != want {
			t.Errorf("Defined with %q = %v %v, want %v", body, got, err, want)
		}
	}
}
