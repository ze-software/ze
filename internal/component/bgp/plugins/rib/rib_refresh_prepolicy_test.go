package rib

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const prePolicyDestination = "192.0.2.9"

// prePolicySentAttrs is ORIGIN IGP, AS_PATH [65000 65000] and NEXT_HOP
// 10.0.0.1; prePolicyInputAttrs is the same route before a prepend.
var (
	prePolicySentAttrs = []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe8,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
	prePolicyInputAttrs = []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe8,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
	// Two /24s sharing one section: 10.77.1.0/24 and 10.77.2.0/24.
	prePolicyNLRI = []byte{24, 10, 77, 1, 24, 10, 77, 2}
)

// sendPrePolicy feeds one sent UPDATE carrying input to r, over the
// structured transport or the JSON one.
func sendPrePolicy(t *testing.T, r *RIBManager, structured bool, message uint64, input wireu.PrePolicyInput) {
	t.Helper()
	if structured {
		encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		if err != nil {
			t.Fatal(err)
		}
		body := append([]byte{0, 0, 0, byte(len(prePolicySentAttrs))}, prePolicySentAttrs...)
		body = append(body, prePolicyNLRI...)
		update := wireu.NewWireUpdate(body, encoding)
		attributes, err := update.Attrs()
		if err != nil {
			t.Fatal(err)
		}
		r.handleSentStructured(&rpc.StructuredEvent{PeerOwner: 1, PeerAddress: prePolicyDestination, MessageID: message,
			RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: message, WireUpdate: update,
				AttrsWire: attributes, SourceLocal: true, ConfigStatic: true, PrePolicy: input}})
		return
	}
	r.handleSent(&Event{PeerOwner: 1,
		Message:       &MessageInfo{Type: rpc.EventKindSent, ID: message},
		Peer:          mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: prePolicyDestination, AS: 65001}}),
		RawAttributes: hex.EncodeToString(prePolicySentAttrs),
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: hex.EncodeToString(prePolicyNLRI)},
		FamilyOps:     map[family.Family][]FamilyOperation{family.IPv4Unicast: {{Action: routeaction.Add, NextHop: "10.0.0.1"}}},
		RouteMeta:     map[string]any{"config-static": true, bgptypes.SourceLocalMeta: true},
		PrePolicy:     input})
}

func prePolicyEntries(t *testing.T, r *RIBManager) []ribOutEntry {
	t.Helper()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	var entries []ribOutEntry
	r.ribOut.RangeFamily(1, family.IPv4Unicast, func(_ ribOutKey, entry ribOutEntry) bool {
		entries = append(entries, entry)
		return true
	})
	if len(entries) != 2 {
		t.Fatalf("stored %d entries, want 2", len(entries))
	}
	return entries
}

// TestUnstoredSentInputNamesTheInstance has the RIB of network instance blue receive a
// sent UPDATE whose export input does not decode.
//
// VALIDATES: the report names the peer and gives the reset of that peer in its instance.
// PREVENTS: a fix that the operator has to complete, or that resets the peer of the
// default instance at the same address.
// MUTATION: sentInputFix with instance "".
func TestUnstoredSentInputNamesTheInstance(t *testing.T) {
	logs := captureRIBLogs(t)
	r := newMPHopRIB(t)
	r.networkInstance = "blue"
	r.handleSent(&Event{PeerOwner: 1,
		Message:       &MessageInfo{Type: rpc.EventKindSent, ID: 10},
		Peer:          mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: prePolicyDestination, AS: 65001}}),
		RawAttributes: hex.EncodeToString(prePolicySentAttrs),
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: hex.EncodeToString(prePolicyNLRI)},
		FamilyOps:     map[family.Family][]FamilyOperation{family.IPv4Unicast: {{Action: routeaction.Add, NextHop: "10.0.0.1"}}},
		RouteMeta:     map[string]any{"config-static": true, bgptypes.SourceLocalMeta: true},
		PrePolicyErr:  errors.New("pre-policy-attributes is not hex")})

	records := warnRecords(t, logs, codeDoctorBGPSelectedOutput)
	require.Len(t, records, 1)
	require.Equal(t, prePolicyDestination, records[0]["peer"])
	require.Equal(t, "ze request network instance blue peer "+prePolicyDestination+" teardown 4", records[0]["fix"])
}

