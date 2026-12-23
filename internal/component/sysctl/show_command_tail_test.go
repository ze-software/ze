// Design: docs/architecture/cli/output-and-pipes.md -- show sysctl subjects narrowed with | limit
// Related: show_command.go -- answerSysctlKeys, answerSysctlProfiles, the default selectors
// Related: register_value_kind.go -- the sysctl-key value kind

package sysctl

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// registerSysctlDeclarations records what the sysctl plugin declares at
// Stage 1 (commandDecls, pipeDecls) as plugin startup records it, after the
// same validation Stage 1 runs, and takes it back when the test ends.
func registerSysctlDeclarations(t *testing.T) {
	t.Helper()
	commands := commandDecls()
	pipes := pipeDecls()
	if err := rpc.ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("Stage 1 refuses the sysctl declarations: %v", err)
	}
	const owner = "sysctl-tail-test"
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(commands)); err != nil {
		t.Fatalf("record the command declarations: %v", err)
	}
	names := make([]string, 0, len(commands))
	for i := range commands {
		names = append(names, commands[i].Name)
	}
	filters := make([]command.PluginPipeFilter, 0, len(pipes))
	for _, p := range pipes {
		kinds := make(map[string]string, len(p.KeyValues))
		for _, kv := range p.KeyValues {
			kinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{Command: p.Command, Filter: command.PipeFilter{
			Name: p.Name, Description: p.Description, Argument: command.ArgText, Keys: p.Keys, KeyKinds: kinds,
		}})
	}
	if err := command.RegisterPluginPipeFilters(owner, names, filters); err != nil {
		t.Fatalf("record the pipe declarations: %v", err)
	}
}

// TestShowSysctlTailJudged asks whether the words typed after the sysctl show
// commands, and their `| limit` values, are judged by the dispatcher from the
// sysctl declarations alone: one word after `show sysctl keys` or `show
// sysctl profiles` runs as its `| limit`, the former `show sysctl key` and
// `show sysctl profile` get the ordinary refusal of words `show sysctl` does
// not take, as any other word after `show sysctl` does, and a key of the
// wrong form is refused with the kind's words. `set sysctl`, which declares
// no selector, keeps its words as arguments.
//
// VALIDATES: AC-9 (default selectors `key` and `profile`), AC-10 (a word
// left over is refused; no former spelling keeps a refusal of its own, the
// 2026-12-13 row of docs/architecture/api/commands.md), AC-13 (a slash key
// and a dotted interface word still accepted).
// PREVENTS: a positional read or refusal in the handler, or a word passing
// through to `show sysctl`.
func TestShowSysctlTailJudged(t *testing.T) {
	registerSysctlDeclarations(t)
	for input, want := range map[string]string{
		"show sysctl keys net.ipv4.conf.all.forwarding":                 "show sysctl keys | limit key net.ipv4.conf.all.forwarding",
		"show sysctl keys net/ipv4/tcp_rmem":                            "show sysctl keys | limit key net/ipv4/tcp_rmem",
		"show sysctl keys | limit key net.ipv4.conf.eth0.100.rp_filter": "show sysctl keys | limit key net.ipv4.conf.eth0.100.rp_filter",
		"show sysctl keys net.ze.nosuch":                                "show sysctl keys | limit key net.ze.nosuch",
		"show sysctl profiles dsr":                                      "show sysctl profiles | limit profile dsr",
		"show sysctl profiles | limit profile dsr":                      "show sysctl profiles | limit profile dsr",
		"set sysctl net.ipv4.ip_forward 1":                              "set sysctl net.ipv4.ip_forward 1",
	} {
		got, err := command.CanonicalLine(input)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", input, got, want)
		}
	}
	for input, wants := range map[string][]string{
		"show sysctl key net.ipv4.ip_forward": {"show sysctl declares no argument or view that takes them", "\nfix: "},
		"show sysctl key":                     {"show sysctl declares no argument or view that takes them", "\nfix: "},
		"show sysctl profile dsr":             {"show sysctl declares no argument or view that takes them", "\nfix: "},
		"show sysctl profile":                 {"show sysctl declares no argument or view that takes them", "\nfix: "},
		"show sysctl foo":                     {"\nfix: "},
		"show sysctl keys | limit key net..ipv4": {
			"invalid sysctl key in | limit key", sysctlKeyForm, "\nfix: show sysctl keys | limit key net.ipv4.conf.all.forwarding",
		},
		"show sysctl keys net.ipv4.ip_forward net.ipv4.tcp_rmem": {"\nfix: "},
	} {
		got, err := command.CanonicalLine(input)
		if err == nil {
			t.Errorf("CanonicalLine(%q) accepted it as %q", input, got)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("CanonicalLine(%q) refusal %q lacks %q", input, err, want)
			}
		}
		if _, fix, _ := strings.Cut(err.Error(), "\nfix: "); strings.Contains(fix, "dsr") {
			t.Errorf("CanonicalLine(%q) copied a typed word into the fix %q", input, fix)
		}
	}
}

