package ledger_test

import (
	"slices"
	"testing"

	"github.com/venabots/autoreview/internal/ledger"
)

func reviewOf(repo string, pr uint64, session string, at int64) ledger.Record {
	return ledger.Record{Source: "autoreview", Repo: to(repo), PR: to(pr), Session: to(session), At: at}
}

func TestSessionsAreThePRsReviewSessionsNewestFirst(t *testing.T) {
	panel := reviewOf("acme/widgets", 9, "panel", 400)
	panel.Source = "panel"
	noSession := reviewOf("acme/widgets", 9, "", 500)
	noSession.Session = nil
	records := []ledger.Record{
		reviewOf("acme/widgets", 9, "first", 100),
		reviewOf("acme/widgets", 9, "third", 300),
		reviewOf("acme/widgets", 9, "second", 200),
		reviewOf("acme/widgets", 10, "another PR", 350),
		reviewOf("acme/gadgets", 9, "another repo", 360),
		reviewOf("acme/widgets", 9, "", 370),
		panel,
		noSession,
		{Source: "autoreview", Session: to("no repo or PR"), At: 600},
	}
	before := slices.Clone(records)
	records = append(records, reviewOf("acme/widgets", 9, "same second, written later", 300))
	before = append(before, records[len(records)-1])

	got := ledger.Sessions(records, "acme/widgets", 9)
	if want := []string{"", "", "same second, written later", "third", "second", "first"}; !slices.Equal(got, want) {
		t.Errorf("Sessions = %q, want %q", got, want)
	}
	if !slices.EqualFunc(records, before, func(a, b ledger.Record) bool { return a.At == b.At }) {
		t.Error("Sessions reordered the records it was given")
	}
}
