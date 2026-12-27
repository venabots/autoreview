package control

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Commands is the subcommands this package reads. Each one is read as a
// subcommand only as the first argument.
var Commands = []string{string(Autofix), string(Fix), string(Review), string(Stop), string(Report)}

// Options is what one command was asked for.
type Options struct {
	Requests []Request
	JSON     bool
	Help     bool
}

var errNoPR = errors.New("name at least one PR, as in 123")

// Parse reads a command and what follows it.
func Parse(args []string) (Options, error) {
	do, rest := Do(args[0]), args[1:]
	if slices.ContainsFunc(rest, func(arg string) bool { return arg == "--help" || arg == "-h" }) {
		return Options{Help: true}, nil
	}
	switch do {
	case Report:
		return parseStatus(rest)
	case Autofix:
		return parseAutofix(rest)
	}
	requests, err := forEach(rest, Request{Do: do})
	return Options{Requests: requests}, err
}

func parseStatus(args []string) (Options, error) {
	opts := Options{Requests: []Request{{Do: Report}}}
	for _, arg := range args {
		if arg != "--json" {
			return Options{}, fmt.Errorf("status does not take %q", arg)
		}
		opts.JSON = true
	}
	return opts, nil
}

func parseAutofix(args []string) (Options, error) {
	if len(args) == 0 || (args[0] != "on" && args[0] != "off") {
		return Options{}, errors.New("say on or off, as in autoreview autofix off 123")
	}
	request := Request{Do: Autofix, On: args[0] == "on"}
	if len(args) == 2 && args[1] == "all" {
		return Options{Requests: []Request{request}}, nil
	}
	requests, err := forEach(args[1:], request)
	return Options{Requests: requests}, err
}

// forEach is request once for each PR named.
func forEach(args []string, request Request) ([]Request, error) {
	if len(args) == 0 {
		return nil, errNoPR
	}
	out := make([]Request, len(args))
	for i, arg := range args {
		pr, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
		if err != nil || pr <= 0 {
			return nil, fmt.Errorf("%q is not a PR number", arg)
		}
		out[i] = request
		out[i].PR = pr
	}
	return out, nil
}
