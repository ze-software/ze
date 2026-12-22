package ddosevent

import (
	"maps"
	"testing"
)

// TestTrafficUsageVictimFix drives blocks that name no victim.
//
// VALIDATES: the fix enables traffic usage only when it is off, and counts
// addresses on the first listed interface that is not disabled. With no such
// interface it answers no command and says so.
// PREVENTS: a fix that leaves the block naming no victim, and one the operator
// has to edit before it can be pasted.
func TestTrafficUsageVictimFix(t *testing.T) {
	type leaves = map[string]any
	const enable = "set traffic usage enabled true\n"
	listed := func(interfaces leaves) leaves {
		return leaves{"interface": interfaces}
	}
	cases := map[string]struct {
		usage      map[string]any
		want       string
		wantListed bool
	}{
		"no block":              {nil, "", false},
		"enabled, none listed":  {leaves{"enabled": "true"}, "", false},
		"every one is disabled": {leaves{"enabled": "true", "interfaces": listed(leaves{"eth0": leaves{"enabled": "false"}})}, "", false},
		"listed, not enabled":   {leaves{"interfaces": listed(leaves{"eth0": leaves{}})}, enable + "set traffic usage interfaces interface eth0 track-ip true", true},
		"first one is disabled": {leaves{"enabled": "true", "interfaces": listed(leaves{"eth0": leaves{"enabled": "false"}, "eth1": leaves{}})}, "set traffic usage interfaces interface eth1 track-ip true", true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, gotListed := TrafficUsageVictimFix(tc.usage)
			if got != tc.want {
				t.Errorf("TrafficUsageVictimFix(%v) = %q, want %q", tc.usage, got, tc.want)
			}
			if gotListed != tc.wantListed {
				t.Errorf("TrafficUsageVictimFix(%v) interfaceListed = %v, want %v", tc.usage, gotListed, tc.wantListed)
			}
		})
	}
}

// TestTrafficUsageNamesVictim drives the switches of a `traffic usage` block.
//
// VALIDATES: traffic usage names a victim only when it is enabled and at least
// one listed interface that is not disabled counts addresses, by its own
// track-ip or by the global one.
// PREVENTS: a disabled interface, or a global track-ip every interface turns
// off, reading as a source of victim addresses.
func TestTrafficUsageNamesVictim(t *testing.T) {
	type leaves = map[string]any
	usage := func(global, interfaces leaves) map[string]any {
		block := map[string]any{"enabled": "true"}
		maps.Copy(block, global)
		if interfaces != nil {
			block["interfaces"] = map[string]any{"interface": interfaces}
		}
		return block
	}
	on, off := leaves{"track-ip": "true"}, leaves{"track-ip": "false"}

	cases := map[string]struct {
		usage map[string]any
		want  bool
	}{
		"no block":                       {nil, false},
		"not enabled":                    {usage(leaves{"enabled": "false", "track-ip": "true"}, leaves{"eth0": leaves{}}), false},
		"no interface listed":            {usage(on, nil), false},
		"global track-ip inherited":      {usage(on, leaves{"eth0": leaves{}}), true},
		"own track-ip":                   {usage(nil, leaves{"eth0": on}), true},
		"no track-ip anywhere":           {usage(nil, leaves{"eth0": leaves{}}), false},
		"global track-ip turned off":     {usage(on, leaves{"eth0": off, "eth1": off}), false},
		"global track-ip off on one":     {usage(on, leaves{"eth0": off, "eth1": leaves{}}), true},
		"only a disabled one tracks":     {usage(nil, leaves{"eth0": leaves{"enabled": "false", "track-ip": "true"}, "eth1": leaves{}}), false},
		"every interface disabled":       {usage(on, leaves{"eth0": leaves{"enabled": "false"}}), false},
		"an interface written enabled":   {usage(on, leaves{"eth0": leaves{"enabled": "true"}}), true},
		"own track-ip over global false": {usage(off, leaves{"eth0": on}), true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := TrafficUsageNamesVictim(tc.usage); got != tc.want {
				t.Errorf("TrafficUsageNamesVictim(%v) = %v, want %v", tc.usage, got, tc.want)
			}
		})
	}
}
