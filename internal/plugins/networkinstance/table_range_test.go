package networkinstance

import (
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/iprule"
)

// VALIDATES: spec-vrf-2: the instance table range the YANG states is
// iprule.VRFTables, which every Go check of a route table reads.
// PREVENTS: a table the configuration accepts and no route can be put in. YANG
// cannot read a Go value, so only this test holds the two together.
func TestInstanceTableRangeMatchesVRFTables(t *testing.T) {
	model, err := os.ReadFile("yang/ze-network-instance-conf.yang")
	require.NoError(t, err)
	assert.Contains(t, string(model), fmt.Sprintf("range \"%d..%d\"", iprule.VRFTables.First, iprule.VRFTables.Last))
}
