package tui

import (
	"errors"
	"slices"
	"testing"
)

const earlierOf5 = "33333333-3333-4333-8333-333333333333"

func TestROnAPRWithNoReviewInThisRunResumesItsLastReviewFromAnEarlierRun(t *testing.T) {
	m, hs := reviewingModel(t, 150, 30)
	hs.earlier = earlierOf5

	next, cmd := press(t, m, "G").Update(keys["r"])
	m = next.(Model)
	wantOnScreen(t, m, "looking for PR #5's last review session")
	if cmd == nil {
		t.Fatal("r started nothing")
	}
	m = send(m, cmd())
	if !slices.Equal(hs.sought, []int{5}) {
		t.Errorf("the sessions of PRs %v were looked for, want PR 5's", hs.sought)
	}
	want := "PR 5 Resume: cd /sandbox/repo && claude --resume " + earlierOf5
	if len(hs.tabs) != 1 || hs.tabs[0] != want {
		t.Errorf("tabs opened: %q, want %q", hs.tabs, want)
	}
	wantOnScreen(t, m, "opened PR #5's last review in a new cmux tab")
}

func TestAnEarlierReviewThatCannotBeResumedIsSaidAndOpensNothing(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"none was found", errors.New("no review of PR #5 left a claude session in this checkout"),
			"could not reopen PR #5's last review: no review of PR #5 left a claude session in this checkout"},
		{"the words are other people's text", errors.New("ledger at /x\x1b[2J is unreadable"),
			"could not reopen PR #5's last review: ledger at /x[2J is unreadable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, hs := reviewingModel(t, 150, 30)
			hs.earlierErr = c.err
			next, cmd := press(t, m, "G").Update(keys["r"])
			m = send(next.(Model), cmd())
			wantOnScreen(t, m, c.want)
			if len(hs.tabs) != 0 {
				t.Errorf("a tab was opened: %q", hs.tabs)
			}
		})
	}
}

func TestAReviewOfThisRunIsResumedWithoutLookingForAnEarlierOne(t *testing.T) {
	m, hs := reviewingModel(t, 150, 30)
	next, cmd := press(t, m, "j", "j").Update(keys["r"])
	_ = send(next.(Model), cmd())
	if len(hs.sought) != 0 {
		t.Errorf("the run looked for earlier sessions of PRs %v", hs.sought)
	}
}

func TestASecondRWaitsForTheFirstSearchAndTheAgentToStart(t *testing.T) {
	m, hs := reviewingModel(t, 150, 30)
	hs.earlier = earlierOf5
	next, first := press(t, m, "G").Update(keys["r"])
	next, second := next.(Model).Update(keys["r"])
	m = next.(Model)
	wantOnScreen(t, m, "still looking for PR #5's last review session")
	if second != nil {
		t.Error("a second r started another search")
	}

	m = send(m, first())
	next, third := m.Update(keys["r"])
	wantOnScreen(t, next.(Model), "PR #5's review is opening")
	if third != nil {
		t.Error("r right after the tab opened started another search")
	}

	m = send(m, tickMsg(start.Add(launchGrace)))
	next, fourth := m.Update(keys["r"])
	if fourth == nil {
		t.Fatal("r after the agent had time to start started nothing")
	}
	_ = send(next.(Model), fourth())
	if len(hs.tabs) != 2 {
		t.Errorf("tabs opened: %q, want one for each search", hs.tabs)
	}
}

func TestASearchThatFoundNothingDoesNotHoldRBack(t *testing.T) {
	m, hs := reviewingModel(t, 150, 30)
	hs.earlierErr = errors.New("no review of PR #5 left a claude session in this checkout")
	next, first := press(t, m, "G").Update(keys["r"])
	m = send(next.(Model), first())
	if _, again := m.Update(keys["r"]); again == nil {
		t.Error("r after a search that found nothing started nothing")
	}
}

func TestAnOlderReviewSaysANewerOneCannotBeResumed(t *testing.T) {
	m, hs := reviewingModel(t, 150, 30)
	hs.earlier, hs.earlierOlder = earlierOf5, true
	next, cmd := press(t, m, "G").Update(keys["r"])
	m = send(next.(Model), cmd())
	wantOnScreen(t, m, "opened PR #5's older review in a new cmux tab; a newer review cannot be resumed here")
}