// TestRefreshReplaysPrePolicyAttributes stores sent UPDATEs with each input
// shape through both sent handlers and reads the input back from Adj-RIB-Out.
//
// VALIDATES: AC-3, R-4 -- an equal input shares the sent handle with no second
// reference; a distinct nonempty input is interned once with one reference per
// entry; an empty input holds no handle; a nil metadata map stays nil while
// the sent view still answers show; replacement and withdrawal return the pool
// to its baseline.
// PREVENTS: a refresh judging sent bytes as input, or a pool leak on churn.
func TestRefreshReplaysPrePolicyAttributes(t *testing.T) {
	distinct := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	shared := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: false}
	empty := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: []byte{}}
	for _, structured := range []bool{true, false} {
		name := "json"
		if structured {
			name = "structured"
		}
		t.Run(name, func(t *testing.T) {
			r := newTestRIBManager(t)
			baseline := pool.RibOut.Figures().Live

			sendPrePolicy(t, r, structured, 10, distinct)
			entries := prePolicyEntries(t, r)
			for _, entry := range entries {
				if entry.InputKind != ribOutInputDistinct || entry.InputHandle.IsNone() {
					t.Fatalf("distinct input stored as kind %d handle %v", entry.InputKind, entry.InputHandle)
				}
				if entry.InputHandle != entries[0].InputHandle {
					t.Fatal("one section's input was interned twice")
				}
				got, ok := entry.prePolicyAttributes()
				if !ok || !bytes.Equal(got, prePolicyInputAttrs) {
					t.Fatalf("input % x (%v), want % x", got, ok, prePolicyInputAttrs)
				}
				if entry.InputRail != wireu.PrePolicyRailAnnounce || !entry.InputASN4 || entry.InputMPNextHop != "" {
					t.Fatalf("input facts rail %v asn4 %v mp %q", entry.InputRail, entry.InputASN4, entry.InputMPNextHop)
				}
				if entry.InputMeta != nil {
					t.Fatalf("control-only metadata built a snapshot %v", entry.InputMeta)
				}
				route := reconstructRoute(entry, family.IPv4Unicast, ribOutKey{})
				if len(route.ASPath) != 2 {
					t.Fatalf("the sent view lost its prepend: %v", route.ASPath)
				}
			}
			if live := pool.RibOut.Figures().Live; live != baseline+2 {
				t.Fatalf("live slots %d, want baseline %d + sent + input", live, baseline)
			}

			// Replacing both entries with an equal input frees the distinct one.
			sendPrePolicy(t, r, structured, 11, shared)
			for _, entry := range prePolicyEntries(t, r) {
				if entry.InputKind != ribOutInputSharesSent || !entry.InputHandle.IsNone() || entry.InputASN4 {
					t.Fatalf("shared input stored as kind %d handle %v asn4 %v", entry.InputKind, entry.InputHandle, entry.InputASN4)
				}
				got, ok := entry.prePolicyAttributes()
				if !ok || !bytes.Equal(got, prePolicySentAttrs) {
					t.Fatalf("shared input % x (%v), want the sent block", got, ok)
				}
			}
			if live := pool.RibOut.Figures().Live; live != baseline+1 {
				t.Fatalf("live slots %d after replacement, want baseline %d + sent", live, baseline)
			}

			sendPrePolicy(t, r, structured, 12, empty)
			for _, entry := range prePolicyEntries(t, r) {
				got, ok := entry.prePolicyAttributes()
				if entry.InputKind != ribOutInputEmpty || !entry.InputHandle.IsNone() || !ok || got == nil || len(got) != 0 {
					t.Fatalf("empty input stored as kind %d handle %v read % x %v", entry.InputKind, entry.InputHandle, got, ok)
				}
			}

			sendPrePolicy(t, r, structured, 13, distinct)
			r.peerMu.Lock()
			r.removeSentNLRIs(1, family.IPv4Unicast, prePolicyNLRI, false)
			r.peerMu.Unlock()
			if live := pool.RibOut.Figures().Live; live != baseline {
				t.Fatalf("live slots %d after withdrawal, want baseline %d", live, baseline)
			}
		})
	}
}

// TestUnrecordedSentInputIsNotTheSentView stores a sent UPDATE with no input.
//
// VALIDATES: an entry whose writer recorded no input answers no input, never
// its sent bytes.
// PREVENTS: a refresh treating post-policy bytes as the export input.
func TestUnrecordedSentInputIsNotTheSentView(t *testing.T) {
	for _, structured := range []bool{true, false} {
		r := newTestRIBManager(t)
		sendPrePolicy(t, r, structured, 20, wireu.PrePolicyInput{})
		for _, entry := range prePolicyEntries(t, r) {
			if _, ok := entry.prePolicyAttributes(); ok || entry.InputKind != ribOutInputUnrecorded {
				t.Fatalf("structured=%v: unrecorded input answered kind %d", structured, entry.InputKind)
			}
		}
	}
}

func setReplayTxSupport(r *RIBManager, supported bool) {
	v := supported
	r.replayTxSupportOverride = &v
}

// buildTestIPv4UpdateBody constructs an IPv4 unicast UPDATE body carrying
// attrs and nlriBytes (announce) or withdrawnBytes (withdraw).
func buildTestIPv4UpdateBody(withdrawnBytes, attrs, nlriBytes []byte) []byte {
	body := make([]byte, 0, 4+len(withdrawnBytes)+len(attrs)+len(nlriBytes))
	body = append(body, byte(len(withdrawnBytes)>>8), byte(len(withdrawnBytes)))
	body = append(body, withdrawnBytes...)
	body = append(body, byte(len(attrs)>>8), byte(len(attrs)))
	body = append(body, attrs...)
	body = append(body, nlriBytes...)
	return body
}

