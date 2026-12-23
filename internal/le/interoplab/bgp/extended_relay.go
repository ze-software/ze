// Design: docs/architecture/testing/interop.md -- RFC 8654 foreign-peer wire evidence.
// Related: check_extended_message.go -- compares original and delivered OPENs.
// FRR 10.3.1: https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgp_open.c
// FRR gates its packet size bilaterally. This test transport changes capability 6
// only, so FRR can produce and decode large UPDATEs while Ze sees either direction.
package bgp

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const extendedCaptureBase = "/tmp/extended"

// extendedRelayFrame is one complete frame forwarded to the other implementation.
// Original is always the sender's frame. Delivered exists only for an OPEN; every
// other message is forwarded byte-for-byte. No frame is recorded before its write.
type extendedRelayFrame struct {
	Original  string                `json:"original"`
	Delivered string                `json:"delivered,omitempty"`
	Complete  *relayCaptureBoundary `json:"complete,omitempty"`
}

type relayCaptureOptions struct {
	advertise   bool
	transparent bool
	interval    *relayCaptureInterval
}

type extendedRelayPeer struct {
	peer        interoplab.PeerConfig
	destination string
}

// prepareExtendedRelayPeers requires at least one relay. scenarioPeers MUST call
// it before appending relays, and it MUST install configuration readiness first.
// A listening BGP port is not readiness for either native daemon, and no probe
// opens a BGP connection, so the relay's one session is never consumed.
func prepareExtendedRelayPeers(peers []interoplab.PeerConfig, relays []extendedRelayPeer, network interoplab.Network) ([]interoplab.PeerConfig, error) {
	zeIndex := -1
	for index := range peers {
		if peers[index].Name == "ze" {
			zeIndex = index
		}
	}
	if zeIndex < 0 {
		return nil, errors.New("extended relay requires a configured Ze peer")
	}
	command := zeCommand("show bgp peer")
	// The listener barrier zeReadyProbe installed for a peer Ze never dials
	// stays, because the peer list can name a relay before Ze listens for a
	// third-party daemon. One probe runs one command, so ss prints the
	// listeners ahead of the peer list on the same stdout, and the probe
	// requires the relay neighbors and the listener ports together.
	var listeners []string
	if peers[zeIndex].Ready != nil {
		listeners = peers[zeIndex].Ready.Contains
	}
	probeCommand := command
	if len(listeners) > 0 {
		var script textbuf.Buffer
		script.Str(strings.Join(zeListenerCommand, " ")).Str(` && exec "$@"`)
		probeCommand = append([]string{"sh", "-c", script.String(), "sh"}, command...)
	}
	ready := &interoplab.ReadyProbe{
		Command: probeCommand, Environment: queryEnvironment("ze", command),
		Contains: make([]string, 0, len(relays)+len(listeners)), Timeout: 30 * time.Second, Interval: time.Second,
	}
	peers[zeIndex].Ready = ready
	for index := range relays {
		relay := relays[index]
		neighbor := networkHostAddress(network, relay.peer.Host)
		ready.Contains = append(ready.Contains, `"`+neighbor+`"`)
		nativeIndex := -1
		for candidate := range peers {
			if peers[candidate].Name == relay.destination {
				nativeIndex = candidate
				break
			}
		}
		if nativeIndex < 0 {
			return nil, fmt.Errorf("extended relay requires a configured %s peer", relay.destination)
		}
		barrier, err := nativeRelayReady(relay.destination, neighbor)
		if err != nil {
			return nil, err
		}
		peers[nativeIndex].Ready = barrier
	}
	ready.Contains = append(ready.Contains, listeners...)
	for index := range relays {
		peers = append(peers, relays[index].peer)
	}
	return peers, nil
}

// nativeRelayReady is the configuration barrier of the daemon a relay dials,
// for the relay at neighbor. It answers only once that daemon will admit the
// relay's connection.
//
// FRR: bgp_accept closes a connection while BGP_PEER_START_SUPPRESSED holds. In
// FRR 10.3.1, peer_unshut_after_cfg clears shut_during_cfg on bgp_config_end and
// queues BGP_Start for all configured peers; bgp_start refuses suppressed peers.
// Waiting for each daemon's last passive neighbor's Active state therefore
// follows config-end. Sources: FRR bgpd/bgpd.c peer_unshut_after_cfg;
// bgpd/bgp_fsm.c bgp_start.
//
// GoBGP: InitialConfig (pkg/config/config.go) calls StartBgp, which opens the
// listener, before addNeighbors calls AddPeer, and passConnToPeer
// (pkg/server/server.go) closes a connection from an address it has no peer for
// ("Can't find configuration for a new passive connection"). `gobgp neighbor
// <address>` lists that peer only after AddPeer, and fails with "not found
// neighbor" before it (cmd/gobgp/neighbor.go getNeighbors, showNeighbor).
// `gobgp global -j` is no barrier: it answers once StartBgp has run.
func nativeRelayReady(destination, neighbor string) (*interoplab.ReadyProbe, error) {
	switch destination {
	case peerFRR, peerFRRSink:
		return &interoplab.ReadyProbe{
			Command:  []string{cmdVtysh, "-c", "show bgp neighbor " + neighbor},
			Contains: []string{"BGP neighbor is " + neighbor, "BGP state = Active (passive)"},
			Timeout:  30 * time.Second, Interval: time.Second,
		}, nil
	case peerGoBGP:
		return &interoplab.ReadyProbe{
			Command:  []string{cmdGoBGP, gobgpNeighbor, neighbor},
			Contains: []string{"BGP neighbor is " + neighbor},
			Timeout:  30 * time.Second, Interval: time.Second,
		}, nil
	}
	return nil, fmt.Errorf("extended relay to %s has no configuration barrier", destination)
}

