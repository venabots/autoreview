// Package trustedref reads a repository's own rules for its PRs as GitHub
// has them on the default branch, at one commit, never from a PR or from a
// PR's base. It also lists the paths a PR changes, which the rules judge.
//
// A PR's base can be any branch, and anyone who can push to that branch
// could rewrite the rules the PR is judged by. The default branch is
// trusted as far as its rules go: where they require a reviewed PR, a
// change reaches it only through a review.
package trustedref

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/venabots/autoreview/internal/gh"
	"github.com/venabots/autoreview/internal/repo"
)

// query asks for the default branch and the commit it is at in one answer,
// so the name and the commit come from the same moment.
const query = `
      query($owner:String!, $name:String!) {
        repository(owner:$owner, name:$name) {
          defaultBranchRef { name target { oid } }
        }
      }`

// commitID is a whole commit id, SHA-1 or SHA-256. GitHub would read
// anything else as the name of a branch or a tag, which a push can move.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Reader reads one repository through gh.
type Reader struct {
	GH   gh.Runner
	Repo repo.Context
}

// Ref is one commit of the default branch, fixed for a whole read, so two
// files never come from two different commits.
type Ref struct {
	Branch string
	Commit string
}

// String names the commit for a person: the branch and a short id.
func (r Ref) String() string {
	return r.Branch + " at " + r.Commit[:12]
}

// Ref asks GitHub for the default branch's commit. A repository with no
// default branch, or an answer without a whole commit id, is an error: read
// by name instead, a move of the branch mid-read could hand two files from
// two different commits.
func (r Reader) Ref(ctx context.Context) (Ref, error) {
	raw, err := r.GH(ctx, "api", "graphql", "-F", "owner="+r.Repo.Owner, "-F", "name="+r.Repo.Name, "-f", "query="+query)
	if err != nil {
		return Ref{}, fmt.Errorf("asking GitHub for the default branch: %w", err)
	}
	var answer struct {
		Data struct {
			Repository struct {
				DefaultBranchRef *struct {
					Name   string `json:"name"`
					Target struct {
						Oid string `json:"oid"`
					} `json:"target"`
				} `json:"defaultBranchRef"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return Ref{}, fmt.Errorf("reading GitHub's answer for the default branch: %w", err)
	}
	ref := answer.Data.Repository.DefaultBranchRef
	switch {
	case ref == nil || ref.Name == "":
		return Ref{}, errors.New("GitHub gave no default branch")
	case !commitID.MatchString(ref.Target.Oid):
		return Ref{}, fmt.Errorf("GitHub gave %q as the commit of %s", ref.Target.Oid, ref.Name)
	}
	return Ref{Branch: ref.Name, Commit: ref.Target.Oid}, nil
}

// Fetch reads one file of the repository as the commit has it. The ref
// goes as a field, so a name that holds '#' or '&' cannot cut the query.
func (r Reader) Fetch(ctx context.Context, path, commit string) ([]byte, error) {
	return r.GH(ctx, "api", "--method", "GET", "-H", "Accept: application/vnd.github.raw",
		r.contents(path), "-f", "ref="+commit)
}

func (r Reader) contents(path string) string {
	return fmt.Sprintf("repos/%s/%s/contents/%s", r.Repo.Owner, r.Repo.Name, path)
}

// Entry is one entry of a directory: its name, and file or dir.
type Entry struct {
	Name string
	Type string
}

// List is the entries of one directory as the commit has it. A path that is
// a file and not a directory is an error.
func (r Reader) List(ctx context.Context, dir, commit string) ([]Entry, error) {
	out, err := r.GH(ctx, "api", "--method", "GET", r.contents(dir), "-f", "ref="+commit,
		"--jq", `if type == "array" then .[] | [.name, .type] | @tsv else error("not a directory") end`)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, row := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if name, kind, found := strings.Cut(row, "\t"); found {
			entries = append(entries, Entry{Name: name, Type: kind})
		}
	}
	return entries, nil
}

// NotFound says gh failed because the file is not there. Every other
// failure is a failure: a GitHub that answers 503 must not read as a
// repository that has no rules.
func NotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "(HTTP 404)")
}

// MaxFiles is the most files GitHub lists for one PR. A PR at the limit may
// change more, and a rule that never saw them cannot judge them.
const MaxFiles = 3000

// Changed is every path the PR changes, with the old path of a rename too:
// a file moved out of a path a rule guards changes that path.
func (r Reader) Changed(ctx context.Context, pr int) ([]string, error) {
	out, err := r.GH(ctx, "api", "--paginate",
		fmt.Sprintf("repos/%s/%s/pulls/%d/files?per_page=100", r.Repo.Owner, r.Repo.Name, pr),
		"--jq", `.[] | [.filename, .previous_filename // ""] | @tsv`)
	if err != nil {
		return nil, fmt.Errorf("listing the PR's files: %w", err)
	}
	var paths []string
	files := 0
	for _, row := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if row == "" {
			continue
		}
		files++
		name, previous, _ := strings.Cut(row, "\t")
		paths = append(paths, name)
		if previous != "" {
			paths = append(paths, previous)
		}
	}
	if files >= MaxFiles {
		return nil, fmt.Errorf("the PR changes %d files or more, and GitHub lists no more", MaxFiles)
	}
	return paths, nil
}
