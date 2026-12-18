// Design: docs/guide/bmp.md -- Loc-RIB dump completion order
// RFC: standards/rfc/short/rfc7854.md
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc9069.md
// Related: plugin_fixture_04_bmp.go -- shared BMP collector driver and PDU validators
// Related: internal/component/bgp/plugins/bmp/bmp_locrib.go -- sender Loc-RIB dump scope and completion
//
// The Loc-RIB dump-order collector state machine and reload observer for
// test/plugin/bmp-locrib-dump-order.ci and test/plugin/bmp-locrib-forked-rib.ci.
// Both register in plugin_fixture_04.go.

package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// modeLocRIBDumpOrder04 selects the BMP collector mode that validates
	// RFC 7854 Section 5 Loc-RIB dump order: Peer Up, then 10.20.30.0/24,
	// then End-of-RIB markers for both IPv4 unicast and IPv6 unicast.
	modeLocRIBDumpOrder04 = "locrib-dump-order"

	// scenarioPrefixText04 is the textual CIDR form of scenarioPrefix04 that
	// show rib | limit protocol bgp | best reports once the test peer's route
	// is elected best.
	scenarioPrefixText04 = "10.20.30.0/24"

	// collectorMarkerOK04 is the atomic marker body written by the
	// locrib-dump-order collector when the full dump order held.
	collectorMarkerOK04 = "ok"

	// bmpRIBPluginName04 is the configured bus endpoint and plugin name whose
	// internal vs forked placement bmpLocRIBDumpOrderObserver04 proves.
	bmpRIBPluginName04 = "bgp-rib"
)

// bmpEORFamily04 classifies an RFC 4724 Section 2 End-of-RIB marker carried in
// a BMP Route Monitoring UPDATE.
type bmpEORFamily04 uint8

const (
	bmpEORNone04 bmpEORFamily04 = iota
	bmpEORIPv4Unicast04
	bmpEORIPv6Unicast04
	bmpEOROther04
)

// locRIBDumpOrder04 verifies the RFC 7854 Section 5 and RFC 9069 Section 5.4
// message order of one Loc-RIB dump on a BMP collector connection:
//
//  1. Loc-RIB Peer Up (Peer Type 3, BMP message type 3),
//  2. Loc-RIB Route Monitoring carrying scenarioPrefix04 (10.20.30.0/24),
//  3. Loc-RIB End-of-RIB markers for BOTH IPv4 unicast and IPv6 unicast.
//
// Any End-of-RIB arriving before 10.20.30.0/24, any Loc-RIB Route Monitoring
// arriving before Peer Up, or a stream ending without both markers fails the
// verdict. Per-peer (non-Loc-RIB) messages and Initiation frames are ignored.
//
// NOT safe for concurrent use: the collector's one reading goroutine owns it.
type locRIBDumpOrder04 struct {
	peerUp    bool
	routeSeen bool
	ipv4EOR   bool
	ipv6EOR   bool
}

// step feeds one decoded BMP frame (message type and payload after the 6-byte
// common header) into the order state machine. It returns done=true once Peer
// Up, 10.20.30.0/24, and both IPv4 and IPv6 End-of-RIB markers have arrived in
// order, or a non-nil error as soon as an ordering or framing violation occurs.
func (s *locRIBDumpOrder04) step(msgType byte, payload []byte) (bool, error) {
	if msgType != 0 {
		if msgType != 3 {
			return false, nil
		}
	}
	if len(payload) == 0 {
		return false, nil
	}
	if payload[0] != 3 {
		return false, nil
	}
	if msgType == 3 {
		if !validatePeerUp04(payload) {
			return false, errors.New("malformed Loc-RIB Peer Up PDU")
		}
		s.peerUp = true
		fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: locrib-peer-up")
		return false, nil
	}
	if !validateMonitoring04(payload) {
		return false, errors.New("malformed Loc-RIB Route Monitoring PDU")
	}
	if !s.peerUp {
		return false, locRIBOrderFailure04("Loc-RIB Route Monitoring arrived before Peer Up")
	}
	switch locRIBEndOfRIBFamily04(payload) {
	case bmpEORNone04:
		if !s.routeSeen && monitoringPrefix04(payload, scenarioPrefix04()) {
			s.routeSeen = true
			fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: valid-locrib-route-monitoring")
		}
		return false, nil
	case bmpEORIPv4Unicast04:
		if !s.routeSeen {
			return false, locRIBOrderFailure04("IPv4 unicast End-of-RIB arrived before route 10.20.30.0/24")
		}
		s.ipv4EOR = true
	case bmpEORIPv6Unicast04:
		if !s.routeSeen {
			return false, locRIBOrderFailure04("IPv6 unicast End-of-RIB arrived before route 10.20.30.0/24")
		}
		s.ipv6EOR = true
	case bmpEOROther04:
		if !s.routeSeen {
			return false, locRIBOrderFailure04("End-of-RIB arrived before route 10.20.30.0/24")
		}
	default:
		panic("BUG: bmpEORFamily04 out of range")
	}
	if s.ipv4EOR && s.ipv6EOR {
		fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: valid-locrib-dump-order")
		return true, nil
	}
	return false, nil
}

