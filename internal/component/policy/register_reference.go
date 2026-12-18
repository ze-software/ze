// Design: docs/guide/route-policy.md -- completing and checking filter names in a chain
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: reference_source.go -- filterReference, the source registered here
// Related: address_group.go -- address group reference source and validator
// Related: pair_group.go -- address pair group reference source and validator
// Related: typed_group.go -- port, interface, mark, and MAC group sources and validators

package policy

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/policygroup"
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

	yang.RegisterContextReferenceSource(policygroup.SourceAddressPair, pairGroupReference)
	if err := config.RegisterEntryTreeValidator(policygroup.SourceAddressPair, pairGroupPath, validatePairGroup); err != nil {
		panic("BUG: policy: address pair group validator registration failed: " + err.Error())
	}
	if err := config.RegisterDefinitionBlock(pairGroupPath, "address pair group"); err != nil {
		panic("BUG: policy: address pair group definition registration failed: " + err.Error())
	}

	yang.RegisterContextReferenceSource(policygroup.SourcePort, portGroupReference)
	if err := config.RegisterEntryTreeValidator(policygroup.SourcePort, portGroupPath, validatePortGroup); err != nil {
		panic("BUG: policy: port group validator registration failed: " + err.Error())
	}
	if err := config.RegisterDefinitionBlock(portGroupPath, "port group"); err != nil {
		panic("BUG: policy: port group definition registration failed: " + err.Error())
	}

	yang.RegisterContextReferenceSource(policygroup.SourceInterface, interfaceGroupReference)
	if err := config.RegisterEntryTreeValidator(policygroup.SourceInterface, interfaceGroupPath, validateInterfaceGroup); err != nil {
		panic("BUG: policy: interface group validator registration failed: " + err.Error())
	}
	if err := config.RegisterDefinitionBlock(interfaceGroupPath, "interface group"); err != nil {
		panic("BUG: policy: interface group definition registration failed: " + err.Error())
	}

	yang.RegisterContextReferenceSource(policygroup.SourceMark, markGroupReference)
	if err := config.RegisterEntryTreeValidator(policygroup.SourceMark, markGroupPath, validateMarkGroup); err != nil {
		panic("BUG: policy: mark group validator registration failed: " + err.Error())
	}
	if err := config.RegisterDefinitionBlock(markGroupPath, "mark group"); err != nil {
		panic("BUG: policy: mark group definition registration failed: " + err.Error())
	}

	yang.RegisterContextReferenceSource(policygroup.SourceMAC, macGroupReference)
	if err := config.RegisterEntryTreeValidator(policygroup.SourceMAC, macGroupPath, validateMACGroup); err != nil {
		panic("BUG: policy: mac group validator registration failed: " + err.Error())
	}
	if err := config.RegisterDefinitionBlock(macGroupPath, "mac group"); err != nil {
		panic("BUG: policy: mac group definition registration failed: " + err.Error())
	}

	if err := config.RegisterTreeValidator(statementPrefixBoundsValidator, validatePolicyStatements); err != nil {
		panic("BUG: policy: statement prefix bounds validator registration failed: " + err.Error())
	}
}
