package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// VALIDATES: the engine is an issuer of its own. A plugin that the operator
// named "engine" is another issuer, and the engine is neither a process nor the
// operator.
// PREVENTS: a configured plugin acting as the engine, or owning what the engine
// sent, because it has its name.
//
// MUTATION: have EngineSender answer SenderOf(DefaultKey("engine")), or compare only
// String in SameIssuer.
func TestEngineIsNotAPluginNamedEngine(t *testing.T) {
	engine := EngineSender()
	named := SenderOf(keytest.Default("engine"))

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

// VALIDATES: two copies of one plugin are two issuers, and a key that states no
// instance names nobody.
// PREVENTS: one copy replacing or withdrawing what the other sent.
//
// MUTATION: compare only the name of the two keys in SameIssuer; drop the
// Validate check of SenderOf.
func TestTwoInstancesAreTwoIssuers(t *testing.T) {
	inDefault := SenderOf(keytest.Default("role"))
	inRed := SenderOf(keytest.Named("red", "role"))

	assert.False(t, inDefault.SameIssuer(inRed))
	key, ok := inRed.Issuer()
	require.True(t, ok)
	assert.Equal(t, keytest.Named("red", "role"), key)

	narrowed, err := inRed.WithDestination(1, 2)
	require.NoError(t, err)
	assert.True(t, narrowed.SameIssuer(inRed), "a destination does not change the issuer")

	assert.False(t, SenderOf(instancekey.Key{}).IsSet())
}
