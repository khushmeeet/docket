// Package cli is the dk command: Docket's functions for a terminal, and mainly for
// coding agents. Its output is short plain text, or JSON with --json.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Exit codes. The help lists them.
const (
	exitOK       = 0
	exitError    = 1
	exitUsage    = 2
	exitNotFound = 3
	exitRefused  = 4
	exitConflict = 5
)

// Env is what the command uses of its process.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
}

// app is one run of the command.
type app struct {
	Env
	ctx    context.Context
	api    *client
	server *string // from --server; findServer gives the one to use
	json   bool
}

// usageError is a command line that is not correct.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return &usageError{fmt.Sprintf(format, args...)} }

// Run runs the command line args and gives the exit code.
func Run(ctx context.Context, args []string, env Env) int {
	a := &app{Env: env, ctx: ctx}
	cmd, err := a.run(args)
	if err == nil {
		return exitOK
	}
	fmt.Fprintln(env.Stderr, "dk: "+err.Error())
	var u *usageError
	var e *apiError
	switch {
	case errors.As(err, &u):
		if cmd != nil {
			fmt.Fprintf(env.Stderr, "Usage: dk %s\nRun \"dk help %s\" for more.\n", cmd.usage(), cmd.name)
		} else {
			fmt.Fprintln(env.Stderr, `Run "dk help" for the commands.`)
		}
		return exitUsage
	case errors.As(err, &e):
		switch e.status {
		case http.StatusNotFound:
			return exitNotFound
		case http.StatusConflict:
			return exitConflict
		case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
			return exitRefused
		}
	}
	return exitError
}

func (a *app) globalFlags(fs *flag.FlagSet) {
	fs.BoolVar(&a.json, "json", a.json, "print JSON")
	fs.Func("server", "`ADDRESS` of the Docket server (default: DOCKET_URL, then dk config, then "+defaultServer+")",
		func(s string) error { a.server = &s; return nil })
}

func newFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("dk", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // Run prints the errors
	return fs
}

// run finds the command and runs it. It gives the command also with an error, for the usage line.
func (a *app) run(args []string) (*command, error) {
	// --json and --server can also stand before the command.
	fs := newFlagSet()
	a.globalFlags(fs)
	err := fs.Parse(args)
	args = fs.Args()
	switch {
	case errors.Is(err, flag.ErrHelp), err == nil && len(args) == 0:
		a.printHelp()
		return nil, nil
	case err != nil:
		return nil, usagef("%s", err)
	case args[0] == "help":
		return nil, a.help(args[1:])
	}

	cmd, rest := find(args)
	if cmd == nil {
		return nil, unknown(args)
	}
	if cmd.off() {
		return nil, cmd.offError()
	}
	fs = newFlagSet()
	a.globalFlags(fs)
	do := cmd.setup(fs)
	pos, err := parse(fs, rest)
	if errors.Is(err, flag.ErrHelp) {
		a.printCommandHelp(cmd)
		return cmd, nil
	}
	if err != nil {
		return cmd, usagef("%s", err)
	}
	if !cmd.local {
		server, _, err := a.findServer()
		if err != nil {
			return cmd, err
		}
		if a.api, err = newClient(server); err != nil {
			return cmd, err
		}
	}
	return cmd, do(a, pos)
}

// parse reads flags and gives the other arguments. Flags can be anywhere, also after
// the other arguments, which package flag alone does not do. After --, nothing is a flag.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		if used := len(args) - len(rest); used > 0 && args[used-1] == "--" {
			return append(pos, rest...), nil
		}
		pos, args = append(pos, rest[0]), rest[1:]
	}
}

// find gives the command for the first one or two words, and the arguments after them.
func find(args []string) (*command, []string) {
	for n := min(2, len(args)); n > 0; n-- {
		name := strings.Join(args[:n], " ")
		for i := range commands {
			if c := &commands[i]; c.name == name || c.alias == name {
				return c, args[n:]
			}
		}
	}
	return nil, nil
}

func unknown(args []string) error {
	var subs []string
	for _, c := range commands {
		if strings.HasPrefix(c.name, args[0]+" ") {
			subs = append(subs, c.name)
		}
	}
	if len(subs) > 0 {
		return usagef("%q needs one of: %s.", args[0], strings.Join(subs, ", "))
	}
	return usagef("there is no command %q.", args[0])
}

func (a *app) get(path string, out any) error {
	return a.api.do(a.ctx, http.MethodGet, path, nil, out)
}

// print writes v as JSON with --json, and else calls text.
func (a *app) print(v any, text func()) error {
	if !a.json {
		text()
		return nil
	}
	enc := json.NewEncoder(a.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
