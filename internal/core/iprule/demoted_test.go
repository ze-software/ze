package iprule

import (
	"testing"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// TestDemotedRAMetricIsBelowTheUnreachableDefault compares the two metrics. rtproto cannot
// import this package, so its number is written out there.
//
// VALIDATES: the default route that the kernel keeps for a router is the last one before the
// unreachable default of a network instance.
// PREVENTS: a change of one metric that leaves the other where it was.
//
// MUTATION: change DemotedRAMetric or UnreachableDefaultMetric, and it is red.
func TestDemotedRAMetricIsBelowTheUnreachableDefault(t *testing.T) {
	if rtproto.DemotedRAMetric != UnreachableDefaultMetric-1 {
		t.Fatalf("the demoted metric is %d, want %d", rtproto.DemotedRAMetric, UnreachableDefaultMetric-1)
	}
	for name, tc := range map[string]struct {
		protocol int
		metric   uint32
		want     bool
	}{
		"the copy of the kernel":        {int(rtproto.RA), rtproto.DemotedRAMetric, true},
		"a learned route Ze left alone": {int(rtproto.RA), 1024, false},
		"another producer":              {int(rtproto.Iface), rtproto.DemotedRAMetric, false},
	} {
		if got := rtproto.IsDemotedRA(tc.protocol, tc.metric); got != tc.want {
			t.Errorf("%s: IsDemotedRA answers %v, want %v", name, got, tc.want)
		}
	}
}
