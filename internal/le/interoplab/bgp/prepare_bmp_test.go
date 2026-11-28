// Design: docs/architecture/testing/interop.md -- the BMP collector a scenario starts.
// Related: ze_ready.go -- readZeConfig, zeSendsBMP, listenerReadyProbe.
// Related: helper.go -- runBMPCollector, writeBMPCollectorStatus.
// Related: check_extras.go -- the bmp-frr checker that reads the collector.
// Related: prepare.go -- scenarioPeers.
package bgp

import (
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// zeBMPSenderFixture is a ze.conf whose BGP block runs the BMP sender toward
// the lab collector, as bmp-frr's does.
const zeBMPSenderFixture = "bgp {\n\tbmp {\n\t\tsender {\n\t\t\tcollector local {\n" +
	"\t\t\t\taddress 172.30.44.6;\n\t\t\t\tport 11019;\n\t\t\t}\n\t\t}\n\t}\n}\n"

// VALIDATES: a scenario's Ze gets the lab BMP collector exactly when its
// parsed ze.conf runs the BMP sender (`bgp bmp sender`): written with the
// usual spacing or with none, and not when `bmp {` appears only in a comment
// or when Ze only receives BMP (`environment bmp`).
// Method: prepare each fixture's peers through scenarioPeers and look for the
// collector peer.
// PREVENTS: a substring match on the raw file deciding the collector, which
// started one for a commented-out block and missed `bmp{`.
func TestScenarioBMPCollectorFollowsParsedSender(t *testing.T) {
	network := interoplab.Network{Name: "lab", IPv4: netip.MustParsePrefix("172.30.44.0/24")}
	for _, scenario := range []struct {
		name      string
		zeConfig  string
		collector bool
	}{
		{"sender", zeBMPSenderFixture, true},
		{"sender-no-spacing", "bgp{bmp{sender{collector local{address 172.30.44.6;port 11019;}}}}\n", true},
		{"comment-only", "# bmp {\n#   sender { collector local { address 172.30.44.6; } }\n# }\nbgp {\n" +
			zeReadyFixturePeer("frr", "ip 172.30.44.3;", "ip 172.30.44.2;") + "}\n", false},
		{"receiver-only", "environment {\n\tbmp {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip 0.0.0.0;\n" +
			"\t\t\tport 11019;\n\t\t}\n\t}\n}\n", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := t.TempDir()
			writeFixture(t, filepath.Join(source, zeConfigFile), scenario.zeConfig)
			peers, err := scenarioPeers(t.TempDir(), source, "fixture", network, scenarioRendering{})
			if err != nil {
				t.Fatal(err)
			}
			started := slices.ContainsFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerBMP })
			if started != scenario.collector {
				t.Fatalf("BMP collector started = %v, want %v", started, scenario.collector)
			}
		})
	}
}

// VALIDATES: the lab BMP collector peer is ready only once ss lists its
// listener on the collector port, and the lab starts it before Ze, so Ze's
// first BMP dial reaches a listening collector.
// Method: prepare a scenario whose ze.conf runs the BMP sender through
// scenarioPeers, then read the collector peer's probe and the peer order.
// PREVENTS: Ze dialing before the collector listens and waiting out its 30 s
// redial, and a probe that connects, which the one-connection collector would
// take as Ze's session.
func TestScenarioBMPCollectorWaitsForItsListener(t *testing.T) {
	network := interoplab.Network{Name: "lab", IPv4: netip.MustParsePrefix("172.30.44.0/24")}
	source := t.TempDir()
	writeFixture(t, filepath.Join(source, zeConfigFile), zeBMPSenderFixture)
	peers, err := scenarioPeers(t.TempDir(), source, "fixture", network, scenarioRendering{})
	if err != nil {
		t.Fatal(err)
	}
	collector := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerBMP })
	daemon := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if collector < 0 || daemon < 0 {
		t.Fatalf("peers lack the BMP collector (%d) or Ze (%d)", collector, daemon)
	}
	if collector > daemon {
		t.Fatalf("BMP collector starts at %d, after Ze at %d", collector, daemon)
	}
	ready := peers[collector].Ready
	if ready == nil {
		t.Fatal("BMP collector has no readiness probe")
	}
	if !slices.Equal(ready.Command, []string{"ss", "-ltn"}) {
		t.Fatalf("BMP collector readiness command = %v, want the socket table", ready.Command)
	}
	if !slices.Equal(ready.Contains, []string{":11019 "}) {
		t.Fatalf("BMP collector readiness needles = %q, want its listener on 11019", ready.Contains)
	}
}

