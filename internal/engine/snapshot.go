package engine

import (
	"slices"
	"time"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/mine"
	"github.com/venabots/autoreview/internal/queue"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/task"
)

// Phase is what the run is doing with reviews. Reading the PR lists is a
// separate matter: a run reads them while it reviews, and between reviews.
type Phase int

const (
	// Idle means no review is running. The run has not started one yet,
	// or the last pass has ended and the run stays for the person.
	Idle Phase = iota
	// Reviewing means reviews are running, or waiting for a slot.
	Reviewing
	// Stopping means the run was told to end, and waits for the reviews it
	// stopped to be collected.
	Stopping
	// Done means the run has ended and Run has returned, or is about to.
	Done
)

// Snapshot is the whole state of a run at one moment. The engine publishes
// a new one after every change and never changes one it has published, so a
// reader may keep it and read it from any goroutine.
type Snapshot struct {
	Question *Question
	// Seq goes up by one with every snapshot.
	Seq   uint64
	Phase Phase
	Repo  repo.Context
	// Authors is whose PRs the review list keeps, or empty for everyone's.
	// A view that did not name them would show a short list as if it held
	// every open PR.
	Authors []string
	// Watch is the wait between looks. Zero means the run looks once.
	Watch time.Duration
	// Looking is true while the run reads the PR lists from GitHub.
	Looking bool
	// NextLookAt keeps the scheduled time through an extra look after a fix.
	// It is zero during a scheduled look or when no look is due.
	NextLookAt time.Time

	// Looked is false until a review list has arrived. Until then an empty
	// Reviews means "not read yet", not "no PRs".
	Looked  bool
	Reviews []queue.Row
	// Truncated means GitHub had more open PRs than one look reads.
	Truncated bool
	// ListErr is why the last look at the review list failed, or empty.
	// Reviews keeps what the last good look found.
	ListErr string

	// MineLooked, Mine and MineErr are the same three for your own PRs.
	MineLooked bool
	Mine       []mine.PR
	MineErr    string
	// MineBots says Mine holds Dependabot's PRs beside yours.
	MineBots bool

	// Pass counts the passes the run has started. It is zero until the
	// first one.
	Pass int
	// Jobs is every review of the newest pass, in the order they start.
	Jobs []Job
	// Earlier is the newest review of each PR from the passes before it.
	Earlier []Job
	// Tasks is every task of the run, oldest first.
	Tasks []Job
	// Babysit is which of your PRs are babysat, and what each has had.
	Babysit babysit.State
	// Refusals says, for each kind of task, why it cannot run in this run.
	// It is worked out once when the run starts and is never changed, so
	// the view can refuse a key before it sends anything.
	Refusals map[task.Kind]string
	// Health is the doctor's last answer, or nil before the first one and
	// in a run that asks none.
	Health *Health
	// AutofixApproved is what autofix still fixes on an approved PR, so
	// the view says the same as the run does.
	AutofixApproved babysit.OnApproved
	// Do not reuse a risk check while GitHub still shows a pre-fix commit.
	staleBranches map[string]bool
	// Reserve a requested repeat review until the next pass starts.
	requested []int
	// asks is what the run found when it asked about rebasing each
	// Dependabot PR, for the head it asked about.
	asks map[int]queue.Ask

	// NotStarted tells the view why a task never ran, including refused fixes.
	NotStarted map[int]string
	// Focus is what the reviewers are told to look at, or empty.
	Focus string
	// Watching says the run reviews what becomes ready at each look.
	// Rest is how long a reviewed PR waits before it may be reviewed again.
	Watching bool
	Rest     time.Duration
	// At is when the snapshot was published: the time a wait is measured
	// from.
	At time.Time
	// RunDir is where the run writes its files, or empty for a run that
	// only looks.
	RunDir string
}

// Reviewed is the newest review of each PR in the whole run: the reviews
// kept from earlier passes, then the newest pass.
func (s *Snapshot) Reviewed() []Job {
	out := []Job{}
	for _, old := range s.Earlier {
		if !slices.ContainsFunc(s.Jobs, func(j Job) bool { return j.PR == old.PR }) {
			out = append(out, old)
		}
	}
	return append(out, s.Jobs...)
}

// Result is how a run ended.
type Result struct {
	// Code is the exit status the process ends with.
	Code int
	// Final is the last snapshot the run published.
	Final *Snapshot
}

// The exit statuses a run ends with.
const (
	// ExitOK means the run did what it was asked.
	ExitOK = 0
	// ExitFailed means something the run was asked to do did not happen.
	ExitFailed = 1
	// ExitInterrupted means a person or a signal stopped a run that would
	// have gone on.
	ExitInterrupted = 130
)
