// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- forwarding acceptance gates signaling
package rsvpte

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const testBypassTableID uint32 = 0x5a00f001

func TestForwardingAcceptancePrecedesReservation(t *testing.T) {
	for _, role := range []string{"ingress", "transit", "egress"} {
		t.Run(role, func(t *testing.T) {
			router := "10.0.0.2"
			if role == "ingress" {
				router = "10.0.0.1"
			}
			if role == "egress" {
				router = "10.0.0.9"
			}
			e, transport, accepted := testEngine(t, router, nil)
			psb := &pathStateBlock{
				Session:        sessionIPv4{TunnelEndpoint: netip.MustParseAddr("10.0.0.9"), TunnelID: 7, ExtTunnelID: 1},
				SenderTemplate: senderTemplateIPv4{SenderAddr: netip.MustParseAddr("10.0.0.1"), LSPID: 1},
				ERO:            []eroHop{{Address: netip.MustParsePrefix("10.0.0.2/32")}, {Address: netip.MustParsePrefix("10.0.0.9/32")}},
				LabelRequest:   labelRequest{L3PID: 0x0800},
				RefreshPeriod:  DefaultRefreshPeriod,
			}
			if role == "egress" {
				psb.ERO = psb.ERO[len(psb.ERO)-1:]
			}
			path := buildPath(psb, psb.SenderTemplate.SenderAddr, defaultIPTTL)
			parsed, err := DecodeMessage(path)
			require.NoError(t, err)
			key := keyFromMessage(parsed)
			switch role {
			case "ingress":
				lsp, _ := e.table.GetOrCreate(key)
				lsp.Role, lsp.PSB = RoleIngress, psb
				lsp.setState(LSPStatePathSent)
			case "transit":
				e.handlePacket(Packet{Src: psb.SenderTemplate.SenderAddr, Payload: path})
			}
			// A transport delivery or published event is not native FIB acceptance.
			e.fib = &busFIB{}
			raw := buildResv(&resvStateBlock{Session: psb.Session, Label: labelObject{Label: 18000}, Style: StyleSharedExplicit},
				psb.SenderTemplate, DefaultRefreshPeriod, psb.Session.TunnelEndpoint)
			packet := Packet{Src: psb.Session.TunnelEndpoint, Payload: raw}
			if role == "egress" {
				packet = Packet{Src: psb.SenderTemplate.SenderAddr, Payload: path}
			}
			e.handlePacket(packet)
			if lsp, ok := e.table.Get(key); ok {
				assert.NotEqual(t, LSPStateUp, lsp.State)
			}
			_, _, sent := transport.lastByType(MsgTypeResv)
			assert.False(t, sent, "an uninstalled label must not be advertised")
			e.fib = accepted
			e.handlePacket(packet)
			lsp, ok := e.table.Get(key)
			require.True(t, ok)
			assert.Equal(t, LSPStateUp, lsp.State)
			if role != "ingress" {
				_, _, sent = transport.lastByType(MsgTypeResv)
				assert.True(t, sent, "native acceptance permits the reservation")
			}
		})
	}
}

// TestSwapForwardingRequest retains the ordinary label-operation assertions.
// It makes no claim about native acceptance or the RFC 3209 Path MTU algorithm.
func TestSwapForwardingRequest(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	var entries []mplsfibevents.Entry
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, func(batch *mplsfibevents.EntryBatch) {
		entries = append(entries, batch.Entries...)
	}))
	fib := &busFIB{bus: bus}
	nextHop := netip.MustParseAddr("10.0.0.3")
	// Capturing the request does not acknowledge installation on an owner's behalf.
	require.Error(t, fib.programSwap(1001, 18000, nextHop, 0))
	require.Len(t, entries, 1)
	entry := entries[0]
	assert.Equal(t, mplsfibevents.ActionAdd, entry.Action)
	assert.Equal(t, mplsfibevents.OpSwap, entry.Op)
	assert.Equal(t, uint32(1001), entry.InLabel)
	assert.Equal(t, []uint32{18000}, entry.OutLabels)
	assert.Equal(t, nextHop, entry.NextHop)
	assert.Equal(t, mplsSourceRSVPTE, entry.Source)
}

// VALIDATES: a rejected transit-to-egress conversion cannot advertise the old
// swap label as an accepted pop when the same PATH arrives again.
func TestEgressConversionRetriesForwardingAcceptance(t *testing.T) {
	e, transport, accepted := testEngine(t, "10.0.0.2", nil)
	psb := &pathStateBlock{
		Session: sessionIPv4{
			TunnelEndpoint: netip.MustParseAddr("10.0.0.9"), TunnelID: 7, ExtTunnelID: 0x0a000001,
		},
		SenderTemplate: senderTemplateIPv4{SenderAddr: netip.MustParseAddr("10.0.0.1"), LSPID: 1},
		ERO: []eroHop{
			{Address: netip.MustParsePrefix("10.0.0.2/32")},
			{Address: netip.MustParsePrefix("10.0.0.9/32")},
		},
		LabelRequest:  labelRequest{L3PID: 0x0800},
		RefreshPeriod: DefaultRefreshPeriod,
	}
	path := Packet{Src: psb.SenderTemplate.SenderAddr,
		Payload: buildPath(psb, psb.SenderTemplate.SenderAddr, defaultIPTTL)}
	e.handlePacket(path)
	reservation := &resvStateBlock{
		Session: psb.Session, FlowSpec: psb.SenderTSpec,
		Label: labelObject{Label: 18000}, Style: StyleSharedExplicit,
	}
	e.handlePacket(Packet{Src: psb.Session.TunnelEndpoint,
		Payload: buildResv(reservation, psb.SenderTemplate, DefaultRefreshPeriod, psb.Session.TunnelEndpoint)})
	require.Len(t, accepted.swapped, 1, "the original transit forwarding was accepted")
	before := transport.countByType(MsgTypeResv)
	require.Equal(t, 1, before)

	transport.localAddresses = append(transport.localAddresses, psb.Session.TunnelEndpoint)
	e.fib = &busFIB{}
	for range 2 {
		e.handlePacket(path)
		assert.Equal(t, before, transport.countByType(MsgTypeResv),
			"a failed pop installation must not advertise a reservation on retry")
	}

	e.fib = accepted
	e.handlePacket(path)
	require.Len(t, accepted.popped, 1, "conversion still requires native pop acceptance")
	assert.Equal(t, before+1, transport.countByType(MsgTypeResv))
}

