// Design: docs/guide/redistribution.md -- import rules and their filter chain
// Related: config.go -- compiles each import chain at chainAttachment
// Related: register.go -- registers chainAttachment, which this needs first

package redistribute

import (
	"github.com/ze-software/ze/internal/component/policy"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// importFiltersPattern is the data path of an import rule's filters leaf-list,
// each list key a wildcard: redistribute destination * import * filters.
var importFiltersPattern = []string{configRoot, destinationLeaf, "*", importLeaf, "*", filtersLeaf}

// instanceImportFiltersPattern is the path of the same leaf-list in the block of a
// network instance.
var instanceImportFiltersPattern = append([]string{ni.ConfigRoot, ni.InstanceListKey, "*"}, importFiltersPattern...)

var (
	defaultV4InstanceImportFiltersPattern = []string{ni.ConfigRoot, importLeaf, fromLeaf, "*", "ipv4", filtersLeaf}
	defaultV6InstanceImportFiltersPattern = []string{ni.ConfigRoot, importLeaf, fromLeaf, "*", "ipv6", filtersLeaf}
	namedV4InstanceImportFiltersPattern   = []string{ni.ConfigRoot, ni.InstanceListKey, "*", importLeaf, fromLeaf, "*", "ipv4", filtersLeaf}
	namedV6InstanceImportFiltersPattern   = []string{ni.ConfigRoot, ni.InstanceListKey, "*", importLeaf, fromLeaf, "*", "ipv6", filtersLeaf}
)

func init() {
	// The import filters leaf declares `ze:reference "policy-filter"`; this
	// tells that source the chain compiles at chainAttachment, so completion
	// offers and `ze config validate` checks the members config.go accepts.
	policy.MustRegisterRouteChainPath(importFiltersPattern, chainAttachment)
	policy.MustRegisterRouteChainPath(instanceImportFiltersPattern, chainAttachment)
	policy.MustRegisterRouteChainPath(defaultV4InstanceImportFiltersPattern, chainAttachment)
	policy.MustRegisterRouteChainPath(defaultV6InstanceImportFiltersPattern, chainAttachment)
	policy.MustRegisterRouteChainPath(namedV4InstanceImportFiltersPattern, chainAttachment)
	policy.MustRegisterRouteChainPath(namedV6InstanceImportFiltersPattern, chainAttachment)
}