// runExtendedRelay keeps the fixture container queryable after a fatal session
// ends. Its caller MUST pass the native configuration readiness barriers before
// starting this process. Its transport finishes first; the retained diagnostic
// and capture files remain available until the configured deadline or teardown.
// A transport error is also printed to stdout, for the container's logs.
func runExtendedRelay(options speakerOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), options.duration)
	defer cancel()
	// RFC 8654 Sections 3 and 4: the transport rewrites OPEN capabilities only.
	resultErr := runExtendedRelaySession(ctx, options)
	diagnostic := ""
	var stdoutErr error
	if resultErr != nil {
		diagnostic = resultErr.Error()
		// The container's docker logs carry stdout, so the failure dump shows
		// the transport error even when the checker never reads the JSON.
		var line textbuf.Buffer
		line.Str("extended relay transport error: ").Str(diagnostic).Byte('\n')
		_, stdoutErr = os.Stdout.WriteString(line.String())
	}
	if err := writeJSON(options.result+"-result.json", map[string]string{"transport-error": diagnostic}); err != nil {
		return errors.Join(resultErr, stdoutErr, err)
	}
	<-ctx.Done()
	if stdoutErr != nil {
		return errors.Join(resultErr, stdoutErr)
	}
	return resultErr
}

// extendedRelayDumpOctetsMax bounds one speaker's relay section of a failure
// dump. A capture row holds a hex frame of up to 131070 characters, so the
// script also cuts each row; this cap bounds what remains.
const extendedRelayDumpOctetsMax = 8192

// extendedRelayDumpScript prints, for the relay prefix $1, its verdict file
// and the last rows of both captures, each row cut to 512 characters. A file
// that does not exist is printed as missing, and a prefix with none of the
// three files says so in one line, because a speaker that runs an oracle
// rather than the relay, or a relay that has not dialed yet, writes none.
const extendedRelayDumpScript = `base=$1
found=0
for suffix in result.json ze.jsonl frr.jsonl; do
	if [ -e "$base-$suffix" ]; then found=1; fi
done
if [ "$found" = 0 ]; then
	echo "no $base-result.json, $base-ze.jsonl or $base-frr.jsonl: no extended relay ran under this prefix, or it has not dialed"
	exit 0
fi
for suffix in result.json ze.jsonl frr.jsonl; do
	echo "== $base-$suffix (last 8 rows, each cut to 512 characters)"
	if [ -e "$base-$suffix" ]; then
		tail -n 8 "$base-$suffix" | cut -c 1-512
	else
		echo "missing"
	fi
done
`

// extendedRelayDump answers the failure-dump section for one speaker's
// extended relay files under extendedCaptureBase. A relay that ended on a
// transport error records it only in its result JSON, so checkerFailure reads
// this section whatever the speaker logged. A query error is printed in the
// section, never dropped.
func extendedRelayDump(ctx context.Context, lab interoplab.CheckerLab, peer string) string {
	var section textbuf.Buffer
	section.Str("\n--- ").Str(peer).Str(" extended relay files (").Str(extendedCaptureBase).Str("-*) ---\n")
	output, err := lab.Query(ctx, peer, []string{"sh", "-c", extendedRelayDumpScript, "sh", extendedCaptureBase}, nil)
	if err != nil {
		section.Str("query error: ").Str(err.Error()).Byte('\n')
		return section.String()
	}
	if len(output) > extendedRelayDumpOctetsMax {
		section.Str("[first ").Int(int64(len(output) - extendedRelayDumpOctetsMax)).Str(" octets cut]\n")
		output = output[len(output)-extendedRelayDumpOctetsMax:]
	}
	section.Str(output)
	return section.String()
}