// VALIDATES: the bmp-frr checker reads the file the lab collector writes, its
// wait outlasts Ze's 30 s redial of a refused collector, and it passes on a
// recorded stream exactly when that stream carried an Initiation, a Peer Up
// and a Route Monitoring (RFC 7854 Section 4.1 types 4, 3 and 0), the set the
// Python original required, whatever else the stream carried.
// Method: write the collector's status for each wire stream through
// writeBMPCollectorStatus, then test the bmp-frr operation's needles against
// the bytes on disk with containsAll, the predicate waitContains applies.
// PREVENTS: a checker that waits on a file nothing writes, or on words the
// collector never records, so that the scenario can never pass; and a needle
// that one kind satisfies for another (route-mirroring for route-monitoring).
func TestBMPFRRCheckReadsTheCollectorStatus(t *testing.T) {
	operations := scenarioExtras["bmp-frr"]
	if len(operations) != 1 {
		t.Fatalf("bmp-frr has %d collector checks, want 1", len(operations))
	}
	check := operations[0]
	if check.kind != opWaitContains || check.peer != peerBMP {
		t.Fatalf("bmp-frr check is kind %d on %q, want a wait on %q", check.kind, check.peer, peerBMP)
	}
	if !slices.Equal(check.command, []string{cmdCat, "/tmp/bmp-collector.json"}) {
		t.Fatalf("bmp-frr check reads %v, want the collector status file", check.command)
	}
	// One refused dial costs Ze's sender 30 s before it dials again.
	if check.timeout < 120*time.Second {
		t.Fatalf("bmp-frr check waits %s, want at least 120s", check.timeout)
	}
	for _, stream := range []struct {
		name    string
		types   []uint8
		failure error
		pass    bool
	}{
		{"initiation-peer-up-route-monitoring", []uint8{4, 3, 0}, nil, true},
		{"with-statistics-peer-down-and-unknown", []uint8{4, 3, 1, 0, 2, 9}, nil, true},
		{"all-three-then-read-error", []uint8{4, 3, 0}, io.EOF, true},
		{"no-initiation", []uint8{3, 0, 0}, nil, false},
		{"no-peer-up", []uint8{4, 0, 2}, nil, false},
		{"no-route-monitoring", []uint8{4, 3, 1}, nil, false},
		{"route-mirroring-not-monitoring", []uint8{4, 3, 6}, nil, false},
		{"termination-not-initiation", []uint8{5, 3, 0}, nil, false},
		// Only the types list answers: a kind named in the error text is
		// escaped by the JSON encoding and matches no needle.
		{"initiation-only-in-error", []uint8{3, 0}, errors.New(`peer sent no "initiation"`), false},
		{"nothing-read", nil, nil, false},
	} {
		t.Run(stream.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "status.json")
			if err := writeBMPCollectorStatus(path, stream.types, stream.failure); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := containsAll(string(data), check.contains); got != stream.pass {
				t.Fatalf("bmp-frr check over %s passes = %v, want %v", data, got, stream.pass)
			}
		})
	}
}

// VALIDATES: the collector's status file names every RFC 7854 Section 4.1
// message type by its kind, in arrival order, an undefined type as type-<n>,
// and the error that ended the read beside them.
// Method: write a status through writeBMPCollectorStatus and compare the bytes
// on disk, once for every defined type plus an undefined one with a read
// error, and once for no message at all.
// PREVENTS: a type recorded under another type's name, an undefined type
// dropped or recorded as a defined one, and an empty read written as null.
func TestBMPCollectorStatusNamesEveryKind(t *testing.T) {
	for _, status := range []struct {
		name    string
		types   []uint8
		failure error
		want    string
	}{
		{"every-kind-and-an-error", []uint8{0, 1, 2, 3, 4, 5, 6, 9}, io.EOF,
			`{"error":"EOF","types":["route-monitoring","statistics-report","peer-down","peer-up",` +
				`"initiation","termination","route-mirroring","type-9"]}`},
		{"nothing-read", nil, nil, `{"types":[]}`},
	} {
		t.Run(status.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "status.json")
			if err := writeBMPCollectorStatus(path, status.types, status.failure); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != status.want {
				t.Fatalf("BMP collector status file = %s, want %s", data, status.want)
			}
		})
	}
}

// VALIDATES: a ze.conf the lab cannot read, or one the schema refuses, fails
// the scenario's preparation with an error naming ze.conf.
// Method: prepare a scenario whose ze.conf does not parse, and one whose
// ze.conf the user cannot read, through scenarioPeers.
// PREVENTS: an unreadable or invalid ze.conf reading as "no BMP" and the lab
// starting without the collector the scenario needs.
func TestScenarioPeersRefusesUnusableZeConfig(t *testing.T) {
	network := interoplab.Network{Name: "lab", IPv4: netip.MustParsePrefix("172.30.44.0/24")}
	t.Run("invalid", func(t *testing.T) {
		source := t.TempDir()
		writeFixture(t, filepath.Join(source, zeConfigFile), "bgp {\n\tbmp {\n\t\tsender {\n")
		_, err := scenarioPeers(t.TempDir(), source, "fixture", network, scenarioRendering{})
		if err == nil || !strings.Contains(err.Error(), zeConfigFile) {
			t.Fatalf("scenarioPeers error = %v, want a parse error naming %s", err, zeConfigFile)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads a mode 000 file, so the read cannot fail")
		}
		source := t.TempDir()
		path := filepath.Join(source, zeConfigFile)
		writeFixture(t, path, zeBMPSenderFixture)
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		_, err := scenarioPeers(t.TempDir(), source, "fixture", network, scenarioRendering{})
		if err == nil || !strings.Contains(err.Error(), zeConfigFile) {
			t.Fatalf("scenarioPeers error = %v, want a read error naming %s", err, zeConfigFile)
		}
	})
}
