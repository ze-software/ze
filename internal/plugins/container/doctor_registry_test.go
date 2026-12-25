// Design: docs/architecture/container/image-store.md -- doctor fix for an unstored image whose registry is not configured
// Related: doctor.go, supervise.go, storeseam_operations.go -- RegistryChecker and imageAbsentFix under test

package container

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/plugins/container/registry"
)

type registryAwareStore struct {
	*fakeStore
	mu         sync.Mutex
	configured map[string]bool
	byRef      map[string]Resolution
}

func (s *registryAwareStore) Resolve(_ context.Context, req ResolveRequest) (Resolution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if res, ok := s.byRef[req.Reference]; ok {
		return res, nil
	}
	return Absent{Reference: req.Reference, Reason: AbsentNeverFetched}, nil
}

func (s *registryAwareStore) RegistryConfigured(host string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.configured[host]
}

// VALIDATES: AC-16 of spec-no-built-in-servers: at start without a configured
// container registry entry, a container whose image is already stored runs
// normally, while a container whose image is absent stays in waiting-image and
// reports `set container registry <host> source-address auto` in both doctor
// and the raised issue. Once the registry entry is configured, the fix names
// `ze create container image reference <ref>`.
// PREVENTS: doctor telling an operator to run a fetch command that will be
// refused because the registry has no configured entry.
func TestWaitingContainerFixNamesUnconfiguredRegistry(t *testing.T) {
	const (
		unstoredRef = "docker.io/library/redis:7"
	)
	store := &registryAwareStore{
		fakeStore:  &fakeStore{},
		configured: map[string]bool{},
		byRef: map[string]Resolution{
			"probe":   readyImage(),
			"redis:7": Absent{Reference: unstoredRef, Reason: AbsentNeverFetched},
		},
	}
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 5153}
	reporter := &fakeIssueReporter{}
	var logged bytes.Buffer
	sup := newSupervisor(slog.New(slog.NewTextHandler(&logged, nil)), lib, storeFactoryOf(store), nil)
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	cfg := configOf(
		instanceConfig{name: "ready", image: "probe", enabled: true},
		instanceConfig{name: "cache", image: "redis:7", enabled: true},
	)
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	ctx := context.Background()
	readyState, err := sup.start(ctx, "ready")
	if err != nil {
		t.Fatalf("start stored container failed: %v", err)
	}
	if readyState != StateRunning {
		t.Fatalf("stored container state = %s, want %s", readyState, StateRunning)
	}

	waitState, err := sup.start(ctx, "cache")
	if err != nil {
		t.Fatalf("start unstored container failed: %v", err)
	}
	if waitState != StateWaitingImage {
		t.Fatalf("unstored container state = %s, want %s", waitState, StateWaitingImage)
	}

	findings, err := sup.answerDoctorCheck("container-image-absent")
	if err != nil {
		t.Fatalf("answerDoctorCheck failed: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings %+v, want 1", len(findings), findings)
	}
	wantRegistryFix := "set container registry " + registry.HubName + " source-address auto"
	if findings[0].Fix != wantRegistryFix {
		t.Errorf("doctor fix without registry = %q, want %q", findings[0].Fix, wantRegistryFix)
	}
	if !strings.Contains(logged.String(), wantRegistryFix) {
		t.Errorf("log %q does not mention %q", logged.String(), wantRegistryFix)
	}

	store.mu.Lock()
	store.configured[registry.HubName] = true
	store.mu.Unlock()
	findings, err = sup.answerDoctorCheck("container-image-absent")
	if err != nil {
		t.Fatalf("answerDoctorCheck after registry configured failed: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings %+v, want 1", len(findings), findings)
	}
	wantFetchFix := "ze create container image reference " + unstoredRef
	if findings[0].Fix != wantFetchFix {
		t.Errorf("doctor fix with registry = %q, want %q", findings[0].Fix, wantFetchFix)
	}
}
