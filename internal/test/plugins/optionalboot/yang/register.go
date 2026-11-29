// Design: docs/functional-tests.md -- test-only internal plugins
// Related: embed.go -- the embedded module texts

package yang

import (
	"github.com/ze-software/ze/internal/component/config/yang"
)

func init() {
	yang.RegisterModule("ze-fake-optional-owner-conf.yang", ZeFakeOptionalOwnerConfYANG)
	yang.RegisterModule("ze-fake-optional-provider-conf.yang", ZeFakeOptionalProviderConfYANG)
}
