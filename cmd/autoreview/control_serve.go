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

// commands is the socket of a run that is starting. It listens before the run
// reads which PRs have autofix off, and answers once the engine is there. A
// command writes the PR down first and looks for sockets second, so it finds
// this run or this run reads what it wrote. In any other order both can miss,
// and the run fixes a PR it was told to leave alone.
type commands struct {
	server *control.Server
	engine chan *engine.Engine
}

func listen(rc repo.Context) (commands, error) {
	c := commands{engine: make(chan *engine.Engine, 1)}
	dir, ok := ledger.StateDir(os.Getenv)
	if !ok {
		return c, errNoStateDir
	}
	server, err := control.Listen(dir, rc.Slug(), func(request control.Request) control.Reply {
		// A machine that slept can deliver a request its caller gave up on.
		until := time.Now().Add(engineAnswers)
		if !request.Until.IsZero() && request.Until.Before(until) {
			until = request.Until
		}
		select {
		case eng := <-c.engine:
			c.engine <- eng
			return handle(eng, request, until)
		case <-time.After(time.Until(until)):
			return silent
		}
	})
	c.server = server
	return c, err
}

func (c commands) attach(eng *engine.Engine) { c.engine <- eng }

func (c commands) close() {
	if c.server != nil {
		_ = c.server.Close()
	}
}

var silent = control.Reply{Silent: true, Notes: []string{"an open autoreview did not answer; look at its view"}}

func handle(eng *engine.Engine, request control.Request, until time.Time) control.Reply {
	if request.Do == control.Report {
		status := statusOf(eng.Snapshot(), time.Now())
		return control.Reply{Done: true, Status: &status}
	}
	command, ok := commandFor(request)
	if !ok {
		return control.Reply{Notes: []string{"this run is another version of autoreview and does not know that command"}}
	}
	answers := make(chan engine.Answer, 1)
	eng.Do(engine.Asked{Command: command, Until: until, Answer: func(a engine.Answer) { answers <- a }})
	select {
	case a := <-answers:
		return control.Reply{Done: a.Done, Notes: a.Notes}
	case <-time.After(time.Until(until)):
		return silent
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
