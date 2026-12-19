// Design: docs/architecture/config/apply-ordering.md -- where a transaction participant runs against the IRR filter and BGP
// Related: irr_live_policy_fixture.go -- the observers that read what these two programs leave
// Related: rfc8212_reload_fault.go -- the operation participant this one follows
//
// Two programs the IRR commit tests run beside their observer:
//
//   - reload/irr-commit-gate, a participant of the config transaction that
//     holds a commit open, or refuses it, at a known place in the apply order;
//   - reload/irr-update-stream, a BGP speaker that never stops sending UPDATEs.

package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// irrGateName is the gate's endpoint name in the .ci configurations, and the
	// owner of its operations.
	irrGateName = "irr-commit-gate"

	irrGateOperation rpc.ConfigOperationType = "irr-commit-gate-record"

	// The gate's two operations, by the side of BGP's apply they run on.
	irrGateBeforeBGP = "before-bgp"
	irrGateAfterBGP  = "after-bgp"

	irrGateModeHold   = "hold"
	irrGateModeRefuse = "refuse"

	// irrGateRefused is the file the gate writes when it refuses a commit.
	irrGateRefused = "irr-gate.refused"

	// irrJudgedMin is how many more routes the filter must have judged before a
	// wait on the stream ends. The stream sends three UPDATEs a tick, one of
	// them outside both configurations, so this many hold several of those.
	irrJudgedMin = 20

	// irrStreamTick spaces the stream. It paces the sender; nothing waits on it.
	irrStreamTick = 10 * time.Millisecond
	// irrStreamPrefixMax is the number of /24 prefixes in 100.64.0.0/10, the
	// prefixes neither configuration accepts. Each is sent once.
	irrStreamPrefixMax = 1 << 14

	irrBGPHeaderLen     = 19
	irrBGPMessageMax    = 4096
	irrBGPTypeOpen      = 1
	irrBGPTypeUpdate    = 2
	irrBGPTypeKeepalive = 4
)

// irrGateReceipt is the file the gate writes once it held the given commit on
// one side of BGP's apply.
func irrGateReceipt(side string, commit int) string {
	return textbuf.New().Str("irr-gate.").Str(side).Byte('-').Int(int64(commit)).String()
}

// irrCommitGate is the gate's state. The SDK runs the callbacks that use it one
// at a time on its event loop, so it needs no lock.
type irrCommitGate struct {
	plugin *sdk.Plugin
	mode   string
	// commits counts the commits that reached the gate; chain is the import
	// chains BGP ran when the last one reached the gate's first operation.
	commits int
	chain   string
}

// irrCommitGateDriver implements `le test fixture reload/irr-commit-gate
// hold|refuse <peer>`, a participant that owns the `environment` root, so each
// commit of its tests also changes `environment cli format`.
//
// It answers each commit with two operations. The first needs nothing, so the
// solver places it after every coarse section apply, the IRR filter's among
// them, and before the routing protocols (transaction/solver.go,
// placeZone3Nodes). The second consumes the peer BGP's own operation produces,
// so it runs after BGP applied. `hold` keeps the commit at each one until the
// filter judged routes of the stream there. `refuse` fails the second.
func irrCommitGateDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/irr-commit-gate hold|refuse <peer>")
	}
	mode, peer := args[0], args[1]
	switch mode {
	case irrGateModeHold, irrGateModeRefuse:
	default:
		return fmt.Errorf("unknown mode %q, want hold or refuse", mode)
	}
	registration := &sdk.Registration{
		WantsConfig:      []string{rfc8212RootEnvironment},
		ApplyBudget:      20,
		ConfigOperations: []rpc.ConfigOperationDecl{{Root: rfc8212RootEnvironment, Decompose: true, Operations: []rpc.ConfigOperationType{irrGateOperation}}},
		Sends:            defaultObserverSends,
	}
	if declared, err := answerQuery(registration); declared {
		return err
	}
	p, err := newObserver(irrGateName)
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // the Run result carries transport errors
	gate := &irrCommitGate{plugin: p, mode: mode}
	p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
		return errors.New("the commit gate received a section apply, so it stands at no known place in the commit")
	})
	p.OnConfigOperationDecompose(func(input sdk.ConfigOperationDecomposeInput) (*sdk.ConfigOperationDecomposeOutput, error) {
		operation := func(side string, consumes []rpc.ResourceRef) rpc.ConfigOperation {
			return rpc.ConfigOperation{
				ID: side, Root: rfc8212RootEnvironment, Owner: irrGateName,
				Type: irrGateOperation, Verb: rpc.VerbModify,
				Target:   rpc.ResourceRef{Kind: "irr-commit-gate", Name: side},
				Consumes: consumes,
				Params:   rpc.ConfigOperationParams{Value: input.Candidate.Data, OldValue: input.Active.Data},
			}
		}
		return &sdk.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{
			operation(irrGateBeforeBGP, nil),
			operation(irrGateAfterBGP, []rpc.ResourceRef{{Kind: rpc.ResourcePeer, Peer: peer}}),
		}}, nil
	})
	p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if err := gate.apply(ctx, input.Operation.ID); err != nil {
			return nil, err
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})
	p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error { return nil })
	p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
	return p.Run(ctx, registration)
}

