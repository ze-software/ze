// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of `| limit` keys
// Related: show_command.go -- `show sysctl keys | limit key`, the key typed sysctl-key, and the refusal of a key nothing holds

package sysctl

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// valueKindSysctlKey is the kind of `show sysctl keys | limit key`: a kernel
// tunable name of a form the kernel read accepts. It is judged by form, not
// by the key registry, because the detail view answered any key the kernel
// holds, the ones no package registers included (`net.ipv4.tcp_rmem`), and
// the kind accepts what that view accepted. A well-formed key that neither
// the registry, the store nor the kernel answers is refused by the handler,
// listing registered keys (unknownSysctlKey).
const valueKindSysctlKey = "sysctl-key"

// sysctlKeyForm is the why of a refused sysctl key: the form checkSysctlKey
// accepts.
const sysctlKeyForm = "A sysctl key is a kernel tunable name such as net.ipv4.conf.all.forwarding: " +
	"no space, no control character, no .., and at most 256 characters"

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindSysctlKey, Check: checkSysctlKey,
		Noun: "sysctl key", Plural: "sysctl keys", Example: "net.ipv4.conf.all.forwarding",
		Form: sysctlKeyForm,
	})
}

// checkSysctlKey accepts a key the registry holds under its own name, a
// template's literal name such as `net.ipv4.conf.<iface>.forwarding` among
// them, and any other key the kernel read could answer, as typed. It refuses
// only what that read never answered: an empty key, one longer than
// maxKeyLen, one holding a space or a control character (never in a /proc/sys
// path), and one holding `..` (the backend refuses it). Every other form
// reaches the kernel read: keyToPath turns dots into slashes and
// filepath.Join cleans the path, so `net/ipv4/ip_forward`,
// `net.ipv4.ip_forward.` and `.net.ipv4.ip_forward` read the same file, and
// the handler refuses a key that reads none. Safe for concurrent use.
func checkSysctlKey(value string) (string, command.ValueVerdict, string) {
	if _, registered := sysctlreg.Lookup(value); registered {
		return value, command.ValueAccepted, ""
	}
	if !wellFormedSysctlKey(value) {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// wellFormedSysctlKey answers whether key has the form checkSysctlKey states.
// Bounded by maxKeyLen.
func wellFormedSysctlKey(key string) bool {
	if key == "" {
		return false
	}
	if len(key) > maxKeyLen {
		return false
	}
	if strings.Contains(key, "..") {
		return false
	}
	for i := range len(key) {
		if key[i] <= ' ' {
			return false
		}
		if key[i] == 0x7f {
			return false
		}
	}
	return true
}
