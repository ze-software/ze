// Design: docs/architecture/plugin/plugin-system.md -- known NTP server suggestions for completion
// Related: register.go -- NTP plugin registration
// Related: internal/component/config/yang/validator_registry.go -- RegisterSuggestion

package ntp

import (
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

const (
	knownNTPServersValidatorName = "known-ntp-servers"
	knownNTPPoolServer           = "pool.ntp.org"
	knownNTPPoolComment          = "NTP Pool. A service run by volunteers"
)

func init() {
	configyang.RegisterSuggestion(knownNTPServersValidatorName, knownNTPServerValues, describeKnownNTPServer)
}

func knownNTPServerValues() []string {
	return []string{knownNTPPoolServer}
}

func describeKnownNTPServer(value string) string {
	if value == knownNTPPoolServer {
		return knownNTPPoolComment
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}