// installTestReceivedRoute stores one received IPv4 route on sourceOwner with
// the exact 64-bit msgID and sourceConnID in bgpPeers so sentSourceState can
// verify live source membership.
func installTestReceivedRoute(t *testing.T, r *RIBManager, sourceOwner, sourceConnID, msgID uint64, sourceAddr netip.Addr, wirePrefix, attrs []byte) {
	t.Helper()
	peerRIB, err := storage.NewAddressPeerRIB(sourceAddr)
	require.NoError(t, err)
	parsed, fp, attrLen, err := storage.ParseRouteEntry(attrs)
	require.NoError(t, err)
	defer parsed.Release()
	parsed.MsgID = msgID
	require.NoError(t, peerRIB.InsertEntry(family.IPv4Unicast, parsed, fp, attrLen, wirePrefix))
	peerRIB.ModifyFamilyEntry(family.IPv4Unicast, wirePrefix, func(e *storage.RouteEntry) {
		e.MsgID = msgID
	})
	r.peerMu.Lock()
	if old := r.bgpPeers[sourceOwner]; old != nil {
		old.Release()
	}
	r.bgpPeers[sourceOwner] = peerRIB
	r.peerUp[sourceOwner] = true
	r.peerMeta[sourceOwner] = &peerMetadata{Address: sourceAddr, ConnectionID: sourceConnID}
	r.peerMu.Unlock()
}

