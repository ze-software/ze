// Design: docs/architecture/testing/interop.md -- unit tests for vpp-lifecycle scenario selection, report formatting, ping timeline analysis, and API trace checks.

package vpplifecycle

import (
	"strings"
	"testing"
)

func TestSelectScenarios(t *testing.T) {
	all, err := SelectScenarios(nil)
	if err != nil {
		t.Fatalf("SelectScenarios(nil): %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("SelectScenarios(nil) len = %d, want 3", len(all))
	}
	if all[0].Name != ScenarioFreezeShort || all[1].Name != ScenarioFreezeAdopt || all[2].Name != ScenarioPortAfterAPI {
		t.Fatalf("unexpected scenario order: %+v", all)
	}

	sub, err := SelectScenarios([]string{ScenarioPortAfterAPI, ScenarioFreezeShort})
	if err != nil {
		t.Fatalf("SelectScenarios(subset): %v", err)
	}
	if len(sub) != 2 {
		t.Fatalf("subset len = %d, want 2", len(sub))
	}
	if sub[0].Name != ScenarioFreezeShort || sub[1].Name != ScenarioPortAfterAPI {
		t.Fatalf("subset not in declaration order: %+v", sub)
	}

	if _, err := SelectScenarios([]string{"no-such-scenario"}); err == nil {
		t.Fatal("expected unknown scenario to return an error")
	} else if !strings.Contains(err.Error(), ScenarioFreezeShort) {
		t.Fatalf("unknown scenario error %q did not name valid scenarios", err.Error())
	}
}

func TestReportText(t *testing.T) {
	pass := Report{
		Image:   "ze-vpp-deployment:latest",
		Version: "v26.06",
		Passed:  true,
		Scenarios: []ScenarioReport{
			finishScenario(ScenarioFreezeShort, []CheckReport{
				passCheck("same-vpp-pid", "VPP PID stayed 42"),
			}, "kept pid"),
		},
	}
	if got := pass.Text(); !strings.Contains(got, "OK: "+ScenarioFreezeShort) {
		t.Fatalf("pass report text = %q, want OK line", got)
	}

	interrupted := Report{
		Image:       "ze-vpp-deployment:latest",
		Interrupted: true,
		Error:       "context canceled",
		Scenarios: []ScenarioReport{
			{
				Scenario:     ScenarioFreezeAdopt,
				CleanupError: "ze-vpplife: busy",
			},
		},
	}
	txt := interrupted.Text()
	for line := range strings.SplitSeq(txt, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "FAIL: cleanup failed:") {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "OK:") || strings.HasPrefix(strings.TrimSpace(line), "FAIL:") {
			t.Fatalf("interrupted report printed verdict line %q", line)
		}
	}
	if !strings.Contains(txt, "FAIL: cleanup failed:") {
		t.Fatalf("interrupted report omitted cleanup failure: %q", txt)
	}
}

func TestParsePingTimeline(t *testing.T) {
	const raw = "" +
		"[1000.000000] 64 bytes from 198.18.20.9: icmp_seq=1 ttl=63 time=0.40 ms\n" +
		"[1000.050000] 64 bytes from 198.18.20.9: icmp_seq=2 ttl=63 time=0.38 ms\n" +
		"[1006.100000] 64 bytes from 198.18.20.9: icmp_seq=120 ttl=63 time=0.45 ms\n" +
		"[1006.150000] 64 bytes from 198.18.20.9: icmp_seq=121 ttl=63 time=0.41 ms\n" +
		"[1006.200000] 64 bytes from 198.18.20.9: icmp_seq=122 ttl=63 time=0.39 ms\n"

	stats, err := analyzePingTimeline(raw, 1006.0)
	if err != nil {
		t.Fatalf("analyzePingTimeline: %v", err)
	}
	if stats.totalReplies != 5 {
		t.Fatalf("totalReplies = %d, want 5", stats.totalReplies)
	}
	if stats.postResumeReplies != 3 {
		t.Fatalf("postResumeReplies = %d, want 3", stats.postResumeReplies)
	}
	if stats.postResumeFirstSec < 0.09 || stats.postResumeFirstSec > 0.11 {
		t.Fatalf("postResumeFirstSec = %.3f, want ~0.100", stats.postResumeFirstSec)
	}
	if stats.postResumeMaxGapSec > 0.06 {
		t.Fatalf("postResumeMaxGapSec = %.3f, want <= 0.06", stats.postResumeMaxGapSec)
	}

	const stalledRaw = "" +
		"[1000.000000] 64 bytes from 198.18.20.9: icmp_seq=1 ttl=63 time=0.40 ms\n" +
		"[1006.100000] 64 bytes from 198.18.20.9: icmp_seq=2 ttl=63 time=0.40 ms\n" +
		"[1007.400000] 64 bytes from 198.18.20.9: icmp_seq=3 ttl=63 time=0.40 ms\n"
	stalled, err := analyzePingTimeline(stalledRaw, 1006.0)
	if err != nil {
		t.Fatalf("analyzePingTimeline(stalled): %v", err)
	}
	if stalled.postResumeMaxGapSec < 1.2 {
		t.Fatalf("stalled postResumeMaxGapSec = %.3f, want >= 1.2", stalled.postResumeMaxGapSec)
	}
}

func TestAPITraceContainsRouteDump(t *testing.T) {
	cleanTrace := "control_ping\nip_route_add_del_v2\nsw_interface_dump\n"
	if bad, ok := traceContainsRouteDump(cleanTrace); ok {
		t.Fatalf("cleanTrace unexpectedly flagged %q", bad)
	}
	badIP := "control_ping\nip_route_v2_dump\nip_route_add_del_v2\n"
	if bad, ok := traceContainsRouteDump(badIP); !ok || bad != "ip_route_v2_dump" {
		t.Fatalf("badIP got (%q, %v), want (ip_route_v2_dump, true)", bad, ok)
	}
	badMPLS := "control_ping\nmpls_route_dump\n"
	if bad, ok := traceContainsRouteDump(badMPLS); !ok || bad != "mpls_route_dump" {
		t.Fatalf("badMPLS got (%q, %v), want (mpls_route_dump, true)", bad, ok)
	}
}
