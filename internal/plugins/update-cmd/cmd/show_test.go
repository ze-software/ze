package cmd

import (
	"context"
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
)

type stubFingerprintBackend struct {
	status system.ExtendedUpdateStatus
}

func (s *stubFingerprintBackend) Name() system.BackendName            { return system.BackendZeSelfUpdate }
func (s *stubFingerprintBackend) Start(context.Context)               {}
func (s *stubFingerprintBackend) Stop()                               {}
func (s *stubFingerprintBackend) Status() system.ExtendedUpdateStatus { return s.status }
func (s *stubFingerprintBackend) Check(context.Context) (system.ExtendedUpdateStatus, error) {
	return s.status, nil
}
func (s *stubFingerprintBackend) Download(context.Context) (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (s *stubFingerprintBackend) Apply(context.Context) (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (s *stubFingerprintBackend) Restart() (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (s *stubFingerprintBackend) Rollback() (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (s *stubFingerprintBackend) History() []system.UpdateEvent { return nil }

func TestShowSystemUpdateBackendField(t *testing.T) {
	backend, err := system.NewBackend(host.PlatformPlainLinux, system.UpdateCheckConfig{}, system.BackendOptions{})
	if err != nil {
		t.Fatalf("NewUpdateBackend() error = %v", err)
	}
	system.SetActiveBackend(backend)
	t.Cleanup(func() { system.SetActiveBackend(nil) })

	resp, err := handleShowSystemUpdate(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowSystemUpdate() error = %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("Data = %T, want map[string]any", resp.Data)
	}
	if got := data["backend"]; got != string(system.BackendZeSelfUpdate) {
		t.Fatalf("backend = %v, want %q", got, system.BackendZeSelfUpdate)
	}
}

// VALIDATES: AC-1 -- show system update surfaces signing-key-fingerprint when
// a signed manifest has verified.
// PREVENTS: operators being unable to audit which key signed a staged release.
func TestShowSystemUpdateSigningKeyFingerprint(t *testing.T) {
	const wantFP = "SHA256:examplefingerprintvalue1234567890"
	system.SetActiveBackend(&stubFingerprintBackend{
		status: system.ExtendedUpdateStatus{
			Backend: system.BackendZeSelfUpdate,
			UpdateStatus: system.UpdateStatus{
				RunningVersion:        "26.20.71",
				RemoteVersion:         "26.21.31",
				UpdateAvailable:       true,
				SigningKeyFingerprint: wantFP,
			},
			StagedVersion:  "26.21.31",
			DownloadStatus: "staged",
		},
	})
	t.Cleanup(func() { system.SetActiveBackend(nil) })

	resp, err := handleShowSystemUpdate(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowSystemUpdate() error = %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("Data = %T, want plugin.Map", resp.Data)
	}
	if got := data["signing-key-fingerprint"]; got != wantFP {
		t.Fatalf("signing-key-fingerprint = %v, want %q", got, wantFP)
	}
}
