// Design: docs/architecture/plugin/feature-gates.md -- naming a plugin this build was compiled without
package registry

import (
	"net"
	"testing"
)

// TestBuiltWithoutAll drives the words a doctor check uses for a plugin the
// build left out.
//
// VALIDATES: the answer names every tag of a gated plugin, names a plugin no
// gate covers itself, and is empty as soon as one named plugin is registered.
// PREVENTS: a finding that names a build tag while the build has another source.
// METHOD: an empty registry stands for the build, with one stand-in plugin
// registered. The registry is restored when the test ends.
func TestBuiltWithoutAll(t *testing.T) {
	saved := Snapshot()
	t.Cleanup(func() { Restore(saved) })
	Reset()
	err := Register(Registration{
		Name:              "traffic-usage",
		Description:       "stand-in",
		RunsInProcessOnly: true,
		RunEngine:         func(net.Conn) int { return 0 },
	})
	if err != nil {
		t.Fatalf("register the stand-in: %v", err)
	}

	cases := map[string]struct {
		names      []string
		want       string
		wantAbsent bool
	}{
		"gated":          {[]string{"flow-export"}, "this ze was built without the build tag ze_flowexport", true},
		"nested gate":    {[]string{"bgp-bmp"}, "this ze was built without the build tags ze_bgp and ze_bmp", true},
		"no gate":        {[]string{"my-external-plugin"}, "this ze was built without the plugin my-external-plugin", true},
		"two absent":     {[]string{"flow-export", "bgp-bmp"}, "this ze was built without the build tag ze_flowexport and without the build tags ze_bgp and ze_bmp", true},
		"present":        {[]string{"traffic-usage"}, "", false},
		"second present": {[]string{"flow-export", "traffic-usage"}, "", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, absent := BuiltWithoutAll(tc.names[0], tc.names[1:]...)
			if got != tc.want {
				t.Errorf("BuiltWithoutAll(%v) = %q, want %q", tc.names, got, tc.want)
			}
			if absent != tc.wantAbsent {
				t.Errorf("BuiltWithoutAll(%v) absent = %v, want %v", tc.names, absent, tc.wantAbsent)
			}
		})
	}
}
