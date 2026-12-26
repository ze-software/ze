// Design: docs/architecture/api/commands.md -- request bgp rpki validate dispatched through its YANG tree
// Related: register_commands.go -- the forwarding handler under test

package rpki

import (
	"errors"
	"strings"
	"testing"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// dispatchValidateLine runs line through a daemon dispatcher that has no
// plugin process, and answers its error.
func dispatchValidateLine(t *testing.T, line string) error {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	_, err = server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
	return err
}

// validateForwardedToNoPlugin reports whether err is the answer of
// ForwardToPlugin when no plugin process serves the command: the proof the
// dispatcher judged the line's words and ran the forwarding handler.
func validateForwardedToNoPlugin(err error) bool {
	if !errors.Is(err, plugindispatch.ErrUnknownCommand) {
		return false
	}
	return strings.Contains(err.Error(), " is not available: ")
}

// TestRequestRPKIValidatePassesItsYANGArguments drives the lines the interop
// lab (check_rpki_reload.go) and an operator send through the daemon
// dispatcher.
//
// VALIDATES: the YANG node binds an IPv4 or IPv6 prefix and an origin AS in
// plain decimal or asdot, so the line reaches the forwarding handler. With no
// plugin process running, ForwardToPlugin answers ErrUnknownCommand, which is
// the proof the arguments were accepted.
// PREVENTS: a declaration that refuses a line the interop lab sends, which
// would turn every RPKI reload scenario red.
func TestRequestRPKIValidatePassesItsYANGArguments(t *testing.T) {
	for _, line := range []string{
		"request bgp rpki validate 9.58.0.0/16 4200000001",
		"request bgp rpki validate 2001:db8:58::/48 4200000001",
		"request bgp rpki validate 10.58.0.0/24 65001",
		"request bgp rpki validate 192.0.2.0/24 64086.59904",
	} {
		if err := dispatchValidateLine(t, line); !validateForwardedToNoPlugin(err) {
			t.Errorf("%q: want the forward to answer that no plugin serves it, got %v", line, err)
		}
	}
}

// TestRequestRPKIValidateRefusesWordsOutsideItsGrammar drives lines that do
// not state one prefix and one origin AS.
//
// VALIDATES: a word typed after the origin AS is refused by the dispatcher,
// named in the refusal, and never forwarded; a line with no origin AS and a
// prefix that is not one are refused too.
// PREVENTS: `request bgp rpki validate 192.0.2.0/24 65001 65002` answering
// for 65001 and dropping 65002 with no word to the operator, which the
// plugin's handler did when it read only the first two words it was handed.
func TestRequestRPKIValidateRefusesWordsOutsideItsGrammar(t *testing.T) {
	for line, named := range map[string]string{
		"request bgp rpki validate 192.0.2.0/24 65001 65002":   "65002",
		"request bgp rpki validate 192.0.2.0/24 65001 zzstray": "zzstray",
		"request bgp rpki validate 192.0.2.0/24":               "origin-asn",
		"request bgp rpki validate not-a-prefix 65001":         "not-a-prefix",
	} {
		err := dispatchValidateLine(t, line)
		if err == nil {
			t.Errorf("%q: accepted, want a refusal", line)
			continue
		}
		if validateForwardedToNoPlugin(err) {
			t.Errorf("%q: forwarded to the plugin, want the dispatcher to refuse it", line)
			continue
		}
		if !strings.Contains(err.Error(), named) {
			t.Errorf("%q: refusal %q does not name %q", line, err, named)
		}
	}
}
