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
// asked again every herdrAppPoll, herdrAppTries times in all.
const (
	herdrAppPoll  = 250 * time.Millisecond
	herdrAppTries = 12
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
	for try := 1; ; try++ {
		_, err = run(ctx, "herdr-app", "do", "terminal.peek", "--terminal", address)
		if err == nil || try == herdrAppTries {
			break
		}
		settle(ctx, herdrAppPoll)
		if ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("herdr-app could not show terminal %s, which runs the session; run hc attach %s: %w", address, address, err)
	}
	return nil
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
