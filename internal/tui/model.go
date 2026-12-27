// Package tui is the full-screen view: every PR the run knows about on the
// left, and the selected one on the right, under two tabs.
//
// The view reads snapshots from the engine and sends it commands. It holds
// no run state of its own, only where the person is looking: which tab,
// which PR, how far the right pane is scrolled.
package tui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/words"
)

// Engine is the run, as the view sees it.
type Engine interface {
	Snapshot() *engine.Snapshot
	Changed() <-chan struct{}
	Do(engine.Command)
}

// Actions is what the view can do outside itself. The view runs no
// process: each of these is handed in.
type Actions struct {
	// Open opens one PR in the browser.
	Open func(ctx context.Context, pr int) error
	// OpenTab runs command in a new terminal, and says where it runs, as in
	// "a new cmux tab", or how to attach to it.
	OpenTab func(ctx context.Context, label, command string) (where string, err error)
	// ResumeCommand writes the command line that reopens a review in dir.
	ResumeCommand func(dir, reopen string) string
	// EarlierSession finds the session of PR pr's last review in this
	// checkout, from a run before this one, or says why there is none.
	// older says a newer review exists that cannot be resumed here. It reads
	// files and the process table, so the view calls it off the update loop.
	EarlierSession func(ctx context.Context, pr int) (id string, older bool, err error)
	// Transcript finds the transcript of a session, for the activity of a
	// review that is running.
	Transcript func(id string) (string, bool)
	// Copy puts text on the system clipboard. It may be nil: the view
	// also asks the terminal to do it.
	Copy func(ctx context.Context, text string) error
	// EditSettings opens the settings file in the person's editor, in this
	// terminal, and is the command that waits for the editor to close. The
	// view stops drawing until then. done hears why the editor or the file
	// it left failed, or nil. EditSettings is nil when the run has no
	// settings file.
	EditSettings func(done tea.ExecCallback) tea.Cmd
}

type tab int

const (
	tabReview tab = iota
	tabMine
)

// side is what the right pane shows.
type side int

const (
	sideDetail side = iota
	sideLog
)

// flashFor is how long a message stays in the footer.
const flashFor = 5 * time.Second

// flash is a message that takes the footer's left side for a few seconds:
// what a key just did, or why it did nothing.
type flash struct {
	text  string
	until time.Time
}

// Model is the view's state.
type Model struct {
	eng Engine
	act Actions

	snap    *engine.Snapshot
	reviews []reviewRow
	mine    []mineRow
	numbers [2][]int
	now     time.Time
	lay     layout

	tab       tab
	cursors   [2]cursor
	side      side
	pane      viewport.Model
	paneLines []string
	// paneKey names what the right pane shows. A different key means a
	// different PR or side, and the pane starts from its top again.
	paneKey string
	// sel is the text a drag in the right pane selected.
	sel selection

	// spin turns while the run is busy. spinning says its ticks are on the
	// way, so a look that starts does not start a second chain of them.
	spin     spinner.Model
	spinning bool

	// mouse is true while the view captures the mouse. Turned off, a drag
	// selects text in the terminal again.
	mouse    bool
	flash    flash
	quitting bool
	// modal is the box that is open over the screen, and has the keys.
	modal modal

	// The focus and question editors share the footer. A nonzero PR
	// keeps a question tied to the selection that opened it.
	input      textinput.Model
	editing    bool
	questionPR int
	// find is the find line; while it is open, it has the keys.
	find finder

	text reviewText
	log  logTail
	// tails follows each running review, by PR.
	tails map[int]followed
	// reopens is the removed worktrees r asked to make again, whose tab
	// opens when the engine says each is back.
	reopens []reopenWait
	// seeking is the PRs whose last review r looks for or just opened.
	seeking []seek
	// dark is true on a dark terminal. It picks the colors of a rendered
	// review.
	dark bool
}

// New makes the view for a run.
func New(eng Engine, act Actions) Model {
	m := Model{
		eng:   eng,
		act:   act,
		now:   time.Now(),
		pane:  viewport.New(),
		spin:  spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		input: textinput.New(),
		mouse: true,
		dark:  true,
	}
	m = m.withSnapshot(eng.Snapshot())
	m.input.Prompt = ""
	m.spinning = m.busy()
	return m
}

