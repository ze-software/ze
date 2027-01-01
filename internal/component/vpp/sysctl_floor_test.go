package vpp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/ze"
)

// TestVerifyVPPSysctlFloorsRefusesLowRmemMax verifies that candidate config
// verification refuses net.core.rmem_max below NLRxBufferSize() while managed
// VPP LCP is active, and accepts equal/higher values, absent values, or
// disabled/LCP-off VPP configurations.
//
// VALIDATES: AC-7 -- verifyVPPSysctlFloors blocks commits setting
// net.core.rmem_max below VPP's nl-rx-buffer-size floor.
// PREVENTS: operator config lowering net.core.rmem_max below 64 MiB while VPP
// LCP relies on it, or falsely blocking unrelated/disabled configs.
func TestVerifyVPPSysctlFloorsRefusesLowRmemMax(t *testing.T) {
	floorStr := strconv.Itoa(NLRxBufferSize())
	wantFix := "set sysctl setting net.core.rmem_max value " + floorStr

	t.Run("low value with explicit LCP enabled is refused", func(t *testing.T) {
		candidate := map[string]any{
			"vpp": map[string]any{
				"enabled": "true",
				"lcp": map[string]any{
					"enabled": "true",
				},
			},
			"sysctl": map[string]any{
				"setting": map[string]any{
					"net.core.rmem_max": map[string]any{
						"value": "4194304",
					},
				},
			},
		}

		err := verifyVPPSysctlFloors(nil, candidate)
		if err == nil {
			t.Fatal("verifyVPPSysctlFloors accepted net.core.rmem_max=4194304 with VPP LCP active, want refusal")
		}
		opErr, isOper := errors.AsType[*opererr.Error](err)
		if !isOper {
			t.Fatalf("error type = %T, want *opererr.Error", err)
		}
		if opErr.Fix() != wantFix {
			t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantFix)
		}
		msg := err.Error()
		for _, want := range []string{"net.core.rmem_max", "4194304", floorStr, "nl-rx-buffer-size", "delete sysctl setting net.core.rmem_max", wantFix} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q missing %q", msg, want)
			}
		}
	})

	t.Run("omitted lcp container defaults to LCP enabled and refuses low value", func(t *testing.T) {
		candidate := map[string]any{
			"vpp": map[string]any{
				"enabled": true,
			},
			"sysctl": map[string]any{
				"setting": map[string]any{
					"net.core.rmem_max": map[string]any{
						"value": "4194304",
					},
				},
			},
		}
		if err := verifyVPPSysctlFloors(nil, candidate); err == nil {
			t.Fatal("expected refusal when vpp.enabled=true and lcp is omitted (defaults to enabled)")
		}
	})

	t.Run("numeric types below floor are refused", func(t *testing.T) {
		for _, raw := range []any{
			int(4194304),
			int64(4194304),
			uint64(4194304),
			float64(4194304),
		} {
			candidate := map[string]any{
				"vpp": map[string]any{
					"enabled": "true",
					"lcp":     map[string]any{"enabled": "true"},
				},
				"sysctl": map[string]any{
					"setting": map[string]any{
						"net.core.rmem_max": map[string]any{"value": raw},
					},
				},
			}
			if err := verifyVPPSysctlFloors(nil, candidate); err == nil {
				t.Errorf("accepted low value %T(%v), want refusal", raw, raw)
			}
		}
	})

	t.Run("values at or above floor are accepted", func(t *testing.T) {
		floor := NLRxBufferSize()
		for _, raw := range []any{
			floorStr,
			floor,
			int64(floor),
			uint64(floor),
			float64(floor),
			strconv.Itoa(floor * 2),
		} {
			candidate := map[string]any{
				"vpp": map[string]any{
					"enabled": "true",
					"lcp":     map[string]any{"enabled": "true"},
				},
				"sysctl": map[string]any{
					"setting": map[string]any{
						"net.core.rmem_max": map[string]any{"value": raw},
					},
				},
			}
			if err := verifyVPPSysctlFloors(nil, candidate); err != nil {
				t.Errorf("refused valid value %T(%v): %v", raw, raw, err)
			}
		}
	})

	t.Run("absent or empty sysctl setting is accepted", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			candidate map[string]any
		}{
			{
				name:      "no sysctl container",
				candidate: map[string]any{"vpp": map[string]any{"enabled": "true"}},
			},
			{
				name: "empty value string",
				candidate: map[string]any{
					"vpp": map[string]any{"enabled": "true"},
					"sysctl": map[string]any{
						"setting": map[string]any{
							"net.core.rmem_max": map[string]any{"value": ""},
						},
					},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := verifyVPPSysctlFloors(nil, tc.candidate); err != nil {
					t.Errorf("got error %v, want nil", err)
				}
			})
		}
	})

	t.Run("disabled or LCP-disabled VPP accepts low rmem_max", func(t *testing.T) {
		lowSysctl := map[string]any{
			"setting": map[string]any{
				"net.core.rmem_max": map[string]any{"value": "4194304"},
			},
		}
		for _, tc := range []struct {
			name string
			vpp  map[string]any
		}{
			{name: "vpp absent", vpp: nil},
			{name: "vpp disabled", vpp: map[string]any{"enabled": "false"}},
			{name: "lcp disabled", vpp: map[string]any{"enabled": "true", "lcp": map[string]any{"enabled": "false"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cand := map[string]any{"sysctl": lowSysctl}
				if tc.vpp != nil {
					cand["vpp"] = tc.vpp
				}
				if err := verifyVPPSysctlFloors(nil, cand); err != nil {
					t.Errorf("got error %v, want nil", err)
				}
			})
		}
	})
}

