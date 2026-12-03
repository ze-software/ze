//go:build linux

package local

import (
	"testing"

	"github.com/ze-software/ze/cmd/ze/install"
)

type recoveringNativeService struct {
	*fakeNativeService
	running   bool
	failStart bool
}

func (f *recoveringNativeService) Running() (bool, error) { return f.running, nil }

func (f *recoveringNativeService) Stop(binary, dir string) (install.StoppedService, error) {
	previous := f.running
	f.running = false
	if _, err := f.fakeNativeService.Stop(binary, dir); err != nil {
		return nil, err
	}
	return recoveringStoppedService{service: f, previous: previous}, nil
}

type recoveringStoppedService struct {
	service  *recoveringNativeService
	previous bool
}

func (stopped recoveringStoppedService) Install() int { return stopped.service.Install("", "") }
func (stopped recoveringStoppedService) Restore() error {
	stopped.service.running = stopped.previous
	return nil
}

func (f *recoveringNativeService) Install(string, string) int {
	if f.failStart {
		return 1
	}
	f.running = true
	return 0
}

// VALIDATES: a failed service start during native install restores a previously
// running service without modifying files (Q-1 (a), AC-52).
// PREVENTS: leaving ze.service stopped after a failed reinstall.
func TestNativeStartFailureRestoresPreviouslyRunningService(t *testing.T) {
	rt, fake, prefix, _, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("initial install=%d: %s", code, output)
	}
	service := &recoveringNativeService{fakeNativeService: fake, running: true, failStart: true}
	rt.service = service
	if code := rt.install([]string{"--prefix", prefix}); code == 0 {
		t.Fatal("failed service start succeeded")
	}
	if !service.running {
		t.Fatal("failed service install left the prior daemon stopped")
	}
}
