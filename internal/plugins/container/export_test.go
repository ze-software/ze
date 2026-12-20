// Design: docs/architecture/container/runtime.md -- test hooks for external verify_test.go

package container

import (
	"slices"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// DoctorFixEntry pairs the check or constant that produced a fix string with
// the raw fix text for schema-parsing guard tests.
type DoctorFixEntry struct {
	Source string
	Line   string
}

// NewConfigTxForTest builds a ConfigTx wired to the plugin's real parser and
// supervisor install callback for external verify tests.
func NewConfigTxForTest() *sdk.ConfigTx[containerConfig] {
	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	return sdk.NewConfigTx(containerConfig{}, parseContainerSectionsWithPrivilege, sup.install)
}

// WithHostProbeForTest temporarily replaces the V-8 CPU count and V-11 root
// privilege probes and returns a cleanup function.
func WithHostProbeForTest(cpus, euid int, username string) func() {
	prevCPUs := hostCPUCount
	prevEuid := currentEuid
	prevUser := currentUsername
	hostCPUCount = func() int { return cpus }
	currentEuid = func() int { return euid }
	currentUsername = func(_ int) string { return username }
	return func() {
		hostCPUCount = prevCPUs
		currentEuid = prevEuid
		currentUsername = prevUser
	}
}

// RuntimeDoctorFixesForTest invokes every runtimeDoctorChecks fix function
// with name and returns the resulting entries.
func RuntimeDoctorFixesForTest(name string) []DoctorFixEntry {
	entries := make([]DoctorFixEntry, 0, len(runtimeDoctorChecks))
	for i := range runtimeDoctorChecks {
		check := &runtimeDoctorChecks[i]
		entries = append(entries, DoctorFixEntry{
			Source: "runtimeDoctorChecks:" + check.decl.Name,
			Line:   check.fix(name),
		})
	}
	return entries
}

// StoreDoctorChecksForTest returns the check names registered in
// storeDoctorChecks.
func StoreDoctorChecksForTest() []string {
	names := make([]string, 0, len(storeDoctorChecks))
	for i := range storeDoctorChecks {
		names = append(names, storeDoctorChecks[i].decl.Name)
	}
	return names
}

// StoreDoctorFixesForTest returns the fix constants and helpers owned by
// doctor_store.go, privilege.go, supervise.go, and tunables.go.
func StoreDoctorFixesForTest(ref, host string) []DoctorFixEntry {
	return []DoctorFixEntry{
		{Source: "FixDeleteAllImages", Line: FixDeleteAllImages},
		{Source: "FixLargestImage", Line: FixLargestImage},
		{Source: "FixShowImageList", Line: FixShowImageList},
		{Source: "FixShowDoctor", Line: FixShowDoctor},
		{Source: "FixShowKernelLog", Line: FixShowKernelLog},
		{Source: "FixFetch", Line: FixFetch(ref)},
		{Source: "FixRegistryCredentials", Line: FixRegistryCredentials(host)},
		{Source: "leftoverFix", Line: leftoverFix},
		{Source: "fallbackTunnelsFix", Line: fallbackTunnelsFix},
		{Source: "privilegeFix", Line: privilegeFix},
	}
}

// SpanningDoctorFixesForTest returns the fix strings emitted by every check
// declared in spanningDoctorChecks using sample placeholder identifiers.
func SpanningDoctorFixesForTest(name, ref, volume string) []DoctorFixEntry {
	entries := make([]DoctorFixEntry, 0, len(spanningDoctorChecks)+1)
	for i := range spanningDoctorChecks {
		checkName := spanningDoctorChecks[i].decl.Name
		switch checkName {
		case "container-image-absent":
			entries = append(entries, DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName, Line: FixFetch(ref)})
		case "container-restarting":
			entries = append(entries, DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName, Line: logCommand(name)})
		case "container-store-orphan":
			entries = append(entries,
				DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName + ":layer", Line: clearLayerCommand(name)},
				DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName + ":volume", Line: deleteVolumeCommand(volume, name)},
			)
		case "container-session-process-survived":
			entries = append(entries, DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName, Line: restartCommand(name)})
		case "container-terminal-refused":
			entries = append(entries, DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName, Line: logCommand(name)})
		case "container-unhealthy":
			entries = append(entries, DoctorFixEntry{Source: "spanningDoctorChecks:" + checkName, Line: extensiveListCommand(name)})
		default:
			panic("BUG: container: spanningDoctorChecks entry missing from SpanningDoctorFixesForTest: " + checkName)
		}
	}
	return entries
}

// ContainerDiagnosticCodesForTest returns a copy of containerDiagnosticCodes.
func ContainerDiagnosticCodesForTest() []diagnostic.CodeMeta {
	return slices.Clone(containerDiagnosticCodes)
}

// StoreDiagnosticCodesForTest returns a copy of storeDiagnosticCodes.
func StoreDiagnosticCodesForTest() []diagnostic.CodeMeta {
	return slices.Clone(storeDiagnosticCodes)
}
