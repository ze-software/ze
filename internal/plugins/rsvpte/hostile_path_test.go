// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- what a sender that is not trusted can make RSVP-TE hold
// Related: fsm.go -- hasRoom, the bound on received LSPs
// Related: peer_identity.go -- refreshLocalAddresses, one read for many messages

package rsvpte

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

// VALIDATES: the table refuses a new received LSP at receivedLSPsMax, still takes
// the refresh of one it has, and has room again when one leaves.
// PREVENTS: forged PATH messages filling the memory of the router for two days.
func TestReceivedLSPsAreBounded(t *testing.T) {
	table := newLSPTable()
	key := func(i int) lspKey {
		return lspKey{TunnelEndpoint: netip.AddrFrom4([4]byte{10, 2, byte(i >> 8), byte(i)}), LSPID: 1}
	}
	for i := range receivedLSPsMax {
		if !table.hasRoom(key(i)) {
			t.Fatalf("LSP %d is refused below the bound", i)
		}
		table.GetOrCreate(key(i))
	}
	if table.hasRoom(key(receivedLSPsMax)) {
		t.Error("a new LSP past the bound has room")
	}
	if !table.hasRoom(key(0)) {
		t.Error("the refresh of an LSP the table holds is refused")
	}
	table.Remove(key(0))
	if !table.hasRoom(key(receivedLSPsMax)) {
		t.Error("the place of a removed LSP did not come back")
	}
}

// countingTransport counts the reads of the router's addresses.
type countingTransport struct {
	Transport
	reads int
	err   error
}

func (c *countingTransport) LocalAddresses() ([]InterfaceAddress, error) {
	c.reads++
	return nil, c.err
}

// VALIDATES: one read of the addresses serves the messages that follow it at once,
// and a failed read serves none.
func TestOneAddressReadServesManyMessages(t *testing.T) {
	transport := &countingTransport{}
	e := &engine{transport: transport}
	e.peers.fresh = time.Hour
	for range 100 {
		if err := e.refreshLocalAddresses(); err != nil {
			t.Fatal(err)
		}
	}
	if transport.reads != 1 {
		t.Errorf("100 messages read the addresses %d times", transport.reads)
	}

	e.peers.fresh = 0
	transport.err = errors.New("no answer")
	if err := e.refreshLocalAddresses(); !errors.Is(err, transport.err) {
		t.Errorf("a failed read answers %v", err)
	}
	e.peers.fresh = time.Hour
	if err := e.refreshLocalAddresses(); !errors.Is(err, transport.err) {
		t.Errorf("the message after a failed read gets %v, want another read", err)
	}
}

