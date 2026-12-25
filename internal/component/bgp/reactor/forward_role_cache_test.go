// Design: docs/architecture/bgp/structural-forwarding.md -- treatment-sensitive body reuse.
package reactor

import (
	"bytes"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// libraryTypePreserveOpaque is a library member that sets the forwarding
// treatment preserve-opaque-attributes, as bgp-rs's transparency step answers
// toward a route-server client (rs/transparency.go).
// It compiles at its own attachment, whose filters may set the treatment as
// a filter at bgp export may (bgp/config exportSettable).
const (
	libraryTypePreserveOpaque   = "reactor-library-test-preserve-opaque"
	libraryTestExportTreatments = "reactor-library-test export-treatments"
)

func init() {
	routepolicy.MustRegisterAttachment("bgp", libraryTestExportTreatments, nil, []routepolicy.Field{policyview.FieldPreserveOpaqueAttributes})
	routepolicy.MustRegisterFilterType(libraryTypePreserveOpaque, nil, []routepolicy.Field{policyview.FieldPreserveOpaqueAttributes})
	policychain.MustRegisterEvaluator(libraryTypePreserveOpaque, rpc.OnErrorReject, func(string, map[string]any, routepolicy.InstanceResolver) (policychain.Evaluator, error) {
		return func(_ *policyview.View, sets *policychain.Sets) (policychain.Decision, error) {
			sets.SetTreatment(policyview.TreatmentPreserveOpaqueAttributes)
			return policychain.DecisionPass, nil
		}, nil
	})
	lp := routepolicy.FieldLocalPreference
	routepolicy.MustRegisterAttachment("bgp", libraryTestExportTreatmentsLP, []routepolicy.Field{lp},
		[]routepolicy.Field{lp, policyview.FieldPreserveOpaqueAttributes})
	routepolicy.MustRegisterFilterType(libraryTypeLP101, nil, []routepolicy.Field{lp})
	policychain.MustRegisterEvaluator(libraryTypeLP101, rpc.OnErrorReject, func(string, map[string]any, routepolicy.InstanceResolver) (policychain.Evaluator, error) {
		return func(_ *policyview.View, sets *policychain.Sets) (policychain.Decision, error) {
			return policychain.DecisionPass, sets.LocalPreference(policychain.NumericActionSet, 101)
		}, nil
	})
}

// libraryTypeLP101 sets local-preference 101; libraryTestExportTreatmentsLP is
// an export attachment whose filters may set it and the opaque treatment.
const (
	libraryTypeLP101              = "reactor-library-test-lp101"
	libraryTestExportTreatmentsLP = "reactor-library-test export-treatments-lp"
)

// opaqueExportPolicy answers a destination's export chain for
// testForwardOpaqueTreatment: a member setting local-preference 101 when
// modify, then a member setting the preserve-opaque treatment when preserve,
// compiled as bgp/config compiles a peer's chain. Neither: no chain.
func opaqueExportPolicy(t *testing.T, preserve, modify bool) filterapi.Policy {
	t.Helper()
	var instances []routepolicy.Instance
	if modify {
		instances = append(instances, routepolicy.Instance{Name: "lp101", Type: libraryTypeLP101})
	}
	if preserve {
		instances = append(instances, routepolicy.Instance{Name: "preserve", Type: libraryTypePreserveOpaque})
	}
	if len(instances) == 0 {
		return filterapi.Policy{}
	}
	reg, err := routepolicy.NewRegistry(instances...)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	members := make([]policychain.Member, len(instances))
	refs := make([]routepolicy.Ref, len(instances))
	for i, instance := range instances {
		members[i] = policychain.Member{Name: instance.Name}
		refs[i] = routepolicy.Ref{Name: instance.Name}
	}
	chain, err := policychain.Compile(libraryTestExportTreatmentsLP, reg, members, routepolicy.FinalAccept,
		policychain.Bases{LocalPreference: 100})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return mustPolicy(t, refs, routepolicy.FinalAccept).WithLibrary(chain)
}

// Both destinations have the same encoding and no pre-body attribute edits.
// Grouping must not let ordinary normalization change the attributes of the
// destination whose export chain set the treatment, or let its transparent
// body escape to an ordinary peer.
func TestForwardBodyCacheSeparatesClientRoles(t *testing.T) {
	testForwardOpaqueTreatment(t, [2]bool{true, false}, false)
}

// A route-server client whose export chain sets no treatment (bgp-rs absent,
// or its step `inactive:`) keeps RFC 4271 Section 5 treatment.
func TestForwardOpaqueTreatmentWithoutPlugin(t *testing.T) {
	testForwardOpaqueTreatment(t, [2]bool{false, false}, false)
	testForwardOpaqueTreatment(t, [2]bool{false, false}, true)
}

// The treatment set on the ordinary destination's chain rather than the
// client's preserves that destination. Exact recipient bytes prove neither
// rail hardcodes the client role: the chain's set alone decides.
func TestForwardOpaqueTreatmentUsesPluginSelection(t *testing.T) {
	testForwardOpaqueTreatment(t, [2]bool{false, true}, false)
	testForwardOpaqueTreatment(t, [2]bool{false, true}, true)
}

// Identical policy edits must materialize separately when the effective opaque
// treatment differs, before either destination publishes bytes into dedup.
func TestForwardOpaqueMaterializationSeparatesTreatment(t *testing.T) {
	testForwardOpaqueTreatment(t, [2]bool{true, false}, true)
}

// RFC 4271 Section 5 and RFC 7947 Section 2.2: compare complete attributes after
// delivery, with both cache settings and both forwarding rails.
func testForwardOpaqueTreatment(t *testing.T, preserve [2]bool, modify bool) {
	t.Helper()
	for _, fast := range []bool{false, true} {
		for _, grouped := range []bool{false, true} {
			name := "general/ungrouped"
			if fast {
				name = "fast/ungrouped"
			}
			if grouped {
				name = "general/grouped"
				if fast {
					name = "fast/grouped"
				}
			}
			if modify {
				name += "/modified"
			}
			t.Run(name, func(t *testing.T) {
				f := newAIGPReplayFixture(t, nil)
				other, otherConn := newAnnouncePeer(t, "198.18.232.3")
				f.r.peers[other.Settings().PeerKey()] = other
				f.r.fwdPool.registerOutgoingPool(fwdKey{peerAddr: other.Settings().PeerKey()}, 4096)
				f.r.updateGroups = newUpdateGroupIndex(grouped)
				f.source.settings.RSClient = true
				f.source.refreshForwardFacts()
				for i, peer := range []*Peer{f.destination, other} {
					peer.settings.GlobalLocalAS = 65000
					peer.settings.PeerAS = 65000
					peer.settings.RSClient = i == 0
					// The LOCAL_PREF 101 edit, when modify, is the destination's
					// own export chain's, as every egress edit is in production.
					peer.settings.ExportPolicy = opaqueExportPolicy(t, preserve[i], modify)
					peer.settings.Bus = f.source.settings.Bus.Clone()
					peer.reactor = f.r
					peer.sendCtx.Store(f.source.sendCtx.Load())
					peer.sendCtxID, peer.recvCtxID = f.ctxID, f.ctxID
					peer.negotiated.Store(f.source.negotiated.Load())
					peer.session.sendCtxID = f.ctxID
					peer.session.negotiated = f.source.session.negotiated
				}
				publishTestBusGraph(t, f.r)
				for _, peer := range []*Peer{f.destination, other} {
					peer.refreshForwardFacts()
				}
				// The export chain is the general rail's one step, as
				// startAPIServer builds it.
				f.r.orderedEgressSteps = buildOrderedEgressSteps()
				attrs := []byte{
					0x40, 1, 1, 2,
					0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9,
					0x40, 3, 4, 192, 0, 2, 1,
					0x40, 5, 4, 0, 0, 0, 100,
					0xc0, 241, 3, 0x11, 0x22, 0x33,
					0x80, 242, 3, 0x44, 0x55, 0x66,
				}
				prefix := []byte{24, 203, 0, 115}
				id := f.receive(t, buildUpdatePayload(attrs, prefix))
				if fast {
					update, ok := f.r.recentUpdates.Get(id)
					if !ok {
						t.Fatal("received UPDATE missing")
					}
					skipped, sent := reactorForwardRS(f.r, update, id, f.source.Settings().Address, f.source)
					if len(skipped) != 0 || sent != 2 {
						t.Fatalf("forwarded=%d skipped=%v", sent, skipped)
					}
					f.source.session.flushFwdDirty()
				} else if err := (&reactorAPIAdapter{r: f.r}).ForwardUpdate(selector.All(), id, "aigp-forwarder", plugin.SenderOf(keytest.Default("aigp-forwarder"))); err != nil {
					t.Fatal(err)
				}
				forwardSocketBarrier(t, f.r)
				wantAttrs := bytes.Clone(attrs)
				if modify {
					_, _, localPref, found := attribute.AttrFind(wantAttrs, attribute.AttrLocalPref)
					if !found {
						t.Fatal("fixture missing LOCAL_PREF")
					}
					localPref[3] = 101
				}
				for i, conn := range []*recordingConn{f.conn, otherConn} {
					bodies := aigpSocketBodies(t, conn)
					if len(bodies) != 1 {
						t.Fatalf("destination%d UPDATE count=%d", i, len(bodies))
					}
					update, err := message.UnpackUpdate(bodies[0])
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(update.NLRI, prefix) {
						t.Fatalf("destination%d NLRI=%x", i, update.NLRI)
					}
					if preserve[i] {
						if !bytes.Equal(update.PathAttributes, wantAttrs) {
							t.Errorf("preserved destination%d attributes=%x, want %x", i, update.PathAttributes, wantAttrs)
						}
						continue
					}
					if _, _, _, found := attribute.AttrFind(update.PathAttributes, attribute.AttributeCode(242)); found {
						t.Error("ordinary treatment passed unknown non-transitive attribute")
					}
					_, flags, value, found := attribute.AttrFind(update.PathAttributes, attribute.AttributeCode(241))
					if !found || flags != 0xe0 || !bytes.Equal(value, []byte{0x11, 0x22, 0x33}) {
						t.Errorf("ordinary transitive attribute flags=%x value=%x present=%v", flags, value, found)
					}
					want := bytes.Clone(wantAttrs[:len(wantAttrs)-6])
					want[len(want)-6] |= byte(attribute.FlagPartial)
					if !bytes.Equal(update.PathAttributes, want) {
						t.Errorf("sanitized destination%d attributes=%x, want %x", i, update.PathAttributes, want)
					}
				}
			})
		}
	}
}
