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
var importFiltersPattern = []string{configRoot, "destination", "*", "import", "*", "filters"}

// instanceImportFiltersPattern is the path of the same leaf-list in the block of a
// network instance.
var instanceImportFiltersPattern = append([]string{ni.ConfigRoot, ni.InstanceListKey, "*"}, importFiltersPattern...)

func init() {
	// The import filters leaf declares `ze:reference "policy-filter"`; this
	// tells that source the chain compiles at chainAttachment, so completion
	// offers and `ze config validate` checks the members config.go accepts.
	policy.MustRegisterRouteChainPath(importFiltersPattern, chainAttachment)
	policy.MustRegisterRouteChainPath(instanceImportFiltersPattern, chainAttachment)
}
