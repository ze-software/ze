// Design: docs/architecture/container/runtime.md -- enriched detail view, capability resolution, and secret exclusion tests

package container

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type fakeDetailStore struct {
	fakeStore
	detail StoreInstanceDetail
	err    error
}

func (f *fakeDetailStore) InstanceStoreDetail(_ context.Context, _ string) (StoreInstanceDetail, error) {
	if f.err != nil {
		return StoreInstanceDetail{}, f.err
	}
	return f.detail, nil
}

// TestDetailCarriesNoVariableValue proves `show container list | extensive`
// exposes environment variable names only (sorted), never plain values or
// secrets, while surfacing limits, description, capabilities, store details,
// and sibling-contributed attachments and ports.
//
// VALIDATES: spec-container-4-operator-surface R-3, AC-11, AC-19.
// PREVENTS: leaking environment values or secrets through extensive output.
func TestDetailCarriesNoVariableValue(t *testing.T) {
	const (
		plainSecretVal = "plain-must-not-leak-value"  // secret-scan: allow
		maskedSecret   = "secret-must-not-leak-token" // secret-scan: allow
		prevDigest     = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)

	detailStore := &fakeDetailStore{
		detail: StoreInstanceDetail{
			PreviousDigest: prevDigest,
			StorageUsed:    4096,
			Volumes: []VolumeRow{{
				Instance: "web",
				Name:     "data",
				Size:     64 << 20,
				Used:     1024,
				State:    VolumeStateInUse,
			}},
		},
	}

	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, func(StoreNotices) Store {
		return detailStore
	}, nil)
	var siblings siblingRegistry
	siblings.addDetail("fake-net", func(_ context.Context, instance string) map[string]any {
		return map[string]any{
			keyAttachments: []map[string]any{{"instance": instance, "network": "lan", "address": "10.0.0.2", "state": "up"}},
			keyPorts:       []map[string]any{{"name": "http", "protocol": "tcp", "public-port": "8080", "container-port": "80"}},
		}
	})
	sup.siblings = &siblings

	cfg := configOf(
		instanceConfig{
			name:            "web",
			image:           "redis",
			enabled:         false,
			description:     "front proxy",
			stopTimeout:     15 * time.Second,
			stopSignal:      stopSignalQuit,
			memoryMiB:       256,
			sharedMemoryMiB: 32,
			cpuPercent:      150,
			processLimit:    128,
			environment: []envVar{
				{name: "ZEBRA_VAR", value: plainSecretVal},
				{name: "ALPHA_SECRET", value: maskedSecret, secret: true},
			},
			capabilityDropAll: true,
			capabilities:      []string{"CAP_NET_BIND_SERVICE"},
		},
		instanceConfig{
			name:            "worker",
			image:           "redis",
			enabled:         false,
			stopTimeout:     10 * time.Second,
			stopSignal:      stopSignalFromImage,
			memoryMiB:       512,
			sharedMemoryMiB: 64,
			cpuPercent:      100,
			processLimit:    256,
			capabilityDrops: []string{"CAP_CHOWN"},
		},
	)
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install: %v", err)
	}

	status, answer, err := handleCommandWithPipe(context.Background(), sup, cmdShowList, nil, []sdk.PipeOperation{
		{Name: pipeOpExtensive},
	})
	if err != nil {
		t.Fatalf("handleCommandWithPipe: %v", err)
	}
	if status != rpc.StatusDone {
		t.Fatalf("status = %q, want %q", status, rpc.StatusDone)
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw := string(encoded)
	if strings.Contains(raw, plainSecretVal) {
		t.Fatalf("extensive detail leaked plain env value: %s", raw)
	}
	if strings.Contains(raw, maskedSecret) {
		t.Fatalf("extensive detail leaked secret env value: %s", raw)
	}

	var decoded struct {
		Containers []map[string]any `json:"containers"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded.Containers) != 2 {
		t.Fatalf("got %d rows, want 2", len(decoded.Containers))
	}

	web := decoded.Containers[0]
	if web[keyDescription] != "front proxy" {
		t.Errorf("web description = %v, want %q", web[keyDescription], "front proxy")
	}
	if web[keyPreviousDigest] != prevDigest {
		t.Errorf("web previous-digest = %v, want %q", web[keyPreviousDigest], prevDigest)
	}
	if got := web[keyStorageUsed]; got != float64(4096) {
		t.Errorf("web storage-used = %v, want 4096", got)
	}

	envNames := stringSliceField(t, web[keyEnvironment])
	if want := []string{"ALPHA_SECRET", "ZEBRA_VAR"}; !slices.Equal(envNames, want) {
		t.Errorf("web environment = %v, want %v", envNames, want)
	}

	webCaps := stringSliceField(t, web[keyCapabilities])
	if want := []string{"CAP_NET_BIND_SERVICE"}; !slices.Equal(webCaps, want) {
		t.Errorf("web capabilities = %v, want %v", webCaps, want)
	}

	limits, ok := web[keyLimits].(map[string]any)
	if !ok {
		t.Fatalf("web limits is %T, want object", web[keyLimits])
	}
	if limits["memory"] != float64(256) || limits["shared-memory"] != float64(32) ||
		limits["cpu"] != float64(150) || limits["process-limit"] != float64(128) ||
		limits["stop-timeout"] != float64(15) || limits["stop-signal"] != "quit" {
		t.Errorf("unexpected web limits: %+v", limits)
	}

	if atts, ok := web[keyAttachments].([]any); !ok || len(atts) != 1 {
		t.Errorf("web attachments = %#v, want 1 sibling attachment", web[keyAttachments])
	}
	if ports, ok := web[keyPorts].([]any); !ok || len(ports) != 1 {
		t.Errorf("web ports = %#v, want 1 sibling port", web[keyPorts])
	}
	if vols, ok := web[keyVolumes].([]any); !ok || len(vols) != 1 {
		t.Errorf("web volumes = %#v, want 1 store volume", web[keyVolumes])
	}

	worker := decoded.Containers[1]
	workerCaps := stringSliceField(t, worker[keyCapabilities])
	if len(workerCaps) != len(defaultCapabilities)-1 {
		t.Errorf("worker capabilities len = %d, want %d: %v", len(workerCaps), len(defaultCapabilities)-1, workerCaps)
	}
	if slices.Contains(workerCaps, capChown) {
		t.Errorf("worker capabilities still contain dropped %s: %v", capChown, workerCaps)
	}
}

func stringSliceField(t *testing.T, v any) []string {
	t.Helper()
	items, ok := v.([]any)
	if !ok {
		t.Fatalf("field is %T, want []any", v)
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, isStr := item.(string)
		if !isStr {
			t.Fatalf("item %d is %T, want string", i, item)
		}
		out[i] = s
	}
	return out
}
