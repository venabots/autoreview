package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/venabots/autoreview/internal/ledger"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/session"
)

const (
	firstReview = "11111111-1111-4111-8111-111111111111"
	lastReview  = "22222222-2222-4222-8222-222222222222"
)

// earlierWorld is a machine with a ledger and a Claude config directory.
type earlierWorld struct {
	env    map[string]string
	config string
	rc     repo.Context
}

func newEarlierWorld(t *testing.T) earlierWorld {
	t.Helper()
	home := t.TempDir()
	return earlierWorld{
		env: map[string]string{
			"HOME":              home,
			"AUTOREVIEW_LEDGER": filepath.Join(home, "ledger.jsonl"),
		},
		config: filepath.Join(home, ".claude"),
		rc:     repo.Context{Owner: "acme", Name: "widgets", Root: "/src/widgets"},
	}
}

func (w earlierWorld) transcript(t *testing.T, id, cwd string) {
	t.Helper()
	path := filepath.Join(w.config, "projects", "-escaped", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"type":"user","cwd":"`+cwd+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (w earlierWorld) recorded(t *testing.T, id string, finished int64) {
	t.Helper()
	err := ledger.Append(w.env["AUTOREVIEW_LEDGER"], ledger.ForReview(ledger.Review{
		Repo: w.rc.Slug(), PR: 7, Session: id,
		StartedAt: time.Unix(finished-60, 0), FinishedAt: time.Unix(finished, 0),
	}))
	if err != nil {
		t.Fatal(err)
	}
}

func (w earlierWorld) find(t *testing.T, open ...string) (string, bool, string) {
	t.Helper()
	inUse := func(_ context.Context, id string) bool {
		for _, o := range open {
			if o == id {
				return true
			}
		}
		return false
	}
	id, older, err := earlierSession(w.rc, func(k string) string { return w.env[k] }, inUse)(context.Background(), 7)
	if err != nil {
		return id, older, err.Error()
	}
	return id, older, ""
}

func TestTheLastReviewInTheLedgerIsResumedBeforeTheDerivedSession(t *testing.T) {
	w := newEarlierWorld(t)
	derived := session.ID(w.rc.Root, w.rc.Owner, w.rc.Name, 7)
	w.transcript(t, derived, w.rc.Root)
	w.transcript(t, firstReview, w.rc.Root)
	w.transcript(t, lastReview, w.rc.Root)
	w.recorded(t, lastReview, 2000)
	w.recorded(t, firstReview, 1000)

	if id, older, why := w.find(t); id != lastReview || older || why != "" {
		t.Errorf("found %q, %v, %q; want the last review's session", id, older, why)
	}
}

func TestTheDerivedSessionIsResumedWhenTheLedgerHasNone(t *testing.T) {
	w := newEarlierWorld(t)
	derived := session.ID(w.rc.Root, w.rc.Owner, w.rc.Name, 7)
	w.transcript(t, derived, w.rc.Root)
	w.env["AUTOREVIEW_LEDGER"] = "off"

	if id, older, why := w.find(t); id != derived || older || why != "" {
		t.Errorf("found %q, %v, %q; want the derived session", id, older, why)
	}
}

func TestASessionOfAnotherCheckoutIsNotResumedHere(t *testing.T) {
	w := newEarlierWorld(t)
	w.transcript(t, lastReview, "/src/widgets.other")
	w.recorded(t, lastReview, 2000)

	want := "no review of PR #7 left a claude session in this checkout"
	if id, _, why := w.find(t); id != "" || why != want {
		t.Errorf("found %q, %q; want nothing", id, why)
	}
}

func TestAnOpenLastReviewIsSaidAndAnOlderOneIsNotOffered(t *testing.T) {
	w := newEarlierWorld(t)
	w.transcript(t, firstReview, w.rc.Root)
	w.transcript(t, lastReview, w.rc.Root)
	w.recorded(t, firstReview, 1000)
	w.recorded(t, lastReview, 2000)

	if id, _, why := w.find(t, lastReview); id != "" || why != "PR #7's review session is open in another tab or process" {
		t.Errorf("found %q, %q; want the open session said", id, why)
	}
}

func TestAnOlderReviewIsResumedWhenTheLastHasNoClaudeSessionAndSaysSo(t *testing.T) {
	w := newEarlierWorld(t)
	w.transcript(t, firstReview, w.rc.Root)
	w.recorded(t, firstReview, 1000)
	w.recorded(t, lastReview, 2000)

	if id, older, why := w.find(t); id != firstReview || !older || why != "" {
		t.Errorf("found %q, %v, %q; want the older review, said to be older", id, older, why)
	}
}