// incompleteErr reports which required Loc-RIB dump message was absent when
// the BMP stream ended before completion.
func (s *locRIBDumpOrder04) incompleteErr() error {
	if !s.peerUp {
		return locRIBOrderFailure04("missing Loc-RIB Peer Up")
	}
	if !s.routeSeen {
		return locRIBOrderFailure04("missing Loc-RIB Route Monitoring for 10.20.30.0/24")
	}
	if !s.ipv4EOR && !s.ipv6EOR {
		return locRIBOrderFailure04("missing IPv4 unicast and IPv6 unicast End-of-RIB markers")
	}
	if !s.ipv4EOR {
		return locRIBOrderFailure04("missing IPv4 unicast End-of-RIB marker")
	}
	if !s.ipv6EOR {
		return locRIBOrderFailure04("missing IPv6 unicast End-of-RIB marker")
	}
	return nil
}

// locRIBEndOfRIBFamily04 classifies whether a validated Route Monitoring
// payload carries an RFC 4724 Section 2 End-of-RIB marker and names its family.
func locRIBEndOfRIBFamily04(payload []byte) bmpEORFamily04 {
	const headerLen = 42 + 19
	if len(payload) < headerLen+4 {
		return bmpEORNone04
	}
	update := payload[headerLen:]
	// RFC 4724 Section 2: IPv4 unicast End-of-RIB is an UPDATE with zero
	// withdrawn length, zero path-attribute length, and no NLRI.
	if len(update) == 4 && bytes.Equal(update, []byte{0, 0, 0, 0}) {
		return bmpEORIPv4Unicast04
	}
	if binary.BigEndian.Uint16(update[0:2]) != 0 {
		return bmpEORNone04
	}
	attrLen := int(binary.BigEndian.Uint16(update[2:4]))
	attrs := update[4:]
	if attrLen != len(attrs) {
		return bmpEORNone04
	}
	// RFC 4724 Section 2: non-IPv4 End-of-RIB carries only an empty
	// MP_UNREACH_NLRI attribute (type 15, value = AFI(2) + SAFI(1)).
	var afi uint16
	var safi byte
	switch {
	case len(attrs) == 6 && attrs[0]&0x10 == 0 && attrs[1] == 15 && attrs[2] == 3:
		afi = binary.BigEndian.Uint16(attrs[3:5])
		safi = attrs[5]
	case len(attrs) == 7 && attrs[0]&0x10 != 0 && attrs[1] == 15 && binary.BigEndian.Uint16(attrs[2:4]) == 3:
		afi = binary.BigEndian.Uint16(attrs[4:6])
		safi = attrs[6]
	default:
		return bmpEORNone04
	}
	if afi == 2 && safi == 1 {
		return bmpEORIPv6Unicast04
	}
	return bmpEOROther04
}

// locRIBOrderFailure04 prints a single invalid-pdu diagnostic line matching the
// .ci reject pattern and returns an error carrying why.
func locRIBOrderFailure04(why string) error {
	var out textbuf.Buffer
	out.Str("BMP-COLLECTOR: invalid-pdu: ").Str(why).Byte('\n').StdErr() //nolint:errcheck // fixture diagnostics
	return errors.New(why)
}

