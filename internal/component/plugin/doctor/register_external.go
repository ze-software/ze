// Design: docs/architecture/doctor-and-health-checks.md -- plugin external blocks and the managed fleet
// Related: check_external.go -- the external name and in-process checks
// Related: check_managed_runtime.go -- the managed listener and client checks

package doctor

import (
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// doctorDependencyConfigTree is the dependency a check declares when it reads
// the config tree.
const doctorDependencyConfigTree = "config-tree"

// doctorDependencyManagedServer is the dependency a check declares when it
// reads the daemon's managed config server record.
const doctorDependencyManagedServer = "managed-server"

func init() {
	// The name check reads the parsed tree, so it still reports a config the
	// commit now refuses and ReadConfig would hide.
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         externalNameCheckName,
		Phase:        diagnostic.DoctorPhaseParsedConfig,
		Order:        703,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{ipc.ConnectBackRefusedCode},
		Check:        checkExternalPluginNames,
	})
	// The in-process check reads the plugins the loaded config starts and
	// each one's registration, both present in the operator's own process.
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         externalInProcessCheckName,
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        704,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{diagnostic.CodeDoctorPluginExternalUnsupported},
		Check:        checkExternalInProcess,
	})
	// The managed checks read the daemon's managed server, so they run at the
	// runtime phase, which only the daemon runs.
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedUnboundCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        711,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedListenerUnbound, managedhub.CodeDoctorManagedServerUnavailable},
		Check:        checkManagedListenerUnbound,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedRejectedCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        712,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedClientRejected},
		Check:        checkManagedClientRejected,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         "managed-device-record-unwritable",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        713,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedDeviceRecordUnwritable},
		Check:        checkManagedDeviceRecordUnwritable,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         "managed-device-record-unreadable",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        714,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedDeviceRecordUnreadable},
		Check:        checkManagedDeviceRecordUnreadable,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedCertRefusedCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        715,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedCertificateRefused},
		Check:        checkManagedCertificateRefused,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedHandshakeSaturatedCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        716,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedHandshakeSaturated},
		Check:        checkManagedHandshakeSaturated,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedHistoryCheckpointCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        717,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedHistoryCheckpointFailed},
		Check:        checkManagedHistoryCheckpoint,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedHistoryCapacityCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        718,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedHistoryCapacityPressure},
		Check:        checkManagedHistoryCapacity,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedHistoryCorruptCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        719,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedHistoryCorrupt},
		Check:        checkManagedHistoryCorrupt,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedAlarmWriteCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        720,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedAlarmWriteFailed},
		Check:        checkManagedAlarmWrite,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedAlarmCorruptCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        721,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedAlarmCorrupt},
		Check:        checkManagedAlarmCorrupt,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedChainDriftCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        722,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedChainDrift},
		Check:        checkManagedChainDrift,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedChainUnreadableCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        723,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedChainUnreadable},
		Check:        checkManagedChainUnreadable,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedAuditWriteCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        724,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedAuditWriteFailed},
		Check:        checkManagedAuditWrite,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedAuditDroppedCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        725,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedAuditDropped},
		Check:        checkManagedAuditDropped,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedAuditCorruptCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        726,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedAuditCorrupt},
		Check:        checkManagedAuditCorrupt,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedTaskWriteCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        727,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedTaskWriteFailed},
		Check:        checkManagedTaskWrite,
	})
	registerOrPanic(diagnostic.DoctorCheck{
		Name:         managedTaskCorruptCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        728,
		Component:    componentPlugin,
		Dependencies: []string{doctorDependencyManagedServer},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{managedhub.CodeDoctorManagedTaskCorrupt},
		Check:        checkManagedTaskCorrupt,
	})
}

// registerOrPanic registers one check and panics on a refusal. Registration
// runs in init(), so a refusal is a compile-time Ze defect.
func registerOrPanic(check diagnostic.DoctorCheck) { //nolint:gocritic // hugeParam: registered once at init
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: plugin: doctor check registration (" + check.Name + "): " + err.Error())
	}
}