type snapshotMsg struct{ snap *engine.Snapshot }

type tickMsg time.Time

type openedMsg struct {
	pr  int
	err error
}

// copiedMsg says whether the clipboard outside the terminal took the
// text.
type copiedMsg struct{ err error }

type resumedMsg struct {
	pr int
	// what is "review", "last review", "older review" or "task".
	what  string
	where string
	err   error
	// earlier is a review from a run before this one. older says a newer
	// review of the PR cannot be resumed here.
	earlier, older bool
}

// Init starts what the view waits on: the engine's next change, the clock,
// the spinner when the run opens busy, and the terminal's answer about its
// background.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{waitForChange(m.eng), tick(), tea.RequestBackgroundColor}
	if m.spinning {
		cmds = append(cmds, m.spin.Tick)
	}
	return tea.Batch(cmds...)
}

// busy says something is in motion: the run reads the lists, or a review
// or a task is running. The spinner turns only then.
func (m Model) busy() bool {
	if m.snap.Looking {
		return true
	}
	for _, jobs := range [][]engine.Job{m.snap.Jobs, m.snap.Tasks} {
		for i := range jobs {
			switch jobs[i].State {
			case engine.JobRunning, engine.JobFinishing, engine.JobPreparing:
				return true
			}
		}
	}
	return false
}

// alive counts the reviews and tasks a quit would cut short or never
// start.
func (m Model) alive() int {
	reviews, tasks := m.aliveEach()
	return reviews + tasks
}

func (m Model) aliveEach() (reviews, tasks int) {
	for _, job := range m.snap.Jobs {
		if !job.State.Settled() {
			reviews++
		}
	}
	for _, job := range m.snap.Tasks {
		if !job.State.Settled() {
			tasks++
		}
	}
	return reviews, tasks
}

// aliveWords is what a quit would stop: "2 reviews", "1 task", or "3 jobs"
// when it is both.
func (m Model) aliveWords() string {
	reviews, tasks := m.aliveEach()
	switch {
	case tasks == 0:
		return words.Count(reviews, "review")
	case reviews == 0:
		return words.Count(tasks, "task")
	}
	return words.Count(reviews+tasks, "job")
}

// waitForChange blocks until the engine has a newer snapshot and delivers
// it. The view asks again after each one, so the engine never has to hold a
// reference to the program or wait on a slow screen.
func waitForChange(eng Engine) tea.Cmd {
	return func() tea.Msg {
		<-eng.Changed()
		return snapshotMsg{snap: eng.Snapshot()}
	}
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Only a new snapshot can change the row order. Navigation and search
// need the PR numbers even when most of the rows are off screen.
func (m Model) withSnapshot(s *engine.Snapshot) Model {
	m.snap = s
	m.reviews = reviewRowsOf(s)
	m.mine = mineRowsOf(s)
	reviews := make([]int, len(m.reviews))
	for i, row := range m.reviews {
		reviews[i] = row.pr
	}
	mine := make([]int, len(m.mine))
	for i, row := range m.mine {
		mine[i] = row.pr.Number
	}
	m.numbers = [2][]int{tabReview: reviews, tabMine: mine}
	return m
}

// selected is the PR under the cursor on the tab that is shown.
func (m Model) selected() (int, bool) {
	rows := m.numbers[m.tab]
	if len(rows) == 0 {
		return 0, false
	}
	return rows[indexOf(rows, m.cursors[m.tab].pr)], true
}

// selectedReview is the row under the cursor on the Review tab.
func (m Model) selectedReview() (reviewRow, bool) {
	if m.tab != tabReview || len(m.reviews) == 0 {
		return reviewRow{}, false
	}
	return m.reviews[indexOf(m.numbers[tabReview], m.cursors[tabReview].pr)], true
}

func (m Model) flashed(text string) Model {
	m.flash = flash{text: text, until: m.now.Add(flashFor)}
	return m
}