// TestSysctlKeyAcceptsWhatTheHandlerAccepted pins the sysctl-key kind to what
// the detail view could answer a value for before the judgment moved: any key
// the kernel read or the registry answers, so the kind judges form only, and
// a form the cleaned kernel path still reads (`net.ipv4.ip_forward.`,
// `.net`, `net//ipv4`) passes on to the handler. What it refuses never read a
// value (empty, `..`, a space or control character, an over-long key): the
// AC-13 silent-no-rows exception.
//
// VALIDATES: AC-13, no narrowing of the keys that answered a value.
// PREVENTS: the kind refusing a kernel-only key the registry does not name.
func TestSysctlKeyAcceptsWhatTheHandlerAccepted(t *testing.T) {
	for _, value := range []string{
		"net.ipv4.conf.all.forwarding",
		"net.ipv4.tcp_rmem",
		"net/ipv4/ip_forward",
		"net.ipv4.conf.eth0.100.forwarding",
		"net.ipv4.conf.<iface>.forwarding",
		"net.ipv4.ip_forward.",
		".net.ipv4.ip_forward",
		"/net/ipv4/ip_forward",
		"net//ipv4/ip_forward",
		"kernel.hostname",
		"nosuch",
		strings.Repeat("a", maxKeyLen),
	} {
		got, verdict, _ := checkSysctlKey(value)
		if verdict != command.ValueAccepted {
			t.Errorf("checkSysctlKey(%q) refused a key the detail view read", value)
			continue
		}
		if got != value {
			t.Errorf("checkSysctlKey(%q) answered %q, want the key as typed", value, got)
		}
	}
	for _, value := range []string{
		"", "net..ipv4", "../etc/passwd", "a b", "a\tb", "a\x7fb",
		strings.Repeat("a", maxKeyLen+1),
	} {
		if _, verdict, _ := checkSysctlKey(value); verdict != command.ValueMalformed {
			t.Errorf("checkSysctlKey(%q) = %v, want malformed", value, verdict)
		}
	}
}

// kernelBackend is a backend whose kernel holds only the keys in values: a
// read of any other key fails, as /proc/sys answers a key it has no file for.
type kernelBackend struct{ values map[string]string }

var errNoSuchKernelKey = errors.New("no such sysctl in the kernel")

func (b kernelBackend) read(key string) (string, error) {
	if v, held := b.values[key]; held {
		return v, nil
	}
	return "", errNoSuchKernelKey
}

func (b kernelBackend) instances(template string) ([]string, error) {
	return instancesIn(b.values, template), nil
}

func (b kernelBackend) write(string, string) error { return nil }

// TestShowSysctlKeysRefusesKeyNothingHolds asks whether `show sysctl keys |
// limit key <key>` answers a key only the kernel holds, and refuses one that
// neither the kernel nor the registry holds, listing registered keys, where
// it used to answer a detail carrying the key alone.
//
// VALIDATES: the kernel-only key keeps its answer (AC-13); the AC-13
// silent-no-rows exception for a key nothing holds.
// PREVENTS: an unknown key answered with an empty detail.
func TestShowSysctlKeysRefusesKeyNothingHolds(t *testing.T) {
	s := newStore(kernelBackend{values: map[string]string{"net.ze.kernel_only": "7"}}, slogutil.DiscardLogger())
	limit := func(key string) []sdk.PipeOperation {
		return []sdk.PipeOperation{{Name: "limit", Args: []string{"key", key}}}
	}

	answer, err := s.answerSysctlKeys(limit("net.ze.kernel_only"))
	require.NoError(t, err)
	assert.Contains(t, fmt.Sprint(answer), "net.ze.kernel_only")
	assert.Contains(t, fmt.Sprint(answer), "7")

	_, err = s.answerSysctlKeys(limit("net.ze.nosuch"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown sysctl key "net.ze.nosuch"`)
	assert.Contains(t, err.Error(), "neither the sysctl key registry nor the kernel answers it")
	assert.Contains(t, err.Error(), "\nfix: show sysctl keys")
}

// TestUnknownSysctlKeyListIsBounded asks whether the refusal of an unknown
// key lists at most heldSysctlKeysShown registered keys, sorted, and says how
// many there are.
//
// VALIDATES: the bound on the listing.
// PREVENTS: a refusal listing every registered key.
func TestUnknownSysctlKeyListIsBounded(t *testing.T) {
	const extra = 4
	held := make([]string, 0, heldSysctlKeysShown+extra)
	for i := range heldSysctlKeysShown + extra {
		held = append(held, "k."+string(rune('a'+heldSysctlKeysShown+extra-1-i)))
	}
	refusal := unknownSysctlKey("net.ze.nosuch", held).Error()
	assert.Contains(t, refusal, "(16 of 20, show sysctl keys lists them all)")
	assert.Contains(t, refusal, "are k.a, k.b")
	assert.NotContains(t, refusal, "k.t", "the 20th sorted key is past the bound")

	refusal = unknownSysctlKey("net.ze.nosuch", nil).Error()
	assert.Contains(t, refusal, "no sysctl key is registered in this build")
}

// TestShowSysctlProfilesRefusesUnknownProfile asks whether `show sysctl
// profiles | limit profile <name>` answers a registered profile and refuses a
// name the profile registry does not hold, listing the ones it holds.
//
// VALIDATES: the owner's refusal of a name-kind value it does not hold (the
// AC-13 exception), replacing the `{"error": "unknown profile"}` answer.
// PREVENTS: an unknown profile answered as a done command.
func TestShowSysctlProfilesRefusesUnknownProfile(t *testing.T) {
	limit := func(name string) []sdk.PipeOperation {
		return []sdk.PipeOperation{{Name: "limit", Args: []string{"profile", name}}}
	}
	answer, err := answerSysctlProfiles(limit("dsr"))
	require.NoError(t, err)
	assert.Contains(t, fmt.Sprint(answer), "arp_announce")

	_, err = answerSysctlProfiles(limit("nosuch"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown sysctl profile "nosuch"`)
	assert.Contains(t, err.Error(), "dsr")
	assert.Contains(t, err.Error(), "\nfix: show sysctl profiles | limit profile ")
}