// replayWriter stands in for a data plane's label writer on the production
// bus: it consumes the batches addressed to the token it holds, records
// them and accepts each one.
type replayWriter struct {
	held    uint64
	batches []mplsfibevents.EntryBatch
}

func (w *replayWriter) handle(batch *mplsfibevents.EntryBatch) {
	if !batch.Addresses(w.held) {
		return
	}
	w.batches = append(w.batches, mplsfibevents.EntryBatch{Entries: slices.Clone(batch.Entries), ReplayID: batch.ReplayID})
	batch.Acknowledge(nil)
}

// TestRSVPTEReplayReappliesInstalledEntries proves RSVP-TE answers a writer's
// replay request with every entry a writer accepted and RSVP-TE has not
// removed, tagged with the request's token.
//
// VALIDATES: AC-25 -- RSVP-TE re-applies every installed entry tagged with
// the token; a removed entry is not re-applied; a writer holding no token
// (fib-kernel) does not receive the replay batch.
// METHOD: two accepting writers on the production bus, one holding a fresh
// token; busFIB installs a push, a swap, a backup stack and a pop, removes the
// swap, then answers a replay request emitted on the bus.
func TestRSVPTEReplayReappliesInstalledEntries(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	kernel := &replayWriter{}
	vpp := &replayWriter{held: mplsfibevents.NewReplayToken()}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, kernel.handle))
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, vpp.handle))
	fib := &busFIB{bus: bus}
	t.Cleanup(mplsfibevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
		assert.NoError(t, fib.replay(req))
	}))

	nh := netip.MustParseAddr("10.0.0.3")
	fec := netip.MustParsePrefix("10.0.0.9/32")
	require.NoError(t, fib.programPush(fec, []uint32{18000}, nh, testBypassTableID, 0, 1))
	require.NoError(t, fib.programSwap(1001, 18001, nh, 0))
	require.NoError(t, fib.programBackup(1002, []uint32{19000, 18002}, nh, 0))
	require.NoError(t, fib.programPop(1003, fec, netip.Addr{}, 0))
	require.NoError(t, fib.removeSwap(1001))
	kernelBefore, vppBefore := len(kernel.batches), len(vpp.batches)

	_, err = mplsfibevents.ReplayRequest.Emit(bus, &replay.Request{ReplayID: vpp.held})
	require.NoError(t, err)

	require.Len(t, vpp.batches, vppBefore+1, "the asking writer receives one replay batch")
	assert.Len(t, kernel.batches, kernelBefore, "a writer that did not ask receives nothing")
	answer := vpp.batches[len(vpp.batches)-1]
	assert.Equal(t, vpp.held, answer.ReplayID)
	require.Len(t, answer.Entries, 3, "bypass push, backup swap and pop; the removed swap is gone")
	byLabel := map[uint32]mplsfibevents.Entry{}
	for _, e := range answer.Entries {
		assert.Equal(t, mplsfibevents.ActionAdd, e.Action)
		assert.Equal(t, mplsSourceRSVPTE, e.Source)
		byLabel[e.InLabel] = e
	}
	assert.Equal(t, fec, byLabel[0].FEC, "the private-table bypass push")
	assert.Equal(t, testBypassTableID, byLabel[0].TableID)
	assert.Equal(t, []uint32{18000}, byLabel[0].OutLabels)
	assert.Equal(t, []uint32{19000, 18002}, byLabel[1002].OutLabels, "the backup stack keeps its order")
	assert.Equal(t, mplsfibevents.OpPop, byLabel[1003].Op)
	assert.Equal(t, fec, byLabel[1003].FEC)
	_, removed := byLabel[1001]
	assert.False(t, removed, "the removed swap is not re-applied")
}

// TestRSVPTEEgressPopCarriesFEC proves the egress pop names the session's
// tunnel endpoint as its FEC, so a writer that disposes of the payload
// itself can identify its network layer protocol.
//
// VALIDATES: AC-19 -- RSVP-TE's egress pop carries its session endpoint as
// FEC (RFC 3032 Section 2.2); the pop has no next hop.
func TestRSVPTEEgressPopCarriesFEC(t *testing.T) {
	e, _, fib := testEngine(t, "10.0.0.9", nil)
	psb := &pathStateBlock{
		Session:        sessionIPv4{TunnelEndpoint: netip.MustParseAddr("10.0.0.9"), TunnelID: 1, ExtTunnelID: 0x0a000001},
		SenderTemplate: senderTemplateIPv4{SenderAddr: netip.MustParseAddr("10.0.0.1"), LSPID: 1},
		SenderTSpec:    FlowSpec{TokenRate: 1e8, TokenBucket: 1e8, PeakRate: 1e8},
		ERO:            []eroHop{{Address: netip.MustParsePrefix("10.0.0.9/32")}},
		LabelRequest:   labelRequest{L3PID: 0x0800},
		RefreshPeriod:  DefaultRefreshPeriod,
	}
	e.handlePacket(Packet{Src: psb.SenderTemplate.SenderAddr,
		Payload: buildPath(psb, psb.SenderTemplate.SenderAddr, defaultIPTTL)})

	require.Len(t, fib.popped, 1, "the egress programs one pop")
	require.Len(t, fib.popFECs, 1)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.9/32"), fib.popFECs[0], "the pop names the tunnel endpoint")
}

