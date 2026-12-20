// Design: docs/architecture/api/process-protocol.md -- eventQueue ceilings judged by the lossless burst fixture.
// Related: bus_burst_observer_fixture.go -- busJudgeDeliveryDoctor.

package fixture

import (
	"strings"
	"testing"
)

// TestBusJudgeDeliveryDoctor proves the burst fixture's doctor judgement
// refuses every lost event batch and every queue-ceiling wait of an ordinary
// endpoint, and accepts the designed backpressure of a named cache consumer.
//
// VALIDATES: busJudgeDeliveryDoctor refuses a failed batch on any plugin, a
// producer backpressure wait on any plugin that is not a named cache consumer
// (bgp-rib and the observer grow to the 65,536 ceiling), and an undecodable
// answer; it accepts a wait on bgp-rs (CacheConsumer, 256 ceiling by design),
// slow batches, other codes, and an answer with no diagnostics. A plugin whose
// name only starts with a cache consumer's is not one.
// PREVENTS: test/plugin/bus-delivery-queue-burst-lossless.ci failing on bgp-rs
// backpressure that docs/architecture/api/process-protocol.md designs, and the
// fix hiding a bgp-rib or observer stall at its ceiling (the 64/320 regression
// the .ci names) or a lost batch.
func TestBusJudgeDeliveryDoctor(t *testing.T) {
	const code = "doctor-plugin-delivery-failed"
	cacheConsumers := []string{"bgp-rs"}
	row := func(plugin, failed, waits string) string {
		message := "plugin " + plugin + " in the last 1m0s: " + failed +
			" event batches failed with no caller waiting, 3 took over 1s (slowest 2s)"
		if waits != "" {
			message += ", " + waits + " producer backpressure waits at queue ceiling"
		}
		return message
	}
	answer := func(diagnostics ...[2]string) string {
		var b strings.Builder
		b.WriteString(`{"diagnostics":[`)
		for i, d := range diagnostics {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"code":"`)
			b.WriteString(d[0])
			b.WriteString(`","message":"`)
			b.WriteString(d[1])
			b.WriteString(`"}`)
		}
		b.WriteString(`]}`)
		return b.String()
	}

	cases := []struct {
		name    string
		answer  string
		wantErr string
	}{
		{"bgp-rs wait at its ceiling", answer([2]string{code, row("bgp-rs", "0", "12")}), ""},
		{"bgp-rib wait at its ceiling", answer([2]string{code, row("bgp-rib", "0", "3")}), "not a cache consumer"},
		{"observer wait at its ceiling", answer([2]string{code, row("burst-observer", "0", "1")}), "not a cache consumer"},
		{"bgp-rs failed batches", answer([2]string{code, row("bgp-rs", "2", "")}), "failed event batch"},
		{"observer slow batches only", answer([2]string{code, row("burst-observer", "0", "")}), ""},
		{"other code with wait text", answer([2]string{"doctor-plugin-other", row("bgp-rib", "2", "5")}), ""},
		{"no diagnostics", answer(), ""},
		{"invalid JSON", `{"diagnostics":`, "decode show doctor JSON"},
		{"prefix-sharing plugin wait", answer([2]string{code, row("bgp-rs-2", "0", "4")}), "not a cache consumer"},
		{"bgp-rs wait beside a bgp-rib wait", answer(
			[2]string{code, row("bgp-rs", "0", "12")},
			[2]string{code, row("bgp-rib", "0", "1")},
		), "not a cache consumer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := busJudgeDeliveryDoctor(tc.answer, cacheConsumers)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("busJudgeDeliveryDoctor(%s) = %v, want nil", tc.answer, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("busJudgeDeliveryDoctor(%s) = nil, want an error containing %q", tc.answer, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("busJudgeDeliveryDoctor(%s) = %v, want an error containing %q", tc.answer, err, tc.wantErr)
			}
		})
	}
}
