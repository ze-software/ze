// Design: docs/architecture/api/commands.md -- set sysctl dispatched through its YANG tree
// Related: register_commands.go -- the forwarding handler under test

package sysctl

import (
	"errors"
	"strings"
	"testing"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// dispatchSysctlLine runs line through a daemon dispatcher that has no plugin
// process, and answers its error.
func dispatchSysctlLine(t *testing.T, line string) error {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	_, err = server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
	return err
}

// forwardedToNoPlugin reports whether err is the answer of ForwardToPlugin
// when no plugin process serves the command: the proof the dispatcher judged
// the line's words and ran the forwarding handler.
func forwardedToNoPlugin(err error) bool {
	if !errors.Is(err, plugindispatch.ErrUnknownCommand) {
		return false
	}
	return strings.Contains(err.Error(), " is not available: ")
}

// TestSetSysctlPassesItsYANGArguments drives each form of `set sysctl` an
// operator types through the daemon dispatcher.
//
// VALIDATES: the YANG node binds a key and a value, a quoted value of several
// words included, so the line reaches the forwarding handler. With no plugin
// process running, ForwardToPlugin answers ErrUnknownCommand, which is the
// proof the arguments were accepted.
// PREVENTS: a declaration that refuses the line an operator, the CLI help and
// the docs give for a transient sysctl write.
func TestSetSysctlPassesItsYANGArguments(t *testing.T) {
	for _, line := range []string{
		"set sysctl net.core.somaxconn 4096",
		"set sysctl net.ipv4.conf.all.forwarding 1",
		`set sysctl net.ipv4.ip_local_port_range "32768 60999"`,
	} {
		if err := dispatchSysctlLine(t, line); !forwardedToNoPlugin(err) {
			t.Errorf("%q: want the forward to answer that no plugin serves it, got %v", line, err)
		}
	}
}

// TestSetSysctlRefusesWordsOutsideItsGrammar drives lines that do not state a
// key and a value.
//
// VALIDATES: a word typed after the value is refused by the dispatcher, named
// in the refusal, and never forwarded; a line with no value is refused too.
// PREVENTS: `set sysctl net.ipv4.ip_local_port_range 32768 60999` writing
// 32768 and dropping 60999 with no word to the operator, which the plugin's
// handler did when it read only the first two words it was handed.
func TestSetSysctlRefusesWordsOutsideItsGrammar(t *testing.T) {
	for line, named := range map[string]string{
		"set sysctl net.ipv4.ip_local_port_range 32768 60999": "60999",
		"set sysctl net.core.somaxconn 4096 zzstray":          "zzstray",
		"set sysctl net.core.somaxconn":                       "value",
	} {
		err := dispatchSysctlLine(t, line)
		if err == nil {
			t.Errorf("%q: accepted, want a refusal", line)
			continue
		}
		if forwardedToNoPlugin(err) {
			t.Errorf("%q: forwarded to the plugin, want the dispatcher to refuse it", line)
			continue
		}
		if !strings.Contains(err.Error(), named) {
			t.Errorf("%q: refusal %q does not name %q", line, err, named)
		}
	}
}
