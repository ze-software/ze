// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_go_ssh_terminal.go -- the registration
// Related: plugin_fixture_session_editor_client.go -- `client go-ssh` runs this program

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

// goSSHTerminalName is the fixture that a session editor script runs as its client.
const goSSHTerminalName = "plugin/go-ssh-terminal"

// goSSHTerminalSize is the terminal that the client asks the server for.
type goSSHTerminalSize struct {
	rows, cols int
}

// goSSHTerminal is an interactive SSH client that is not Ze's: the client of the Go
// SSH library with nothing added. It announces nothing, and it answers a global
// request that it does not know with a failure, which is what the library does.
// It logs in with the password that every session editor user has, accepts any host
// key, and does not follow a change of the terminal size.
func goSSHTerminal(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: " + goSSHTerminalName + " <address>:<port> <user>")
	}
	fd := int(os.Stdin.Fd())
	cols, rows, err := term.GetSize(fd)
	if err != nil {
		return fmt.Errorf("%s needs a terminal: %w", goSSHTerminalName, err)
	}
	before, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, before) //nolint:errcheck // the terminal ends with this program
	return goSSHSession(ctx, args[0], args[1], goSSHTerminalSize{rows: rows, cols: cols}, os.Stdin, os.Stdout)
}

// goSSHSession logs in and runs one shell until the server ends it. The goroutine
// that copies input lives as long as input does, which is the life of the program.
func goSSHSession(ctx context.Context, target, user string, size goSSHTerminalSize, input io.Reader, output io.Writer) error {
	client, err := ssh.Dial(protocolTCP, target, &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.Password("testpass")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // the host key is not the subject of a script
		Timeout:         sessionEditorWaitBound,
	})
	if err != nil {
		return err
	}
	defer client.Close() //nolint:errcheck // the session below reports how the connection ended
	stop := context.AfterFunc(ctx, func() {
		_ = client.Close() //nolint:errcheck // the close ends the session, which reports it
	})
	defer stop()

	session, err := client.NewSession()
	if err != nil {
		return err
	}
	session.Stdout, session.Stderr = output, output
	// A Stdin field would make Wait below wait for the end of the input too.
	stdin, err := session.StdinPipe()
	if err != nil {
		return err
	}
	if err := session.RequestPty("xterm", size.rows, size.cols, ssh.TerminalModes{}); err != nil {
		return err
	}
	if err := session.Shell(); err != nil {
		return err
	}
	go io.Copy(stdin, input) //nolint:errcheck // a write fails when the session ended, which Wait reports
	return session.Wait()
}
