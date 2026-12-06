// Design: docs/architecture/plugin/rib-storage-design.md -- publication before recovery.
// Related: peer_run.go -- the real session delivery worker supplies the receipt.
package reactor

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// TestRecoveryWaitsForFilteredReceivedPublication runs actual Peer.runOnce
// sessions over net.Pipe, including their delivery workers and registered RIB.
// A departs; B's filtered withdrawal must publish and apply before recovery
// can elect a replacement for A. When B's delivery worker panics instead, B is
// torn down with Cease / Unspecific, the destination is NOT retired, and
// every lookup of a round that captured B's failed publication runs with B in
// every key's excluded-source set, so the destination receives the withdrawal
// and never B's withdrawn route. A later round, once B reconnected, captures
// B's new publication; by then B's down purged its routes from the RIB, which
// the lookup checks instead (seen in 7 of 100 runs under -race).
func TestRecoveryWaitsForFilteredReceivedPublication(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "published"
		if fail {
			name = "worker-failure"
		}
		t.Run(name, func(t *testing.T) {
			settings := []*PeerSettings{
				lowLiveSettings("192.0.2.1", 65000, 65002),
				lowLiveSettings("192.0.2.2", 65000, 65003),
				lowLiveSettings("192.0.2.3", 65000, 65004),
			}
			for _, setting := range settings {
				setting.RSClient = true
				setting.RSFastPath = true
				// Every session is EBGP, and RFC 8212 Section 3 rejects at an absent
				// policy, so each carries explicit accepting import and export policies.
				setting.ImportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
				setting.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
			}
			peers := lowLiveRouter(t, settings...)
			a, b, destination := peers[0], peers[1], peers[2]
			r := a.peer.reactor
			prefix := netip.MustParsePrefix("203.0.114.0/24")
			attrsA := firstASAttrs(4, 65002)             // RFC 6793 Section 3.
			attrsB := firstASAttrs(4, 65003)             // RFC 6793 Section 3.
			ownershipLiveSend(t, b, nil, attrsB, prefix) // RFC 4271 Section 4.3.
			ownershipLiveThrough(t, destination, prefix, attrsB)
			ownershipLiveSend(t, a, nil, attrsA, prefix) // RFC 4271 Section 4.3.
			ownershipLiveThrough(t, destination, prefix, attrsA)
			lowEventually(t, func() bool {
				return bytes.Equal(extendedRecoveryStoredAttributes(b.peer.addrString, []byte{203, 0, 114}), attrsB)
			}, "candidate retained in the actual selecting RIB")

			r.mu.RLock()
			receiver := r.messageReceiver
			r.mu.RUnlock()
			gate := &ownershipPublicationReceiver{MessageReceiver: receiver,
				source: b.peer.Settings().Address, entered: make(chan struct{}),
				release: make(chan struct{}), fail: fail}
			r.setMessageReceiver(gate)
			t.Cleanup(func() {
				gate.open()
				r.setMessageReceiver(receiver)
			})
			prior := ribevents.RecoveryProvider()
			if prior == nil {
				t.Fatal("registered selecting RIB has no recovery provider")
			}
			var lookups, excludedLookups atomic.Int32
			provider := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
				lookups.Add(1)
				if fail {
					if slices.Contains(request.Keys[0].Excluded, b.peer.sourceOwner) {
						excludedLookups.Add(1)
						return prior.Lookup(request)
					}
					// A round that captured B's failed publication MUST
					// exclude B. A later round, after B's session ended and
					// B reconnected, captures B's new publication instead;
					// B's down then purged its routes, so the RIB MUST no
					// longer hold the route whose withdrawal never published.
					if current := b.peer.receivePublication.Load(); current == nil || current.failed.Load() {
						return nil, fmt.Errorf("a source whose publication failed was not excluded")
					}
					if len(extendedRecoveryStoredAttributes(b.peer.addrString, []byte{203, 0, 114})) != 0 {
						return nil, fmt.Errorf("a source whose failed session ended still holds its withdrawn route")
					}
					return prior.Lookup(request)
				}
				if len(extendedRecoveryStoredAttributes(b.peer.addrString, []byte{203, 0, 114})) != 0 {
					return nil, fmt.Errorf("recovery lookup preceded actual RIB withdrawal application")
				}
				return prior.Lookup(request)
			})
			defer func() {
				provider.Close()
				restored := ribevents.PublishRecovery(prior.Lookup)
				t.Cleanup(restored.Close)
			}()

			ownershipLiveSend(t, b, []netip.Prefix{prefix}, nil) // RFC 4271 Section 4.3.
			awaitEntered(t, gate.entered)
			// The batch callback can run before a queued destination write.
			// A later marker from B fences that same writer while publication
			// is still blocked; the recovery cut must include the marker too.
			marker := netip.MustParsePrefix("203.0.120.0/24")
			ownershipLiveSend(t, b, nil, attrsB, marker)                 // RFC 4271 Section 4.3.
			view := ownershipLiveThrough(t, destination, marker, attrsB) // RFC 4271 Section 9.
			cut := b.peer.receiveCut()
			if cut.publication == nil || cut.publication.done == nil || cut.messageID == 0 {
				t.Fatal("withdrawal did not enter the real runOnce delivery worker")
			}
			if cut.messageID <= gate.messageID {
				t.Fatal("recovery publication cut omitted the later wire marker")
			}
			if cut.publication.completed.Load() >= cut.messageID {
				t.Fatal("blocked delivery was already marked published")
			}
			if !gate.forwarded.Load() {
				t.Fatal("withdrawal did not traverse native forwarding before delivery")
			}
			ownershipLiveRoute(t, view, prefix, attrsA)
			ownershipLiveWithdrawals(t, view, prefix, 0)

			batch := adjOutBatch(prefix.String(), "10.0.0.1")
			batch.RecoverySource = a.peer.Settings().Address
			batch.RecoverySourceOwner = a.peer.sourceOwner
			batch.RecoveryGeneration = a.peer.forwardGeneration.Load()
			lowLiveDepart(t, a)
			session := destination.peer.currentSession()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			done := make(chan error, 1)
			joined := false
			t.Cleanup(func() {
				gate.open()
				cancel()
				if !joined {
					<-done //nolint:errcheck // Cleanup cancels recovery after an earlier assertion failed; the normal path checks its result.
				}
			})
			go func() {
				done <- (&reactorAPIAdapter{r: r}).recoverNLRIBatch(ctx, &batch,
					[]*Peer{destination.peer}, plugin.OperatorSender())
			}()
			lowEventually(t, func() bool { return cut.publication.waiting.Load() },
				"live recovery waiting on actual batch publication")
			if lookups.Load() != 0 {
				t.Fatal("RIB lookup crossed the blocked received publication")
			}
			select {
			case err := <-done:
				joined = true
				t.Fatalf("recovery completed before publication: %v", err)
			default:
			}
			gate.open()
			err := <-done
			joined = true
			cancel()
			if fail {
				if err != nil {
					t.Fatalf("departure after a source's failed publication returned %v", err)
				}
				if excludedLookups.Load() == 0 {
					t.Fatal("the lookup never ran with the failed source excluded")
				}
				// RFC 4271 Section 4.5: a panic has no defined subcode, so
				// Cease (6) carries Unspecific (0).
				lowEventually(t, func() bool { return ceaseSent(b, message.NotifyCeaseUnspecific) },
					"failed publication sends its source Cease Unspecific")
				if session.tearingDown.Load() {
					t.Fatal("a source's failed publication retired the destination session")
				}
				lowEventually(t, func() bool {
					view = ownershipLiveRead(t, destination) // RFC 4271 Section 9.
					return view.withdrawals[prefix] == 1
				}, "recovery withdraws the owner with the failed source excluded")
				ownershipLiveAbsent(t, view, prefix)
				ownershipLiveAnnouncements(t, view, prefix, attrsB, attrsA)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if lookups.Load() == 0 {
				t.Fatal("published recovery never reached the actual selecting RIB")
			}
			lowEventually(t, func() bool {
				view = ownershipLiveRead(t, destination) // RFC 4271 Section 9.
				return view.withdrawals[prefix] == 1
			}, "recovery withdraws owner without resurrecting the removed candidate")
			ownershipLiveAbsent(t, view, prefix)
			ownershipLiveAnnouncements(t, view, prefix, attrsB, attrsA)
			ownershipLiveWithdrawals(t, view, prefix, 1)
			ownershipLiveEstablished(t, []*lowLivePeer{b, destination}) // A departed.
		})
	}
}

