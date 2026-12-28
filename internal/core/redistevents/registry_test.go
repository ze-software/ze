package redistevents

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWouldLoop verifies the single definition of the redistribution loop
// invariant: a route from source protocol loops iff it would be redistributed
// back into the same protocol (source == dest).
//
// VALIDATES: WouldLoop(a, b) is true iff a == b, on opaque protocol names.
// PREVENTS: divergence between the three guard sites that previously inlined
// this comparison (config evaluator, egress fan-out, late-join replay).
func TestWouldLoop(t *testing.T) {
	tests := []struct {
		name   string
		source string
		dest   string
		want   bool
	}{
		{name: "equal non-empty loops", source: "bgp", dest: "bgp", want: true},
		{name: "differing does not loop", source: "ospf", dest: "bgp", want: false},
		{name: "source empty does not loop", source: "", dest: "bgp", want: false},
		{name: "dest empty does not loop", source: "bgp", dest: "", want: false},
		{name: "both empty matches string equality", source: "", dest: "", want: true},
		{name: "bgp sub-source name differs from umbrella", source: "ibgp", dest: "bgp", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, WouldLoop(tc.source, tc.dest))
		})
	}
}

// TestWouldLoopNoAlloc pins AC-4: the predicate is an O(1) string compare with
// zero heap allocation (it sits on the redistribution fan-out path).
func TestWouldLoopNoAlloc(t *testing.T) {
	allocs := testing.AllocsPerRun(100, func() {
		_ = WouldLoop("bgp", "ospf")
		_ = WouldLoop("bgp", "bgp")
	})
	assert.Zero(t, allocs, "WouldLoop must not allocate")
}

// TestOSInstalledIsDeclaredNotDerived pins the shape of the property: a protocol
// SAYS the operating system creates its forwarding entries, and an id nobody
// registered is reported as UNKNOWN rather than as "Ze programs it".
//
// The two answers have to stay apart. A consumer reading a bare false cannot tell
// a protocol that declared nothing from one that does not exist, and the second
// is a defect while the first is the ordinary case.
func TestOSInstalledIsDeclaredNotDerived(t *testing.T) {
	ResetForTest()

	declared := RegisterProtocol("declares-os-installed")
	silent := RegisterProtocol("declares-nothing")
	RegisterOSInstalled(declared)

	if osInstalled, known := OSInstalled(declared); !osInstalled || !known {
		t.Errorf("OSInstalled(declared) = (%v, %v), want (true, true)", osInstalled, known)
	}
	if osInstalled, known := OSInstalled(silent); osInstalled || !known {
		t.Errorf("OSInstalled(silent) = (%v, %v), want (false, true)", osInstalled, known)
	}
	if osInstalled, known := OSInstalled(ProtocolID(9999)); osInstalled || known {
		t.Errorf("OSInstalled(unregistered) = (%v, %v), want (false, false)", osInstalled, known)
	}
	if osInstalled, known := OSInstalled(ProtocolUnspecified); osInstalled || known {
		t.Errorf("OSInstalled(ProtocolUnspecified) = (%v, %v), want (false, false)", osInstalled, known)
	}
}

// TestLDPDecoratableIsDeclaredNotDerived pins the protocol-declared LDP
// decoration property in the core registry.
//
// VALIDATES: RegisterLDPDecoratable marks a registered protocol decoratable
// (idempotently), silent registered protocols return (false, true), unknown or
// unspecified IDs fail closed with (false, false), registering an unknown ID
// panics with BUG:, and PreserveForTest restores the flag.
// PREVENTS: sysrib hardcoding plugin names or decorating routes from an
// unregistered/unknown protocol.
func TestLDPDecoratableIsDeclaredNotDerived(t *testing.T) {
	t.Cleanup(PreserveForTest())
	ResetForTest()

	declared := RegisterProtocol("declares-ldp-decoratable")
	silent := RegisterProtocol("declares-no-ldp")
	RegisterLDPDecoratable(declared)
	RegisterLDPDecoratable(declared) // idempotent

	if decoratable, known := LDPDecoratable(declared); !decoratable || !known {
		t.Errorf("LDPDecoratable(declared) = (%v, %v), want (true, true)", decoratable, known)
	}
	if decoratable, known := LDPDecoratable(silent); decoratable || !known {
		t.Errorf("LDPDecoratable(silent) = (%v, %v), want (false, true)", decoratable, known)
	}
	if decoratable, known := LDPDecoratable(ProtocolID(9999)); decoratable || known {
		t.Errorf("LDPDecoratable(unregistered) = (%v, %v), want (false, false)", decoratable, known)
	}
	if decoratable, known := LDPDecoratable(ProtocolUnspecified); decoratable || known {
		t.Errorf("LDPDecoratable(ProtocolUnspecified) = (%v, %v), want (false, false)", decoratable, known)
	}

	for _, bad := range []ProtocolID{ProtocolUnspecified, ProtocolID(9999)} {
		msg, panicked := capturePanicText(func() {
			RegisterLDPDecoratable(bad)
		})
		require.True(t, panicked, "expected panic for unknown ProtocolID %d", bad)
		assert.Contains(t, msg, "BUG:")
	}

	restore := PreserveForTest()
	RegisterLDPDecoratable(silent)
	if decoratable, known := LDPDecoratable(silent); !decoratable || !known {
		t.Fatalf("precondition: LDPDecoratable(silent) = (%v, %v), want (true, true)", decoratable, known)
	}
	restore()
	if decoratable, known := LDPDecoratable(silent); decoratable || !known {
		t.Errorf("after PreserveForTest restore: LDPDecoratable(silent) = (%v, %v), want (false, true)", decoratable, known)
	}
}

func capturePanicText(fn func()) (text string, panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			text = fmt.Sprint(r)
		}
	}()
	fn()
	return "", false
}

