// Design: docs/architecture/api/process-protocol.md -- selected-output receipts.
package yang

import (
	"reflect"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the published selected-route RPC accepts the SDK's optional
// refresh flag and declares every numeric outcome, including unchanged and
// held-back.
func TestSelectedRoutesSchemaMatchesPublicValues(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	require.NoError(t, err)
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	operation := identitySchemaChild(t, module.SubStatements(), "rpc", "select-routes")
	identitySchemaChild(t, operation.SubStatements(), "ze:method", rpc.MethodSelectRoutes)
	input := identitySchemaChild(t, operation.SubStatements(), "input", "")
	require.ElementsMatch(t, originSchemaJSONFields(reflect.TypeFor[rpc.SelectRoutesInput]()), originSchemaFields(t, input))
	refresh := identitySchemaChild(t, input.SubStatements(), "leaf", "refresh")
	identitySchemaChild(t, refresh.SubStatements(), "type", "boolean")
	identitySchemaChild(t, refresh.SubStatements(), "default", "false")
	output := identitySchemaChild(t, operation.SubStatements(), "output", "")
	results := identitySchemaChild(t, output.SubStatements(), "list", "results")
	require.ElementsMatch(t, originSchemaJSONFields(reflect.TypeFor[rpc.SelectedRouteResult]()), originSchemaFields(t, results))
	outcome := identitySchemaChild(t, results.SubStatements(), "leaf", "outcome")
	kind := identitySchemaChild(t, outcome.SubStatements(), "type", "uint8")
	require.Equal(t, rpc.SelectedRouteOutcome(1), rpc.SelectedWritten)
	require.Equal(t, rpc.SelectedRouteOutcome(6), rpc.SelectedHeldBack)
	identitySchemaChild(t, kind.SubStatements(), "range", "1..6")
}
