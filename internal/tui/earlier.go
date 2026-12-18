package tui

import (
	"context"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/venabots/autoreview/internal/review"
)

// launchGrace is how long r waits after it opened a PR's earlier review
// before it looks for that review again. The tab can open before its agent
// starts, and the process check cannot see an agent that has not started.
const launchGrace = 5 * time.Second

// seek is r looking for a PR's review from an earlier run, or having just
// opened it. until is zero while the search runs.
type seek struct {
	pr    int
	until time.Time
}

// seekEarlier looks for the PR's last review from a run before this one. A
// second r waits for the first: both could pass the check that the session
// is free before either agent starts, and open one session twice.
func (m Model) seekEarlier(pr int) (tea.Model, tea.Cmd) {
	i := slices.IndexFunc(m.seeking, func(s seek) bool { return s.pr == pr })
	switch {
	case i >= 0 && m.seeking[i].until.IsZero():
		return m.flashed(fmt.Sprintf("still looking for PR #%d's last review session", pr)), nil
	case i >= 0 && m.now.Before(m.seeking[i].until):
		return m.flashed(fmt.Sprintf("PR #%d's review is opening", pr)), nil
	}
	m.seeking = append(withoutSeek(m.seeking, pr), seek{pr: pr})
	return m.flashed(fmt.Sprintf("looking for PR #%d's last review session", pr)), m.resumeEarlier(pr)
}

// sought takes the end of a search: a review that opened holds r back for
// launchGrace, and one that did not frees it at once.
func (m Model) sought(msg resumedMsg) Model {
	m.seeking = withoutSeek(m.seeking, msg.pr)
	if msg.err == nil {
		m.seeking = append(m.seeking, seek{pr: msg.pr, until: m.now.Add(launchGrace)})
	}
	return m
}

func withoutSeek(seeking []seek, pr int) []seek {
	return slices.DeleteFunc(slices.Clone(seeking), func(s seek) bool { return s.pr == pr })
}

// resumeEarlier opens the session of the PR's last review from a run
// before this one. The search reads the ledger and the process table, so
// it runs off the update loop with the tab launch.
//
// Only claude sessions are found, so the command is claude's whatever this
// run reviews with.
func (m Model) resumeEarlier(pr int) tea.Cmd {
	find, openTab, resume, root := m.act.EarlierSession, m.act.OpenTab, m.act.ResumeCommand, m.snap.Repo.Root
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
		defer cancel()
		id, older, err := find(ctx, pr)
		if err != nil {
			return resumedMsg{pr: pr, what: "last review", err: err, earlier: true}
		}
		what := "last review"
		if older {
			what = "older review"
		}
		where, err := openTab(ctx, resumeLabel(pr), resume(root, review.Claude().ReopenCommand(id)))
		return resumedMsg{pr: pr, what: what, where: where, err: err, earlier: true, older: older}
	}
}
