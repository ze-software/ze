// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: plugin_fixture_session_editor.go -- the session editor driver whose client this chooses
// Related: go_ssh_terminal_fixture.go -- the program that `client go-ssh` runs

package fixture

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
)

// sessionEditorClient is the program a session editor script types into. The
// zero value is `ze config edit`, which every driver line that names no client
// runs.
type sessionEditorClient uint8

const (
	// sessionEditorClientConfigEdit opens in configuration mode.
	sessionEditorClientConfigEdit sessionEditorClient = iota
	// sessionEditorClientZeCLI is the interactive `ze cli`. It opens in
	// operational mode, so its script sends `configure` first.
	sessionEditorClientZeCLI
	// sessionEditorClientZeSSH is `ze ssh`: Ze's client, in a terminal that the
	// daemon draws. It opens in operational mode too.
	sessionEditorClientZeSSH
	// sessionEditorClientGoSSH is goSSHTerminal, a client that is not Ze's: it
	// announces nothing to the daemon. It opens in operational mode too, and it
	// does not follow a `redraw`.
	sessionEditorClientGoSSH
)

// sessionEditorWordClient introduces the client in the driver's arguments.
const sessionEditorWordClient = "client"

// sessionEditorFixedArgs is how many arguments come before every optional one:
// the port, the config and the script.
const sessionEditorFixedArgs = 3

// sessionEditorClientChoice is what the end of a driver line says about the
// program the script types into.
type sessionEditorClientChoice struct {
	client sessionEditorClient
	// options are the options of ze that go before its verb, such as
	// --system-ssh-heartbeat-loss-limit 20.
	options []string
}

// sessionEditorClientArg reads a trailing `client <program> [<ze option>...]`,
// and answers the arguments before it. go-ssh takes no option of ze.
func sessionEditorClientArg(args []string) (sessionEditorClientChoice, []string, error) {
	if len(args) <= sessionEditorFixedArgs {
		return sessionEditorClientChoice{}, args, nil
	}
	found := slices.Index(args[sessionEditorFixedArgs:], sessionEditorWordClient)
	if found < 0 {
		return sessionEditorClientChoice{}, args, nil
	}
	rest := args[:sessionEditorFixedArgs+found]
	words := args[sessionEditorFixedArgs+found+1:]
	if len(words) == 0 {
		return sessionEditorClientChoice{}, nil, errors.New("session-editor: client names no program: use ze-cli, ze-ssh or go-ssh")
	}
	name, options := words[0], words[1:]
	if name == "ze-cli" {
		return sessionEditorClientChoice{client: sessionEditorClientZeCLI, options: options}, rest, nil
	}
	if name == "ze-ssh" {
		return sessionEditorClientChoice{client: sessionEditorClientZeSSH, options: options}, rest, nil
	}
	if name != "go-ssh" {
		return sessionEditorClientChoice{}, nil, fmt.Errorf("session-editor: unknown client %q: use ze-cli, ze-ssh or go-ssh", name)
	}
	if len(options) != 0 {
		return sessionEditorClientChoice{}, nil, fmt.Errorf("session-editor: go-ssh takes no option of ze, and the line gives it %q", options)
	}
	return sessionEditorClientChoice{client: sessionEditorClientGoSSH}, rest, nil
}

// zeCommand is the command line of ze for verb, with the options of the driver
// line before the verb, where an operator types them.
func (choice sessionEditorClientChoice) zeCommand(verb string) []string {
	return slices.Concat([]string{"ze"}, choice.options, []string{verb})
}

// command answers the program that opens one editor, and its arguments. env is
// the environment of the user who logs in.
func (script sessionEditorScript) command(env []string) ([]string, error) {
	switch script.choice.client {
	case sessionEditorClientConfigEdit:
		return []string{"ze", argConfig, argEdit, script.config}, nil
	case sessionEditorClientZeCLI:
		return script.choice.zeCommand("cli"), nil
	case sessionEditorClientZeSSH:
		return script.choice.zeCommand("ssh"), nil
	case sessionEditorClientGoSSH:
		host, port, err := sessionEditorTarget(script.port)
		if err != nil {
			return nil, err
		}
		user := ""
		for _, entry := range env {
			if value, found := strings.CutPrefix(entry, "ZE_SSH_USERNAME="); found {
				user = value
			}
		}
		if user == "" {
			return nil, errors.New("session-editor: the environment of the go-ssh client names no user")
		}
		return []string{binaryLE, areaTest, "fixture", goSSHTerminalName, net.JoinHostPort(host, port), user}, nil
	}
	panic("BUG: unknown session editor client")
}