// apply runs one of the gate's operations.
func (g *irrCommitGate) apply(ctx context.Context, side string) error {
	chain, err := irrImportChains(ctx, g.plugin)
	if err != nil {
		return err
	}
	switch side {
	case irrGateBeforeBGP:
		g.commits++
		g.chain = chain
		return g.hold(ctx, side)
	case irrGateAfterBGP:
		// Every commit of these tests changes an import chain. Read at both
		// operations, it says BGP applied between them: an order the solver
		// changed fails the test here.
		if chain == g.chain {
			return fmt.Errorf("the import chains did not change between the gate's two operations, so BGP did not apply between them: %s", chain)
		}
		return g.hold(ctx, side)
	default:
		return fmt.Errorf("operation %q is not one of the gate's", side)
	}
}

// hold keeps the commit where it is until the filter judged routes of the
// stream, or refuses it on the far side of BGP's apply.
func (g *irrCommitGate) hold(ctx context.Context, side string) error {
	if g.mode == irrGateModeHold {
		if err := irrAwaitJudged(ctx, g.plugin); err != nil {
			return fmt.Errorf("held %s: %w", side, err)
		}
		return os.WriteFile(irrGateReceipt(side, g.commits), []byte("ok"), 0o600)
	}
	if side == irrGateBeforeBGP {
		return nil
	}
	if err := os.WriteFile(irrGateRefused, []byte("ok"), 0o600); err != nil {
		return err
	}
	return errors.New("irr-commit-gate refuses this commit on purpose, after the IRR filter and BGP applied it")
}

// irrImportChains answers the import chain of every peer as BGP runs it now.
func irrImportChains(ctx context.Context, p *sdk.Plugin) (string, error) {
	const command = "show policy chain import"
	result := command07(ctx, p, command)
	if result.status != statusDone {
		return "", fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
	}
	if len(array07(object07(result.data)["chains"])) == 0 {
		return "", fmt.Errorf("%s answered no chain: %s", command, text07(result.data))
	}
	return text07(result.data), nil
}

// irrAwaitJudged waits until the engine has handed the IRR filter irrJudgedMin
// more routes than when it was called. No other plugin filter is in these
// chains, so the transport counters are the IRR filter's. One session's UPDATEs
// are judged in order, so all but the last of those routes have a verdict.
func irrAwaitJudged(ctx context.Context, p *sdk.Plugin) error {
	start, err := filterWireTransportsCounts(ctx, p)
	if err != nil {
		return err
	}
	judged := 0.0
	var problem error
	if Poll(ctx, 100, 100*time.Millisecond, func() bool {
		var now [2]float64
		now, problem = filterWireTransportsCounts(ctx, p)
		if problem != nil {
			return false
		}
		judged = now[0] + now[1] - start[0] - start[1]
		return judged >= irrJudgedMin
	}) {
		return nil
	}
	if problem != nil {
		return problem
	}
	return fmt.Errorf("the IRR filter judged %v routes of the stream, want %d", judged, irrJudgedMin)
}

// irrUpdateStream implements `le test fixture reload/irr-update-stream <port>`,
// the peer of irr-opt-out-commit-window.ci. It accepts one BGP session as AS
// 65001, waits for irr-listed, then sends three UPDATEs a tick until the session
// ends: a prefix of 100.64.0.0/10 it never sends again, 10.0.0.0/24 and
// 192.0.2.0/24. ze-peer runs a script of fixed length, so it cannot still be
// sending when a commit of unknown duration applies.
func irrUpdateStream(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: reload/irr-update-stream <port>")
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(addrLoopback, args[0]))
	if err != nil {
		return err
	}
	defer listener.Close() //nolint:errcheck // the process ends with it
	if err := textbuf.New().Str("irr-update-stream: listening on ").Str(listener.Addr().String()).Byte('\n').StdErr(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	conn, err := listener.Accept()
	if err != nil {
		return fmt.Errorf("accept the session: %w", err)
	}
	defer conn.Close() //nolint:errcheck // the process ends with it
	if err := irrStreamHandshake(conn); err != nil {
		return fmt.Errorf("establish the session: %w", err)
	}

	closed := make(chan struct{})
	go irrDrainSession(conn, closed)
	if !waitForFile(ctx, filterIRRListedMarker, 300, 100*time.Millisecond) {
		return fmt.Errorf("%s never appeared", filterIRRListedMarker)
	}

	ticker := time.NewTicker(irrStreamTick)
	defer ticker.Stop()
	listed, strict := netip.MustParsePrefix(irrListedPrefix), netip.MustParsePrefix(irrV4OnlyPrefix)
	for sent := range uint32(irrStreamPrefixMax) {
		select {
		case <-ctx.Done():
			return nil
		case <-closed:
			return nil
		case <-ticker.C:
		}
		outside := netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64 + byte(sent>>8), byte(sent), 0}), 24)
		// A MED of its own keeps the session from merging one UPDATE with the
		// next.
		var updates []byte
		for i, prefix := range []netip.Prefix{outside, listed, strict} {
			updates = irrAppendUpdate(updates, prefix, 3*sent+uint32(i))
		}
		if _, err := conn.Write(updates); err != nil {
			return fmt.Errorf("the session ended while the stream was sending: %w", err)
		}
	}
	return fmt.Errorf("the stream sent all its %d prefixes before the test ended", irrStreamPrefixMax)
}