// VALIDATES: a facility-backup PATH merges into an existing protected LSP even
// when receivedLSPsMax slots are full, while a non-merging PATH for the same
// tunnel is still refused without growing the table.
// PREVENTS: hasRoom blocking RFC 4090 FRR failover when the LSP table is full.
func TestBackupPathMergesWhenLSPTableIsFull(t *testing.T) {
	mpAddr := netip.MustParseAddr("10.0.0.9")
	e, ft, _ := testEngine(t, mpAddr.String(), nil)
	prev := netip.MustParseAddr("10.0.0.3")
	plrAddr := netip.MustParseAddr("10.0.0.2")

	// Establish one protected LSP at the merge point (egress).
	psb := protectedTransitPSB(&protectionRequest{Facility: true, HopLimit: 16, Bandwidth: 1e8, SetupPrio: 7, HoldPrio: 7})
	psb.ERO = []eroHop{{Address: netip.PrefixFrom(mpAddr, 32)}}
	e.handlePacket(Packet{Src: prev, Payload: buildPath(psb, prev, 64)})

	protKey := lspKey{
		TunnelEndpoint: psb.Session.TunnelEndpoint,
		TunnelID:       psb.Session.TunnelID,
		ExtTunnelID:    psb.Session.ExtTunnelID,
		SenderAddr:     psb.SenderTemplate.SenderAddr,
		LSPID:          psb.SenderTemplate.LSPID,
	}
	protLSP, ok := e.table.Get(protKey)
	if !ok {
		t.Fatal("protected LSP was not installed")
	}

	// Fill the remaining LSP table capacity to receivedLSPsMax.
	for i := 1; i < receivedLSPsMax; i++ {
		fillKey := lspKey{
			TunnelEndpoint: netip.AddrFrom4([4]byte{10, 9, byte(i >> 8), byte(i)}),
			TunnelID:       1,
			LSPID:          1,
		}
		e.table.GetOrCreate(fillKey)
	}
	if got := e.table.Len(); got != receivedLSPsMax {
		t.Fatalf("table len = %d, want %d", got, receivedLSPsMax)
	}

	resvBefore := ft.countByType(MsgTypeResv)
	errBefore := ft.countByType(MsgTypePathErr)

	// Send a valid PLR facility-backup PATH (distinct SenderAddr, matching Session/LSPID/TSpec).
	backupPSB := &pathStateBlock{
		Session:        psb.Session,
		SenderTemplate: senderTemplateIPv4{SenderAddr: plrAddr, LSPID: psb.SenderTemplate.LSPID},
		RecordRoute:    true,
		SenderTSpec:    psb.SenderTSpec,
		LabelRequest:   psb.LabelRequest,
		RefreshPeriod:  DefaultRefreshPeriod,
		ERO:            psb.ERO,
	}
	e.handlePacket(Packet{Src: plrAddr, Payload: buildPath(backupPSB, plrAddr, 64)})

	if got := ft.countByType(MsgTypePathErr); got != errBefore {
		t.Fatalf("PathErr count = %d, want %d (valid FRR merge was refused)", got, errBefore)
	}
	if got := ft.countByType(MsgTypeResv); got != resvBefore+2 {
		t.Fatalf("Resv count = %d, want %d (merge point did not refresh primary and backup branches)", got, resvBefore+2)
	}
	resvToPLR := false
	ft.mu.Lock()
	for index := range ft.sent {
		sent := &ft.sent[index]
		if sent.dst != plrAddr {
			continue
		}
		decoded, err := DecodeMessage(sent.payload)
		if err != nil {
			continue
		}
		if decoded.Header.MsgType == MsgTypeResv {
			resvToPLR = true
			break
		}
	}
	ft.mu.Unlock()
	if !resvToPLR {
		t.Fatal("merge point did not send RESV to backup PLR branch")
	}
	if got := e.table.Len(); got != receivedLSPsMax {
		t.Fatalf("table len = %d, want %d (merge must not allocate a new slot)", got, receivedLSPsMax)
	}
	protLSP.mu.Lock()
	_, merged := protLSP.MergedPaths[backupPSB.SenderTemplate]
	protLSP.mu.Unlock()
	if !merged {
		t.Fatal("backup branch missing from protected LSP MergedPaths")
	}

	// A backup-shaped PATH with a mismatched TSpec cannot merge and must still be refused.
	mismatchPSB := *backupPSB
	mismatchPSB.SenderTemplate.SenderAddr = netip.MustParseAddr("10.0.0.4")
	mismatchPSB.SenderTSpec = FlowSpec{TokenRate: 2e8, TokenBucket: 2e8, PeakRate: 2e8}
	e.handlePacket(Packet{Src: mismatchPSB.SenderTemplate.SenderAddr, Payload: buildPath(&mismatchPSB, mismatchPSB.SenderTemplate.SenderAddr, 64)})

	if got := ft.countByType(MsgTypePathErr); got != errBefore+1 {
		t.Fatalf("PathErr count = %d, want %d (non-merging PATH was not refused)", got, errBefore+1)
	}
	perr, _, ok := ft.lastByType(MsgTypePathErr)
	if !ok || perr.ErrorSpec.ErrorCode != ErrCodeTrafficControlSystem {
		t.Fatalf("last PathErr = %+v (ok=%v), want ErrCodeTrafficControlSystem", perr, ok)
	}
	if got := e.table.Len(); got != receivedLSPsMax {
		t.Fatalf("table len = %d, want %d after refused PATH", got, receivedLSPsMax)
	}
}
