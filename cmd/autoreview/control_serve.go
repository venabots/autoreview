package main

import (
	"errors"
	"os"
	"time"

	"github.com/venabots/autoreview/internal/autofixoff"
	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/control"
	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/ledger"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/report"
)

// engineAnswers is how long the engine has to answer a command. It is
// shorter than the caller waits, so the caller hears why.
const engineAnswers = 5 * time.Second

var errNoStateDir = errors.New("there is no $HOME or $XDG_STATE_HOME to keep it in")

// autofixStore is where autofix off is remembered for a repository.
func autofixStore(rc repo.Context) (autofixoff.Store, error) {
	dir, ok := ledger.StateDir(os.Getenv)
	if !ok {
		return autofixoff.Store{}, errNoStateDir
	}
	return autofixoff.In(dir, rc.Owner, rc.Name), nil
}

// listen lets `autoreview stop` and its siblings reach this run.
func listen(eng *engine.Engine, rc repo.Context) (*control.Server, error) {
	dir, ok := ledger.StateDir(os.Getenv)
	if !ok {
		return nil, errNoStateDir
	}
	return control.Listen(dir, rc.Slug(), func(request control.Request) control.Reply {
		return handle(eng, request)
	})
}

func handle(eng *engine.Engine, request control.Request) control.Reply {
	if request.Do == control.Report {
		status := statusOf(eng.Snapshot(), time.Now())
		return control.Reply{Done: true, Status: &status}
	}
	command, ok := commandFor(request)
	if !ok {
		return control.Reply{Notes: []string{"this run is another version of autoreview and does not know that command"}}
	}
	answers := make(chan engine.Answer, 1)
	eng.Do(engine.Asked{Command: command, Answer: func(a engine.Answer) { answers <- a }})
	select {
	case a := <-answers:
		return control.Reply{Done: a.Done, Notes: a.Notes}
	case <-time.After(engineAnswers):
		return control.Reply{Notes: []string{"the run did not answer; it may be ending"}}
	}
}

func commandFor(request control.Request) (engine.Command, bool) {
	switch request.Do {
	case control.Autofix:
		if request.PR == 0 {
			return engine.Babysit{Change: babysit.All(request.On)}, true
		}
		return engine.Babysit{Change: babysit.One(request.PR, request.On)}, true
	case control.Fix:
		return engine.FixMine{PR: request.PR}, true
	case control.Review:
		return engine.ReviewNow{PR: request.PR}, true
	case control.Stop:
		return engine.StopJob{PR: request.PR}, true
	}
	return nil, false
}

func statusOf(s *engine.Snapshot, now time.Time) control.Status {
	status := control.Status{
		PID: os.Getpid(), Watching: s.Watching, AutofixAll: s.Babysit.All(), Read: s.MineLooked,
		Yours: make([]control.Mine, len(s.Mine)), Jobs: []control.Job{},
	}
	for i, pr := range s.Mine {
		status.Yours[i] = control.Mine{PR: pr.Number, Title: pr.Title, Autofix: s.Babysit.Covers(pr)}
	}
	for _, jobs := range [][]engine.Job{s.Tasks, s.Jobs} {
		for _, job := range jobs {
			if !job.State.Settled() {
				status.Jobs = append(status.Jobs, control.Job{PR: job.PR, Title: job.Title, Kind: job.Task.Noun(), Progress: report.Progress(job, now)})
			}
		}
	}
	return status
}
