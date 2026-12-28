// Design: docs/architecture/fleet-alarms.md -- the hub alarm kind relay-not-granted
// Related: register.go -- init calls registerRelayNotGrantedAlarm
// Related: relay_profile.go -- the relay-profile leaf the fix sets

package managed

import (
	"github.com/ze-software/ze/internal/component/authz"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/core/configtext"
)

// AlarmKindRelayNotGranted is the hub alarm kind of a declared device that can
// run commands for its hub and lets the hub run none.
const AlarmKindRelayNotGranted = "relay-not-granted"

func registerRelayNotGrantedAlarm() {
	managedhub.MustRegisterAlarmKind(managedhub.AlarmKindSpec{
		Name:     AlarmKindRelayNotGranted,
		Severity: managedhub.AlarmSeverityInformational,
		Scope:    managedhub.AlarmScopeDevice,
		Summary:  "Device lets its hub run no command",
		Evaluate: evaluateRelayNotGrantedAlarm,
	})
}

// evaluateRelayNotGrantedAlarm observes each declared device that last stated
// that it grants nothing. A device that cannot relay, and one that has not said
// yet, are not observed. The state outlives the connection, so the alarm stays
// open while the device is offline.
func evaluateRelayNotGrantedAlarm(ctx managedhub.AlarmEvalContext) []managedhub.AlarmObservation {
	var observed []managedhub.AlarmObservation
	for i := range ctx.Devices {
		device := &ctx.Devices[i]
		if !device.Declared {
			continue
		}
		if device.Relay.Grant != managedhub.ManagedRelayNotGranted {
			continue
		}
		change := "set bus hub client " + configtext.QuoteCommandWord(device.Name) + " " + leafRelayProfile + " " + authz.ReadOnlyProfile
		observed = append(observed, managedhub.AlarmObservation{
			Device:  device.Name,
			Summary: "Device " + device.Name + " lets its hub run no command",
			Detail:  "its configuration names no usable " + leafRelayProfile + "; to let the hub run commands, " + fixOnHub(device.Name, change),
		})
	}
	return observed
}
