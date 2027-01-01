// Design: docs/architecture/testing/interop.md -- "A spoke whose tunnel is down", the pure judgements its checker uses
// Related: hubspoke.go -- judgeHubSightings, holdsTemplate
package ipsec

import (
	"errors"
	"strings"
	"testing"
)

// VALIDATES: a clear packet is refused in every phase, and with the tunnel up so is a
// probe that Ze did not encrypt. Each finding is named.
// PREVENTS: a run that saw a leak, or saw nothing at all, passing as proof.
func TestJudgeHubSightings(t *testing.T) {
	still := errors.New("the SA did not move")
	for name, test := range map[string]struct {
		sightings []hubSighting
		want      []string
	}{
		"dropped while down and carried while up": {
			sightings: []hubSighting{
				{phase: "down", probe: hubProbes[0].name},
				{phase: "up", probe: hubProbes[0].name, tunnelUp: true},
			},
		},
		"clear while down": {
			sightings: []hubSighting{
				{phase: "down", probe: hubProbes[0].name, clear: hubEchoes},
				{phase: "down", probe: hubProbes[1].name, clear: 1},
			},
			want: []string{"from " + hubProbes[0].name, "from " + hubProbes[1].name},
		},
		"clear while up": {
			sightings: []hubSighting{
				{phase: "up", probe: hubProbes[0].name, tunnelUp: true, clear: hubEchoes, carried: still},
			},
			want: []string{"in the clear", "were not carried"},
		},
		"dropped while up": {
			sightings: []hubSighting{{phase: "up", probe: hubProbes[1].name, tunnelUp: true, carried: still}},
			want:      []string{"were not carried"},
		},
		"nothing observed": {want: []string{"nothing is proven"}},
	} {
		t.Run(name, func(t *testing.T) {
			err := judgeHubSightings(test.sightings)
			if len(test.want) == 0 {
				if err != nil {
					t.Fatalf("a clean run was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("accepted, want a refusal naming %q", test.want)
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal does not name %q: %v", want, err)
				}
			}
		})
	}
}

// VALIDATES: a template line is matched whole.
// PREVENTS: one spoke's tunnel being read as another's whose address it begins.
func TestHoldsTemplateComparesTheWholeLine(t *testing.T) {
	dump := "src 10.0.0.0/8 dst 10.1.0.0/16\n\tdir out priority 2000\n\ttmpl src 172.28.0.2 dst 172.28.0.80\n"
	if holdsTemplate(dump, "tmpl src 172.28.0.2 dst 172.28.0.8") {
		t.Fatal("172.28.0.8 was read out of 172.28.0.80")
	}
	if !holdsTemplate(dump, "tmpl src 172.28.0.2 dst 172.28.0.80") {
		t.Fatal("the template of the dump was not found")
	}
}
