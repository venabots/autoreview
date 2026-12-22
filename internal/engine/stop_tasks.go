package engine

import "fmt"

// stopTask stops the live task on pr, whatever it has reached. One of your
// own PRs' tasks that has not started is dropped: its worktree is given back
// and its process never runs.
func (e *Engine) stopTask(w workers, r run, pr int) (run, bool) {
	i := liveTask(r.tasks, pr)
	if i < 0 {
		return r, false
	}
	t := r.tasks[i]
	switch {
	case t.view.Takeover && t.view.State == JobQueued:
		r = withoutTask(r, i)
	case t.view.Takeover && t.view.State == JobPreparing:
		t.cancelPrepare()
		t.stopped = true
		r = withTask(r, i, t)
	case t.view.State == JobQueued:
		// The PR stays busy until its worktree is gone. The next task uses
		// the same path, and this cleanup would remove it.
		r = e.cleanUnstartedTask(w, r, i, t)
	case t.view.State == JobPreparing:
		t.cancelPrepare()
		t.dropped = true
		r = withTask(r, i, t)
	case t.view.State == JobRunning:
		t.stopped = true
		t.proc.Stop()
		r = withTask(r, i, t)
	default:
		return r, false
	}
	e.journal(Noted{Text: fmt.Sprintf("stopped the task on PR #%d", pr)})
	return r, true
}

// stopTasks stops every live task when the run ends. A queued task never
// starts and gives its worktree back. A task still making its worktree
// gives it back when it is made.
func (e *Engine) stopTasks(w workers, r run) run {
	tasks := []taskJob{}
	for _, t := range r.tasks {
		switch t.view.State {
		case JobRunning:
			t.stopped = true
			t.proc.Stop()
		case JobQueued:
			if t.tree.Path != "" {
				e.release(w, t.tree)
			}
			continue
		case JobPreparing:
			if t.cancelPrepare != nil {
				t.cancelPrepare()
			}
			t.dropped = true
		}
		tasks = append(tasks, t)
	}
	r.tasks = tasks
	return r
}
