package term

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// The window hears of a terminal about a second after hc has started it,
// and refuses a peek before then as "no running terminal". The peek is
// asked again every herdrAppPoll until herdrAppWait has passed. The wait
// bounds the slow calls too, not only the pauses between them.
const (
	herdrAppPoll = 250 * time.Millisecond
	herdrAppWait = 3 * time.Second
)

// openInHerdrApp runs the command in a new herdr-core terminal, then shows
// that terminal over the person's tab in the herdr-app window. The person
// keeps it as a tab or closes it there.
//
// The terminal is a child of the view's own terminal, so the window lists
// it under autoreview after the peek closes. It outlives autoreview, and hc
// types no notes about it into the view, where they would land as keys.
//
// hc gives a terminal no tab name, so the label is not used.
//
// A peek that never works is reported with the terminal's address: the
// session runs by then, and the person can attach to it.
func openInHerdrApp(ctx context.Context, run Runner, command string) error {
	out, err := run(ctx, "hc", "run", "--bg", "--json", "--no-notify", "--outlive-parent", "--", command)
	if err != nil {
		return fmt.Errorf("hc run: %w", err)
	}
	address, ok := parseAddress(string(out))
	if !ok {
		return fmt.Errorf("hc run: no terminal address in its output: %s", trimEnd(string(out)))
	}
	if err := peek(ctx, run, address); err != nil {
		return &NotShown{Address: address, Err: err}
	}
	return nil
}

// NotShown is a session that runs in a herdr-core terminal that herdr-app
// did not show. It is not a failure to reopen: the person attaches to the
// terminal, and a second r would start a second agent on one session.
type NotShown struct {
	Address string
	Err     error
}

func (e *NotShown) Error() string {
	return fmt.Sprintf("the session runs in %s (hc attach %s), but herdr-app did not show it: %v", e.Address, e.Address, e.Err)
}

func (e *NotShown) Unwrap() error {
	return e.Err
}

// peek shows the terminal in the window, and asks again until the wait
// ends.
func peek(ctx context.Context, run Runner, address string) error {
	ctx, cancel := context.WithTimeout(ctx, herdrAppWait)
	defer cancel()
	for {
		_, err := run(ctx, "herdr-app", "do", "terminal.peek", "--terminal", address)
		if err == nil {
			return nil
		}
		settle(ctx, herdrAppPoll)
		if ctx.Err() != nil {
			return err
		}
	}
}

// hcAddress is a terminal's address, `t7` or `machine/t7`. An address that
// starts with a dash would be read as an option by the next command.
var hcAddress = regexp.MustCompile(`^([a-z0-9][a-z0-9_-]*/)?[a-z0-9][a-z0-9_-]*$`)

// parseAddress reads the new terminal's address out of the JSON that
// `hc run --json` prints. Text that is not JSON gives no address: an error
// that hc printed must not become the target of the next command.
func parseAddress(out string) (string, bool) {
	var reply struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		return "", false
	}
	return reply.Address, hcAddress.MatchString(reply.Address)
}
