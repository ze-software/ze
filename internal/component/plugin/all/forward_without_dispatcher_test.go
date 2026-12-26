// Design: docs/architecture/api/commands.md -- a command proxy with no dispatcher to forward through

package all

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: a builtin that forwards to its plugin, run with a context that
// names no server, answers that the command cannot run, and its fix is the same
// command typed with ze, which the CLI sends to the daemon; method: each
// registered handler is called with an empty CommandContext.
// PREVENTS: a fix that lists plugins. The plugin is not the cause here, so a
// list of plugins, compiled in or running, repairs nothing.
func TestForwardWithoutDispatcherNamesTheDaemonCommand(t *testing.T) {
	handlers := map[string]plugindispatch.Handler{}
	for _, registration := range plugindispatch.AllBuiltinRPCs() {
		handlers[registration.WireMethod] = registration.Handler
	}

	for _, tc := range []struct {
		wire    string
		command string
		// words are the words typed after command, which its YANG node judges.
		words []string
		// line is the fix's command when it is not command and words.
		line string
		// gate is the build tag the plugin compiles under, empty for a plugin
		// every build carries. plugin is the name that plugin registers under.
		gate   string
		plugin string
	}{
		{wire: "ze-sysrib:show-rib", command: "show rib"},
		{wire: "ze-sysrib:show-rib-rpf", command: "show rib rpf",
			words: []string{"family", "ipv4/unicast", "address", "192.0.2.1"}},
		{wire: "ze-sysrib:show-rib-nexthop", command: "show rib nexthop"},
		{wire: "ze-fib:show-fib-dummy", command: "show fib dummy"},
		{wire: "ze-fib:show-fib-kernel", command: "show fib kernel"},
		{wire: "ze-fib:show-fib-p4", command: "show fib p4"},
		{wire: "ze-fib:show-fib-vpp", command: "show fib vpp", gate: "ze_vpp", plugin: "fib-vpp"},
		{wire: "ze-bgp:show-rs", command: "show bgp rs", gate: "ze_bgp", plugin: "bgp-rs"},
		{wire: "ze-mrt:dump-rib", command: "request mrt dump-rib", gate: "ze_bgp", plugin: "mrt"},
		{wire: "ze-l2tp:pool-show", command: "show l2tp pool", gate: "ze_l2tp", plugin: "l2tp-pool"},
		{wire: "ze-l2tp:shaper-show", command: "show l2tp shaper", gate: "ze_l2tp", plugin: "l2tp-shaper"},
		{wire: "ze-l2tp:shaper-rate", command: "request l2tp shaper rate",
			line: "request l2tp shaper rate transaction <json>", gate: "ze_l2tp", plugin: "l2tp-shaper"},
		{wire: "ze-cos:show-class-of-service", command: "show class-of-service", gate: "ze_cos", plugin: "cos"},
		{wire: "ze-cos:cleanup", command: "request class-of-service cleanup", gate: "ze_cos", plugin: "cos"},
		{wire: "ze-cos:session", command: "request class-of-service session",
			line: "request class-of-service session transaction <json>", gate: "ze_cos", plugin: "cos"},
	} {
		handler, built := handlers[tc.wire]
		if !built {
			if tc.gate == "" {
				t.Errorf("%s is not registered, and every build carries %q", tc.wire, tc.command)
				continue
			}
			if registry.Has(tc.plugin) {
				t.Errorf("%s is not registered, and this build carries plugin %s, which serves %q", tc.wire, tc.plugin, tc.command)
				continue
			}
			t.Logf("%q is not in this build: it needs the tag %s", tc.command, tc.gate)
			continue
		}
		// The row of a build without the plugin is skipped on this name, so a name
		// no plugin has would hide a handler that is missing.
		if tc.gate != "" {
			if !registry.Has(tc.plugin) {
				t.Errorf("%s is registered, and no plugin is named %q", tc.wire, tc.plugin)
			}
		}

		var validated command.ValidatedArgs
		if tc.words != nil {
			var err error
			if validated, err = command.ValidateModelArgs(tc.command, tc.words, nil); err != nil {
				t.Errorf("%q refuses the words %q: %v", tc.command, tc.words, err)
				continue
			}
		}
		response, err := handler(&plugindispatch.CommandContext{}, validated)
		if err != nil {
			t.Errorf("%q answered the error %v, want an error response", tc.command, err)
			continue
		}
		if response.Status != plugin.StatusError {
			t.Errorf("%q answered status %q, want %q", tc.command, response.Status, plugin.StatusError)
		}
		problem := tc.command + " cannot run without an active command dispatcher\n"
		if !strings.HasPrefix(response.Error, problem) {
			t.Errorf("%q answered %q, want it to begin with %q", tc.command, response.Error, problem)
		}
		line := tc.line
		if line == "" {
			line = strings.Join(append([]string{tc.command}, tc.words...), " ")
		}
		if fix := "\nfix: ze " + line; !strings.HasSuffix(response.Error, fix) {
			t.Errorf("%q answered %q, want it to end with %q", tc.command, response.Error, fix)
		}
	}
}