type recordedEvent struct {
	namespace string
	eventType string
	payload   string
}

type recordingEventBus struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (r *recordingEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	s, _ := payload.(string)
	r.mu.Lock()
	r.events = append(r.events, recordedEvent{namespace: namespace, eventType: eventType, payload: s})
	r.mu.Unlock()
	return 1, nil
}

func (r *recordingEventBus) Subscribe(string, string, func(any)) func() {
	return func() {}
}

func setupSysctlFloorHostRoot(t *testing.T, rmemMaxContent string) {
	t.Helper()
	hostRoot := t.TempDir()
	cpuDir := filepath.Join(hostRoot, "sys", "devices", "system", "cpu")
	if err := os.MkdirAll(cpuDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpuDir, "online"), []byte("0-3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpuDir, "isolated"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if rmemMaxContent != "" {
		procDir := filepath.Join(hostRoot, "proc", "sys", "net", "core")
		if err := os.MkdirAll(procDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(procDir, "rmem_max"), []byte(rmemMaxContent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(env.ResetCache)
	t.Setenv(hostRootEnv, hostRoot)
	t.Setenv(cpuRootEnv, cpuDir)
	env.ResetCache()
}

func newTestFloorSettings(lcpEnabled bool) *VPPSettings {
	return &VPPSettings{
		Enabled:   true,
		APISocket: "/run/vpp/api.sock",
		Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     StatsSettings{SegmentSize: "512M", SocketPath: "/run/vpp/stats.sock", PollInterval: 30},
		LCP:       LCPSettings{Enabled: lcpEnabled},
	}
}

// TestVPPManagerSysctlFloorAcquireAndRelease verifies that VPPManager requests
// the net.core.rmem_max floor before execing VPP, installs and removes the
// runtime write guard, aborts before execing when SetFloorDefaultNow or
// procfs readback fails, and releases VPP's sysctl default claims on stop.
//
// VALIDATES: AC-5, AC-8 -- VPPManager claims net.core.rmem_max >=
// nlRxBufferSize before VPP start, guards runtime lowering, and clears
// componentVPP claims and write guards on stop.
// PREVENTS: VPP starting with a 4 MiB netlink receive buffer or leaving stale
// sysctl floor claims or write guards behind after VPP stops.
func TestVPPManagerSysctlFloorAcquireAndRelease(t *testing.T) {
	floorStr := strconv.Itoa(NLRxBufferSize())
	wantFix := "set sysctl setting net.core.rmem_max value " + floorStr

	t.Run("claims floor, enforces write guard during run, and cleans up on stop", func(t *testing.T) {
		var (
			mu          sync.Mutex
			events      []string
			floorKey    string
			floorValue  string
			floorSource string
			clearSource string
		)

		removeFloor, err := sysctlreg.RegisterFloorDefaultNow(func(key, value, source string) error {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, "floor:"+key)
			floorKey = key
			floorValue = value
			floorSource = source
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterFloorDefaultNow: %v", err)
		}
		t.Cleanup(removeFloor)

		removeClear, err := sysctlreg.RegisterClearSourceDefaultsNow(func(source string) error {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, "clear:"+source)
			clearSource = source
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterClearSourceDefaultsNow: %v", err)
		}
		t.Cleanup(removeClear)

		setupSysctlFloorHostRoot(t, "")
		mgr := NewVPPManager(newTestFloorSettings(true), t.TempDir(), "/usr/bin/vpp")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var lowWriteErr, highWriteErr, unrelatedWriteErr error
		err = mgr.runWithOps(ctx, managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				mu.Lock()
				events = append(events, "runOnce")
				mu.Unlock()
				lowWriteErr = sysctlreg.CheckWrite("net.core.rmem_max", "4194304")
				highWriteErr = sysctlreg.CheckWrite("net.core.rmem_max", floorStr)
				unrelatedWriteErr = sysctlreg.CheckWrite("net.ipv4.ip_forward", "0")
				cancel()
				return ctx.Err()
			},
			unbindAll: func() error { return nil },
		})
		if err != nil {
			t.Fatalf("runWithOps: %v", err)
		}

		if lowWriteErr == nil {
			t.Fatal("write guard allowed net.core.rmem_max=4194304 while VPP LCP was running")
		}
		for _, want := range []string{"net.core.rmem_max", floorStr, wantFix} {
			if !strings.Contains(lowWriteErr.Error(), want) {
				t.Errorf("write guard error %q missing %q", lowWriteErr.Error(), want)
			}
		}
		if highWriteErr != nil {
			t.Errorf("write guard refused %s: %v", floorStr, highWriteErr)
		}
		if unrelatedWriteErr != nil {
			t.Errorf("write guard refused unrelated key: %v", unrelatedWriteErr)
		}
		if afterStopErr := sysctlreg.CheckWrite("net.core.rmem_max", "4194304"); afterStopErr != nil {
			t.Errorf("write guard remained active after VPP stop: %v", afterStopErr)
		}

		mu.Lock()
		defer mu.Unlock()
		if floorKey != "net.core.rmem_max" {
			t.Errorf("floor key = %q, want net.core.rmem_max (events=%v)", floorKey, events)
		}
		if floorValue != floorStr {
			t.Errorf("floor value = %q, want %s", floorValue, floorStr)
		}
		if floorSource != componentVPP {
			t.Errorf("floor source = %q, want %q", floorSource, componentVPP)
		}
		if clearSource != componentVPP {
			t.Errorf("clear source = %q, want %q (events=%v)", clearSource, componentVPP, events)
		}
	})

	t.Run("SetFloorDefaultNow failure aborts before runOnce", func(t *testing.T) {
		wantErr := errors.New("kernel sysctl permission denied")
		removeFloor, err := sysctlreg.RegisterFloorDefaultNow(func(string, string, string) error {
			return wantErr
		})
		if err != nil {
			t.Fatalf("RegisterFloorDefaultNow: %v", err)
		}
		t.Cleanup(removeFloor)

		setupSysctlFloorHostRoot(t, "")
		mgr := NewVPPManager(newTestFloorSettings(true), t.TempDir(), "/usr/bin/vpp")

		runOnceCalled := false
		err = mgr.runWithOps(t.Context(), managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				runOnceCalled = true
				return nil
			},
			unbindAll: func() error { return nil },
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("runWithOps error = %v, want %v", err, wantErr)
		}
		if runOnceCalled {
			t.Fatal("runOnce was called despite SetFloorDefaultNow failure")
		}
		if gerr := sysctlreg.CheckWrite("net.core.rmem_max", "4194304"); gerr != nil {
			t.Errorf("unexpected write guard left active: %v", gerr)
		}
	})

	t.Run("low procfs readback aborts before runOnce and clears claim", func(t *testing.T) {
		removeFloor, err := sysctlreg.RegisterFloorDefaultNow(func(string, string, string) error {
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterFloorDefaultNow: %v", err)
		}
		t.Cleanup(removeFloor)

		var cleared string
		removeClear, err := sysctlreg.RegisterClearSourceDefaultsNow(func(source string) error {
			cleared = source
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterClearSourceDefaultsNow: %v", err)
		}
		t.Cleanup(removeClear)

		setupSysctlFloorHostRoot(t, "4194304\n")
		mgr := NewVPPManager(newTestFloorSettings(true), t.TempDir(), "/usr/bin/vpp")

		runOnceCalled := false
		err = mgr.runWithOps(t.Context(), managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				runOnceCalled = true
				return nil
			},
			unbindAll: func() error { return nil },
		})
		if err == nil {
			t.Fatal("runWithOps succeeded despite procfs net.core.rmem_max=4194304")
		}
		for _, want := range []string{"net.core.rmem_max", "4194304", floorStr} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}
		if runOnceCalled {
			t.Fatal("runOnce was called despite low procfs readback")
		}
		if cleared != componentVPP {
			t.Errorf("clear source = %q, want %q", cleared, componentVPP)
		}
		if gerr := sysctlreg.CheckWrite("net.core.rmem_max", "4194304"); gerr != nil {
			t.Errorf("unexpected write guard left active: %v", gerr)
		}
	})

	t.Run("procfs readback at or above floor starts cleanly", func(t *testing.T) {
		removeFloor, err := sysctlreg.RegisterFloorDefaultNow(func(string, string, string) error {
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterFloorDefaultNow: %v", err)
		}
		t.Cleanup(removeFloor)

		removeClear, err := sysctlreg.RegisterClearSourceDefaultsNow(func(string) error {
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterClearSourceDefaultsNow: %v", err)
		}
		t.Cleanup(removeClear)

		setupSysctlFloorHostRoot(t, strconv.Itoa(NLRxBufferSize()*2)+"\n")
		mgr := NewVPPManager(newTestFloorSettings(true), t.TempDir(), "/usr/bin/vpp")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runOnceCalled := false
		err = mgr.runWithOps(ctx, managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				runOnceCalled = true
				cancel()
				return ctx.Err()
			},
			unbindAll: func() error { return nil },
		})
		if err != nil {
			t.Fatalf("runWithOps: %v", err)
		}
		if !runOnceCalled {
			t.Fatal("runOnce was not called")
		}
		if gerr := sysctlreg.CheckWrite("net.core.rmem_max", "4194304"); gerr != nil {
			t.Errorf("write guard remained active after stop: %v", gerr)
		}
	})

	t.Run("LCP disabled skips floor claim and write guard", func(t *testing.T) {
		floorCalled := false
		removeFloor, err := sysctlreg.RegisterFloorDefaultNow(func(string, string, string) error {
			floorCalled = true
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterFloorDefaultNow: %v", err)
		}
		t.Cleanup(removeFloor)

		setupSysctlFloorHostRoot(t, "4194304\n")
		mgr := NewVPPManager(newTestFloorSettings(false), t.TempDir(), "/usr/bin/vpp")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var guardErr error
		err = mgr.runWithOps(ctx, managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				guardErr = sysctlreg.CheckWrite("net.core.rmem_max", "4194304")
				cancel()
				return ctx.Err()
			},
			unbindAll: func() error { return nil },
		})
		if err != nil {
			t.Fatalf("runWithOps: %v", err)
		}
		if floorCalled {
			t.Error("SetFloorDefaultNow was called when LCP is disabled")
		}
		if guardErr != nil {
			t.Errorf("write guard refused net.core.rmem_max when LCP is disabled: %v", guardErr)
		}
	})

	t.Run("EventBus fallback emits floor=true and enforces procfs readback", func(t *testing.T) {
		eb := &recordingEventBus{}
		setVPPEventBus(eb)
		t.Cleanup(func() { setVPPEventBus(nil) })

		setupSysctlFloorHostRoot(t, "4194304\n")
		mgr := NewVPPManager(newTestFloorSettings(true), t.TempDir(), "/usr/bin/vpp")

		runOnceCalled := false
		err := mgr.runWithOps(t.Context(), managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				runOnceCalled = true
				return nil
			},
			unbindAll: func() error { return nil },
		})
		if err == nil {
			t.Fatal("runWithOps succeeded despite low procfs readback in EventBus fallback path")
		}
		if runOnceCalled {
			t.Fatal("runOnce was called despite low procfs readback")
		}

		eb.mu.Lock()
		evs := append([]recordedEvent(nil), eb.events...)
		eb.mu.Unlock()
		if len(evs) != 2 {
			t.Fatalf("recorded %d events (%+v), want 2 (default + clear-source-defaults)", len(evs), evs)
		}
		if evs[0].namespace != sysctlevents.Namespace || evs[0].eventType != sysctlevents.EventDefault {
			t.Fatalf("events[0] = %+v, want sysctl:default", evs[0])
		}
		var defPayload struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Source string `json:"source"`
			Floor  bool   `json:"floor"`
		}
		if uerr := json.Unmarshal([]byte(evs[0].payload), &defPayload); uerr != nil {
			t.Fatalf("unmarshal default event payload %q: %v", evs[0].payload, uerr)
		}
		if defPayload.Key != "net.core.rmem_max" || defPayload.Value != floorStr || defPayload.Source != componentVPP || !defPayload.Floor {
			t.Errorf("default payload = %+v, want key=net.core.rmem_max value=%s source=%s floor=true",
				defPayload, floorStr, componentVPP)
		}
		if evs[1].namespace != sysctlevents.Namespace || evs[1].eventType != sysctlevents.EventClearSourceDefaults {
			t.Fatalf("events[1] = %+v, want sysctl:clear-source-defaults", evs[1])
		}
	})
}

