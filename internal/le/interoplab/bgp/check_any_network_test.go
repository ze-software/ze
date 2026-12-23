// Design: docs/architecture/testing/interop.md -- a scenario passes on whichever /24 the lab selected.
package bgp

import (
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// anyNetworkRecordingDirectory holds, per scenario, the reviewed recording of
// one passing lab run on 172.30.1.0/24 (ZE_INTEROP_SUBNET_PREFIX=172.30.1.).
const anyNetworkRecordingDirectory = "testdata/any-network"

// TestCheckersPassOnARenumberedLab replays a real run of each scenario on a /24
// other than the base one through its registered checker.
// PREVENTS: a checker that names a base-network address and so passes only while
// 172.30.0.0/24 is free.
func TestCheckersPassOnARenumberedLab(t *testing.T) {
	t.Parallel()
	checkout, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	renumbered := netip.MustParsePrefix("172.30.1.0/24")
	for _, scenario := range []string{
		"bgp-attribute-default-localpref-gobgp",
		"bgp-local-pref-strip-gobgp",
		"bgp-med-across-as-gobgp",
		"bgp-rfc7606-relay-shape-frr",
		"bgp-self-nexthop-withheld-frr",
		"bgp-wellknown-noexport-frr",
	} {
		t.Run(scenario, func(t *testing.T) {
			// A replay keeps the checker's real polling intervals.
			t.Parallel()
			recordings, err := filepath.Glob(filepath.Join(anyNetworkRecordingDirectory, scenario, "*.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if len(recordings) != 1 {
				t.Fatalf("%s/%s holds %d recordings, want exactly one. Fix: run `ZE_INTEROP_SUBNET_PREFIX=172.30.1. INTEROP_SCENARIO=%s ./le test integration interop`, "+
					"copy the recording it names under <session scratch>/%s/bgp/ into that directory, review it like any fixture, and commit it",
					anyNetworkRecordingDirectory, scenario, len(recordings), scenario, interoplab.RecordingDirectory)
			}
			requireRecordingNetwork(t, recordings[0], renumbered)
			result, err := interoplab.ReplayScenario(t.Context(), checkout, recordings[0])
			if err != nil {
				t.Fatalf("replay of %s: %v", recordings[0], err)
			}
			if !result.Lab.Passed {
				t.Fatalf("the recording is of a failed lab run (%s); commit one of a passing run", result.Lab.Error)
			}
			if result.Replay != result.Lab {
				t.Errorf("the checker replayed verdict %#v on a lab run whose verdict was %#v", result.Replay, result.Lab)
			}
		})
	}
}

// requireRecordingNetwork refuses a recording taken on the wrong network: a
// base-network one would pass and prove nothing about a renumbered lab.
func requireRecordingNetwork(t *testing.T, path string, want netip.Prefix) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // a read-only file; every read error is already returned
	var header struct {
		Network interoplab.Network `json:"network"`
	}
	if err := json.NewDecoder(file).Decode(&header); err != nil {
		t.Fatalf("header of %s: %v", path, err)
	}
	if header.Network.IPv4 != want {
		t.Fatalf("%s was recorded on %s, want %s", path, header.Network.IPv4, want)
	}
}

// TestLocalPrefRelayFollowsTheLabNetwork drives the observers the relay builds
// inside its container, which no replay reaches, with each speaker's OPEN.
// VALIDATES: both observers take the speakers' router IDs from the relay's own
// connections, and refuse a base-network router ID on another network.
func TestLocalPrefRelayFollowsTheLabNetwork(t *testing.T) {
	const ze, gobgp = "172.30.1.2", "172.30.1.5"
	for _, tc := range []struct {
		name, zeID, gobgpID string
		refused             bool
	}{
		{name: "selected network", zeID: ze, gobgpID: gobgp},
		{name: "base network", zeID: zeLabAddress, gobgpID: "172.30.0.5", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			toGoBGP, toZe, err := localPrefRelayIntervals(ze+":179", gobgp+":179")
			if err != nil {
				t.Fatal(err)
			}
			for _, side := range []struct {
				interval *relayCaptureInterval
				asn      uint32
				id       string
			}{{toGoBGP, 65001, tc.zeID}, {toZe, 65003, tc.gobgpID}} {
				open, err := speakerOpen(side.asn, 90, net.ParseIP(side.id), nil, false, false)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := side.interval.Observe(open, false); (err != nil) != tc.refused {
					t.Errorf("OPEN from AS %d with router ID %s: err=%v, want refusal=%t", side.asn, side.id, err, tc.refused)
				}
			}
		})
	}
	if _, _, err := localPrefRelayIntervals("not-an-address", gobgp+":179"); err == nil {
		t.Error("a relay source with no address was accepted")
	}
}
