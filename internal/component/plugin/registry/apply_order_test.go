// VALIDATES: Registration.ApplyStage and Registration.RoutingDistance validation
// at registry.Register time, plus ValidRoutingDistanceKey bounds and pattern.
// PREVENTS: Ambiguous dual static+dynamic distance declarations or malformed
// distance keys reaching boot and live-commit routing ordering.
package registry

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func baseValidReg(name string) Registration {
	return Registration{
		Name:        name,
		Description: "test plugin",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}
}

// TestValidRoutingDistanceKey verifies pattern and length boundaries (1..64).
func TestValidRoutingDistanceKey(t *testing.T) {
	assert.True(t, ValidRoutingDistanceKey("a"))
	assert.True(t, ValidRoutingDistanceKey("ospf"))
	assert.True(t, ValidRoutingDistanceKey("rsvp-te"))
	assert.True(t, ValidRoutingDistanceKey("proto-9"))
	assert.True(t, ValidRoutingDistanceKey(strings.Repeat("a", 64)))

	assert.False(t, ValidRoutingDistanceKey(""))
	assert.False(t, ValidRoutingDistanceKey(strings.Repeat("a", 65)))
	assert.False(t, ValidRoutingDistanceKey("0proto"))
	assert.False(t, ValidRoutingDistanceKey("-proto"))
	assert.False(t, ValidRoutingDistanceKey("OSPF"))
	assert.False(t, ValidRoutingDistanceKey("proto_name"))
	assert.False(t, ValidRoutingDistanceKey("proto name"))
}

// TestRegisterRoutingDistanceAndApplyStageValidation verifies Register accepts
// valid ApplyStage and RoutingDistance declarations and refuses invalid ones.
func TestRegisterRoutingDistanceAndApplyStageValidation(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	Reset()

	t.Run("accepts interface apply stage", func(t *testing.T) {
		reg := baseValidReg("iface-stage-ok")
		reg.ApplyStage = ApplyStageInterface
		require.NoError(t, Register(reg))
		got := Lookup("iface-stage-ok")
		require.NotNil(t, got)
		assert.Equal(t, ApplyStageInterface, got.ApplyStage)
	})

	t.Run("accepts static routing distance key", func(t *testing.T) {
		reg := baseValidReg("static-dist-ok")
		reg.RoutingDistance = RoutingDistanceDecl{Key: "rsvp-te"}
		require.NoError(t, Register(reg))
		got := Lookup("static-dist-ok")
		require.NotNil(t, got)
		assert.True(t, got.RoutingDistance.IsDeclared())
		assert.Equal(t, "rsvp-te", got.RoutingDistance.Key)
	})

	t.Run("accepts dynamic routing distance resolver", func(t *testing.T) {
		reg := baseValidReg("dynamic-dist-ok")
		reg.RoutingDistance = RoutingDistanceDecl{
			ResolveKey: func(map[string]any) (string, error) { return "ebgp", nil },
		}
		require.NoError(t, Register(reg))
		got := Lookup("dynamic-dist-ok")
		require.NotNil(t, got)
		assert.True(t, got.RoutingDistance.IsDeclared())
		require.NotNil(t, got.RoutingDistance.ResolveKey)
		key, err := got.RoutingDistance.ResolveKey(nil)
		require.NoError(t, err)
		assert.Equal(t, "ebgp", key)
	})

	t.Run("refuses both Key and ResolveKey", func(t *testing.T) {
		reg := baseValidReg("dual-dist-bad")
		reg.RoutingDistance = RoutingDistanceDecl{
			Key:        "ospf",
			ResolveKey: func(map[string]any) (string, error) { return "ospf", nil },
		}
		err := Register(reg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, ErrInvalidRoutingDistance))
	})

	t.Run("refuses malformed Key", func(t *testing.T) {
		for _, bad := range []string{"OSPF", "1bad", "bad_key", strings.Repeat("a", 65)} {
			reg := baseValidReg("bad-key-" + bad)
			reg.RoutingDistance = RoutingDistanceDecl{Key: bad}
			err := Register(reg)
			require.Error(t, err, "key %q must be refused", bad)
			assert.True(t, errors.Is(err, ErrInvalidRoutingDistance))
		}
	})

	t.Run("refuses unknown ApplyStage", func(t *testing.T) {
		reg := baseValidReg("bad-stage")
		reg.ApplyStage = ApplyStage(99)
		err := Register(reg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, ErrInvalidApplyStage))
	})
}