// VALIDATES: a refused write of net.core.rmem_max, as in a container, says which value is
// there, which one VPP needs and why, and gives the command for the host. Once the host has
// the value, VPP starts although Ze may still not write it.
// PREVENTS: an operator who reads only "permission denied".
func TestRefusedRmemMaxWriteSaysWhatToDo(t *testing.T) {
	refused := errors.New("open /proc/sys/net/core/rmem_max: permission denied")
	removeFloor, err := sysctlreg.RegisterFloorDefaultNow(func(string, string, string) error { return refused })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(removeFloor)
	removeClear, err := sysctlreg.RegisterClearSourceDefaultsNow(func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(removeClear)
	floor := strconv.Itoa(NLRxBufferSize())
	start := func(t *testing.T, value string) (started bool, failure error) {
		t.Helper()
		setupSysctlFloorHostRoot(t, value+"\n")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		failure = NewVPPManager(newTestFloorSettings(true), t.TempDir(), "/usr/bin/vpp").runWithOps(ctx, managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				started = true
				cancel()
				return ctx.Err()
			},
			unbindAll: func() error { return nil },
		})
		return started, failure
	}
	t.Run("too low", func(t *testing.T) {
		started, err := start(t, "212992")
		if started {
			t.Error("VPP was started with a value that is too low")
		}
		if !errors.Is(err, refused) {
			t.Fatalf("got %v, want the refused write as the cause", err)
		}
		operator, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("got %T, want an operator error", err)
		}
		if want := "sudo sysctl -w net.core.rmem_max=" + floor; operator.Fix() != want {
			t.Errorf("the fix is %q, want %q", operator.Fix(), want)
		}
		for _, want := range []string{"net.core.rmem_max is 212992", floor, "nl-rx-buffer-size", "container", "host"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the message does not say %q:\n%v", want, err)
			}
		}
	})
	t.Run("raised on the host", func(t *testing.T) {
		started, err := start(t, floor)
		if err != nil || !started {
			t.Errorf("with the value of the host the start answers %v and %v", started, err)
		}
	})
}

var _ ze.EventBus = (*recordingEventBus)(nil)
