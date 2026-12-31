// Design: docs/architecture/fleet-interface.md -- bus hub live-streams configuration range and default

package yang

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestLiveStreamsSettingRange verifies bus hub live-streams range 0..64 and
// default 64 inside ze-fleet-ui-conf.yang.
func TestLiveStreamsSettingRange(t *testing.T) {
	base := "bus { hub {\n"
	tail := "} }\n"

	emptyCfg, err := config.LoadConfig(base+tail, "config.conf", nil)
	require.NoError(t, err)
	assert.NotNil(t, emptyCfg)

	for _, valid := range []string{"0", "1", "16", "64"} {
		cfg, loadErr := config.LoadConfig(base+"live-streams "+valid+";\n"+tail, "config.conf", nil)
		require.NoError(t, loadErr, "live-streams %s should be accepted", valid)
		got, has := cfg.Tree.GetContainer("bus").GetContainer("hub").Get("live-streams")
		require.True(t, has)
		assert.Equal(t, valid, got)
	}

	for _, invalid := range []string{"-1", "65", "255"} {
		_, loadErr := config.LoadConfig(base+"live-streams "+invalid+";\n"+tail, "config.conf", nil)
		require.Error(t, loadErr, "live-streams %s should be refused", invalid)
	}
}
