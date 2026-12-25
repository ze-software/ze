// VALIDATES: Sender keeps three states apart -- the operator, one named
// process, and nobody -- and no input to its constructors collapses one into
// another.
// PREVENTS: an unnamed issuer reading as the operator, which would hand the
// operator's authority to any dispatch path that forgot to name its sender
// (internal/component/bgp/reactor/send_permission.go).

package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

func TestSenderZeroValueNamesNobody(t *testing.T) {
	var s Sender

	assert.False(t, s.IsSet(), "the zero Sender must report that nobody named the issuer")
	assert.False(t, s.IsOperator(), "the zero Sender must not read as the operator")
	key, ok := s.Issuer()
	assert.False(t, ok, "the zero Sender names no process")
	assert.Equal(t, instancekey.Key{}, key)
	assert.Equal(t, "unset", s.String(), "a log line and a metric label need a bounded name for it")
}

func TestSenderOperatorAndProcessAreDistinct(t *testing.T) {
	op := OperatorSender()
	require.True(t, op.IsSet())
	assert.True(t, op.IsOperator())
	_, ok := op.Issuer()
	assert.False(t, ok, "the operator is not a process, so no attach block matches it")
	assert.Equal(t, "operator", op.String())

	proc := SenderOf(keytest.Default("bgp-rib"))
	require.True(t, proc.IsSet())
	assert.False(t, proc.IsOperator(), "a process must never read as the operator")
	key, ok := proc.Issuer()
	require.True(t, ok)
	assert.Equal(t, keytest.Default("bgp-rib"), key, "the key holds the name a peer's attach block is matched against")
	assert.Equal(t, "bgp-rib", proc.String())
}

// TestSenderOfRefusesAKeyItCannotTrust is the guard, and it is driven with
// the two inputs a caller can supply that would otherwise be granted something.
//
// A zero key is the omission the type exists to catch. The reserved operator
// name is the one string that would promote a process to the operator, so the
// constructor refuses it and the guarantee holds whatever a config parser
// accepts (ai/rules/evidence.md).
func TestSenderOfRefusesAKeyItCannotTrust(t *testing.T) {
	empty := SenderOf(instancekey.Key{})
	assert.False(t, empty.IsSet(), "a process with no key must yield the zero Sender")
	assert.False(t, empty.IsOperator())

	forged := SenderOf(keytest.Default(operatorName))
	assert.False(t, forged.IsOperator(), "no process may present itself as the operator")
	assert.False(t, forged.IsSet(), "the refused name yields the zero Sender, which every guard denies")
}
