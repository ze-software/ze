// Design: docs/architecture/doctor-and-health-checks.md -- plugin state a runtime check reads
// Related: doctor_snapshot.go -- doctorSnapshot, which asks for each plugin

package server

import (
	"time"

	"github.com/ze-software/ze/internal/core/instancekey"
)

// pluginStateOf reads the state of the plugin of key. The OPEN-policy record
// and the enricher failures are by name until Phase 6 of spec-vrf-4e-1, and the
// state names no instance until Phase 9.
func (s *Server) pluginStateOf(key instancekey.Key, configured bool) PluginDoctorState {
	pm := s.procManager.Load()
	name := key.Name()
	state := PluginDoctorState{
		Name:             name,
		RegistrationName: pm.RegistrationOf(key),
		Configured:       configured,
		Disabled:         pm.IsDisabled(key),
	}
	state.CleanupOwed = s.cleanupOwed(key)
	state.OpenPolicyOwed = s.openPolicyOwed.owed(name)
	state.Stop, state.Down = pm.StopOf(key)
	state.Enrichers = enricherFailures(name)
	state.EnrichersDropped = enricherFailuresDropped(name)
	proc := pm.Get(key)
	state.HasProcess = proc != nil
	if !state.HasProcess {
		return state
	}
	if state.RegistrationName == "" {
		state.RegistrationName = proc.RegistrationName()
	}
	state.Records = proc.DoctorRecord(time.Now())
	state.Running = proc.Running()
	state.Stage = proc.Stage()
	if err := proc.StartupError(); err != nil {
		state.LastError = err.Error()
	}
	return state
}