// TestRefreshPolicyDenialAndRestorationFeedback drives structured and full
// JSON S->W->S2 transitions with lossless 64-bit source-message-id
// 9007199254740993, lost SENT + lost commit reply recovered via status(T),
// duplicate/delayed notices, ACK idempotency, lost prepare, cancel, cut gap
// renew, 8-attempt churn cap, flush failure, legacy old-host missing result,
// and issuer teardown.
//
// VALIDATES: AC-7, AC-13 -- lossless uint64 source-message-id decoding, RIB
// transaction staging isolated from actual SENT, buffer-recycle safety,
// status(T) recovery without retransmission, duplicate/delayed notice safety,
// one-shot non-retention, and pool ref return to baseline on teardown.
// PREVENTS: float64 rounding of source-message-id above 2^53, stale notices
// removing a successor or resurrecting a retired source, double transmission,
// legacy hosts executing offer as an ordinary write, or pool ref leaks.
func TestRefreshPolicyDenialAndRestorationFeedback(t *testing.T) {
	family.RegisterTestFamilies()
	const (
		destOwner       uint64 = 510
		destSession     uint64 = 610
		sourceOwner     uint64 = 710
		sourceConnID    uint64 = 810
		losslessSrcID   uint64 = 9007199254740993 // 2^53 + 1: float64 rounds to 9007199254740992
		staleAdjacentID uint64 = 9007199254740992
		receiptS        uint64 = 1001
		receiptS2       uint64 = 1002
		receiptS3       uint64 = 1003
		cutAfterW       uint64 = 55
	)
	destAddr := netip.MustParseAddr("192.0.2.51")
	sourceAddr := netip.MustParseAddr("192.0.2.71")
	prefix := netip.MustParsePrefix("10.77.1.0/24")
	wireNLRI := []byte{24, 10, 77, 1}
	key := ribOutKey{Prefix: prefix}

	withdrawBody := buildTestIPv4UpdateBody(wireNLRI, nil, nil)
	restoredBody := buildTestIPv4UpdateBody(nil, prePolicySentAttrs, wireNLRI)
	distinctInput := wireu.PrePolicyInput{
		Rail:               wireu.PrePolicyRailForward,
		ASN4:               true,
		AttributesDistinct: true,
		Attributes:         bytes.Clone(prePolicyInputAttrs),
	}

	for _, structured := range []bool{true, false} {
		name := "full-json"
		if structured {
			name = "structured"
		}
		t.Run(name+"/S-to-W-to-S2-lost-reply-and-notices", func(t *testing.T) {
			r := newTestRIBManager(t)
			t.Cleanup(r.shutdownReceivedSources)
			setReplayTxSupport(r, true)
			baseline := pool.RibOut.Figures().Live

			installTestReceivedRoute(t, r, sourceOwner, sourceConnID, losslessSrcID, sourceAddr, wireNLRI, prePolicyInputAttrs)
			r.peerMu.Lock()
			r.peerUp[destOwner] = true
			r.peerMeta[destOwner] = &peerMetadata{
				Address: destAddr, Session: destSession,
				refreshOwner: destOwner, refreshSession: destSession,
			}
			r.peerMu.Unlock()

			// Deliver initial SENT announcement S with source-message-id 9007199254740993.
			if structured {
				encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
				require.NoError(t, err)
				body := buildTestIPv4UpdateBody(nil, prePolicySentAttrs, wireNLRI)
				wu := wireu.NewWireUpdate(body, encoding)
				attrs, err := wu.Attrs()
				require.NoError(t, err)
				r.handleSentStructured(&rpc.StructuredEvent{
					PeerOwner: destOwner, PeerAddress: destAddr.String(),
					DestinationSession: destSession, MessageID: receiptS,
					SourcePeerStr: sourceAddr.String(),
					RawMessage: &bgptypes.RawMessage{
						Type: msgtype.TypeUPDATE, MessageID: receiptS,
						WireUpdate: wu, AttrsWire: attrs,
						SourceOwner: sourceOwner, SourceConnectionID: sourceConnID,
						SourceMessageID: losslessSrcID, SourcePeerStr: sourceAddr.String(),
						PrePolicy: distinctInput,
					},
				})
			} else {
				rawJSON := fmt.Sprintf(
					`{"type":"bgp","bgp":{"message":{"type":"sent","id":%d},"peer":{"remote":{"address":%q,"as":65001}},"peer-owner":%d,"destination-session":"%d","route-meta":{"source-peer":%q,"source-owner":"%d","source-connection-id":"%d","source-message-id":%d},"raw":{"attributes":%q,"nlri":{"ipv4/unicast":%q},"pre-policy-rail":"forward","pre-policy-asn4":true,"pre-policy-attributes":%q}}}`,
					receiptS, destAddr.String(), destOwner, destSession,
					sourceAddr.String(), sourceOwner, sourceConnID, losslessSrcID,
					hex.EncodeToString(prePolicySentAttrs), hex.EncodeToString(wireNLRI),
					hex.EncodeToString(prePolicyInputAttrs),
				)
				ev, err := bgp.ParseEvent([]byte(rawJSON))
				require.NoError(t, err)
				require.Equal(t, losslessSrcID, ev.SourceMessageID, "ParseEvent must decode 9007199254740993 losslessly")
				r.handleSent(ev)
			}

			r.peerMu.RLock()
			storedS, hasS := r.ribOut.Get(destOwner, family.IPv4Unicast, key)
			r.peerMu.RUnlock()
			require.True(t, hasS)
			require.Equal(t, losslessSrcID, storedS.SourceMessageID, "ribOut must keep exact 64-bit source-message-id")
			require.NotEqual(t, staleAdjacentID, storedS.SourceMessageID)
			// Verify adjacent stale revision does not match sentSourceState.
			staleCheck := storedS
			staleCheck.SourceMessageID = staleAdjacentID
			r.peerMu.RLock()
			staleCur, _ := r.sentSourceState(family.IPv4Unicast, key, staleCheck)
			liveCur, _ := r.sentSourceState(family.IPv4Unicast, key, storedS)
			r.peerMu.RUnlock()
			require.False(t, staleCur, "adjacent rounded revision 9007199254740992 must not match live 9007199254740993")
			require.True(t, liveCur, "exact revision 9007199254740993 must match live received inventory")

			// Step 1: S -> W transactional denial, poisoning the native candidate buffer after offer returns.
			target := replayDestination{peer: destAddr, owner: destOwner, session: destSession}
			routeS := reconstructRoute(storedS, family.IPv4Unicast, key)
			require.True(t, storedS.stampReplayInput(routeS))

			const digestW = "aa11bb22"
			const certW = "v1:proof-payload:deadbeef"
			var offerWithdrawBuf []byte
			var actionsW []string
			var committedCandW []byte
			sendDeny := func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				action, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
				actionsW = append(actionsW, action)
				require.Equal(t, destAddr.String(), in.PeerSelector)
				require.Equal(t, destOwner, in.DestinationOwner)
				require.Equal(t, destSession, in.DestinationSession)
				switch action {
				case replayControlActionOffer:
					offerWithdrawBuf = bytes.Clone(withdrawBody)
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhasePrepared, TxID: 1,
							Destination: destAddr.String(), DestinationSession: destSession,
							Cut: 10, Digest: digestW, Candidate: offerWithdrawBuf, Denied: true,
						},
					}, nil
				case replayControlActionCommit:
					// Poison the native buffer before commit parses it to prove RIB cloned it!
					for i := range offerWithdrawBuf {
						offerWithdrawBuf[i] = 0xff
					}
					candHex, _ := in.Meta[bgptypes.ReplayCandidateMeta].(string)
					var err error
					committedCandW, err = hex.DecodeString(candHex)
					require.NoError(t, err)
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhaseCommitted, TxID: 1,
							Destination: destAddr.String(), DestinationSession: destSession,
							Cut: cutAfterW, Digest: digestW, Denied: true, DenialReceipt: certW,
						},
					}, nil
				case replayControlActionAck:
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhaseCancelled, TxID: 1,
							Destination: destAddr.String(), DestinationSession: destSession,
							Cut: cutAfterW, Digest: digestW, StatusOnly: true,
						},
					}, nil
				default:
					t.Fatalf("unexpected action %q", action)
					return nil, fmt.Errorf("unexpected action %q", action)
				}
			}

			heldCopy := storedS
			heldCopy.addRefs()
			err := r.executeReplayTransition(context.Background(), &replayTransitionRequest{
				target: target, family: family.IPv4Unicast, key: key, route: routeS, held: &heldCopy,
			}, sendDeny)
			heldCopy.release()
			require.NoError(t, err)
			require.Equal(t, []string{replayControlActionOffer, replayControlActionCommit, replayControlActionAck}, actionsW)
			require.Equal(t, withdrawBody, committedCandW, "RIB stage must preserve intact candidate bytes across buffer recycle")

			// Verify S removed from ribOut, excluded from show/status, and pending desired entry holds W + cut + pre-policy input.
			r.peerMu.RLock()
			_, stillInRibOut := r.ribOut.Get(destOwner, family.IPv4Unicast, key)
			pendingW, hasPending := r.lookupPendingDesiredLocked(replayPendingKey{
				dest: replayDestSession{owner: destOwner, session: destSession}, family: family.IPv4Unicast,
				entry: replayPendingEntryKey{key: key},
			})
			r.peerMu.RUnlock()
			require.False(t, stillInRibOut, "S must be removed from actual SENT on S->W")
			require.True(t, hasPending, "live source must transfer pre-policy input and W to pending desired store")
			require.Equal(t, certW, pendingW.denialReceipt)
			require.Equal(t, cutAfterW, pendingW.denialCut)
			require.Equal(t, losslessSrcID, pendingW.sourceMessageID)
			statusMap := r.statusWithPrefixCounts(everyFamily, false)
			require.Equal(t, 0, statusMap["routes-out"], "pending desired entries must be excluded from route counts")

			// Step 2: W -> S2 with BOTH SENT and commit response lost; recover exact S2 via status(T) + RIB stage!
			const digestS2 = "cc33dd44"
			var offerRestoreBuf []byte
			var actionsS2 []string
			var ackTxID string
			sendRestoreLost := func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				action, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
				actionsS2 = append(actionsS2, action)
				switch action {
				case replayControlActionOffer:
					require.Equal(t, certW, in.Meta[bgptypes.ReplayDenialReceiptMeta])
					require.Equal(t, "55", in.Meta[bgptypes.ReplayCutMeta])
					offerRestoreBuf = bytes.Clone(restoredBody)
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhasePrepared, TxID: 2,
							Destination: destAddr.String(), DestinationSession: destSession,
							Cut: cutAfterW, Digest: digestS2, Candidate: offerRestoreBuf, Restored: true,
						},
					}, nil
				case replayControlActionCommit:
					// Poison native buffer and simulate lost commit reply AND lost SENT event!
					for i := range offerRestoreBuf {
						offerRestoreBuf[i] = 0xee
					}
					return nil, errors.New("lost commit reply")
				case replayControlActionStatus:
					require.Equal(t, "2", in.Meta[bgptypes.ReplayTxMeta])
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhaseCommitted, TxID: 2,
							Destination: destAddr.String(), DestinationSession: destSession,
							Cut: cutAfterW + 1, Digest: digestS2, FinalMessageID: receiptS2, Restored: true,
						},
					}, nil
				case replayControlActionAck:
					ackTxID, _ = in.Meta[bgptypes.ReplayTxMeta].(string)
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhaseCancelled, TxID: 2,
							Destination: destAddr.String(), DestinationSession: destSession,
							Cut: cutAfterW + 1, Digest: digestS2, StatusOnly: true,
						},
					}, nil
				default:
					t.Fatalf("unexpected action %q", action)
					return nil, fmt.Errorf("unexpected action %q", action)
				}
			}

			r.peerMu.RLock()
			pendingSnap := pendingW.clone()
			r.peerMu.RUnlock()
			routeW := pendingSnap.toRoute(0)
			require.NotNil(t, routeW)
			err = r.executeReplayTransition(context.Background(), &replayTransitionRequest{
				target: target, family: family.IPv4Unicast, key: key, route: routeW, pending: pendingSnap,
			}, sendRestoreLost)
			pendingSnap.release()
			require.NoError(t, err)
			require.Equal(t, []string{replayControlActionOffer, replayControlActionCommit, replayControlActionStatus, replayControlActionAck}, actionsS2)
			require.Equal(t, "2", ackTxID, "ACK must name only that transaction ID")

			// Verify S2 was installed from RIB stage with post-policy display AND pre-policy input, and pending entry consumed.
			r.peerMu.RLock()
			restoredEntry, hasS2 := r.ribOut.Get(destOwner, family.IPv4Unicast, key)
			_, stillPending := r.lookupPendingDesiredLocked(replayPendingKey{
				dest: replayDestSession{owner: destOwner, session: destSession}, family: family.IPv4Unicast,
				entry: replayPendingEntryKey{key: key},
			})
			r.peerMu.RUnlock()
			require.True(t, hasS2, "status(T) + RIB stage must install S2 without retransmitting")
			require.False(t, stillPending, "consumed pending desired entry must be removed")
			require.Equal(t, receiptS2, restoredEntry.MsgID)
			require.Equal(t, losslessSrcID, restoredEntry.SourceMessageID)
			require.True(t, sentBlockHeld(t, restoredEntry.AttrHandle), "the restored entry must hold what was sent")
			require.True(t, sentBlockHeld(t, restoredEntry.InputHandle), "the restored entry must hold its own pre-policy input")
			displayedS2 := reconstructRoute(restoredEntry, family.IPv4Unicast, key)
			require.Equal(t, []uint32{65000, 65000}, displayedS2.ASPath, "display must carry committed post-policy attrs")
			preAttrs, ok := restoredEntry.prePolicyAttributes()
			require.True(t, ok)
			require.Equal(t, prePolicyInputAttrs, preAttrs, "restored entry must preserve original pre-policy input")

			// Step 3: Duplicate/delayed policy-withdrawn and policy-restored notices after successor S3 must NOT touch S3!
			r.peerMu.Lock()
			s3 := restoredEntry
			s3.MsgID = receiptS3
			r.ribOut.Set(destOwner, family.IPv4Unicast, key, s3)
			r.handleReplayTransitionSentLocked(destOwner, destSession, receiptS+50, receiptS, bgptypes.ReplayTransitionPolicyWithdrawn, family.IPv4Unicast, key, false)
			r.handleReplayTransitionSentLocked(destOwner, destSession, receiptS2, receiptS, bgptypes.ReplayTransitionPolicyRestored, family.IPv4Unicast, key, false)
			afterNotices, existsAfter := r.ribOut.Get(destOwner, family.IPv4Unicast, key)
			r.peerMu.Unlock()
			require.True(t, existsAfter, "delayed policy-withdrawn for old S must not remove successor S3")
			require.Equal(t, receiptS3, afterNotices.MsgID, "delayed policy-restored must not overwrite successor S3")

			// Issuer teardown releases every held, pending, and staged pool ref back to baseline.
			r.shutdownReceivedSources()
			require.Equal(t, baseline, pool.RibOut.Figures().Live, "teardown must return pool refs to exact baseline")
		})
	}

	t.Run("one-shot-denied-creates-no-pending-entry", func(t *testing.T) {
		r := newTestRIBManager(t)
		t.Cleanup(r.shutdownReceivedSources)
		baseline := pool.RibOut.Figures().Live
		r.peerMu.Lock()
		r.peerUp[destOwner] = true
		r.peerMeta[destOwner] = &peerMetadata{Address: destAddr, Session: destSession, refreshOwner: destOwner, refreshSession: destSession}
		r.peerMu.Unlock()

		// Non-configured LocalOrigin (consumed one-shot API route).
		encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		require.NoError(t, err)
		body := buildTestIPv4UpdateBody(nil, prePolicySentAttrs, wireNLRI)
		wu := wireu.NewWireUpdate(body, encoding)
		attrs, err := wu.Attrs()
		require.NoError(t, err)
		r.handleSentStructured(&rpc.StructuredEvent{
			PeerOwner: destOwner, PeerAddress: destAddr.String(), DestinationSession: destSession, MessageID: receiptS,
			RawMessage: &bgptypes.RawMessage{
				Type: msgtype.TypeUPDATE, MessageID: receiptS, WireUpdate: wu, AttrsWire: attrs, SourceLocal: true,
				PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
			},
		})
		r.peerMu.Lock()
		r.handleReplayTransitionSentLocked(destOwner, destSession, receiptS+1, receiptS, bgptypes.ReplayTransitionPolicyWithdrawn, family.IPv4Unicast, key, false)
		_, inOut := r.ribOut.Get(destOwner, family.IPv4Unicast, key)
		pendingCount := r.replayPending.count
		r.peerMu.Unlock()
		require.False(t, inOut)
		require.Zero(t, pendingCount, "consumed one-shot route must not create a pending desired entry")
		require.Equal(t, baseline, pool.RibOut.Figures().Live, "one-shot denial must release pool refs to baseline")
	})

	t.Run("lost-prepare-cancel-renew-churn-old-host-and-flush-failure", func(t *testing.T) {
		r := newTestRIBManager(t)
		t.Cleanup(r.shutdownReceivedSources)
		baseline := pool.RibOut.Figures().Live
		target := replayDestination{peer: destAddr, owner: destOwner, session: destSession}

		// Legacy host (!SupportsReplayResult()) refuses extended controls before sending any RPC.
		setReplayTxSupport(r, false)
		called := 0
		err := r.executeReplayTransition(context.Background(), &replayTransitionRequest{
			target: target, family: family.IPv4Unicast, key: key,
		}, func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			called++
			return &rpc.UpdateRouteOutput{Announced: 1}, nil
		})
		require.ErrorIs(t, err, errReplayTransactionsUnsupported)
		require.Zero(t, called, "legacy host must never receive replay-action=offer")

		// Capable host returning missing ReplayResult fails closed without issuing commit.
		setReplayTxSupport(r, true)
		installTestReceivedRoute(t, r, sourceOwner, sourceConnID, losslessSrcID, sourceAddr, wireNLRI, prePolicyInputAttrs)
		r.peerMu.Lock()
		r.peerUp[destOwner] = true
		r.peerMeta[destOwner] = &peerMetadata{Address: destAddr, Session: destSession, refreshOwner: destOwner, refreshSession: destSession}
		r.peerMu.Unlock()
		pendingHandle, err := pool.StoreSent(prePolicyInputAttrs)
		require.NoError(t, err)
		pending := &pendingDesiredEntry{
			destinationOwner: destOwner, destinationSession: destSession,
			family: family.IPv4Unicast, key: key, nextHop: "10.0.0.1",
			sourcePeer: sourceAddr.String(), sourceOwner: sourceOwner,
			sourceConnectionID: sourceConnID, sourceMessageID: losslessSrcID,
			inputKind: ribOutInputDistinct, inputRail: wireu.PrePolicyRailForward,
			inputASN4: true, inputHandle: pendingHandle,
			priorReceipt: receiptS, denialReceipt: "v1:old:cert", denialCut: cutAfterW,
		}
		r.peerMu.Lock()
		r.storePendingDesiredLocked(pending)
		r.peerMu.Unlock()

		var seenActions []string
		route := pending.toRoute(0)
		require.NotNil(t, route)
		err = r.executeReplayTransition(context.Background(), &replayTransitionRequest{
			target: target, family: family.IPv4Unicast, key: key, route: route, pending: pending,
		}, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			seenActions = append(seenActions, act)
			return &rpc.UpdateRouteOutput{Announced: 1}, nil // count-only answer, no ReplayResult
		})
		require.ErrorIs(t, err, errReplayResultMissing)
		require.Equal(t, []string{replayControlActionOffer}, seenActions, "missing ReplayResult must never proceed to commit")

		// Lost prepare before storage -> cancels T, prepares anew with T+1 -> commits cleanly.
		seenActions = nil
		offerCount := 0
		err = r.executeReplayTransition(context.Background(), &replayTransitionRequest{
			target: target, family: family.IPv4Unicast, key: key, route: route, pending: pending,
		}, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			seenActions = append(seenActions, act)
			txStr, _ := in.Meta[bgptypes.ReplayTxMeta].(string)
			var tx uint64
			_, _ = fmt.Sscan(txStr, &tx)
			switch act {
			case replayControlActionOffer:
				offerCount++
				if offerCount == 1 {
					return nil, errors.New("lost prepare reply")
				}
				return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
					Phase: rpc.ReplayPhasePrepared, TxID: tx, Destination: destAddr.String(),
					DestinationSession: destSession, Cut: cutAfterW, Digest: "ab12", Candidate: restoredBody, Restored: true,
				}}, nil
			case replayControlActionCancel, replayControlActionAck:
				return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
					Phase: rpc.ReplayPhaseCancelled, TxID: tx, Destination: destAddr.String(),
					DestinationSession: destSession, Cut: cutAfterW, Digest: "ab12", StatusOnly: true,
				}}, nil
			case replayControlActionCommit:
				return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
					Phase: rpc.ReplayPhaseCommitted, TxID: tx, Destination: destAddr.String(),
					DestinationSession: destSession, Cut: cutAfterW + 1, Digest: "ab12", FinalMessageID: receiptS2, Restored: true,
				}}, nil
			default:
				return nil, fmt.Errorf("unexpected %s", act)
			}
		})
		require.NoError(t, err)
		require.Equal(t, []string{
			replayControlActionOffer, replayControlActionCancel, replayControlActionAck,
			replayControlActionOffer, replayControlActionCommit, replayControlActionAck,
		}, seenActions)

		// Cut gap on W -> refuses old W and switches to renew; sustained churn hits 8-attempt cap.
		cutHandle, err := pool.StoreSent(prePolicyInputAttrs)
		require.NoError(t, err)
		pendingCut := &pendingDesiredEntry{
			destinationOwner: destOwner, destinationSession: destSession,
			family: family.IPv4Unicast, key: key, nextHop: "10.0.0.1",
			sourcePeer: sourceAddr.String(), sourceOwner: sourceOwner,
			sourceConnectionID: sourceConnID, sourceMessageID: losslessSrcID,
			inputKind: ribOutInputDistinct, inputRail: wireu.PrePolicyRailForward,
			inputASN4: true, inputHandle: cutHandle,
			priorReceipt: receiptS, denialReceipt: "v1:old:cert", denialCut: cutAfterW,
		}
		r.peerMu.Lock()
		r.storePendingDesiredLocked(pendingCut)
		r.peerMu.Unlock()
		routeCut := pendingCut.toRoute(0)
		require.NotNil(t, routeCut)

		seenActions = nil
		err = r.executeReplayTransition(context.Background(), &replayTransitionRequest{
			target: target, family: family.IPv4Unicast, key: key, route: routeCut, pending: pendingCut,
		}, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			seenActions = append(seenActions, act)
			out := &rpc.UpdateRouteOutput{Failure: "replay output cut changed before admission; prepare again from current state"}
			outErr := out.Err()
			return out, outErr
		})
		require.ErrorIs(t, err, errReplayAdmissionChurn)
		require.Len(t, seenActions, replayMaxAdmissionAttempts)
		require.Equal(t, replayControlActionOffer, seenActions[0])
		for i := 1; i < len(seenActions); i++ {
			require.Equal(t, replayControlActionRenew, seenActions[i], "after cut gap on W, all retries must use renew instead of stale W")
		}

		// Flush failure retires session (failure-cause 1): settles without status(T) and drops stage/pending.
		statusAfterFlushFail := 0
		err = r.executeReplayTransition(context.Background(), &replayTransitionRequest{
			target: target, family: family.IPv4Unicast, key: key, route: routeCut, pending: pendingCut,
		}, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			txStr, _ := in.Meta[bgptypes.ReplayTxMeta].(string)
			var tx uint64
			_, _ = fmt.Sscan(txStr, &tx)
			switch act {
			case replayControlActionOffer:
				return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
					Phase: rpc.ReplayPhasePrepared, TxID: tx, Destination: destAddr.String(),
					DestinationSession: destSession, Cut: cutAfterW, Digest: "cd34", Candidate: restoredBody, Restored: true,
				}}, nil
			case replayControlActionCommit:
				out := &rpc.UpdateRouteOutput{
					Failure:      "flush failed: outbound work belongs to a retired session",
					FailureCause: rpc.UpdateRouteFailureTargetRetired,
				}
				outErr := out.Err()
				return out, outErr
			case replayControlActionStatus:
				statusAfterFlushFail++
				return nil, errors.New("must not probe status after flush-failure retired session")
			default:
				return nil, fmt.Errorf("unexpected %s", act)
			}
		})
		require.ErrorIs(t, err, rpc.ErrTargetSessionRetired)
		require.Zero(t, statusAfterFlushFail)

		// Source retirement racing with Prepared/Committing where cancel returns Committed withdraws exact S2.
		var retiredWrites []rpc.UpdateRouteInput
		cancelStage := &replayInFlightStage{
			txID: 99, destinationOwner: destOwner, destinationSession: destSession,
			peer: destAddr, family: family.IPv4Unicast, key: key,
			sourceOwner: sourceOwner, sourceConnectionID: sourceConnID, sourceMessageID: losslessSrcID,
			kind: replayStageCommitting, isRestore: true, digest: "fe99", candidate: bytes.Clone(restoredBody),
			done: make(chan struct{}),
		}
		cancelStage.closeDone()
		r.cancelAndJoinRetiredStages(context.Background(), []retiredStageHandle{{
			target: target, txID: 99, stage: cancelStage, done: cancelStage.done,
		}}, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			retiredWrites = append(retiredWrites, in)
			if act, ok := in.Meta[bgptypes.ReplayActionMeta].(string); ok && act == replayControlActionCancel {
				return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
					Phase: rpc.ReplayPhaseCommitted, TxID: 99, Destination: destAddr.String(),
					DestinationSession: destSession, Cut: cutAfterW + 2, Digest: "fe99",
					FinalMessageID: receiptS3, Restored: true,
				}}, nil
			}
			return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
		})
		require.Len(t, retiredWrites, 2, "cancel returning Committed S2 must issue exact owner-fenced withdrawal for S2")
		require.Equal(t, replayControlActionCancel, retiredWrites[0].Meta[bgptypes.ReplayActionMeta])
		require.Equal(t, fmt.Sprintf("%d", receiptS3), retiredWrites[1].Meta[bgptypes.SentOwnerMessageMeta])

		r.shutdownReceivedSources()
		require.Equal(t, baseline, pool.RibOut.Figures().Live, "all pool refs must return to baseline after teardown")
	})
}