// runExtendedRelaySession owns exactly two socket workers for one session. Its
// caller MUST configure both native peers before starting it; scenarioPeers uses
// prepareExtendedRelayPeers for that barrier. It MUST close both connections and
// join both workers before returning. Reconnects are forbidden: a reset must not
// replace the session whose original OPEN was checked.
// RFC 8654 Section 3: "The BGP Extended Message Capability is a new BGP capability
// [RFC5492] defined with Capability Code 6 and Capability Length 0".
func runExtendedRelaySession(ctx context.Context, options speakerOptions) (resultErr error) {
	frr, err := dialExtendedRelay(ctx, options.relayPeer)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, frr.Close()) }()
	ze, err := dialExtendedRelay(ctx, options.connect)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, ze.Close()) }()
	deadline, ok := ctx.Deadline()
	if !ok {
		return errors.New("relay context has no deadline")
	}
	if err := frr.SetDeadline(deadline); err != nil {
		return err
	}
	if err := ze.SetDeadline(deadline); err != nil {
		return err
	}
	results := make(chan error, 2)
	toNative := relayCaptureOptions{advertise: true, transparent: options.relayTransparent}
	toZe := relayCaptureOptions{advertise: options.relayExtended, transparent: options.relayTransparent}
	if options.test == localPrefCapturePersonality {
		if !options.relayTransparent {
			return errors.New("LOCAL_PREF capture requires transparent relay")
		}
		toNative.interval, toZe.interval, err = localPrefRelayIntervals(ze.RemoteAddr().String(), frr.RemoteAddr().String())
		if err != nil {
			return err
		}
	}
	// RFC 8654 Sections 3 and 4. FRR sees capability 6 regardless of Ze's
	// original OPEN. This does NOT change the OPEN Ze generated or its state.
	go forwardExtendedRelay(frr, ze, toNative, options.result+"-ze.jsonl", results)
	// RFC 8654 Sections 3 and 4. Ze sees the scenario's remote advertisement.
	go forwardExtendedRelay(ze, frr, toZe, options.result+"-frr.jsonl", results)
	first := <-results
	// Expiring both sockets stops the other worker without double-closing them.
	stopErr := errors.Join(frr.SetDeadline(time.Now()), ze.SetDeadline(time.Now()))
	second := <-results
	return errors.Join(first, second, stopErr)
}

// dialExtendedRelay bounds initial connection failures by the session context.
// Native configuration readiness MUST precede this dial; TCP success alone does
// not prove that a daemon will admit BGP. A connected socket is never retried.
func dialExtendedRelay(ctx context.Context, address string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: time.Second}
	for ctx.Err() == nil {
		connection, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			return connection, nil
		}
		if err := sleepContext(ctx, 250*time.Millisecond); err != nil {
			return nil, fmt.Errorf("relay dial %s: %w", address, err)
		}
	}
	return nil, fmt.Errorf("relay dial %s: %w", address, ctx.Err())
}

// forwardExtendedRelay is one session worker. runExtendedRelaySession MUST stop its
// sockets and receive its result before returning. The 256-frame ceiling and
// socket deadline bound disk use, loops and all blocking I/O.
// RFC 8654 Section 2: "BGP Extended Messages have a maximum message size of
// 65,535 octets".
func forwardExtendedRelay(target, source net.Conn, policy relayCaptureOptions, path string, results chan<- error) {
	// RFC 8654 Sections 2-4: capture complete messages and change only OPEN code6.
	results <- captureExtendedRelay(target, source, policy, path)
}

// captureExtendedRelay retains complete original frames after their writes.
// RFC 8654 Section 4: "The BGP Extended Message Capability applies to all messages
// except for OPEN and KEEPALIVE messages.".
func captureExtendedRelay(target io.Writer, source io.Reader, policy relayCaptureOptions, path string) (resultErr error) {
	capture, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // Path comes from the trusted fixture CLI --result, never from BGP bytes; exclusive creation prevents overwrite.
	if err != nil {
		return err
	}
	captureOpen := true
	defer func() {
		if captureOpen {
			resultErr = errors.Join(resultErr, capture.Close())
		}
	}()
	encoder := json.NewEncoder(capture)
	var frame [65535]byte
	var rewritten [4096]byte
	for index := range 256 {
		afterFence := policy.interval != nil && policy.interval.BeforeRead != nil && policy.interval.BeforeRead()
		// RFC 8654 Section 2: retain complete frames, including >4096 UPDATEs.
		octets, err := readExtendedFrame(source, frame[:])
		if err != nil {
			return err
		}
		original := frame[:octets]
		delivered := original
		row := extendedRelayFrame{}
		if captureOpen {
			row.Original = textbuf.StringHexUpper(original)
		}
		if original[18] == bgpOpen && !policy.transparent {
			// RFC 8654 Section 3: the only wire transformation in this relay.
			octets, _, err = rewriteExtendedOpen(rewritten[:], original, policy.advertise)
			if err != nil {
				return err
			}
			delivered = rewritten[:octets]
			row.Delivered = textbuf.StringHexUpper(delivered)
		}
		written, err := target.Write(delivered)
		if err != nil {
			return err
		}
		if written != len(delivered) {
			return io.ErrShortWrite
		}
		if !captureOpen {
			continue
		}
		if err := encoder.Encode(row); err != nil {
			return err
		}
		if policy.interval == nil {
			continue
		}
		sealed, err := policy.interval.Observe(original, afterFence)
		if err != nil {
			return err
		}
		if !sealed {
			continue
		}
		if index == 255 {
			return errors.New("relay capture reached 256-frame limit before completion")
		}
		boundary := policy.interval.Boundary
		boundary.Frames = index + 1
		if err := encoder.Encode(extendedRelayFrame{Complete: &boundary}); err != nil {
			return err
		}
		captureOpen = false
		if err := capture.Close(); err != nil {
			return err
		}
	}
	return errors.New("extended relay exceeded 256 frames")
}

