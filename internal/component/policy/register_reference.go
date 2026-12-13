// Design: docs/guide/route-policy.md -- completing and checking filter names in a chain
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: reference_source.go -- filterReference, the source registered here

package policy

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
)

func init() {
	// A chain's filters leaf-list declares `ze:reference "policy-filter"`:
	// the editor completes it, and commit judges it, through this source.
	yang.RegisterReferenceSource(ReferenceSourceName, filterReference)
	yang.RegisterContextReferenceSource(addressGroupSource, addressGroupReference)
	if err := config.RegisterEntryTreeValidator(addressGroupSource, addressGroupPath, validateAddressGroup); err != nil {
		panic("BUG: policy: address group validator registration failed: " + err.Error())
	}
	if err := config.RegisterDefinitionBlock(addressGroupPath, "address group"); err != nil {
		panic("BUG: policy: address group definition registration failed: " + err.Error())
	}
}
