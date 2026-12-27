// Package control lets one autoreview process tell another what to do.
//
// A person or an agent that opens a PR has no view in front of them, and the
// view that autofixes it can be on another screen. Each run listens on a
// socket of its own in autoreview's state directory. A command finds the
// runs of its repository there, asks, and prints what they answer.
//
// One connection carries one Request and one Reply, each a line of JSON.
package control

import "time"

type Do string

const (
	Autofix Do = "autofix"
	Fix     Do = "fix"
	Review  Do = "review"
	Stop    Do = "stop"
	Report  Do = "status"
)

// Request is one command to one run.
type Request struct {
	Do Do `json:"do"`
	// PR is the PR it is about. It is zero for a status, and for autofix on
	// all PRs.
	PR int `json:"pr,omitempty"`
	// On is read for autofix only.
	On bool `json:"on,omitempty"`
	// Until is when the caller stops waiting. Send sets it.
	Until time.Time `json:"until,omitzero"`
}

// Reply is what one run answered. Done says it does what was asked. Notes
// say what it did, or why it did not.
type Reply struct {
	Done   bool     `json:"done"`
	Notes  []string `json:"notes,omitempty"`
	Status *Status  `json:"status,omitempty"`
	// Silent says the run gave no answer in time. It is not a refusal: the
	// run may be at work on the request, or on the PR.
	Silent bool `json:"silent,omitempty"`
}

// Status is one run at one moment.
type Status struct {
	PID int `json:"pid"`
	// Watching says the run reviews what becomes ready at each look.
	Watching bool `json:"watching"`
	// AutofixAll says autofix is on for all your PRs but the ones turned
	// off by name.
	AutofixAll bool `json:"autofix_all"`
	// Read says the run has read your PRs. Until then Yours is empty and
	// means nothing.
	Read  bool   `json:"read"`
	Yours []Mine `json:"yours"`
	Jobs  []Job  `json:"jobs"`
}

// Mine is one of your PRs.
type Mine struct {
	PR      int    `json:"pr"`
	Title   string `json:"title"`
	Autofix bool   `json:"autofix"`
}

// Job is a review or a fix that has not ended.
type Job struct {
	PR       int    `json:"pr"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Progress string `json:"progress"`
}