// irrDrainSession reads and drops what ze sends for the life of one session. It
// is that session's only reader after the handshake. It ends when either side
// closes conn, and closes closed then, which ends the stream.
func irrDrainSession(conn net.Conn, closed chan<- struct{}) {
	defer close(closed)
	_, _ = io.Copy(io.Discard, conn)
}

// irrStreamHandshake takes the session to Established: OPEN out, OPEN in,
// KEEPALIVE out, KEEPALIVE in.
func irrStreamHandshake(conn net.Conn) error {
	if _, err := conn.Write(irrStreamOpen()); err != nil {
		return err
	}
	if err := irrExpectMessage(conn, irrBGPTypeOpen); err != nil {
		return err
	}
	if _, err := conn.Write(irrAppendHeader(nil, irrBGPTypeKeepalive, 0)); err != nil {
		return err
	}
	return irrExpectMessage(conn, irrBGPTypeKeepalive)
}

// irrExpectMessage reads one BGP message and requires its type.
func irrExpectMessage(conn net.Conn, want byte) error {
	header := make([]byte, irrBGPHeaderLen)
	if _, err := io.ReadFull(conn, header); err != nil {
		return fmt.Errorf("read a header: %w", err)
	}
	length := int(binary.BigEndian.Uint16(header[16:18]))
	if length < irrBGPHeaderLen {
		return fmt.Errorf("a message of %d octets, shorter than its header", length)
	}
	if length > irrBGPMessageMax {
		return fmt.Errorf("a message of %d octets, longer than BGP allows", length)
	}
	body := make([]byte, length-irrBGPHeaderLen)
	if _, err := io.ReadFull(conn, body); err != nil {
		return fmt.Errorf("read a body: %w", err)
	}
	if header[18] != want {
		return fmt.Errorf("message type %d, want %d: %x", header[18], want, body)
	}
	return nil
}

// irrAppendHeader appends a BGP message header for a body of the given length.
func irrAppendHeader(buf []byte, kind byte, body int) []byte {
	buf = append(buf, bytes.Repeat([]byte{0xff}, 16)...)
	buf = binary.BigEndian.AppendUint16(buf, uint16(irrBGPHeaderLen+body))
	return append(buf, kind)
}

// irrStreamOpen builds the OPEN of AS 65001: hold time 180, the IPv4 unicast
// and four-octet AS capabilities, and no Route Refresh, so ze never asks this
// peer to send anything again.
func irrStreamOpen() []byte {
	capabilities := []byte{1, 4, 0, 1, 0, 1, 65, 4}
	capabilities = binary.BigEndian.AppendUint32(capabilities, irrPolicyASN)
	body := []byte{4}
	body = binary.BigEndian.AppendUint16(body, irrPolicyASN)
	body = binary.BigEndian.AppendUint16(body, 180)
	body = append(body, 127, 0, 0, 1, byte(len(capabilities)+2), 2, byte(len(capabilities)))
	body = append(body, capabilities...)
	return append(irrAppendHeader(nil, irrBGPTypeOpen, len(body)), body...)
}

// irrAppendUpdate appends an UPDATE announcing one /24: ORIGIN IGP, AS_PATH
// [65001], NEXT_HOP 1.1.1.1 and the given MED.
func irrAppendUpdate(buf []byte, prefix netip.Prefix, med uint32) []byte {
	attributes := []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1}
	attributes = binary.BigEndian.AppendUint32(attributes, irrPolicyASN)
	attributes = append(attributes, 0x40, 3, 4, 1, 1, 1, 1, 0x80, 4, 4)
	attributes = binary.BigEndian.AppendUint32(attributes, med)
	address := prefix.Addr().As4()

	buf = irrAppendHeader(buf, irrBGPTypeUpdate, 4+len(attributes)+4)
	buf = append(buf, 0, 0, 0, byte(len(attributes)))
	buf = append(buf, attributes...)
	return append(buf, byte(prefix.Bits()), address[0], address[1], address[2])
}
