package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	newer = "11111111-1111-4111-8111-111111111111"
	older = "22222222-2222-4222-8222-222222222222"
)

func probeOf(onDisk, open []string) Probe {
	return Probe{
		Exists: func(id string) bool { return slices.Contains(onDisk, id) },
		InUse:  func(id string) bool { return slices.Contains(open, id) },
	}
}

func TestEarlierIsTheNewestSessionThatIsOnDiskAndNotOpen(t *testing.T) {
	cases := []struct {
		name   string
		ids    []string
		onDisk []string
		open   []string
		want   string
		why    string
	}{
		{"the newest one wins", []string{newer, older}, []string{newer, older}, nil, newer, ""},
		{"one that is gone is passed over", []string{newer, older}, []string{older}, nil, older, ""},
		{"an id that is not UUID-shaped is passed over", []string{"$(rm -rf ~)", older}, []string{"$(rm -rf ~)", older}, nil, older, ""},
		{"none on disk is said", []string{newer, older}, nil, nil, "", "no review of PR #7 left a session in this checkout"},
		{"no ids is said", nil, nil, nil, "", "no review of PR #7 left a session in this checkout"},
		{"an open newest one is said, not passed over", []string{newer, older}, []string{newer, older}, []string{newer}, "", "PR #7's last review session is open in another tab or process"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Earlier(c.ids, 7, probeOf(c.onDisk, c.open))
			why := ""
			if err != nil {
				why = err.Error()
			}
			if got != c.want || why != c.why {
				t.Errorf("Earlier = %q, %q; want %q, %q", got, why, c.want, c.why)
			}
		})
	}
}

func TestEarlierDoesNotChangeTheIDsItIsGiven(t *testing.T) {
	ids := []string{"not an id", older}
	_, _ = Earlier(ids, 7, probeOf([]string{older}, nil))
	if !slices.Equal(ids, []string{"not an id", older}) {
		t.Errorf("the ids are now %q", ids)
	}
}

func storeWithLines(t *testing.T, id string, lines ...string) Store {
	t.Helper()
	config := t.TempDir()
	path := filepath.Join(config, "projects", "-escaped", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return StoreIn(config)
}

func TestMadeInSaysWhichCheckoutATranscriptBelongsTo(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		dir   string
		want  bool
	}{
		{"the first cwd is the checkout", []string{`{"type":"summary"}`, `{"type":"user","cwd":"/src/repo"}`}, "/src/repo", true},
		{"a cwd in another checkout", []string{`{"type":"user","cwd":"/src/repo.worktree"}`}, "/src/repo", false},
		{"the checkout with a trailing slash", []string{`{"type":"user","cwd":"/src/repo/"}`}, "/src/repo", true},
		{"a later cwd does not count", []string{`{"cwd":"/src/repo"}`, `{"cwd":"/elsewhere"}`}, "/src/repo", true},
		{"no cwd at all is taken", []string{`{"type":"summary"}`, `not json`}, "/src/repo", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := storeWithLines(t, newer, c.lines...)
			if got := store.MadeIn(newer, c.dir); got != c.want {
				t.Errorf("MadeIn = %v, want %v", got, c.want)
			}
		})
	}
	if StoreIn(t.TempDir()).MadeIn(newer, "/src/repo") {
		t.Error("MadeIn is true for a session with no transcript")
	}
}

func TestMadeInFollowsALinkToTheCheckout(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	store := storeWithLines(t, newer, `{"cwd":"`+real+`"}`)
	if !store.MadeIn(newer, link) {
		t.Error("a transcript made in the checkout is refused when the root is a link to it")
	}
}
