package engine

import (
	"context"
	"testing"
	"testing/synctest"
)

func TestAQuestionWaitsForASlotAndLeavesTheReviewAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan Ask, 2)
		reply := make(chan string, 1)
		b := newBench(t, held(setup{prs: []int{9}, deps: func(d *Deps) {
			d.Answer = func(ctx context.Context, q Ask) (string, error) {
				started <- q
				select {
				case a := <-reply:
					return a, nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
		}}))
		q := Ask{PR: 9, Text: "why?"}
		b.eng.Do(q)
		synctest.Wait()
		if len(started) != 0 || b.eng.Snapshot().Question.State != JobQueued {
			t.Fatal("question exceeded the job limit")
		}
		b.reviewer.finish(t, 9, 0, answer(9, "approved"))
		synctest.Wait()
		old := b.eng.Snapshot()
		if len(started) != 1 || <-started != q || old.Question.State != JobRunning {
			t.Fatal("question did not run")
		}
		b.eng.Do(Ask{PR: 9, Text: "another"})
		synctest.Wait()
		reply <- "because"
		synctest.Wait()
		if got := b.eng.Snapshot().Question; got.Answer != "because" || got.State != JobDone || got.Ask != q || old.Question.Answer != "" || len(started) != 0 {
			t.Fatalf("answer %+v", got)
		}
		if len(b.recorded) != 1 || len(b.asked) != 1 {
			t.Fatal("question counted as a review")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestQuittingCancelsTheQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stopped := make(chan struct{})
		b := newBench(t, held(setup{deps: func(d *Deps) {
			d.Answer = func(ctx context.Context, _ Ask) (string, error) { <-ctx.Done(); close(stopped); return "", ctx.Err() }
		}}))
		b.eng.Do(Ask{PR: 9, Text: "why?"})
		synctest.Wait()
		b.eng.Do(Quit{})
		<-b.results
		select {
		case <-stopped:
		default:
			t.Fatal("question outlived the run")
		}
	})
}