// TestRegisterProtocolRepeatedNameSameDisposition pins AC-24's registry
// contract for drain dispositions.
//
// VALIDATES: a protocol registered with no disposition fails
// CheckDrainDispositions naming it; an explicit invalid disposition panics
// naming the protocol; repeated registration of the same name with the same
// disposition is idempotent; repeated registration with a different
// disposition panics naming the protocol and both dispositions; and
// DrainDispositions reports every registered protocol's disposition.
// PREVENTS: a route-producing protocol silently omitting its drain disposition
// or two packages registering conflicting dispositions for the same protocol.
func TestRegisterProtocolRepeatedNameSameDisposition(t *testing.T) {
	t.Cleanup(PreserveForTest())
	ResetForTest()

	t.Run("missing disposition fails CheckDrainDispositions naming protocol", func(t *testing.T) {
		t.Cleanup(PreserveForTest())
		ResetForTest()

		RegisterProtocol("test-valid-proto", NoDrain("test fixture"))
		RegisterProtocol("test-no-disp-proto")

		err := CheckDrainDispositions()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "test-no-disp-proto")
		assert.NotContains(t, err.Error(), "test-valid-proto")
	})

	t.Run("explicit invalid disposition panics naming protocol", func(t *testing.T) {
		cases := []struct {
			name string
			disp []DrainDisposition
		}{
			{name: "zero disposition", disp: []DrainDisposition{{}}},
			{name: "empty drained-by plugin", disp: []DrainDisposition{DrainedBy("")}},
			{name: "empty no-drain reason", disp: []DrainDisposition{NoDrain("")}},
			{name: "two dispositions", disp: []DrainDisposition{DrainedBy("bgp"), NoDrain("extra")}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Cleanup(PreserveForTest())
				ResetForTest()

				msg, panicked := capturePanicText(func() {
					RegisterProtocol("test-invalid-proto", tc.disp...)
				})
				require.True(t, panicked, "expected panic for %s", tc.name)
				assert.Contains(t, msg, "test-invalid-proto")
			})
		}
	})

	t.Run("repeated name with same disposition is idempotent", func(t *testing.T) {
		t.Cleanup(PreserveForTest())
		ResetForTest()

		first := RegisterProtocol("bgp", DrainedBy("bgp"))
		second := RegisterProtocol("bgp", DrainedBy("bgp"))
		third := RegisterProtocol("bgp")

		assert.Equal(t, first, second)
		assert.Equal(t, first, third)
		require.NoError(t, CheckDrainDispositions())

		disps := DrainDispositions()
		require.Len(t, disps, 1)
		assert.Equal(t, "bgp", disps[0].Name)
		assert.Equal(t, first, disps[0].ID)
		assert.True(t, disps[0].Disposition.IsValid())
		assert.True(t, disps[0].Disposition.IsDrained())
		assert.Equal(t, "bgp", disps[0].Disposition.Plugin())
		assert.Equal(t, "drained by bgp", disps[0].Disposition.String())
	})

	t.Run("unspecified entry accepts later disposition", func(t *testing.T) {
		t.Cleanup(PreserveForTest())
		ResetForTest()

		first := RegisterProtocol("ospf")
		second := RegisterProtocol("ospf", DrainedBy("ospf"))

		assert.Equal(t, first, second)
		require.NoError(t, CheckDrainDispositions())
	})

	t.Run("repeated name with different disposition panics naming protocol and both dispositions", func(t *testing.T) {
		t.Cleanup(PreserveForTest())
		ResetForTest()

		RegisterProtocol("bgp", DrainedBy("bgp"))

		msg, panicked := capturePanicText(func() {
			RegisterProtocol("bgp", NoDrain("monitoring only"))
		})
		require.True(t, panicked, "expected panic on conflicting disposition")
		assert.Contains(t, msg, "bgp")
		assert.Contains(t, msg, "drained by bgp")
		assert.Contains(t, msg, "no drain: monitoring only")
	})

	t.Run("DrainDispositions returns every registered protocol sorted by name", func(t *testing.T) {
		t.Cleanup(PreserveForTest())
		ResetForTest()

		staticID := RegisterProtocol("static", NoDrain("operator static routes"))
		bgpID := RegisterProtocol("bgp", DrainedBy("bgp"))

		require.NoError(t, CheckDrainDispositions())
		disps := DrainDispositions()
		require.Len(t, disps, 2)

		assert.Equal(t, "bgp", disps[0].Name)
		assert.Equal(t, bgpID, disps[0].ID)
		assert.Equal(t, DrainedBy("bgp"), disps[0].Disposition)

		assert.Equal(t, "static", disps[1].Name)
		assert.Equal(t, staticID, disps[1].ID)
		assert.Equal(t, NoDrain("operator static routes"), disps[1].Disposition)
		assert.Equal(t, "operator static routes", disps[1].Disposition.NoDrainReason())
		assert.False(t, disps[1].Disposition.IsDrained())
	})
}

// VALIDATES: spec-vrf-6-redistribution Step 4.1 -- RegisterVRFLeakProtocol
// registers "vrf-leak" idempotently with a valid NoDrain disposition without
// registering a producer.
func TestRegisterVRFLeakProtocol(t *testing.T) {
	t.Cleanup(PreserveForTest())
	ResetForTest()

	first := RegisterVRFLeakProtocol()
	second := RegisterVRFLeakProtocol()
	assert.NotEqual(t, ProtocolUnspecified, first)
	assert.Equal(t, first, second)
	assert.Equal(t, VRFLeakProtocolName, ProtocolName(first))
	assert.Empty(t, Producers(), "vrf-leak must not register as an EventBus producer")
	require.NoError(t, CheckDrainDispositions())
}
