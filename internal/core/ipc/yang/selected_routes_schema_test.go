// Design: docs/architecture/api/process-protocol.md -- selected-output receipts.
package yang

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the published selected-route RPC accepts the SDK's optional
// refresh flag and declares every numeric outcome, including unchanged and
// held-back.
func TestSelectedRoutesSchemaMatchesPublicValues(t *testing.T) {
	module := resolvedSchema(t, ZePluginEngine.SourceText(), "ze-plugin-engine")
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
	require.Equal(t, rpc.SelectedRouteOutcome(7), rpc.SelectedRefused)
	identitySchemaChild(t, kind.SubStatements(), "range", "1..7")
	refusal := identitySchemaChild(t, results.SubStatements(), "leaf", "refusal")
	cause := identitySchemaChild(t, refusal.SubStatements(), "type", "uint8")
	require.Equal(t, rpc.SelectedRefusal(3), rpc.SelectedRefusalBuild)
	identitySchemaChild(t, cause.SubStatements(), "range", "1..3")
}
