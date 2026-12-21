// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- sFlow flow-sample encoder adapter

package sflow

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/flowexport"
)

// VALIDATES: a packet sampled as it left names the sampled interface as its data
// source and its output, and its input is the ingress interface, or 0, which sFlow
// v5 Section 5 gives to an interface that is not known. A packet sampled as it
// arrived names the sampled interface as its input.
// PREVENTS: a collector told that a packet arrived on the interface it left by.
func TestFlowSampleInputAndOutputFollowTheDirection(t *testing.T) {
	pc, s := newLoopbackFlowTarget(t)
	defer func() { _ = pc.Close() }()
	defer func() { _ = s.Close() }()
	enc := NewFlowEncoder(testAgent, 1, time.Unix(1716000000, 0))
	for _, tt := range []struct {
		name                  string
		sample                flowexport.FlowSample
		wantInput, wantOutput uint32
	}{
		{name: "arrived", sample: flowexport.FlowSample{IfIndex: 3}, wantInput: 3},
		{name: "arrived, egress known", sample: flowexport.FlowSample{IfIndex: 3, Output: 70000}, wantInput: 3, wantOutput: 70000},
		{name: "left, forwarded", sample: flowexport.FlowSample{IfIndex: 3, Egress: true, Input: 70000}, wantInput: 70000, wantOutput: 3},
		{name: "left, sent by the host", sample: flowexport.FlowSample{IfIndex: 3, Egress: true}, wantOutput: 3},
	} {
		tt.sample.Rate, tt.sample.OrigSize, tt.sample.Header = 1, 60, []byte{1}
		data := encodeOne(t, enc, s, pc, tt.sample).samples[0].data
		if source := binary.BigEndian.Uint32(data[8:]); source != 3 {
			t.Errorf("%s: data source = %d, want 3", tt.name, source)
		}
		if input := binary.BigEndian.Uint32(data[28:]); input != tt.wantInput {
			t.Errorf("%s: input = %d, want %d", tt.name, input, tt.wantInput)
		}
		if output := binary.BigEndian.Uint32(data[36:]); output != tt.wantOutput {
			t.Errorf("%s: output = %d, want %d", tt.name, output, tt.wantOutput)
		}
	}
}
