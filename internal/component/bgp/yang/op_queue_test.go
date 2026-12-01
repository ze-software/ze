// Design: docs/guide/configuration.md -- operation queue bounds on static and dynamic peers.
package yang_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

func TestSchemaOperationQueueSize(t *testing.T) {
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	v := yang.NewValidator(schema)
	for _, path := range []string{"bgp/peer/behavior/op-queue-size", "bgp/group/behavior/op-queue-size", "bgp/group/peer/behavior/op-queue-size"} {
		for _, limit := range []uint32{1, 10_000, 2_000_000} {
			require.NoError(t, v.Validate(path, limit), "%s=%d", path, limit)
		}
		for _, limit := range []uint32{0, 2_000_001} {
			err := v.Validate(path, limit)
			var invalid *yang.ValidationError
			require.ErrorAs(t, err, &invalid)
			require.Equal(t, yang.ErrTypeRange, invalid.Type, "%s=%d", path, limit)
		}
	}
}
