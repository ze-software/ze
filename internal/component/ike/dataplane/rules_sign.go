// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "The sign that an engine uses the rules"
// Related: rules_sign_linux.go -- the sign itself
// Related: kernel_rules_linux.go -- the command and the doctor check, which ask for it

package dataplane

import (
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// RulesSignWait is how long an engine waits for another holder before its first rule goes in.
// The command that removes the rules works for less than that (rulesWorkMax).
const RulesSignWait = 5 * time.Second

// RulesWatch is how long the command that removes the rules watches whether somebody takes the
// sign, before it takes the sign itself. An engine without the sign tries every second, so
// it has it well before that is over.
const RulesWatch = 5 * time.Second

// RemoveKernelRulesCommand is the command that an operator types for RemoveKernelRules.
const RemoveKernelRulesCommand = "sudo ze ipsec hold remove"

// RulesSigner is implemented by a backend whose rules stay in the host when Ze ends, and which
// can therefore say to other programs of the host that an engine uses them (the Linux kernel).
type RulesSigner interface {
	// SignRules gives the backend the sign that AwaitRulesSign answered, which Close gives
	// back. The IPsec engine MUST call it after the load and before its first rule.
	SignRules(sign *RulesSign)
}

// RulesHolder is the process that holds the sign.
type RulesHolder struct {
	// PID is 0 when the kernel cannot name the process here, as for one in another container.
	PID int
	// Process is the name of the program, and User that of its user. Each is empty when it
	// could not be read.
	Process string
	User    string
	// Trusted says that the user is root or the one that Ze runs as, so that the process is
	// taken for a Ze. Anybody on the host can take the sign.
	Trusted bool
}

// String names the process for a message.
func (h RulesHolder) String() string {
	if h.PID == 0 {
		return "a process that this host cannot name, for example one in another container"
	}
	var b textbuf.Buffer
	b.Str("process ").Int(int64(h.PID))
	if h.Process != "" {
		b.Str(" (").Str(h.Process).Byte(')')
	}
	if h.User != "" {
		b.Str(" of user ").Str(h.User)
	}
	return b.String()
}

// RulesInUseError says that another process holds the sign.
type RulesInUseError struct{ Holder RulesHolder }

// Error names the holder.
func (e *RulesInUseError) Error() string {
	return "the IPsec rules in the kernel are in use by " + e.Holder.String()
}

// RemovedRules is what RemoveKernelRules took out of the kernel, in the order of removal.
type RemovedRules struct {
	Policies []PolicyInfo
	SAs      []SAInfo
	// ForwardingAccepted says that the forwarding default was "block" and is "accept" now.
	ForwardingAccepted bool
}
