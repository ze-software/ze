// Design: docs/functional-tests.md -- the requests a VPP stub leaves unanswered.
// Related: cmd_vpp_stub.go -- the stub that reads one request at a time.

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// vppStubInjectFault is the one fault the stub can make, as --inject spells it
// between the message and the path.
const vppStubInjectFault = ":no-reply:while="

// vppStubSilence maps a message name to the file that makes the stub silent for
// it: while the file exists, the stub reads the request and sends no reply.
type vppStubSilence map[string]string

// add reads one --inject value, <message>:no-reply:while=<path>. The stub cannot
// tell here if the message exists: check does, once the message table is there.
func (silence vppStubSilence) add(value string) error {
	name, path, found := strings.Cut(value, vppStubInjectFault)
	if !found {
		return fmt.Errorf("want <message>%s<path>, the one fault the stub can make", vppStubInjectFault)
	}
	if name == "" {
		return fmt.Errorf("want <message>%s<path>, and the message is empty", vppStubInjectFault)
	}
	if path == "" {
		return fmt.Errorf("want <message>%s<path>, and the path is empty", vppStubInjectFault)
	}
	if _, twice := silence[name]; twice {
		return fmt.Errorf("%s is named twice", name)
	}
	silence[name] = path
	return nil
}

// check refuses a message the stub does not know, and one that has no reply of
// its own. A dump is such a message: GoVPP ends it with a control_ping, which
// the stub still answers, so a silent dump reads as an empty one and not as a
// missing answer.
func (silence vppStubSilence) check(messages map[string]vppStubMessage) error {
	for name := range silence {
		if _, ok := messages[name]; !ok {
			return fmt.Errorf("--inject: the stub knows no message %s", name)
		}
		if _, ok := messages[name+"_reply"]; !ok {
			return fmt.Errorf("--inject: %s has no %s_reply to leave out", name, name)
		}
	}
	return nil
}

// withholds reports whether the stub must leave this request unanswered now. A
// file it cannot look up is an error, never an answer.
func (silence vppStubSilence) withholds(name string) (bool, error) {
	path, ok := silence[name]
	if !ok {
		return false, nil
	}
	_, err := os.Stat(path) //nolint:gosec // the path is the test's own scratch file
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up the silence file of %s: %w", name, err)
	}
	return true, nil
}
