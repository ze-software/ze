// Design: docs/architecture/static-routes.md -- routing-table config need auto-loading static

package routingtable

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config/configneedtest"
	// Link ze-static-conf so the augmented `static` container inside
	// `routing { table ... }` exists in config.YANGSchema().
	_ "github.com/ze-software/ze/internal/plugins/static/yang"
)

// TestConfigNeedPathsExistInSchema walks every config need the routing-table
// plugin declares against the linked YANG schema (`routing table * static`).
//
// VALIDATES: routing-table's ConfigNeed path resolves to the augmented static
// container inside `routing { table ... }`.
// PREVENTS: a renamed or moved static augment leaving a dead ConfigNeed that
// never auto-loads `static` when no top-level `static {}` block is configured.
func TestConfigNeedPathsExistInSchema(t *testing.T) {
	configneedtest.RequirePathsInSchemaForTest(t, pluginName)
}
