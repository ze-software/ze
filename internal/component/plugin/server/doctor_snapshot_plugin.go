// Design: docs/architecture/doctor-and-health-checks.md -- plugin state a runtime check reads
// Related: doctor_snapshot.go -- doctorSnapshot, which asks for each plugin

package server

import (
	"time"
)

// pluginStateOf reads the state of the plugin named name.
func (s *Server) pluginStateOf(name string, configured bool) PluginDoctorState {
	pm := s.procManager.Load()
	state := PluginDoctorState{
		Name:             name,
		RegistrationName: pm.RegistrationOf(name),
		Configured:       configured,
		Disabled:         pm.IsDisabled(name),
	}
	state.CleanupOwed = s.cleanupOwed(name)
	state.OpenPolicyOwed = s.openPolicyOwed.owed(name)
	state.Stop, state.Down = pm.StopOf(name)
	state.Enrichers = enricherFailures(name)
	state.EnrichersDropped = enricherFailuresDropped(name)
	proc := pm.Get(name)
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
