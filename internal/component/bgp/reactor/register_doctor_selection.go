// Design: docs/architecture/behavior/peer-lifecycle.md -- the startup convergence hold, which also waits for the route selection
// Related: update_delay.go -- awaitSelection, the limit that raises this warning
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the upper bound of a deferred route selection

package reactor

import (
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// CodeDoctorBGPSelectionNotReported identifies a startup hold that ended at its
	// limit, because nobody said that the routes of its instance are selected.
	CodeDoctorBGPSelectionNotReported = "doctor-bgp-selection-not-reported"

	exampleShowUpdateDelay = "ze show bgp update-delay"
)

// warnSelectionNotReported says that the hold of instance ended without knowing
// whether the routes are selected. waited counts from the start of the hold.
func warnSelectionNotReported(instance string, waited time.Duration) {
	reactorLogger().Warn("no plugin said in time that it selected the BGP routes after the start, so Ze advertises without knowing",
		"code", CodeDoctorBGPSelectionNotReported,
		"why", "a neighbor can drop routes of Ze that it kept over the restart, until Ze sends them again",
		"fix", updateDelayFix(instance),
		"network-instance", metricInstanceLabel(instance),
		"waited", waited)
}

// updateDelayFix is the command that shows the hold of instance.
func updateDelayFix(instance string) string {
	name := canonicalInstance(instance)
	if name == "" {
		return exampleShowUpdateDelay
	}
	var fix textbuf.Buffer
	return fix.Str("ze show network instance ").Str(name).Str(" bgp update-delay").String()
}

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPSelectionNotReported,
		Title: "BGP advertised before the route selection was reported",
		Description: "After a start, Ze holds its first advertisement until its routes are selected. No plugin reported that within the longest max-delay of all network instances plus 30 seconds, so Ze ended the hold. " +
			"Its End-of-RIB can then come before some routes, and a neighbor with graceful restart can drop the routes it kept until Ze sends them again. " +
			"This happens when bgp-rib stops or restarts during the hold. Read the hold, then check that bgp-rib runs.",
		Examples: []string{exampleShowUpdateDelay, exampleShowDoctor, "ze show diagnostic " + CodeDoctorBGPSelectionNotReported},
	}); err != nil {
		panic("BUG: reactor: selection-not-reported doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPSelectionNotReported}); err != nil {
		panic("BUG: reactor: selection-not-reported event code registration failed: " + err.Error())
	}
}
