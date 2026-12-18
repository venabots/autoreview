package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	newer   = "11111111-1111-4111-8111-111111111111"
	older   = "22222222-2222-4222-8222-222222222222"
	derived = "33333333-3333-5333-a333-333333333333"
)

func TestEarlierIsTheNewestReviewOfThisCheckoutThatCanBeResumed(t *testing.T) {
	const (
		none      = "no review of PR #7 left a claude session in this checkout"
		notHere   = none
		open      = "PR #7's review session is open in another tab or process"
		notAnID   = "$(rm -rf ~)"
		noSession = ""
	)
	cases := []struct {
		name     string
		recorded []string
		here     []string
		onDisk   []string
		open     []string
		want     Found
		why      string
	}{
		{"the newest one wins", []string{newer, older}, []string{newer, older}, nil, nil, Found{ID: newer}, ""},
		{"a newer one of another checkout is passed over and said", []string{newer, older}, []string{older}, nil, nil, Found{ID: older, Older: true}, ""},
		{"a newer review with no session is passed over and said", []string{noSession, older}, []string{older}, nil, nil, Found{ID: older, Older: true}, ""},
		{"an id that is not UUID-shaped is passed over and said", []string{notAnID, older}, []string{notAnID, older}, nil, nil, Found{ID: older, Older: true}, ""},
		{"an open newest one is refused, and no older one is offered", []string{newer, older}, []string{newer, older}, nil, []string{newer}, Found{}, open},
		{"the derived id in the ledger needs no directory", []string{newer, derived}, nil, []string{derived}, nil, Found{ID: derived, Older: true}, ""},
		{"the derived id comes after the ledger", []string{newer}, nil, []string{derived}, nil, Found{ID: derived, Older: true}, ""},
		{"the derived id alone is not older", nil, nil, []string{derived}, nil, Found{ID: derived}, ""},
		{"an open derived id is refused", nil, nil, []string{derived}, []string{derived}, Found{}, open},
		{"reviews with none here are said", []string{newer}, nil, nil, nil, Found{}, notHere},
		{"nothing at all is said", nil, nil, nil, nil, Found{}, none},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			madeHere := func(id string) bool { return slices.Contains(c.here, id) }
			probe := Probe{
				Exists: func(id string) bool { return slices.Contains(c.onDisk, id) },
				InUse:  func(id string) bool { return slices.Contains(c.open, id) },
			}
			got, err := Earlier(c.recorded, derived, 7, madeHere, probe)
			why := ""
			if err != nil {
				why = err.Error()
			}
			if got != c.want || why != c.why {
				t.Errorf("Earlier = %+v, %q; want %+v, %q", got, why, c.want, c.why)
			}
		})
	}
}

func TestEarlierDoesNotChangeTheIDsItIsGiven(t *testing.T) {
	ids := []string{"not an id", older}
	madeHere := func(string) bool { return true }
	_, _ = Earlier(ids, derived, 7, madeHere, Probe{Exists: func(string) bool { return false }, InUse: func(string) bool { return false }})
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
	summaries := slices.Repeat([]string{`{"type":"summary"}`}, 200)
	cases := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"the first cwd is the checkout", []string{`{"type":"summary"}`, `{"type":"user","cwd":"/src/repo"}`}, true},
		{"a cwd in another checkout", []string{`{"type":"user","cwd":"/src/repo.worktree"}`}, false},
		{"the checkout with a trailing slash", []string{`{"type":"user","cwd":"/src/repo/"}`}, true},
		{"a later cwd does not count", []string{`{"cwd":"/src/repo"}`, `{"cwd":"/elsewhere"}`}, true},
		{"a cwd far down the file is read", append(slices.Clone(summaries), `{"cwd":"/src/repo"}`), true},
		{"no cwd at all cannot show it is here", []string{`{"type":"summary"}`, `not json`}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := storeWithLines(t, newer, c.lines...)
			if got := store.MadeIn(newer, "/src/repo"); got != c.want {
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
