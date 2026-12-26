package report

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// VALIDATES: AC-4 — warningKey includes normalized network-instance so
// overlapping peer 192.0.2.2 in default and red stay independent, default
// omits network-instance in JSON, per-(source, instance) cap admits 32 and
// evicts only within (source, red) on 33rd, named-VRF aggregate cap admits 256
// and evicts oldest named-VRF on 257th without ever evicting default warnings,
// and default warnings filling the bus cannot be evicted by named-VRF raises.
// PREVENTS: cross-VRF warning aliasing or a noisy VRF starving default-instance
// operational warnings.
func TestReportWarningKeyAndPerInstanceQuota(t *testing.T) {
	if CodeReportQuotaExceeded != "doctor-report-quota-exceeded" {
		t.Fatalf("CodeReportQuotaExceeded = %q, want %q", CodeReportQuotaExceeded, "doctor-report-quota-exceeded")
	}

	t.Run("overlapping subject in default and red with JSON omission", func(t *testing.T) {
		reset()
		t.Cleanup(reset)

		RaiseWarning("bgp", "prefix-threshold", "192.0.2.2", "default peer warning")
		RaiseWarningInInstance("default", "bgp", "prefix-threshold", "192.0.2.2", "default refreshed")
		RaiseWarningInInstance("red", "bgp", "prefix-threshold", "192.0.2.2", "red peer warning")

		got := Warnings()
		if len(got) != 2 {
			t.Fatalf("len(Warnings()) = %d, want 2 (default and red)", len(got))
		}

		byInst := make(map[string]Issue, len(got))
		for _, w := range got {
			byInst[w.NetworkInstance] = w
		}
		defIssue, okDef := byInst[""]
		redIssue, okRed := byInst["red"]
		if !okDef || !okRed {
			t.Fatalf("missing expected instances: got %+v", got)
		}
		if defIssue.Message != "default refreshed" {
			t.Errorf("default message = %q, want %q", defIssue.Message, "default refreshed")
		}
		if redIssue.Message != "red peer warning" {
			t.Errorf("red message = %q, want %q", redIssue.Message, "red peer warning")
		}

		defJSON, err := json.Marshal(defIssue)
		if err != nil {
			t.Fatalf("marshal default issue: %v", err)
		}
		if strings.Contains(string(defJSON), `"network-instance"`) {
			t.Errorf("default issue JSON must omit network-instance, got %s", defJSON)
		}

		redJSON, err := json.Marshal(redIssue)
		if err != nil {
			t.Fatalf("marshal red issue: %v", err)
		}
		if !strings.Contains(string(redJSON), `"network-instance":"red"`) {
			t.Errorf("red issue JSON must carry network-instance=red, got %s", redJSON)
		}

		ClearWarningInInstance("red", "bgp", "prefix-threshold", "192.0.2.2")
		remaining := Warnings()
		if len(remaining) != 1 || remaining[0].NetworkInstance != "" {
			t.Fatalf("after clearing red, want only default warning, got %+v", remaining)
		}
	})

	t.Run("per-source-instance cap 32 admitted and 33rd evicts within red only", func(t *testing.T) {
		reset()
		t.Cleanup(reset)

		RaiseWarning("bgp", "peer-down", "192.0.2.2", "default survivor")
		RaiseWarningInInstance("blue", "bgp", "peer-down", "192.0.2.2", "blue survivor")

		for i := range 32 {
			RaiseWarningInInstance("red", "bgp", "peer-down", "subj-"+strconv.Itoa(i), "red msg")
		}
		activeRed, _, wcap := SourceWarningsInInstance("red", "bgp", "peer-down", "subj-0")
		if wcap != defaultWarningCap {
			t.Fatalf("warningCap = %d, want %d", wcap, defaultWarningCap)
		}
		if activeRed != 32 {
			t.Fatalf("active red warnings = %d, want 32", activeRed)
		}
		if lost := Losses().WarningsEvicted; lost != 0 {
			t.Fatalf("WarningsEvicted at 32 = %d, want 0", lost)
		}

		// 33rd warning in (bgp, red) evicts oldest within (bgp, red) only.
		RaiseWarningInInstance("red", "bgp", "peer-down", "subj-32", "red overflow")
		activeRed, presentOldest, _ := SourceWarningsInInstance("red", "bgp", "peer-down", "subj-0")
		_, presentNewest, _ := SourceWarningsInInstance("red", "bgp", "peer-down", "subj-32")
		if activeRed != 32 {
			t.Fatalf("active red warnings after 33rd = %d, want 32", activeRed)
		}
		if presentOldest {
			t.Error("expected oldest red warning subj-0 to be evicted")
		}
		if !presentNewest {
			t.Error("expected newest red warning subj-32 to be present")
		}
		_, presentDef, _ := SourceWarningsInInstance("", "bgp", "peer-down", "192.0.2.2")
		_, presentBlue, _ := SourceWarningsInInstance("blue", "bgp", "peer-down", "192.0.2.2")
		if !presentDef {
			t.Error("default warning was evicted by red per-instance overflow")
		}
		if !presentBlue {
			t.Error("blue warning was evicted by red per-instance overflow")
		}
	})

	t.Run("named-VRF aggregate cap 256 admitted and 257th never evicts default", func(t *testing.T) {
		reset()
		t.Cleanup(reset)

		for i := range 4 {
			RaiseWarning("bgp", "default-code", "def-"+strconv.Itoa(i), "default warning")
		}

		// 8 VRFs x 32 warnings = 256 named-VRF warnings (at cap, 0 evictions).
		for v := range 8 {
			vrf := "vrf-" + strconv.Itoa(v)
			for i := range 32 {
				RaiseWarningInInstance(vrf, "bgp", "vrf-code", "s-"+strconv.Itoa(i), "vrf warning")
			}
		}
		if lost := Losses().WarningsEvicted; lost != 0 {
			t.Fatalf("WarningsEvicted at 256 named warnings = %d, want 0", lost)
		}

		// 257th named-VRF warning in vrf-8 evicts oldest named-VRF warning (vrf-0/s-0), never default.
		RaiseWarningInInstance("vrf-8", "bgp", "vrf-code", "s-0", "vrf-8 warning")

		namedCount := 0
		defaultCount := 0
		for _, w := range Warnings() {
			if w.NetworkInstance == "" {
				defaultCount++
			} else {
				namedCount++
			}
		}
		if defaultCount != 4 {
			t.Fatalf("default warnings = %d, want 4 (must never be evicted by named-VRF flood)", defaultCount)
		}
		if namedCount != 256 {
			t.Fatalf("named-VRF warnings = %d, want 256", namedCount)
		}
		_, stillInVRF0, _ := SourceWarningsInInstance("vrf-0", "bgp", "vrf-code", "s-0")
		if stillInVRF0 {
			t.Error("expected oldest named-VRF warning (vrf-0, s-0) to be evicted")
		}
		_, presentVRF8, _ := SourceWarningsInInstance("vrf-8", "bgp", "vrf-code", "s-0")
		if !presentVRF8 {
			t.Error("expected vrf-8 warning to be admitted")
		}
	})

	t.Run("default-filled bus refuses named-VRF eviction of default warnings", func(t *testing.T) {
		resetWithCaps(8, 8)
		t.Cleanup(reset)

		for i := range 8 {
			RaiseWarning("bgp", "def-full", "d-"+strconv.Itoa(i), "default")
		}
		RaiseWarningInInstance("red", "bgp", "vrf-flood", "r-0", "red")

		got := Warnings()
		if len(got) != 8 {
			t.Fatalf("len(Warnings()) = %d, want 8", len(got))
		}
		for _, w := range got {
			if w.NetworkInstance != "" {
				t.Fatalf("named-VRF warning %+v evicted a default warning on a full bus", w)
			}
		}
	})

	t.Run("error event retains named instance and omits default", func(t *testing.T) {
		reset()
		t.Cleanup(reset)

		RaiseErrorFix("bgp", "err-code", "192.0.2.2", "default err", "ze show errors")
		RaiseErrorFixInInstance("red", "bgp", "err-code", "192.0.2.2", "red err", "ze show errors")

		errs := Errors(2)
		if len(errs) != 2 {
			t.Fatalf("len(Errors) = %d, want 2", len(errs))
		}
		if errs[0].NetworkInstance != "red" {
			t.Errorf("newest error NetworkInstance = %q, want red", errs[0].NetworkInstance)
		}
		if errs[1].NetworkInstance != "" {
			t.Errorf("older error NetworkInstance = %q, want empty", errs[1].NetworkInstance)
		}
	})
}