// switchableLabelWriter accepts or refuses batches addressed to held based on
// liveErr (for live Apply) and replayErr (for ApplyReplay).
type switchableLabelWriter struct {
	held      uint64
	liveErr   error
	replayErr error
	batches   []mplsfibevents.EntryBatch
}

func (w *switchableLabelWriter) handle(batch *mplsfibevents.EntryBatch) {
	if batch == nil {
		return
	}
	if !batch.Addresses(w.held) {
		return
	}
	w.batches = append(w.batches, mplsfibevents.EntryBatch{
		Entries:  slices.Clone(batch.Entries),
		ReplayID: batch.ReplayID,
	})
	if replay.IsReplay(batch.ReplayID) {
		batch.Acknowledge(w.replayErr)
		return
	}
	batch.Acknowledge(w.liveErr)
}

// VALIDATES: spec-fib-dummy AC-18 -- a live refusal from mplsfib.Apply is
// returned to the engine AND recorded so rsvp-te-label-entries reports it
// under doctor-fib-mpls-no-writer with the writer's cause and updated fix.
// PREVENTS: RSVP-TE silently hiding a writer's live refusal from `show doctor`.
func TestRSVPTELiveRefusalIsRecorded(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	cause := errors.New("fib dummy programs no label, so this entry is not installed; delete fib dummy, or remove the label protocol")
	writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken(), liveErr: cause}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))
	fib := &busFIB{bus: bus}

	err = fib.programSwap(1001, 18001, netip.MustParseAddr("10.0.0.3"), 0)
	require.ErrorIs(t, err, cause)

	findings := fib.labelDoctorFindings()
	require.Len(t, findings, 1)
	assert.Equal(t, mplsfibevents.CodeDoctorNoWriter, findings[0].Code)
	assert.Equal(t, "error", findings[0].Severity)
	assert.Contains(t, findings[0].Message, "swap of in-label 1001")
	assert.Contains(t, findings[0].Message, cause.Error())
	assert.Contains(t, findings[0].Fix, "next refreshed")
	assert.Contains(t, findings[0].Fix, "next opens")
}

// VALIDATES: spec-fib-dummy AC-18, R-11 -- an accepted apply of the same slot
// clears a previously recorded live refusal.
// PREVENTS: stale live refusals lingering after recovery.
func TestRSVPTEAcceptedApplyClearsLiveRefusal(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken(), liveErr: errors.New("writer refused")}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))
	fib := &busFIB{bus: bus}

	nh := netip.MustParseAddr("10.0.0.3")
	require.Error(t, fib.programSwap(1001, 18001, nh, 0))
	require.Len(t, fib.labelDoctorFindings(), 1)

	writer.liveErr = nil
	require.NoError(t, fib.programSwap(1001, 18001, nh, 0))
	assert.Empty(t, fib.labelDoctorFindings())
}

// VALIDATES: spec-fib-dummy AC-18 -- a successful replay of installed entries
// clears replay refusals whose recorded entry equals a replayed entry, while
// preserving a live refusal of an entry that is not installed.
// PREVENTS: busFIB.replay calling Reset() and wiping unrelated live refusals.
func TestRSVPTEReplaySuccessKeepsLiveRefusal(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))
	fib := &busFIB{bus: bus}

	nh := netip.MustParseAddr("10.0.0.3")
	// Install swap 1001 cleanly.
	require.NoError(t, fib.programSwap(1001, 18001, nh, 0))

	// Refuse a replay of installed swap 1001.
	writer.replayErr = errors.New("replay refused")
	require.Error(t, fib.replay(&replay.Request{ReplayID: writer.held}))
	require.Len(t, fib.labelDoctorFindings(), 1)

	// Record a live refusal of uninstalled swap 1002.
	writer.liveErr = errors.New("live refused")
	require.Error(t, fib.programSwap(1002, 18002, nh, 0))
	require.Len(t, fib.labelDoctorFindings(), 2)

	// A successful replay re-sends swap 1001 (clearing its replay refusal) but
	// must keep the live refusal for uninstalled swap 1002.
	writer.replayErr = nil
	require.NoError(t, fib.replay(&replay.Request{ReplayID: writer.held}))
	findings := fib.labelDoctorFindings()
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "swap of in-label 1002")
	assert.Contains(t, findings[0].Message, "live refused")
}

