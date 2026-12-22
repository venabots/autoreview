package control

import (
	"strings"
	"testing"
)

func TestTheStatusNamesWhatRunsAndWhatAutofixCovers(t *testing.T) {
	got := Text("acme/widgets", []Status{{
		PID: 42, Watching: true, AutofixAll: true, Read: true,
		Yours: []Mine{{PR: 4, Title: "My own\x1b[2J work", Autofix: true}, {PR: 12, Title: "Leave me"}},
		Jobs:  []Job{{PR: 9, Title: "Theirs", Progress: "reviewing 1m03s"}},
	}}, nil)
	for _, want := range []string{
		"autoreview is open for acme/widgets (pid 42): watching, autofix on for your PRs\n",
		"  #9  reviewing 1m03s  Theirs\n", "  #4   autofix on   My own", "  #12  autofix off  Leave me\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the status lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b") {
		t.Error("a PR title reached the terminal with its escape")
	}
}

func TestTheStatusWithNothingOpenNamesThePRsWithAutofixOff(t *testing.T) {
	if got, want := Text("acme/widgets", nil, []int{4, 12}), "no autoreview is open for acme/widgets\nautofix is off for #4, #12\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