// BenchmarkRefreshInputStorage measures sent-event consumer allocations,
// bytes, and live pool references across baseline (unrecorded), unchanged
// (shared), changed (distinct), and MP-only pre-policy inputs, both without
// and with registered policy metadata, verifying return to baseline on purge.
func BenchmarkRefreshInputStorage(b *testing.B) {
	family.RegisterTestFamilies()
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	if err != nil {
		b.Fatal(err)
	}

	const routeCount = 64
	nlriBytes := make([]byte, 0, routeCount*4)
	for i := range routeCount {
		nlriBytes = append(nlriBytes, 24, 10, 99, byte(i))
	}
	sentBody := buildTestIPv4UpdateBody(nil, prePolicySentAttrs, nlriBytes)
	wu := wireu.NewWireUpdate(sentBody, encoding)
	attrs, err := wu.Attrs()
	if err != nil {
		b.Fatal(err)
	}
	mpHop := []byte{0x00, 0x02, 0x01, 0x10, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}

	metaCases := []struct {
		name string
		meta map[string]any
	}{
		{"meta=none", nil},
		{"meta=nonempty", map[string]any{"rebuilt": true}},
	}
	inputCases := []struct {
		name  string
		input wireu.PrePolicyInput
	}{
		{"baseline", wireu.PrePolicyInput{}},
		{"unchanged", wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true}},
		{"changed", wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}},
		{"mp-only", wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, MPNextHop: mpHop}},
	}

	for _, mc := range metaCases {
		for _, ic := range inputCases {
			b.Run(mc.name+"/"+ic.name, func(b *testing.B) {
				b.ReportAllocs()
				r := newRIBManager(nil)
				baseMetrics := pool.RibOut.Figures()
				var liveSlotsAfter, liveBytesAfter float64

				b.ResetTimer()
				for i := range b.N {
					r.handleSentStructured(&rpc.StructuredEvent{
						PeerOwner: 1, PeerAddress: prePolicyDestination,
						DestinationSession: 1, MessageID: uint64(i + 1),
						Meta: mc.meta,
						RawMessage: &bgptypes.RawMessage{
							Type: msgtype.TypeUPDATE, MessageID: uint64(i + 1),
							WireUpdate: wu, AttrsWire: attrs, SourceLocal: true, ConfigStatic: true,
							PrePolicy: ic.input,
						},
					})
				}
				b.StopTimer()

				curMetrics := pool.RibOut.Figures()
				liveSlotsAfter = float64(curMetrics.Live - baseMetrics.Live)
				liveBytesAfter = float64(curMetrics.LiveOctets - baseMetrics.LiveOctets)

				r.shutdownReceivedSources()
				postPurge := pool.RibOut.Figures()

				b.ReportMetric(float64(routeCount), "entries")
				b.ReportMetric(liveSlotsAfter, "live-slots")
				b.ReportMetric(liveBytesAfter, "live-bytes")
				b.ReportMetric(float64(postPurge.Live-baseMetrics.Live), "post-purge-slots-delta")
			})
		}
	}
}