// VALIDATES: spec-fib-dummy AC-18, R-11 -- a refused replacement (programBackup)
// sharing an installed swap's slot survives a successful replay of the old
// installed swap because replay clears only when the recorded entry equals the
// replayed one.
// PREVENTS: slot-keyed clearing erasing a refused backup swap during replay.
func TestRSVPTEReplaySuccessKeepsRefusedReplacement(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))
	fib := &busFIB{bus: bus}

	nh := netip.MustParseAddr("10.0.0.3")
	require.NoError(t, fib.programSwap(1001, 18001, nh, 0))

	writer.liveErr = errors.New("backup stack rejected")
	require.Error(t, fib.programBackup(1001, []uint32{19000, 18001}, nh, 0))
	require.Len(t, fib.labelDoctorFindings(), 1)

	// Replay re-sends the old accepted swap [18001]; the refused backup
	// [19000, 18001] on the same slot differs and MUST stay reported.
	require.NoError(t, fib.replay(&replay.Request{ReplayID: writer.held}))
	findings := fib.labelDoctorFindings()
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "swap of in-label 1001")
	assert.Contains(t, findings[0].Message, "backup stack rejected")
}

// VALIDATES: spec-fib-dummy AC-18, AC-23, R-11 -- an installed push whose
// removal the writer refuses leaves installed (never replayed) and keeps its
// refused-removal finding across a successful replay of other entries.
// PREVENTS: replay re-installing a withdrawn push or erasing its removal error.
func TestRSVPTEReplaySuccessKeepsRefusedRemoval(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))
	fib := &busFIB{bus: bus}

	nh := netip.MustParseAddr("10.0.0.3")
	fec := netip.MustParsePrefix("10.0.0.9/32")
	require.NoError(t, fib.programPush(fec, []uint32{18000}, nh, testBypassTableID, 0, 1))
	require.NoError(t, fib.programSwap(1001, 18001, nh, 0))

	writer.liveErr = errors.New("remove refused")
	require.Error(t, fib.removePush(fec, testBypassTableID, 1))

	before := len(writer.batches)
	require.NoError(t, fib.replay(&replay.Request{ReplayID: writer.held}))
	require.Len(t, writer.batches, before+1)
	replayed := writer.batches[len(writer.batches)-1]
	require.Len(t, replayed.Entries, 1, "withdrawn push must not be replayed")
	assert.Equal(t, uint32(1001), replayed.Entries[0].InLabel)

	findings := fib.labelDoctorFindings()
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "may still hold")
	assert.Contains(t, findings[0].Message, "push for FEC 10.0.0.9/32")
	assert.Contains(t, findings[0].Message, "remove refused")
}

// VALIDATES: spec-fib-dummy AC-23 -- an accepted swap and push followed by a
// refused removeSwap leaves only the push in the replay batch, once.
// PREVENTS: a refused removal keeping a withdrawn swap in busFIB.installed.
func TestRSVPTEReplaySkipsWithdrawnEntry(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))
	fib := &busFIB{bus: bus}

	nh := netip.MustParseAddr("10.0.0.3")
	fec := netip.MustParsePrefix("10.0.0.9/32")
	require.NoError(t, fib.programSwap(1001, 18001, nh, 0))
	require.NoError(t, fib.programPush(fec, []uint32{18000}, nh, testBypassTableID, 0, 1))

	writer.liveErr = errors.New("fib dummy programs no label")
	require.Error(t, fib.removeSwap(1001))

	before := len(writer.batches)
	require.NoError(t, fib.replay(&replay.Request{ReplayID: writer.held}))
	require.Len(t, writer.batches, before+1)
	replayed := writer.batches[len(writer.batches)-1]
	require.Len(t, replayed.Entries, 1, "only the push remains wanted")
	assert.Equal(t, mplsfibevents.OpPush, replayed.Entries[0].Op)
	assert.Equal(t, fec, replayed.Entries[0].FEC)
}

// VALIDATES: spec-fib-dummy AC-23, A-13 -- a transit Resv refused by the label
// writer is rejected with no entry in busFIB.installed, and the downstream
// neighbor's next Resv refresh installs the swap once the writer accepts.
// PREVENTS: a transit RSVP-TE reservation staying permanently down after a
// reload replaces fib-dummy with a real writer.
func TestRSVPTERefreshReappliesRefusedReservation(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{
		held:    mplsfibevents.NewReplayToken(),
		liveErr: errors.New("fib dummy programs no label"),
	}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))

	e, transport, _ := testEngine(t, "10.0.0.2", nil)
	fib := &busFIB{bus: bus}
	e.fib = fib

	psb := &pathStateBlock{
		Session:        sessionIPv4{TunnelEndpoint: netip.MustParseAddr("10.0.0.9"), TunnelID: 11, ExtTunnelID: 0x0a000001},
		SenderTemplate: senderTemplateIPv4{SenderAddr: netip.MustParseAddr("10.0.0.1"), LSPID: 1},
		SenderTSpec:    FlowSpec{TokenRate: 1e8, TokenBucket: 1e8, PeakRate: 1e8},
		ERO:            []eroHop{{Address: netip.MustParsePrefix("10.0.0.2/32")}, {Address: netip.MustParsePrefix("10.0.0.9/32")}},
		LabelRequest:   labelRequest{L3PID: 0x0800},
		RefreshPeriod:  DefaultRefreshPeriod,
	}
	pathBytes := buildPath(psb, psb.SenderTemplate.SenderAddr, defaultIPTTL)
	e.handlePacket(Packet{Src: psb.SenderTemplate.SenderAddr, Payload: pathBytes})

	parsed, err := DecodeMessage(pathBytes)
	require.NoError(t, err)
	key := keyFromMessage(parsed)

	resv := buildResv(&resvStateBlock{
		Session:  psb.Session,
		FlowSpec: psb.SenderTSpec,
		Label:    labelObject{Label: 18000},
		Style:    StyleSharedExplicit,
	}, psb.SenderTemplate, DefaultRefreshPeriod, psb.Session.TunnelEndpoint)
	resvPkt := Packet{Src: psb.Session.TunnelEndpoint, Payload: resv}

	// First Resv arrives while the writer refuses: reservation is rejected and
	// nothing enters installed.
	e.handlePacket(resvPkt)
	lsp, ok := e.table.Get(key)
	require.True(t, ok)
	assert.NotEqual(t, LSPStateUp, lsp.State)
	assert.False(t, lsp.Reserved)
	assert.Empty(t, fib.installed)
	assert.Equal(t, 0, transport.countByType(MsgTypeResv))
	require.Len(t, fib.labelDoctorFindings(), 1)

	// Writer starts accepting (e.g., fib-dummy stopped, fib-kernel running);
	// downstream's next Resv refresh programs the swap and brings the LSP up.
	writer.liveErr = nil
	e.handlePacket(resvPkt)
	lsp, ok = e.table.Get(key)
	require.True(t, ok)
	assert.Equal(t, LSPStateUp, lsp.State)
	assert.True(t, lsp.Reserved)
	assert.Len(t, fib.installed, 1)
	assert.Equal(t, 1, transport.countByType(MsgTypeResv))
	assert.Empty(t, fib.labelDoctorFindings())
}