// ownershipPublicationReceiver gates only the chosen source's withdrawal batch;
// every successful delivery still enters the real event dispatcher. Its owner
// MUST open the gate before joining sessions. The worker itself is production's.
type ownershipPublicationReceiver struct {
	MessageReceiver
	source    netip.Addr
	entered   chan struct{}
	release   chan struct{}
	once      sync.Once
	fail      bool
	forwarded atomic.Bool
	messageID uint64 // Written before entered closes; read only after that receipt.
}

func (receiver *ownershipPublicationReceiver) open() {
	receiver.once.Do(func() { close(receiver.release) })
}

func (receiver *ownershipPublicationReceiver) OnMessageBatchReceived(peer *plugin.PeerInfo, messages []bgptypes.RawMessage) []int {
	if peer.Address == receiver.source {
		for i := range messages {
			if !bytes.Equal(messages[i].RawBytes, []byte{0, 4, 24, 203, 0, 114, 0, 0}) {
				continue
			}
			receiver.forwarded.Store(messages[i].ReactorForwarded)
			receiver.messageID = messages[i].MessageID
			close(receiver.entered)
			<-receiver.release
			if receiver.fail {
				panic("BUG: injected received batch publication failure")
			}
			break
		}
	}
	return receiver.MessageReceiver.OnMessageBatchReceived(peer, messages)
}
