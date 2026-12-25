// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- Flowtriq api-base and source-address validation
// Related: register.go -- registers this validator and closed leaves at init
// Related: config.go -- ParseConfig, Validate, validateAPIBase

package flowtriq

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

const flowtriqClosedEffect = "keeps DDoS detection and mitigation running without posting incidents to Flowtriq"

// validateFlowtriqAPIBaseTree enforces that an enabled Flowtriq block names
// both api-base and source-address (with one combined refusal when both are
// absent), refuses source-address without api-base even when disabled, and
// validates that api-base is an HTTPS URL when enabled. When api-base is set,
// config.RegisterSourceAddress validates source-address on
// ddos/flowtriq/source-address.
func validateFlowtriqAPIBaseTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	block := tree.GetContainerPath(configRoot)
	if block == nil {
		return nil
	}
	rawEnabled, _ := block.Get("enabled")
	enabled, _ := cfgBool(rawEnabled)
	apiBase, _ := block.Get("api-base")
	sourceAddr, _ := block.Get("source-address")

	if apiBase != "" {
		if enabled {
			return validateAPIBase(apiBase)
		}
		return nil
	}
	if sourceAddr != "" {
		return opererr.New(
			"ddos flowtriq: api-base is not set",
			flowtriqNoBuiltIn,
			flowtriqFixAPIBase,
		)
	}
	if enabled {
		return opererr.New(
			"ddos flowtriq: api-base and source-address are not set",
			flowtriqNoBuiltIn,
			flowtriqFixAPIBase+"\n     "+flowtriqFixSource,
		)
	}
	return nil
}