// VALIDATES: spec-fib-dummy AC-23, A-13 -- an egress Path whose programPop the
// writer refuses sends PathErr upstream, removes the newly created LSP from
// e.table, leaves nothing in busFIB.installed, and the upstream neighbor's
// next Path refresh installs the pop and brings the LSP up once the writer
// accepts.
// PREVENTS: an egress RSVP-TE LSP staying permanently down after fib-dummy
// stops.
func TestRSVPTEPathRefreshReappliesRefusedEgressPop(t *testing.T) {
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	writer := &switchableLabelWriter{
		held:    mplsfibevents.NewReplayToken(),
		liveErr: errors.New("fib dummy programs no label"),
	}
	t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))

	e, transport, _ := testEngine(t, "10.0.0.9", nil)
	fib := &busFIB{bus: bus}
	e.fib = fib

	psb := &pathStateBlock{
		Session:        sessionIPv4{TunnelEndpoint: netip.MustParseAddr("10.0.0.9"), TunnelID: 12, ExtTunnelID: 0x0a000001},
		SenderTemplate: senderTemplateIPv4{SenderAddr: netip.MustParseAddr("10.0.0.1"), LSPID: 1},
		SenderTSpec:    FlowSpec{TokenRate: 1e8, TokenBucket: 1e8, PeakRate: 1e8},
		ERO:            []eroHop{{Address: netip.MustParsePrefix("10.0.0.9/32")}},
		LabelRequest:   labelRequest{L3PID: 0x0800},
		RefreshPeriod:  DefaultRefreshPeriod,
	}
	pathBytes := buildPath(psb, psb.SenderTemplate.SenderAddr, defaultIPTTL)
	parsed, err := DecodeMessage(pathBytes)
	require.NoError(t, err)
	key := keyFromMessage(parsed)
	pathPkt := Packet{Src: psb.SenderTemplate.SenderAddr, Payload: pathBytes}

	// First Path arrives while writer refuses: PathErr sent upstream, no LSP
	// kept in table, nothing in installed.
	e.handlePacket(pathPkt)
	_, exists := e.table.Get(key)
	assert.False(t, exists, "refused egress Path must not leave an LSP in the table")
	assert.Empty(t, fib.installed)
	assert.Equal(t, 1, transport.countByType(MsgTypePathErr))
	assert.Equal(t, 0, transport.countByType(MsgTypeResv))
	require.Len(t, fib.labelDoctorFindings(), 1)

	// Writer starts accepting; upstream's next Path refresh installs the pop
	// and brings the egress LSP up.
	writer.liveErr = nil
	e.handlePacket(pathPkt)
	lsp, exists := e.table.Get(key)
	require.True(t, exists)
	assert.Equal(t, LSPStateUp, lsp.State)
	assert.Len(t, fib.installed, 1)
	assert.Equal(t, 1, transport.countByType(MsgTypeResv))
	assert.Empty(t, fib.labelDoctorFindings())
}

// captureRouteClient records forked route-install and route-remove RPC batches
// emitted by routeinstall.Sink.
type captureRouteClient struct {
	mu       sync.Mutex
	installs [][]rpc.RouteInstallEntry
	removes  [][]rpc.RouteRemoveEntry
}

func (c *captureRouteClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.installs = append(c.installs, slices.Clone(routes))
	return uint32(len(routes)), nil
}

func (c *captureRouteClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removes = append(c.removes, slices.Clone(routes))
	return uint32(len(routes)), nil
}

func (c *captureRouteClient) Close() error { return nil }

func testFlowSpecWithMTU(mtu uint32) FlowSpec {
	return FlowSpec{
		Service:        serviceControlledLoad,
		TokenRate:      1e6,
		TokenBucket:    1e6,
		PeakRate:       1e6,
		MinPolicedUnit: 20,
		MaxPacketSize:  mtu,
	}
}

func lookupRSVPTEPaths(t *testing.T, loc *locrib.RIB, fec netip.Prefix) map[uint32]locrib.Path {
	t.Helper()
	grp, ok := loc.Lookup(family.IPv4Unicast, fec)
	out := make(map[uint32]locrib.Path)
	if !ok {
		return out
	}
	for i := range grp.Paths {
		p := &grp.Paths[i]
		if p.Source == rsvpteProtocolID {
			out[p.Instance] = *p
		}
	}
	return out
}

