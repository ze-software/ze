// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- known Flowtriq API base suggestion for completion
// Related: register.go -- ddos-flowtriq plugin registration
// Related: internal/component/config/yang/validator_registry.go -- RegisterSuggestion

package flowtriq

import (
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

const (
	knownFlowtriqURLsValidatorName = "known-flowtriq-urls"
	knownFlowtriqAPIBase           = "https://flowtriq.com/api/v1"
	knownFlowtriqAPIBaseComment    = "Flowtriq, its REST API"
)

func init() {
	configyang.RegisterSuggestion(knownFlowtriqURLsValidatorName, knownFlowtriqURLValues, describeKnownFlowtriqURL)
}

func knownFlowtriqURLValues() []string {
	return []string{knownFlowtriqAPIBase}
}

func describeKnownFlowtriqURL(value string) string {
	if value == knownFlowtriqAPIBase {
		return knownFlowtriqAPIBaseComment
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}