// readExtendedFrame uses the wire length, never a TCP read's size.
// RFC 4271 Section 4.1: "This 2-octet unsigned integer indicates the total
// length of the message, including the header in octets."
// RFC 8654 Section 2: "BGP Extended Messages have a maximum message size of
// 65,535 octets."
// Wire offsets: [0:16] marker | [16:18] length | [18] type | [19:] body.
func readExtendedFrame(source io.Reader, frame []byte) (int, error) {
	if len(frame) < bgpHeaderLength {
		return 0, io.ErrShortBuffer
	}
	if _, err := io.ReadFull(source, frame[:bgpHeaderLength]); err != nil {
		return 0, err
	}
	octets, err := validateSpeakerHeader(frame[:bgpHeaderLength])
	if err != nil {
		return 0, err
	}
	if octets > len(frame) {
		return 0, io.ErrShortBuffer
	}
	_, err = io.ReadFull(source, frame[bgpHeaderLength:octets])
	return octets, err
}

// rewriteExtendedOpen removes all capability 6 TLVs, then optionally adds one.
// It never mutates the input: the checker needs Ze's ORIGINAL advertisement.
// RFC 8654 Section 3: "The BGP Extended Message Capability is a new BGP capability
// [RFC5492] defined with Capability Code 6 and Capability Length 0."
// Wire offsets: [19] version | [20:22] AS | [22:24] hold | [24:28] ID |
// [28] optional length | [29:] parameter(type,length,value); type 2 contains
// capability(code,length,value). These fixtures use ordinary OPEN parameters,
// not RFC 9072 extended optional parameters, and reject that form explicitly.
func rewriteExtendedOpen(target, frame []byte, advertise bool) (int, bool, error) {
	if len(frame) < 29 {
		return 0, false, errors.New("short relay OPEN")
	}
	if frame[18] != bgpOpen {
		return 0, false, errors.New("relay rewrite requires OPEN")
	}
	if int(frame[28])+29 != len(frame) {
		return 0, false, errors.New("invalid relay OPEN optional length")
	}
	if len(target) < len(frame)+4 {
		return 0, false, io.ErrShortBuffer
	}
	copy(target[:29], frame[:29])
	written := 29
	found := false
	for offset := 29; offset < len(frame); {
		if offset+2 > len(frame) {
			return 0, false, errors.New("truncated OPEN parameter")
		}
		end := offset + 2 + int(frame[offset+1])
		if end > len(frame) {
			return 0, false, errors.New("truncated OPEN parameter value")
		}
		if frame[offset] != 2 {
			written += copy(target[written:], frame[offset:end])
			offset = end
			continue
		}
		start := written
		target[written] = 2
		written += 2
		for capability := offset + 2; capability < end; {
			if capability+2 > end {
				return 0, false, errors.New("truncated OPEN capability")
			}
			next := capability + 2 + int(frame[capability+1])
			if next > end {
				return 0, false, errors.New("truncated OPEN capability value")
			}
			if frame[capability] == 6 {
				if next != capability+2 {
					return 0, false, errors.New("nonempty extended-message capability")
				}
				found = true
			} else {
				written += copy(target[written:], frame[capability:next])
			}
			capability = next
		}
		if written == start+2 {
			written = start
		} else {
			target[start+1] = byte(written - start - 2)
		}
		offset = end
	}
	if advertise {
		copy(target[written:], []byte{2, 2, 6, 0})
		written += 4
	}
	if written-29 > 254 {
		return 0, false, errors.New("relay OPEN requires extended optional parameters")
	}
	target[28] = byte(written - 29)
	binary.BigEndian.PutUint16(target[16:18], uint16(written))
	return written, found, nil
}
