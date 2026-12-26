package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the engine is an issuer of its own. A plugin that the operator
// named "engine" is another issuer, and the engine is neither a process nor the
// operator.
// PREVENTS: a configured plugin acting as the engine, or owning what the engine
// sent, because it has its name.
//
// MUTATION: have EngineSender answer SenderOf("engine"), or compare only
// String in SameIssuer.
func TestEngineIsNotAPluginNamedEngine(t *testing.T) {
	engine := EngineSender()
	named := SenderOf("engine")

	require.True(t, engine.IsSet())
	assert.False(t, engine.IsOperator(), "the engine holds no operator authority")
	_, isProcess := engine.Issuer()
	assert.False(t, isProcess, "no bus rule of a process matches the engine")
	assert.Equal(t, "engine", engine.String())

	assert.False(t, engine.SameIssuer(named))
	assert.False(t, named.SameIssuer(engine))
	assert.NotEqual(t, engine, named)
	assert.True(t, engine.SameIssuer(EngineSender()))
}

// VALIDATES: SenderOf names one process issuer, narrowing with a destination
// does not change the issuer, two distinct plugin names are two issuers, and an
// empty name yields the zero Sender.
// PREVENTS: a destination narrowing changing issuer identity, or an empty
// process name acquiring a valid Sender.
//
// MUTATION: compare destinationOwner or destinationSession in SameIssuer; drop
// the empty-name check of SenderOf.
func TestSenderDestinationPreservesIssuer(t *testing.T) {
	role := SenderOf("role")
	other := SenderOf("other")

	assert.False(t, role.SameIssuer(other))
	name, ok := role.Issuer()
	require.True(t, ok)
	assert.Equal(t, "role", name)

	narrowed, err := role.WithDestination(1, 2)
	require.NoError(t, err)
	assert.True(t, narrowed.SameIssuer(role), "a destination does not change the issuer")

	assert.False(t, SenderOf("").IsSet())
}
