// Design: docs/architecture/api/process-protocol.md -- the route-metrics answer
// Related: route_metrics_schema_test.go
package yang

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the published schema of one route-metrics distance declares every
// field the engine sends, recursion-loop included.
// PREVENTS: a wire field that a plugin author cannot find in the schema.
func TestRouteMetricsAnswerSchemaMatchesWireType(t *testing.T) {
	module := resolvedSchema(t, ZePluginEngine.SourceText(), "ze-plugin-engine")
	operation := identitySchemaChild(t, module.SubStatements(), "rpc", "route-metrics")
	output := identitySchemaChild(t, operation.SubStatements(), "output", "")
	distances := identitySchemaChild(t, output.SubStatements(), "list", "distances")
	require.ElementsMatch(t, originSchemaJSONFields(reflect.TypeFor[rpc.RouteMetric]()), originSchemaFields(t, distances))
}