// VALIDATES: spec-fib-kernel-label-ownership AC-7, AC-8 -- table-0 ingress
// LSPs, Implicit NULL (RFC 3032 Section 2.1), make-before-break same-TunnelID
// replacement, teardown removal, and ingress FRR local repair insert, update,
// and remove locrib.Path values (with Labels and PathMTU, both in-process and
// forked via routeinstall.Sink), while facility-backup bypass pushes
// (TableID != 0) and transit OpSwap/OpPop continue using synchronous
// mplsfib.Apply and ReplayRequest.
// PREVENTS: RSVP-TE table-0 ingress pushes bypassing locrib/sysrib over
// mpls-fib, label 3 leaking into locrib.Path.Labels, make-before-break
// leaving orphaned ECMP siblings or tearing down a replacement tunnel's Path,
// or table-0 pushes entering busFIB.installed / ReplayRequest.
func TestRSVPTEIngressLSPUsesLocRIBAndBypassUsesMPLSFIB(t *testing.T) {
	t.Run("protocol-registration", func(t *testing.T) {
		id, ok := redistevents.ProtocolIDOf(Namespace)
		require.True(t, ok, "rsvp-te protocol must be registered at init")
		assert.Equal(t, rsvpteProtocolID, id)
		assert.Equal(t, Namespace, redistevents.ProtocolName(rsvpteProtocolID))
		require.NoError(t, redistevents.CheckDrainDispositions())
		decoratable, known := redistevents.LDPDecoratable(rsvpteProtocolID)
		assert.True(t, known)
		assert.False(t, decoratable, "RSVP-TE routes must never be LDP-decorated")
	})

	t.Run("ingress-locrib-implicit-null-mbb-and-teardown", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
		t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))

		loc := locrib.NewRIB()
		e, _, _ := testEngine(t, "10.0.0.1", nil)
		fib := &busFIB{bus: bus, loc: loc}
		e.fib = fib

		endpoint := netip.MustParseAddr("10.0.0.9")
		fec := netip.PrefixFrom(endpoint, 32)
		nh1 := netip.MustParseAddr("10.0.0.5")
		nh2 := netip.MustParseAddr("10.0.0.6")
		nh3 := netip.MustParseAddr("10.0.0.7")

		// Establish TunnelID 1 via nh1 with label 200 and PathMTU 1400.
		t1 := tunnelConfig{
			Name: "t1", Destination: endpoint, TunnelID: 1, Bandwidth: 8e6,
			ERO: []eroHop{{Address: netip.PrefixFrom(nh1, 32)}, {Address: fec}},
		}
		setupTunnel(e.log, e.table, t1, e.cfg(), e)
		t1Key := tunnelKey(t1, e.cfg().RouterID)
		resv1 := buildResv(&resvStateBlock{
			Session:  sessionIPv4{TunnelEndpoint: endpoint, TunnelID: 1, ExtTunnelID: t1Key.ExtTunnelID},
			FlowSpec: testFlowSpecWithMTU(1400),
			Label:    labelObject{Label: 200},
			Style:    StyleSharedExplicit,
		}, senderTemplateIPv4{SenderAddr: t1Key.SenderAddr, LSPID: 1}, DefaultRefreshPeriod, nh1)
		e.handlePacket(Packet{Src: nh1, Payload: resv1})

		assert.Empty(t, writer.batches, "table-0 ingress LSP must not emit mpls-fib entries")
		assert.Empty(t, fib.installed, "table-0 ingress LSP must not enter busFIB.installed")
		paths := lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 1)
		assert.Equal(t, nh1, paths[1].NextHop)
		assert.Equal(t, []uint32{200}, paths[1].Labels)
		assert.Equal(t, uint32(1400), paths[1].PathMTU)

		// Establish distinct TunnelID 2 to the same destination with Implicit NULL (3).
		t2 := tunnelConfig{
			Name: "t2", Destination: endpoint, TunnelID: 2, Bandwidth: 8e6,
			ERO: []eroHop{{Address: netip.PrefixFrom(nh2, 32)}, {Address: fec}},
		}
		setupTunnel(e.log, e.table, t2, e.cfg(), e)
		t2Key := tunnelKey(t2, e.cfg().RouterID)
		resv2 := buildResv(&resvStateBlock{
			Session:  sessionIPv4{TunnelEndpoint: endpoint, TunnelID: 2, ExtTunnelID: t2Key.ExtTunnelID},
			FlowSpec: testFlowSpecWithMTU(1420),
			Label:    labelObject{Label: labelImplicitNull},
			Style:    StyleSharedExplicit,
		}, senderTemplateIPv4{SenderAddr: t2Key.SenderAddr, LSPID: 1}, DefaultRefreshPeriod, nh2)
		e.handlePacket(Packet{Src: nh2, Payload: resv2})

		paths = lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 2, "distinct tunnels to the same destination hold distinct instances")
		assert.Equal(t, nh2, paths[2].NextHop)
		assert.Nil(t, paths[2].Labels, "RFC 3032 Section 2.1: Implicit NULL installs a plain IP route with no label 3")
		assert.Equal(t, uint32(1420), paths[2].PathMTU)

		// Make-before-break reroute of TunnelID 1 (LSPID 1 -> 2) replaces Instance 1
		// in place and retiring LSPID 1 skips Remove.
		newKey, started := e.reroute(t1Key, []eroHop{{Address: netip.PrefixFrom(nh3, 32)}, {Address: fec}})
		require.True(t, started)
		require.Equal(t, uint16(1), newKey.TunnelID)
		require.Equal(t, uint16(2), newKey.LSPID)
		resvMBB := buildResv(&resvStateBlock{
			Session:  sessionIPv4{TunnelEndpoint: endpoint, TunnelID: 1, ExtTunnelID: newKey.ExtTunnelID},
			FlowSpec: testFlowSpecWithMTU(1380),
			Label:    labelObject{Label: 201},
			Style:    StyleSharedExplicit,
		}, senderTemplateIPv4{SenderAddr: newKey.SenderAddr, LSPID: newKey.LSPID}, DefaultRefreshPeriod, nh3)
		e.handlePacket(Packet{Src: nh3, Payload: resvMBB})

		_, oldAlive := e.table.Get(t1Key)
		assert.False(t, oldAlive, "MBB retired LSPID 1")
		paths = lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 2, "MBB updates Instance 1 in place with no orphaned ECMP sibling")
		assert.Equal(t, nh3, paths[1].NextHop)
		assert.Equal(t, []uint32{201}, paths[1].Labels)
		assert.Equal(t, uint32(1380), paths[1].PathMTU)
		assert.Equal(t, nh2, paths[2].NextHop)

		// Tearing down TunnelID 2 removes only Instance 2; Instance 1 survives.
		e.teardownLSP(t2Key)
		paths = lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 1, "teardown of TunnelID 2 must remove Instance 2 even while TunnelID 1 is up")
		assert.Equal(t, []uint32{201}, paths[1].Labels)

		// Tearing down TunnelID 1 removes Instance 1 completely.
		e.teardownLSP(newKey)
		assert.Empty(t, lookupRSVPTEPaths(t, loc, fec))
		assert.Empty(t, writer.batches, "no table-0 ingress operation ever touched mpls-fib")
	})

	t.Run("ingress-frr-locrib-and-bypass-transit-mplsfib", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
		t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))

		loc := locrib.NewRIB()
		e, ft, _ := plrEngine(t)
		fib := &busFIB{bus: bus, loc: loc}
		e.fib = fib

		cfg := e.cfg()
		cfg.Interfaces[0].Prefix = netip.MustParsePrefix("10.0.0.2/24")
		cfg.Interfaces[1].Prefix = netip.MustParsePrefix("10.0.1.2/24")
		ft.localAddresses = append(ft.localAddresses, netip.MustParseAddr("10.0.1.2"))
		e.setConfig(cfg)

		// Configure and bring up the facility-backup bypass LSP (TableID != 0).
		bpKey := bypassKey(cfg.Bypasses[0], cfg.RouterID)
		bpTable := bypassTableID(bpKey)
		bpNextHop := netip.MustParseAddr("10.0.1.3")
		setupBypass(e.log, e.table, cfg.Bypasses[0], cfg, e)
		bpResv := buildResv(&resvStateBlock{
			Session:  bypassSession(cfg.Bypasses[0], bpKey),
			FlowSpec: testFlowSpecWithMTU(1360),
			Label:    labelObject{Label: 5000},
			Style:    StyleSharedExplicit,
		}, senderTemplateIPv4{SenderAddr: bpKey.SenderAddr, LSPID: bpKey.LSPID}, DefaultRefreshPeriod, bpNextHop)
		e.handlePacket(Packet{Src: bpNextHop, Payload: bpResv})

		require.Len(t, writer.batches, 1, "TableID != 0 bypass uses mplsfib.Apply")
		require.Len(t, writer.batches[0].Entries, 1)
		bpEntry := writer.batches[0].Entries[0]
		assert.Equal(t, mplsfibevents.OpPush, bpEntry.Op)
		assert.Equal(t, bpTable, bpEntry.TableID)
		assert.Equal(t, []uint32{5000}, bpEntry.OutLabels)
		assert.Empty(t, lookupRSVPTEPaths(t, loc, netip.PrefixFrom(bpKey.TunnelEndpoint, 32)),
			"private-table bypass must not enter Loc-RIB")

		// Establish a protected table-0 ingress tunnel on the same head-end PLR.
		psb := protectedTransitPSB(&protectionRequest{Facility: true})
		psb.SenderTemplate.SenderAddr = cfg.RouterID
		psb.RefreshPeriod = DefaultRefreshPeriod
		psb.LastRefresh = time.Now()
		key := keyFromMessage(mustDecode(t, buildPath(psb, cfg.RouterID, 64)))
		lsp, _ := e.table.GetOrCreate(key)
		lsp.mu.Lock()
		lsp.Role = RoleIngress
		lsp.PSB = psb
		lsp.mu.Unlock()
		require.NoError(t, e.sendPath(lsp))

		mp := cfg.Bypasses[0].MergePoint
		fec := netip.PrefixFrom(key.TunnelEndpoint, 32)
		origResv := buildResv(&resvStateBlock{
			Session:  psb.Session,
			FlowSpec: testFlowSpecWithMTU(1400),
			Label:    labelObject{Label: 18000},
			Style:    StyleSharedExplicit,
		}, psb.SenderTemplate, DefaultRefreshPeriod, mp)
		e.handlePacket(Packet{Src: mp, Payload: origResv})

		paths := lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 1)
		inst := uint32(key.TunnelID)
		assert.Equal(t, []uint32{18000}, paths[inst].Labels)
		assert.Equal(t, uint32(1400), paths[inst].PathMTU)
		mplsBatchesBefore := len(writer.batches)

		// Link down triggers ingress FRR local repair: updates the same
		// locrib.Path with [bypassLabel, protectedLabel] and min(1400, 1360),
		// without touching mpls-fib.
		e.handleLinkDown("eth0")
		assert.Len(t, writer.batches, mplsBatchesBefore, "ingress FRR local repair uses Loc-RIB, not mpls-fib")
		paths = lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 1)
		assert.Equal(t, bpNextHop, paths[inst].NextHop)
		assert.Equal(t, []uint32{5000, 18000}, paths[inst].Labels)
		assert.Equal(t, uint32(1360), paths[inst].PathMTU)

		// Returning backup RESV updates the inner label in Loc-RIB via refreshBackupForwarding.
		alternate := netip.MustParseAddr("10.0.1.2")
		backupResv := buildResv(&resvStateBlock{
			Session:  psb.Session,
			FlowSpec: testFlowSpecWithMTU(1340),
			Label:    labelObject{Label: 21000},
			Style:    StyleSharedExplicit,
		}, senderTemplateIPv4{SenderAddr: alternate, LSPID: psb.SenderTemplate.LSPID}, DefaultRefreshPeriod, mp)
		e.handlePacket(Packet{Src: mp, Payload: backupResv})
		assert.Len(t, writer.batches, mplsBatchesBefore, "backup RESV refresh for table-0 ingress uses Loc-RIB")
		paths = lookupRSVPTEPaths(t, loc, fec)
		require.Len(t, paths, 1)
		assert.Equal(t, []uint32{5000, 21000}, paths[inst].Labels)
		assert.Equal(t, uint32(1340), paths[inst].PathMTU)

		// Transit OpSwap and OpPop continue using synchronous mplsfib.Apply,
		// and ReplayRequest replays only bypass push + swap + pop (never table-0 pushes).
		require.NoError(t, fib.programSwap(1010, 22000, bpNextHop, 1400))
		require.NoError(t, fib.programPop(1011, fec, netip.Addr{}, 0))
		beforeReplay := len(writer.batches)
		require.NoError(t, fib.replay(&replay.Request{ReplayID: writer.held}))
		require.Len(t, writer.batches, beforeReplay+1)
		replayed := writer.batches[len(writer.batches)-1]
		require.Len(t, replayed.Entries, 3, "only bypass push, transit swap, and pop are replayed")
		for _, entry := range replayed.Entries {
			if entry.Op == mplsfibevents.OpPush {
				assert.NotZero(t, entry.TableID, "table-0 push must never appear in mpls-fib replay")
			}
		}

		// Tearing down the bypass retires the repaired ingress LSP's Loc-RIB path
		// and removes the bypass's TableID != 0 push over mpls-fib.
		e.teardownLSP(bpKey)
		assert.Empty(t, lookupRSVPTEPaths(t, loc, fec), "bypass teardown withdraws repaired ingress Loc-RIB path")
		last := writer.batches[len(writer.batches)-1]
		require.Len(t, last.Entries, 1)
		assert.Equal(t, mplsfibevents.ActionRemove, last.Entries[0].Action)
		assert.Equal(t, mplsfibevents.OpPush, last.Entries[0].Op)
		assert.Equal(t, bpTable, last.Entries[0].TableID)
	})

	t.Run("forked-routeinstall-sink", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		writer := &switchableLabelWriter{held: mplsfibevents.NewReplayToken()}
		t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, writer.handle))

		client := &captureRouteClient{}
		remote := routeinstall.New(t.Context(), client)
		e, _, _ := testEngine(t, "10.0.0.1", nil)
		e.fib = &busFIB{bus: bus, remote: remote}

		endpoint := netip.MustParseAddr("10.0.0.9")
		fec := netip.PrefixFrom(endpoint, 32)
		nh := netip.MustParseAddr("10.0.0.5")
		tc := tunnelConfig{
			Name: "forked-t1", Destination: endpoint, TunnelID: 7, Bandwidth: 8e6,
			ERO: []eroHop{{Address: netip.PrefixFrom(nh, 32)}, {Address: fec}},
		}
		setupTunnel(e.log, e.table, tc, e.cfg(), e)
		key := tunnelKey(tc, e.cfg().RouterID)

		resv := buildResv(&resvStateBlock{
			Session:  sessionIPv4{TunnelEndpoint: endpoint, TunnelID: 7, ExtTunnelID: key.ExtTunnelID},
			FlowSpec: testFlowSpecWithMTU(1400),
			Label:    labelObject{Label: 250},
			Style:    StyleSharedExplicit,
		}, senderTemplateIPv4{SenderAddr: key.SenderAddr, LSPID: 1}, DefaultRefreshPeriod, nh)
		e.handlePacket(Packet{Src: nh, Payload: resv})

		require.Len(t, client.installs, 1, "forked ingress RESV flushes one route-install batch")
		require.Len(t, client.installs[0], 1)
		got := client.installs[0][0]
		assert.Equal(t, Namespace, got.Protocol)
		assert.Equal(t, fec.String(), got.Prefix)
		assert.Equal(t, uint32(7), got.Instance)
		assert.Equal(t, nh.String(), got.NextHop)
		assert.Equal(t, []uint32{250}, got.Labels)
		assert.Equal(t, uint32(1400), got.PathMTU)

		e.teardownLSP(key)
		require.Len(t, client.removes, 1, "forked teardown flushes one route-remove batch")
		require.Len(t, client.removes[0], 1)
		rem := client.removes[0][0]
		assert.Equal(t, Namespace, rem.Protocol)
		assert.Equal(t, fec.String(), rem.Prefix)
		assert.Equal(t, uint32(7), rem.Instance)
		assert.Empty(t, writer.batches, "forked table-0 ingress never emits mpls-fib entries")
	})
}