// writeMarkerAtomic04 writes body to path via a sibling temp file and rename so
// a polling observer never reads a truncated marker.
func writeMarkerAtomic04(path, body string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// hasBestPath04 reports whether a show rib | limit protocol bgp | best response contains prefix.
func hasBestPath04(value any, prefix string) bool {
	data, ok := value.(map[string]any)
	if !ok {
		return false
	}
	for _, row := range mapSlice04(data["routes"]) {
		if row["prefix"] == prefix {
			return true
		}
	}
	return false
}

// bmpLocRIBDumpOrderObserver04 drives the reload scenario of
// bmp-locrib-dump-order.ci and bmp-locrib-forked-rib.ci:
//
//  1. Proves bgp-rib runs in the requested placement (internal or forked).
//  2. Waits for the BMP collector to connect while loc-rib is still false.
//  3. Waits for 10.20.30.0/24 to be elected best in show rib | limit protocol bgp | best and for
//     ze to finish initial sync (eor-sent) with the test peer.
//  4. Reloads config2.conf (which flips only loc-rib false -> true), forcing
//     startLocRIB to dump the populated table to the connected collector.
//  5. Waits for the collector's atomic marker and requires its verdict to be ok.
func bmpLocRIBDumpOrderObserver04(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: bmp-locrib-dump-order <config-file> <internal|forked>")
	}
	configPath := args[0]
	placement := args[1]
	if placement != sysribPlacementInternal {
		if placement != sysribPlacementForked {
			return fmt.Errorf("unknown bgp-rib placement %q: want internal or forked", placement)
		}
	}
	return Observe(ctx, "fixture-bmp-locrib-dump-order", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		const delay = 100 * time.Millisecond
		if err := sysribExecutionPluginPlacement(ctx, p, bmpRIBPluginName04, bmpRIBPluginName04, placement); err != nil {
			return err
		}
		_, value, err := pollCommand04(ctx, p, WaitAttempts(25, delay, 100), "show bmp | collectors", func(status string, value any) bool {
			data, _ := value.(map[string]any)
			collectors := mapSlice04(data["collectors"])
			if status != statusDone {
				return false
			}
			if len(collectors) == 0 {
				return false
			}
			if number04(collectors[0]["port"]) <= 0 {
				return false
			}
			return collectors[0]["connected"] == true
		})
		if err != nil {
			return fmt.Errorf("collector never connected before reload: %w", err)
		}
		data, _ := value.(map[string]any)
		port := strconv.Itoa(int(number04(mapSlice04(data["collectors"])[0]["port"])))
		marker := bmpMarkerPath04(port)
		defer os.Remove(marker)          //nolint:errcheck // scratch cleanup on exit
		defer os.Remove(marker + ".tmp") //nolint:errcheck // scratch cleanup on exit

		if _, _, err := pollCommand04(ctx, p, WaitAttempts(25, delay, 100), "show rib | limit protocol bgp | best", func(status string, value any) bool {
			return status == statusDone && hasBestPath04(value, scenarioPrefixText04)
		}); err != nil {
			return fmt.Errorf("route %s never became best before reload: %w", scenarioPrefixText04, err)
		}
		if err := waitPeerEOR04(ctx, p); err != nil {
			return fmt.Errorf("test peer never received its initial-sync End-of-RIB before reload: %w", err)
		}
		if err := liveStagesReload(ctx, p, configPath); err != nil {
			return fmt.Errorf("reload loc-rib true from %s: %w", configPath, err)
		}
		if err := waitMarker04(ctx, marker, WaitAttempts(80, delay, 100), delay); err != nil {
			return fmt.Errorf("bmp collector never wrote its completion marker after reload: %w", err)
		}
		raw, err := os.ReadFile(marker) //nolint:gosec // fixture reads its own per-port marker path under TempDir
		if err != nil {
			return fmt.Errorf("read collector marker: %w", err)
		}
		verdict := strings.TrimSpace(string(raw))
		if verdict != collectorMarkerOK04 {
			return fmt.Errorf("bmp collector rejected Loc-RIB dump order: %s", verdict)
		}
		fmt.Fprintln(os.Stderr, "OK: bmp loc-rib dump order verified")
		return nil
	})
}
