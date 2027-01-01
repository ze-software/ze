// Design: docs/architecture/plugin/rib-storage-design.md — RIB command handlers
// RFC: standards/rfc/short/rfc4724.md — Graceful Restart (mark-stale, purge-stale, retain/release)
// RFC: standards/rfc/short/rfc9494.md — LLGR stale propagation to Adj-RIB-Out
// RFC: standards/rfc/short/rfc8950.md — IPv6 next-hop validation for injected routes
// Overview: rib.go — RIB plugin core types and event handlers
// Related: rib_nlri.go — NLRI wire format helpers
// Related: rib_attr_format.go — attribute formatting for show enrichment
// Related: bestpath.go — best-path selection (extractCandidate, gatherCandidatesLocked, SelectBest)
// Related: rib_commands_community.go — community attach/delete operations
// Related: rib_pipeline.go — iterator pipeline for show commands (scope, filters, terminals)
// Related: rib_pipeline_best.go — best-path pipeline (bestSource, bestPipeline, bestPathRows)
package rib

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/stringsx"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// grTimerMargin is the extra time added to restart-time for the RIB's safety-net timer.
// The margin avoids racing with bgp-gr's normal expiry path.
const grTimerMargin = 5 * time.Second

// autoExpireStale is called by the safety-net timer when restart-time + margin elapses.
// It purges all remaining stale routes for the peer and cleans up GR state.
// RFC 4724 Section 4.2: "If the session does not get re-established within the
// "Restart Time" that the peer advertised previously, the Receiving Speaker MUST
// delete all the stale routes from the peer that it is retaining."
// A reconnect does not stop the timer. The GR plugin moves its deadline at the
// return of the session, with a source mark-stale that carries end-of-rib-wait.
// From then on it is the optional bound of the same section, for a GR plugin that
// stopped before its own timer ended: "To put an upper bound on the amount of
// time a router retains the stale routes, an implementation MAY support a
// (configurable) timer that imposes this upper bound."
//
// The owner parameter is the peerGRState that created this timer. If a consecutive
// restart replaced it (new mark-stale created a new state), the callback is stale
// and must be a no-op — otherwise it would purge the new cycle's routes.
func (r *RIBManager) autoExpireStale(peerOwner uint64, owner *peerGRState) {
	if owner.source != nil {
		r.expirePhysicalSource(owner)
		return
	}
	receipts := r.sourceLeases.receiptsForPeer(peerOwner)
	active, captureErr := r.selectedDispatch.sourceDestinations(receipts)
	release := r.sourceLeases.holdSourceOutput(receipts, active)
	defer release()
	type staleNLRI struct {
		fam     family.Family
		nlri    []byte
		addPath bool
	}
	var affected []staleNLRI
	var removed removedReceivedOwners

	r.peerMu.Lock()

	// Guard: skip if grState was replaced by a consecutive restart.
	if r.grState[peerOwner] != owner {
		r.peerMu.Unlock()
		return
	}
	// Only this timer's actual expiry owes completion. A superseded timer
	// above MUST NOT wait on output belonging to its successor.
	defer func() {
		receipts = append(receipts, r.sourceLeases.receiptsForPeer(peerOwner)...)
		if err := errors.Join(captureErr, r.settlePurgedSource(active, receipts, release)); err != nil && r.sourceLeases != nil {
			r.sourceLeases.notify()
		}
		r.sourceLeases.reportFailures(context.Background())
	}()
	defer r.beginAggregatePurge().end()

	peerRIB := r.bgpPeers[peerOwner]
	if peerRIB != nil {
		purged := 0
		for _, fam := range peerRIB.Families() {
			purged += peerRIB.RemoveFamilyMatching(fam, func(entry storage.RouteEntry) bool {
				return entry.StaleLevel > storage.StaleLevelFresh
			}, func(raw []byte, message uint64, addPath bool) {
				affected = append(affected, staleNLRI{fam: fam, nlri: raw, addPath: addPath})
				removed.add(fam, raw, addPath, message)
			})
		}
		logger().Info("auto-expire stale", "peer-owner", peerOwner, "purged", purged)
	}

	delete(r.grState, peerOwner)
	writes := r.withdrawRemovedSentLocked(peerOwner, removed)
	r.peerMu.Unlock()
	r.dispatchSentLifecycle(writes) //nolint:errcheck // No caller waits on this answer (a timer, or a command whose answer carries no error); updateRouteRequest logs each refusal

	// Ends before the settlement deferred above, which can wait for a slow peer.
	batch := r.beginForkedBatch()
	defer batch.end()
	for _, a := range affected {
		change, ok := r.checkBestPathChange(a.fam, a.nlri, a.addPath, nil)
		if ok {
			r.publishElected([]bestChangeEntry{change}, a.fam)
		}
	}
}

// CommandHandler is the signature for RIB command handlers that take no pipe
// operation. Every handler is registered by doRegisterBuiltinCommands, which
// is the table's only writer.
type CommandHandler func(r *RIBManager, selector string, args []string) (string, any, error)

// PipelineHandler is the signature of the unified RIB show command (`request bgp rib query-routes`).
// pipe is the list the engine declared for the line, in chain order
// (ExecuteCommandInput.Pipe), and the handler builds its stages from it alone;
// args holds any leftover tokens on the path.
type PipelineHandler func(r *RIBManager, selector string, args []string, pipe []sdk.PipeOperation) (string, any, error)

// cmdShowRIB is the hidden plugin command that answers BGP's table for
// `show rib bgp` and `show rib bmp`. Its views and stages are driven by the
// declared pipe operations the forwarding provider hands over (`request bgp
// rib provider-query` in bgp-cmd-rib, the bmp provider's hidden RPC). bgp-rib
// alone declares and answers it; the ze:hidden of its node keeps it out of
// every help, completion and catalog listing.
const cmdShowRIB = "request bgp rib query-routes"

// operatorShowRIB is the line an operator reads BGP's table with. A refusal of
// cmdShowRIB names it: the hidden command is no line to type.
const operatorShowRIB = "show rib bgp"

// cmdInjectWireRoute is the hidden internal command that routes wire-level
// protocol route injection (such as BMP Route Monitoring) across the process
// boundary when bgp-rib runs forked.
const cmdInjectWireRoute = "request bgp rib wire-inject"

// ribCommandEntry holds a registered command handler. run takes the declared
// list for every command: a command registered through registerCommand
// refuses a non-empty one rather than ignore it. A command's summary,
// explanation and hidden flag are statements of its node in the bgp-rib
// command modules (ze-rib-cmd.yang, ze-bgp-replay-cmd.yang), never entries
// of this table.
type ribCommandEntry struct {
	run PipelineHandler
}

// registeredCommands is the command dispatch table. It is built once, by
// registerBuiltinCommands, and read-only after that, so it needs no mutex.
//
// The build happens at init() in every process linking the composition root:
// this plugin's init() calls commandDecls() (rib.go), which builds the table
// first, to put the declaration on its registry.Registration.
var registeredCommands = map[string]*ribCommandEntry{}

// builtinsOnce guards against concurrent/double-registration of builtin commands.
var builtinsOnce sync.Once

// registerCommand adds a command that declares no pipe operation to the
// dispatch table. Returns an error if the command name is already registered.
//
// The engine hands a command only the operations it declared, so a non-empty
// list here means a declaration and this table disagree. The entry refuses it,
// naming the first operation, rather than answer as if it had not been typed.
func registerCommand(name string, handler CommandHandler) error {
	return registerPipelineCommand(name, func(r *RIBManager, selector string, args []string, pipe []sdk.PipeOperation) (string, any, error) {
		if len(pipe) > 0 {
			return statusError, "", refuseUndeclaredOperation(name, pipe[0].Name)
		}
		return handler(r, selector, args)
	})
}

// registerPipelineCommand adds a command that reads the declared pipe
// operations to the dispatch table. Returns an error if the command name is
// already registered.
func registerPipelineCommand(name string, handler PipelineHandler) error {
	if _, exists := registeredCommands[name]; exists {
		return fmt.Errorf("RIB command %q already registered", name)
	}
	registeredCommands[name] = &ribCommandEntry{run: handler}
	return nil
}

// refuseUndeclaredOperation is the refusal of a pipe operation handed to a
// command that declares none.
func refuseUndeclaredOperation(name, operation string) error {
	var problem, fix textbuf.Buffer
	problem.Str(name).Str(" declares no pipe operation, and was handed ").Str(operation)
	fix.Str("show command help \"").Str(name).Str("\"")
	return opererr.New(problem.String(),
		"The engine hands a command only the operations it declares, so the command and its declaration disagree.",
		fix.String())
}

// refuseRouteReadArguments refuses a word handed to the route read
// (cmdShowRIB) as an argument. The read takes its selection as pipe
// operations, which the engine hands as the declared list, so a word here was
// bound to nothing and cannot be read. The engine's line reader judges every
// word typed after show rib bgp (command.CanonicalLine), and the proxy of the
// hidden command refuses one its node declares no leaf for (positionalArgs,
// bgp/plugins/cmd/rib), so no word reaches here on the dispatcher's route;
// this answers a caller that skipped it, on every route into the plugin. The
// refusal names the operator's line (operatorShowRIB).
func refuseRouteReadArguments(args []string) (pipelineRefusal, bool) {
	if len(args) == 0 {
		return pipelineRefusal{}, false
	}
	var problem, fix textbuf.Buffer
	problem.Str(operatorShowRIB).Str(" takes its selection after a pipe, and was given the argument ").Str(args[0])
	fix.Str(operatorShowRIB).Str(" | count")
	return pipelineRefusal{reason: opererr.New(problem.String(),
		"The route list was not read because a word on the command path selects nothing.",
		fix.String())}, true
}

// registerBuiltinCommands populates the command table with RIB-native commands
// and LLGR extensions. It is called from this package's init(), through
// commandDecls(), and again when the engine starts.
// Idempotent via sync.Once (safe for concurrent calls from multiple plugin goroutines).
func registerBuiltinCommands() {
	builtinsOnce.Do(doRegisterBuiltinCommands)
}

func doRegisterBuiltinCommands() {
	builtins := []struct {
		names   []string
		handler CommandHandler
	}{
		{[]string{"request bgp rib recovery"}, (*RIBManager).recoveryCommand},
		{[]string{cmdDrainReplay}, (*RIBManager).drainReplayCommand},
		{[]string{ribevents.ReconcileExportLocalCommand}, (*RIBManager).reconcileExportLocalCommand},
		{[]string{ribevents.RefeedLocalCommand}, (*RIBManager).refeedLocalCommand},
		{[]string{ribevents.RefreshSelectedCommand}, (*RIBManager).refreshSelectedCommand},
		{[]string{flowSpecGateCommand}, (*RIBManager).flowSpecGateAnswerCommand},
		{[]string{ribinspect.CommandQuerySelected}, (*RIBManager).querySelectedCommand},
		{[]string{ribevents.QueryRetainedCommand}, (*RIBManager).queryRetainedCommand},
		{[]string{cmdFleetSourceBGPRIB}, (*RIBManager).fleetSourceCommand},
		{[]string{"clear bgp rib in"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				if len(args) == 0 {
					return statusError, "", errBgpRibClearInRequiresA
				}
				return statusDone, r.inboundEmpty(args[0]), nil
			}},
		{[]string{"clear bgp rib out"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				if len(args) == 0 {
					return statusError, "", errBgpRibClearOutRequiresA
				}
				family, err := clearOutFamilyArg(args[1:])
				if err != nil {
					return statusError, "", err
				}
				return clearOutResult(r.networkInstance, r.outboundResend(args[0], family))
			}},
		{[]string{ownerExcludedResendCommand}, (*RIBManager).ownerExcludedResendCommand},
		{[]string{boundReplayCommand}, (*RIBManager).boundReplayCommand},
		{[]string{"request bgp rib retain-routes"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				if len(args) == 0 {
					return statusError, "", errBgpRibRetainRoutesRequiresA
				}
				familyArgs := args[1:]
				onDown := len(familyArgs) != 0 && familyArgs[0] == "on-down"
				if onDown {
					familyArgs = familyArgs[1:]
				}
				var families []family.Family
				for _, name := range familyArgs {
					fam, ok := parseFamily(name)
					if !ok {
						return statusError, "", fmt.Errorf("retain-routes: unknown family %q", name)
					}
					families = append(families, fam)
				}
				result, err := r.retainRoutes(args[0], families, onDown)
				if err != nil {
					return statusError, result, err
				}
				return statusDone, result, nil
			}},
		{[]string{"request bgp rib release-routes"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				if len(args) == 0 {
					return statusError, "", errBgpRibReleaseRoutesRequiresA
				}
				result, err := r.releaseRetainedRoutes(args[0])
				if err != nil {
					return statusError, result, err
				}
				return statusDone, result, nil
			}},
		{[]string{"request bgp rib mark-stale"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.markStaleCommand(args)
			}},
		{[]string{"request bgp rib purge-stale"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.purgeStaleCommand(args)
			}},
		{[]string{ribevents.PurgeRetainedCommand}, (*RIBManager).purgeRetainedCommand},
		{[]string{"request bgp rib inject"},
			func(r *RIBManager, sel string, args []string) (string, any, error) {
				return r.injectRoute(sel, args)
			}},
		{[]string{cmdInjectWireRoute},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.injectWireRouteCommand(args)
			}},
		{[]string{"request bgp rib withdraw peer"},
			func(r *RIBManager, sel string, args []string) (string, any, error) {
				return r.withdrawRoute(sel, args)
			}},
		{[]string{"request bgp rib fastpath"},
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.fastpathCommand(args)
			}},
	}

	for _, b := range builtins {
		for _, name := range b.names {
			if err := registerCommand(name, b.handler); err != nil {
				panic("BUG: rib command " + name + " registered twice: " + err.Error())
			}
		}
	}

	// The unified RIB inspection command builds its view and filter stages from
	// the declared pipe operations (showPipeline). Internal callers such as
	// bgp-bmp's `show bmp | rib` may pass the keyword pair `protocol <name>`
	// (optionally followed by `peer <key>` pairs resolved from `| limit asn`)
	// via DispatchCommandArgs so no `request` action command owns `| limit`.
	if err := registerPipelineCommand(cmdShowRIB,
		func(r *RIBManager, sel string, args []string, pipe []sdk.PipeOperation) (string, any, error) {
			if promoted, ok := promoteProtocolQueryArgs(args); ok {
				withProto := make([]sdk.PipeOperation, 0, len(promoted)+len(pipe))
				withProto = append(withProto, promoted...)
				withProto = append(withProto, pipe...)
				pipe = withProto
				args = nil
			}
			if refusal, refused := refuseRouteReadArguments(args); refused {
				return commandAnswer(refusal)
			}
			return commandAnswer(r.showPipeline(sel, pipe))
		}); err != nil {
		panic("BUG: rib command " + cmdShowRIB + " registered twice: " + err.Error())
	}

	// Generic community manipulation commands. Plugins compose these
	// to implement protocol-specific behavior (e.g., GR/LLGR stale handling).
	registerCommunityCommands()

	registerSourceCommands()
	registerInjectCommands()
}

// promoteProtocolQueryArgs converts internal DispatchCommandArgs pairs of the
// form `protocol <name> [peer <key> ...]` into `| limit` pipe operations for
// cmdShowRIB. Returns (nil, false) for any other argument shape so unexpected
// words reach refuseRouteReadArguments.
func promoteProtocolQueryArgs(args []string) ([]sdk.PipeOperation, bool) {
	if len(args) < 2 {
		return nil, false
	}
	if len(args)%2 != 0 {
		return nil, false
	}
	if args[0] != limitKeyProtocol {
		return nil, false
	}
	if args[1] == "" {
		return nil, false
	}
	ops := make([]sdk.PipeOperation, 0, len(args)/2)
	ops = append(ops, sdk.PipeOperation{Name: filterLimit, Args: []string{limitKeyProtocol, args[1]}})
	for i := 2; i < len(args); i += 2 {
		if args[i] != rowKeyPeer {
			return nil, false
		}
		if args[i+1] == "" {
			return nil, false
		}
		ops = append(ops, sdk.PipeOperation{Name: filterLimit, Args: []string{rowKeyPeer, args[i+1]}})
	}
	return ops, true
}

// injectRoute inserts a route into adj-rib-in as if received from a peer.
// Syntax: request bgp rib inject <peer> <family> <prefix> [origin <igp|egp|incomplete>] [nhop|nexthop <ip>] [aspath <asn,asn,...>] [localpref <n>] [med <n>]
// The peer address is a label; no live BGP session required.
func (r *RIBManager) injectRoute(_ string, args []string) (string, any, error) {
	if len(args) < 3 {
		return statusError, "", errUsageRibInjectPeerFamilyPrefix
	}

	familyStr := args[1]
	prefix := args[2]

	// Parse the peer address once at the command boundary.
	peer, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("bgp rib inject: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}

	// Validate family is a simple prefix type (IPv4/IPv6 unicast/multicast).
	fam, ok := parseFamily(familyStr)
	if !ok {
		return statusError, "", fmt.Errorf("unknown family: %s", familyStr)
	}
	if !isSimplePrefixFamily(fam) {
		return statusError, "", fmt.Errorf("request bgp rib inject only supports simple prefix families (IPv4/IPv6 unicast/multicast), not %s", familyStr)
	}

	// Validate remaining args form complete key-value pairs.
	attrArgs := args[3:]
	if len(attrArgs)%2 != 0 {
		return statusError, "", fmt.Errorf("attribute %q has no value", attrArgs[len(attrArgs)-1])
	}

	// Parse optional attributes from remaining args.
	ab := attribute.NewBuilder()
	ab.SetOrigin(uint8(attribute.OriginIGP)) // default

	// extNextHop holds an IPv6 next-hop that must be carried in MP_REACH_NLRI
	// (the legacy NEXT_HOP attribute is IPv4-only). Set below when the operator
	// supplies an IPv6 next-hop; emitted as an MP_REACH attribute after the loop.
	var extNextHop netip.Addr
	var suppliedNextHop netip.Addr
	var injectedMED uint32

	for i := 0; i < len(attrArgs); i += 2 {
		key := attrArgs[i]
		val := attrArgs[i+1]

		if key == kwOrigin {
			// The names and their wire values come from the attribute package,
			// which holds the one spelling of them.
			origin, ok := attribute.OriginFromText(val)
			if !ok {
				return statusError, "", fmt.Errorf("unknown origin: %s (use %s)", val, strings.Join(attribute.OriginTextNames(), ", "))
			}
			ab.SetOrigin(uint8(origin))
			continue
		}
		if key == kwNextHop || key == kwNextHopLong {
			nhAddr, err := netip.ParseAddr(val)
			if err != nil {
				return statusError, "", fmt.Errorf("invalid next-hop IP: %s", val)
			}
			nhAddr = nhAddr.Unmap()
			suppliedNextHop = nhAddr
			if nhAddr.Is4() {
				// Legacy NEXT_HOP attribute (type 3, IPv4 only).
				ab.SetNextHop(nhAddr.As4())
			} else {
				// IPv6 next-hop. RFC 5549/8950: an IPv4 NLRI reachable via an IPv6
				// next-hop is a cross-family extended next-hop and requires the peer
				// to have negotiated extended-nexthop. A native IPv6 NLRI with an
				// IPv6 next-hop is ordinary MP-BGP and needs no such capability.
				// Either way the next-hop can only live in MP_REACH_NLRI (NEXT_HOP
				// type 3 is IPv4-only), so record it and emit MP_REACH below.
				if fam.AFI == family.AFIIPv4 {
					if err := r.validateIPv6NextHop(peer, fam); err != nil {
						return statusError, "", err
					}
				}
				extNextHop = nhAddr
			}
			continue
		}
		if key == kwASPath {
			asns, err := parseASNList(val)
			if err != nil {
				return statusError, "", fmt.Errorf("invalid aspath: %w", err)
			}
			ab.SetASPath(asns)
			continue
		}
		if key == kwLocalPref {
			n, err := strconv.ParseUint(val, 10, 32)
			if err != nil {
				return statusError, "", fmt.Errorf("invalid localpref: %w", err)
			}
			ab.SetLocalPref(uint32(n))
			continue
		}
		if key == kwMED {
			n, err := strconv.ParseUint(val, 10, 32)
			if err != nil {
				return statusError, "", fmt.Errorf("invalid med: %w", err)
			}
			injectedMED = uint32(n)
			ab.SetMED(injectedMED)
			continue
		}
		return statusError, "", fmt.Errorf("unknown attribute: %s", key)
	}

	attrBytes := ab.Build()

	nlriBytes, err := prefixToWire(familyStr, prefix, 0, false)
	if err != nil {
		return statusError, "", fmt.Errorf("invalid prefix: %w", err)
	}

	// RFC 5549 / RFC 8950: an IPv6 next-hop (for an IPv4 NLRI -- extended next-hop
	// -- or a native IPv6 NLRI) is carried in MP_REACH_NLRI, not the IPv4-only
	// NEXT_HOP attribute. Mirror the receive path (rib_structured.go): store the
	// MP_REACH inside the attribute block and keep nlriBytes as the separate
	// storage key. On readback extractMPNextHopAddr recovers the IPv6 next-hop and
	// the forward encoder (commit.go useTraditionalNLRI -> buildMPReachNLRI)
	// re-emits it as an RFC 5549/8950 extended next-hop.
	if extNextHop.IsValid() {
		mpReach := attribute.NewMPReachNLRI(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI), []netip.Addr{extNextHop}, nlriBytes)
		mpBuf := make([]byte, 4+mpReach.Len())
		n := attribute.WriteAttrTo(mpReach, mpBuf, 0)
		combined := make([]byte, 0, len(attrBytes)+n)
		combined = append(combined, attrBytes...)
		combined = append(combined, mpBuf[:n]...)
		attrBytes = combined
	}

	r.peerMu.Lock()
	manual := r.ribInPool[bgpProtocolID]
	if manual == nil {
		manual = make(map[string]*storage.PeerRIB)
		r.ribInPool[bgpProtocolID] = manual
	}
	key := peer.String()
	routes := manual[key]
	if routes == nil {
		routes, err = storage.NewAddressPeerRIB(peer)
		if err != nil {
			r.peerMu.Unlock()
			return statusError, nil, err
		}
		manual[key] = routes
	}
	// The injected route is stamped like a received one: this command stores
	// one route, so it reads the route clock once. Injecting the same route
	// again is an equal re-announcement to storage.FamilyRIB.InsertAt, by its
	// fingerprint or by its parsed attributes, so the stored time stays.
	insertErr := routes.InsertAt(fam, attrBytes, nlriBytes, r.routeClock.now())
	r.peerMu.Unlock()

	// A route refused for room took the older one with it, so the prefix is
	// elected again either way.
	r.reconcileBestPath(fam, nlriBytes)
	if insertErr != nil {
		return statusError, nil, errInjectedRouteNotStored(prefix, insertErr)
	}

	resp := map[string]any{
		jsonKeyInjected: prefix,
		rowKeyPeer:      args[0],
		rowKeyFamily:    familyStr,
	}
	if suppliedNextHop.IsValid() {
		_, pfx, _ := parsePrevKey(fam, nlriBytes, false)
		if !r.nextHopResolved(fam, pfx, suppliedNextHop, true, injectedMED, 0, false) {
			var warnBuf textbuf.Buffer
			warnBuf.Str("next hop ").Str(suppliedNextHop.String()).
				Str(" is not resolvable in the Loc-RIB; route retained in Adj-RIB-In but excluded from best-path selection (RFC 4271 Section 9.1.2). Check covering routes with ze show rib or inspect excluded routes with ").
				Str(unresolvedNextHopDoctorFix).Byte('.')
			resp[rowKeyHidden] = true
			resp[rowKeyHiddenReason] = reasonNextHopUnresolvable
			resp[jsonKeyWarning] = warnBuf.String()
			// Best-path selection already logged a next hop that resolves
			// through itself, with the reason (logNextHopLoops).
			if !r.unresolvedNextHops.tracksLoop(fam, pfx, key, suppliedNextHop) {
				logger().Warn("injected BGP route has an unresolvable next hop",
					"code", codeDoctorBGPNextHopUnresolvable,
					"prefix", prefix,
					"peer", args[0],
					"next-hop", suppliedNextHop.String(),
					"fix", unresolvedNextHopDoctorFix,
				)
			}
		}
	}

	return statusDone, resp, nil
}

// validateIPv6NextHop checks whether an IPv6 next-hop is valid for this peer and family.
// Real peers (seen in peerMeta): check ExtendedNextHop capability (RFC 8950).
// Unknown peers (injected, no session): accept with a warning log.
//
// Acquires r.peerMu.RLock for the brief peerMeta read.
func (r *RIBManager) validateIPv6NextHop(peer netip.Addr, fam family.Family) error {
	r.peerMu.RLock()
	var contexts []bgpctx.ContextID
	for _, meta := range r.peerMeta {
		if meta.Address == peer {
			contexts = append(contexts, meta.ContextID)
		}
	}
	r.peerMu.RUnlock()
	if len(contexts) == 0 {
		// Unknown peer (injected, no prior session). Accept any valid IP.
		r.reportInjectNoSession(peer, "the peer has no active session", 0)
		return nil
	}

	for _, context := range contexts {
		if context == 0 {
			r.reportInjectNoSession(peer, "the peer has no negotiated encoding context", 0)
			continue
		}
		// The explicit address-wide operator check must honor every observed
		// session at that address, without choosing one as source authority.
		ctx := bgpctx.Registry.Get(context)
		if ctx == nil {
			r.reportInjectNoSession(peer, "its negotiated encoding context was not found", context)
			continue
		}
		if ctx.ExtendedNextHopFor(fam) == 0 {
			return fmt.Errorf("peer %s has not negotiated extended-nexthop (RFC 8950) for %s", peer, formatFamily(fam))
		}
	}

	return nil
}

// withdrawRoute removes a route from adj-rib-in.
// Syntax: request bgp rib withdraw peer <peer> <family> <prefix>
// The peer address is a label; no live BGP session required.
func (r *RIBManager) withdrawRoute(_ string, args []string) (string, any, error) {
	if len(args) < 3 {
		return statusError, "", errUsageRibWithdrawPeerFamilyPrefix
	}

	familyStr := args[1]
	prefix := args[2]

	peer, err := netip.ParseAddr(args[0])
	if err != nil {
		var problem textbuf.Buffer
		problem.Str(`request bgp rib withdraw peer: invalid peer address "`).Str(args[0]).Byte('"')
		return statusError, "", opererr.Wrap(err, problem.String(),
			"The peer must be the IPv4 or IPv6 address the route was injected for.",
			"ze request bgp rib withdraw peer <peer> <family> <prefix>")
	}

	nlriBytes, err := prefixToWire(familyStr, prefix, 0, false)
	if err != nil {
		return statusError, "", fmt.Errorf("invalid prefix: %w", err)
	}

	fam, ok := parseFamily(familyStr)
	if !ok {
		return statusError, "", fmt.Errorf("unknown family: %s", familyStr)
	}

	r.peerMu.RLock()
	peerRIB := r.ribInPool[bgpProtocolID][peer.String()]
	r.peerMu.RUnlock()

	if peerRIB == nil {
		return statusError, "", fmt.Errorf("no RIB for peer %s", peer)
	}

	removed := peerRIB.Remove(fam, nlriBytes)
	r.peerMu.Lock()
	manual := r.ribInPool[bgpProtocolID]
	key := peer.String()
	if manual[key] == peerRIB {
		if peerRIB.Len() == 0 {
			delete(manual, key)
			peerRIB.Release()
			if len(manual) == 0 {
				delete(r.ribInPool, bgpProtocolID)
			}
			r.purgeUnresolvedByOwner(bestPeer{owner: 0, address: key})
		}
	}
	r.peerMu.Unlock()

	r.reconcileBestPath(fam, nlriBytes)

	return statusDone, map[string]any{jsonKeyWithdrawn: prefix, rowKeyPeer: args[0], rowKeyFamily: familyStr, jsonKeyExisted: removed}, nil
}

// parseASNList parses a comma-separated list of ASNs into uint32 slice.
func parseASNList(s string) ([]uint32, error) {
	parts, count := stringsx.SplitCount(s, ",")
	asns := make([]uint32, 0, count)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// asn.Parse reads the asdot spellings beside the decimal one, so an
		// operator injecting a route types the AS path the way they read it.
		number, err := asn.Parse(p)
		if err != nil {
			return nil, fmt.Errorf("invalid ASN %q: %w", p, err)
		}
		asns = append(asns, number)
	}
	return asns, nil
}

// Attribute keywords of `request bgp rib inject`. An operator types these, and
// each one names a BGP path attribute rather than a metric label or a JSON
// field, even where the three spell the same word.
const (
	kwOrigin      = "origin"
	kwNextHop     = "nhop"
	kwNextHopLong = "nexthop"
	kwASPath      = "aspath"
	kwLocalPref   = "localpref"
	kwMED         = "med"
)

// handleCommand processes command requests via SDK execute-command callback.
// Dispatches to registered handlers from the command table, with pipe, the
// operations the engine declared for the line in chain order (none for a
// command that declares none).
// Returns (status, data, error) for the SDK to send back to the engine.
func (r *RIBManager) handleCommand(command, selector string, args []string, pipe ...sdk.PipeOperation) (string, any, error) {
	if entry, ok := registeredCommands[command]; ok {
		return entry.run(r, selector, args, pipe)
	}
	return statusError, "", fmt.Errorf("unknown command: %s", command)
}

// inboundEmpty clears Adj-RIB-In routes for matching peers.
func (r *RIBManager) inboundEmpty(selectorStr string) any {
	sel := selector.ParseDefault(selectorStr)
	r.peerMu.Lock()
	cleared := 0
	var purgedPeers []uint64
	var sourceKeys []affectedPrefix
	defer func() { r.settleSourceLeases(purgedPeers...) }()
	defer r.beginAggregatePurge().end()

	for peer, peerRIB := range r.bgpPeers {
		if !r.selectsPeer(sel, peer) {
			continue
		}
		peerAddr := peerRIB.PeerAddr()
		cleared += peerRIB.Len()
		sourceKeys = append(sourceKeys, r.captureScopedSourceKeysLocked(peerRIB)...)
		peerRIB.Release()
		delete(r.bgpPeers, peer)
		r.purgeUnresolvedByOwner(bestPeer{owner: peer, address: peerAddr})
		r.clearPeerRouteMetadataLocked(peer)
		purgedPeers = append(purgedPeers, peer)
	}
	var manualKeys []affectedPrefix
	for address, routes := range r.ribInPool[bgpProtocolID] {
		if !sel.Matches(routes.PeerAddress()) {
			continue
		}
		cleared += routes.Len()
		flags := routes.AddPathFamilies()
		for _, fam := range routes.Families() {
			routes.IterateFamily(fam, func(raw []byte, _ storage.RouteEntry) bool {
				manualKeys = append(manualKeys, affectedPrefix{fam: fam, nlriBytes: slices.Clone(raw), addPath: flags[fam]})
				return true
			})
		}
		routes.Release()
		delete(r.ribInPool[bgpProtocolID], address)
		r.purgeUnresolvedByOwner(bestPeer{owner: 0, address: address})
	}
	r.peerMu.Unlock()

	r.reconcileBestPathBulk(purgedPeers)
	r.reconcileSourceKeys(sourceKeys)
	r.reconcileSourceKeys(manualKeys)

	return map[string]any{"cleared": cleared}
}

// outboundResend replays Adj-RIB-Out routes for matching peers, each family
// bracketed by BoRR and EoRR (resendFamiliesBracketed).
// If family is non-empty, only routes from that family are resent.
// Does NOT send "plugin session ready" - that's only for initial reconnect.
// Uses cursor mode for efficient batched replay with delta encoding.
func (r *RIBManager) outboundResend(selectorStr, famStr string) any {
	sel := selector.ParseDefault(selectorStr)
	var filterFam family.Family
	validFamFilter := true
	if famStr != "" {
		if parsed, ok := family.LookupFamily(famStr); ok {
			filterFam = parsed
		} else {
			validFamFilter = false
		}
	}

	r.peerMu.RLock()
	var peersToResend []uint64
	familiesToResend := make(map[uint64][]refreshFamily)
	destinations := make(map[uint64]replayDestination)
	var ordinaryTargets []localOrdinaryRefreshTarget

	choose := func(peer uint64) {
		if _, chosen := destinations[peer]; chosen {
			return
		}
		if !r.selectsDestination(sel, peer) {
			return
		}
		if !r.peerUp[peer] {
			return // Only resend to up peers
		}
		if meta := r.peerMeta[peer]; meta != nil {
			if meta.refreshOrdinary {
				return // Ordinary destinations refresh solely through selectedDispatch below.
			}
			if meta.ribFromDisable {
				return // Peers with `rib from disable` are answered by the reactor.
			}
		}
		address, known := r.peerAddressLocked(peer)
		if !known {
			return
		}
		// The resend is bound to the Session captured here, so it relays a route
		// of a retained source that is down. Only peers and families are chosen
		// now: resendFamilyBracketed reads the routes, once the BoRR left.
		target, captured := r.replayDestinationLocked(peer, address)
		if !captured {
			logger().Warn("clear bgp rib out skipped a destination whose captured session names another peer",
				"peer", address, "code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
			return
		}
		destinations[peer] = target
		if !validFamFilter {
			return
		}
		if families := r.refreshFamiliesLocked(target, filterFam, 0); len(families) > 0 {
			peersToResend = append(peersToResend, peer)
			familiesToResend[peer] = families
		}
	}
	r.ribOut.RangePeers(func(peer uint64) bool {
		choose(peer)
		return true
	})
	// A peer from which policy withdrew every route has no row, and it is owed them
	// once policy permits them again.
	for session := range r.replayPending.byDest {
		choose(session.owner)
	}

	if validFamFilter {
		for owner, up := range r.peerUp {
			if !up {
				continue
			}
			if !r.selectsDestination(sel, owner) {
				continue
			}
			meta := r.peerMeta[owner]
			if meta == nil {
				continue
			}
			if !meta.refreshOrdinary {
				continue
			}
			if meta.ribFromDisable {
				continue
			}
			if !meta.Address.IsValid() {
				continue
			}
			if meta.refreshSession == 0 {
				continue
			}
			var configured []family.Family
			r.ribOut.RangePeerFamilies(owner, func(fam family.Family, routes ribOutFamilyView) bool {
				routes.Range(func(_ ribOutKey, route ribOutEntry) bool {
					if route.configuredForSession(meta.refreshSession) {
						configured = append(configured, fam)
						return false
					}
					return true
				})
				return true
			})
			for _, fam := range r.configuredPendingFamiliesLocked(owner, meta.refreshSession) {
				if !slices.Contains(configured, fam) {
					configured = append(configured, fam)
				}
			}
			ordinaryTargets = append(ordinaryTargets, localOrdinaryRefreshTarget{
				peer:               meta.Address,
				owner:              owner,
				session:            meta.refreshSession,
				configuredFamilies: configured,
			})
		}
	}
	r.peerMu.RUnlock()

	resent, refused := 0, 0
	var postponed []ribevents.PostponedRefresh
	var failures []*refreshFailure
	for _, peer := range peersToResend {
		peerResent, peerRefused, peerPostponed, peerFailures := r.resendFamiliesBracketed(destinations[peer], familiesToResend[peer])
		resent += peerResent
		refused += peerRefused
		postponed = append(postponed, peerPostponed...)
		failures = append(failures, peerFailures...)
	}

	// RFC 7313 Section 4: locally initiated refresh on admitted ordinary
	// destinations uses selectedDispatch (BoRR -> Adj-RIB-Out -> EoRR).
	ordinaryPeers := 0
	if validFamFilter {
		ordinaryPeers = r.selectedDispatch.requestLocalRefresh(ordinaryTargets, filterFam)
	}

	// refused names the routes the engine did not take, so an operator never
	// reads a resend the engine rejected as delivered.
	answer := map[string]any{"resent": resent, "refused": refused, jsonKeyPeers: len(peersToResend) + ordinaryPeers}
	if len(postponed) != 0 {
		answer[ribevents.PostponedRefreshesKey] = postponed
	}
	if len(failures) != 0 {
		answer[boundReplayResultFailed] = failures
	}
	return answer
}

// resendFamiliesBracketed resends a peer's Adj-RIB-Out one family at a time,
// each family between a BoRR and an EoRR.
//
// RFC 7313 Section 4: "Before the speaker starts a route refresh that is either
// initiated locally, or in response to a "normal route refresh request" from the
// peer, the speaker MUST send a BoRR message.  After the speaker completes the
// re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR
// message."
//
// A resend here is the locally initiated refresh. The markers are dispatched for
// every peer; the engine sends them only to a peer that advertised Enhanced Route
// Refresh (reactor sendRouteRefresh), since Section 4 applies "only if a BGP
// speaker has received the "Enhanced Route Refresh Capability" from a peer".
// A family with no route in the Adj-RIB-Out, and none that policy withdrew earlier,
// gets no bracket: there is nothing of it that this refresh offers.
//
// A family whose End-of-RIB is not sent yet is postponed: nothing of it is sent
// now, its routes count as neither resent nor refused, and the retry worker
// sends its whole refresh later (postponeUnfinished). A family whose End-of-RIB has
// a sent event that is not applied yet is postponed in the same way
// (postponeForSentEvent). The commands apply the queued events once, before they run
// (ForwardToPluginAfterEvents). They serve the peers one after another, so a peer
// served late can have been sent routes after that. A family with a route that cannot
// be sent yet is postponed too: the worker offers that route again and sends the EoRR.
// A family fails without an EoRR when its BoRR did not leave, or when a route of it
// was refused, was judged by no filter, or has no export input that can be read.
// The other families go on.
func (r *RIBManager) resendFamiliesBracketed(target replayDestination, families []refreshFamily) (resent, refused int, postponed []ribevents.PostponedRefresh, failures []*refreshFailure) {
	for _, asked := range families {
		fam := asked.family
		if why, kept := r.joinPostponedRefresh(target, fam); kept {
			postponed = append(postponed, ribevents.NewPostponedRefresh(target.peer, fam, why))
			continue
		}
		if r.postponeForSentEvent(target, fam) {
			postponed = append(postponed, ribevents.NewPostponedRefresh(target.peer, fam, ribevents.RefreshPostponedForSentRoutes))
			continue
		}
		famResent, famRefused, err := r.resendFamilyBracketed(target, asked)
		resent += famResent
		refused += famRefused
		if why, kept := r.postponeUnfinished(target, fam, err); kept {
			postponed = append(postponed, ribevents.NewPostponedRefresh(target.peer, fam, why))
			continue
		}
		if failure, failed := errors.AsType[*refreshFailure](err); failed {
			failures = append(failures, failure)
			continue
		}
		if isReplaySessionEnded(err) {
			logger().Warn("clear bgp rib out stopped: its destination session ended", "peer", target.peer,
				"session", target.session, "family", fam, "code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
		}
	}
	return resent, refused, postponed, failures
}

// resendFamilyBracketed sends the whole refresh of one family. The routes are read
// once the BoRR is accepted: it marked each route sent before it, so a route
// missing from an earlier read would be removed by the peer at the EoRR. While the sent
// event of such a route is not applied, the error is a refreshUnread, nothing follows
// the BoRR, and the retry worker sends the rest.
//
// It offers the routes of the Adj-RIB-Out, and after them those that policy
// withdrew earlier, as the answer to a ROUTE-REFRESH does (answerRefresh): policy
// can permit them again.
//
// The counts are of the routes read then, and refused includes a route left out
// because its export input cannot be read. offerWithdrawnRoutes says how a route
// that policy withdrew counts. When no route could be offered, refused is what the
// family had to offer when the refresh was asked for, and zero for a family that is
// postponed.
func (r *RIBManager) resendFamilyBracketed(target replayDestination, asked refreshFamily) (resent, refused int, err error) {
	turn, err := r.openRefresh(target, asked.family)
	if errors.Is(err, rpc.ErrEndOfRIBNotSent) {
		return 0, 0, err
	}
	if errors.Is(err, errRefreshBracketTaken) {
		return 0, 0, err
	}
	if err != nil {
		return 0, asked.routes, err
	}
	if err := r.refreshReadable(target, turn); err != nil {
		if _, unread := errors.AsType[*refreshUnread](err); unread {
			return 0, 0, err
		}
		return 0, asked.routes, err
	}

	r.peerMu.RLock()
	if !r.replayDestinationHeldLocked(target) {
		r.peerMu.RUnlock()
		return 0, asked.routes, errReplayDestinationEnded
	}
	groups, leftOut := r.collectGroupedRibOutRoutesFiltered(target.owner, asked.family, false)
	withdrawn := r.collectWithdrawnRoutesLocked(target, asked.family, 0)
	r.peerMu.RUnlock()
	defer releasePendingDesired(withdrawn)

	offers := &refreshOffers{turn: turn}
	resent, refused = r.resendGroupsWithCursor(target, groups, offers)
	restored, unrestored := r.offerWithdrawnRoutes(context.Background(), target, asked.family, withdrawn, offers)
	offers.noteLeftOut(leftOut[asked.family])
	return resent + restored, refused + unrestored + leftOut[asked.family], r.finishRefresh(target, asked.family, offers)
}

// clearOutResult is the answer of `clear bgp rib out`: an error when a refresh of
// a family failed, once every destination was served. The counts stay beside it.
// The error names each failure in its own text, so it wraps none of them. instance is
// the network instance of the command.
func clearOutResult(instance string, answer any) (string, any, error) {
	rows, isObject := answer.(map[string]any)
	if !isObject {
		return statusError, nil, errors.New("BUG: clear bgp rib out answered no object")
	}
	failures, _ := rows[boundReplayResultFailed].([]*refreshFailure)
	// refuse-by-default: guards handleCommand -- outboundResend leaves the key out when no family failed
	if len(failures) == 0 {
		return statusDone, rows, nil
	}
	var why textbuf.Buffer
	for i, failure := range failures {
		if i > 0 {
			why.Byte('\n')
		}
		why.Str("- ").Str(failure.Address).Str(" (").Str(failure.Family).Str("): ").Str(failure.Reason).
			Str("; no EoRR was sent, so the peer keeps the routes it was not sent again until a later refresh succeeds")
	}
	var problem textbuf.Buffer
	problem.Str("clear bgp rib out did not finish the refresh of ").Int(int64(len(failures)))
	if len(failures) == 1 {
		problem.Str(" family")
	} else {
		problem.Str(" families")
	}
	return statusError, rows, opererr.New(problem.String(), why.String(), failures[0].repair(instance))
}

// sendRoutes sends routes to a peer without the "plugin session ready" signal.
// Used by RFC 7313 route refresh (BoRR/EoRR). Includes full path attributes.
// RFC 9494: stale routes carry meta["stale"] so egress filters can suppress or modify.
//
// Every command carries meta["replay"], for the reason resendGroupsWithCursor
// states: the session is UP, so the destination peer's Adj-RIB-Out holds every
// route being re-sent and withholds each one under RFC 4271 Section 9.2
// (reactor/adj_rib_out.go). The peer asked for them back, so the request says so.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy." That "shall" outranks the Section 9.2
// "SHOULD NOT advertise ... the same BGP route as was previously advertised",
// because a refresh exists to send exactly what the peer already holds.
//
// Silence here is worse than a missing UPDATE. RFC 7313 Section 4 has the peer
// mark every route of the <AFI, SAFI> stale on the BoRR and "MUST immediately
// remove any routes from the peer that are still marked as stale" on the EoRR,
// so a refresh answered by the two markers alone withdraws the whole family.
//
// Every command is bound to target, the destination Session the caller
// captured (sendReplayResult). A route forwarded from a source whose session is
// down but retained reaches the engine's retained source lease only through a
// bound request; an unbound one is refused for want of a live source.
// It answers what became of the routes, and stops when target's Session retired:
// the rest of its Adj-RIB-Out went with it. After any other refusal, which
// offerReplay reports, the independent routes still leave.
func (r *RIBManager) sendRoutes(target replayDestination, routes []*Route) *refreshOffers {
	sort.Slice(routes, func(i, j int) bool {
		return routes[i].MsgID < routes[j].MsgID
	})

	offers := &refreshOffers{}
	for _, route := range routes {
		r.offerRoute(context.Background(), target, route, offers)
		if offers.ended != nil {
			break
		}
	}
	return offers
}

// ribSummary returns a compact RIB overview object without per-peer tables.
// scope is the family the selected-table totals count, converted once by
// singleStatusFamilyFilter.
func (r *RIBManager) ribSummary(scope statusFamilyScope) map[string]any {
	scopeFam, scoped := scope.fam, scope.scoped
	haveTable := r.bestPrev != nil
	var destinations, recordBytes, revision uint64
	if haveTable {
		destinations, recordBytes, revision = r.bestPrev.selectedTableStatus(scopeFam, scoped)
	}
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	routesIn := 0
	staleRoutes := 0
	for _, peerRIB := range r.bgpPeers {
		routesIn += peerRIB.Len()
		staleRoutes += peerRIB.StaleCount()
	}
	for _, protoPeers := range r.ribInPool {
		for _, peerRIB := range protoPeers {
			routesIn += peerRIB.Len()
			staleRoutes += peerRIB.StaleCount()
		}
	}
	routesOut := 0
	r.ribOut.RangePeers(func(owner uint64) bool {
		r.ribOut.RangePeerFamilies(owner, func(_ family.Family, familyRoutes ribOutFamilyView) bool {
			routesOut += familyRoutes.Len()
			return true
		})
		return true
	})

	result := map[string]any{
		jsonKeyRunning:     true,
		jsonKeyPeers:       len(r.peerUp),
		jsonKeyRoutesIn:    routesIn,
		jsonKeyRoutesOut:   routesOut,
		jsonKeyStaleRoutes: staleRoutes,
	}
	if haveTable {
		result["rib-entries"] = destinations
		result["rib-record-bytes"] = recordBytes
		result["table-version"] = revision
	}
	return result
}

func (r *RIBManager) statusWithPrefixCounts(scope statusFamilyScope, distinct bool) map[string]any {
	// Per-peer Adj-RIB-In / Adj-RIB-Out sizes emitted as row arrays holding
	// address and owner fields (AC-K3). summary.go merges these into `show bgp`
	// via ForwardToPlugin without cmd/peer importing this plugin.
	// RFC 4271 Section 3.2: Adj-RIB-In holds routes advertised by a peer,
	// Adj-RIB-Out holds routes advertised to a peer.
	//
	// scope narrows the per-peer counts to one family, or is everyFamily for
	// all-family totals; singleStatusFamilyFilter converted it once and refused
	// a name the RIB does not hold. The global routes-in/routes-out stay
	// all-family totals regardless.
	scopeFam, scoped := scope.fam, scope.scoped
	// Elections take the selected-store shard before peerMu.
	haveTable := distinct && r.bestPrev != nil
	var destinations, recordBytes, revision uint64
	if haveTable {
		destinations, recordBytes, revision = r.bestPrev.selectedTableStatus(scopeFam, scoped)
	}
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	counts := newRIBStatusCounts(len(r.bgpPeers))
	// Keep a zero row for an up peer whose source and destination tables
	// are both empty. Same-address peers remain distinct by owner.
	for owner := range r.peerUp {
		if addr, known := r.peerAddressLocked(owner); known {
			counts.add(owner, addr, r.peerNames[owner], ribStatusCount{})
		}
	}

	routesIn := 0
	staleRoutes := 0
	for owner, peerRIB := range r.bgpPeers {
		peerIn := peerRIB.Len()
		routesIn += peerIn
		staleRoutes += peerRIB.StaleCount()
		addr, known := r.peerAddressLocked(owner)
		if !known {
			continue
		}
		in := peerIn
		if scoped {
			in = peerRIB.FamilyLen(scopeFam)
		}
		count := ribStatusCount{in: in}
		if distinct {
			count.accepted = peerRIB.DestinationLen(scopeFam)
		}
		counts.add(owner, addr, r.peerNames[owner], count)
	}
	for proto, protoPeers := range r.ribInPool {
		for _, peerRIB := range protoPeers {
			peerIn := peerRIB.Len()
			routesIn += peerIn
			staleRoutes += peerRIB.StaleCount()
			if proto == bgpProtocolID {
				in := peerIn
				if scoped {
					in = peerRIB.FamilyLen(scopeFam)
				}
				count := ribStatusCount{in: in}
				if distinct {
					count.accepted = peerRIB.DestinationLen(scopeFam)
				}
				counts.add(0, peerRIB.PeerAddress(), "", count)
			}
		}
	}

	routesOut := 0
	r.ribOut.RangePeers(func(owner uint64) bool {
		var peerCount ribStatusCount
		r.ribOut.RangePeerFamilies(owner, func(fam family.Family, familyRoutes ribOutFamilyView) bool {
			n := familyRoutes.Len()
			routesOut += n
			if !scoped || fam == scopeFam {
				peerCount.out += n
				if distinct {
					if r.sentUsesSingleKeyLocked(owner, fam) {
						peerCount.sent += n
					} else {
						peerCount.sent += outDestinationCount(familyRoutes)
					}
				}
			}
			return true
		})
		if addr, known := r.peerAddressLocked(owner); known {
			counts.add(owner, addr, r.peerNames[owner], peerCount)
		}
		return true
	})

	result := map[string]any{
		jsonKeyRunning:          true,
		jsonKeyPeers:            len(r.peerUp),
		jsonKeyRoutesIn:         routesIn,
		jsonKeyRoutesOut:        routesOut,
		jsonKeyStaleRoutes:      staleRoutes,
		"route-counts":          counts.encodeAddressRows(distinct),
		"route-counts-by-owner": counts.encodeOwnerRows(distinct),
	}
	if haveTable {
		result["rib-entries"] = destinations
		result["rib-record-bytes"] = recordBytes
		result["table-version"] = revision
	}
	if r.selectedDispatch != nil {
		result["selected-output"] = r.selectedDispatch.unsettledStatus()
	}

	// Add per-peer GR state as a row array if any peers have stale routes.
	if grRows := r.grStateRowsLocked(admitEveryOwner); len(grRows) > 0 {
		result[jsonKeyGRState] = grRows
	}

	return result
}

// jsonKeyGRState names the status rows of the peers in graceful restart.
const jsonKeyGRState = "gr-state"

// admitEveryOwner admits every peer to grStateRowsLocked: the whole-table
// status reports every peer in graceful restart.
func admitEveryOwner(uint64) bool { return true }

// grStateRowsLocked answers one row per peer in graceful restart whose owner
// admit accepts, in owner order. A peer whose address is no longer known has
// no row. Neither has one whose routes are retained and not yet marked stale:
// its restart time and deadline arrive with the mark, and until then a row
// could only answer 0 seconds and year 1 for them. Caller MUST hold peerMu.
func (r *RIBManager) grStateRowsLocked(admit func(owner uint64) bool) []map[string]any {
	owners := make([]uint64, 0, len(r.grState))
	for owner := range r.grState {
		if admit(owner) {
			owners = append(owners, owner)
		}
	}
	slices.Sort(owners)

	grRows := make([]map[string]any, 0, len(owners))
	for _, owner := range owners {
		state := r.grState[owner]
		if state.StaleAt.IsZero() {
			continue
		}
		address, known := r.peerAddressLocked(owner)
		if !known {
			continue
		}
		row := map[string]any{
			kwBoundOwner:   textbuf.StringUint(owner),
			rowKeyAddress:  address.String(),
			"stale-at":     state.StaleAt.Format(time.RFC3339),
			"restart-time": state.RestartTime,
			"expires-at":   state.ExpiresAt.Format(time.RFC3339),
		}
		if name := r.peerNames[owner]; name != "" {
			row[rowKeyPeer] = name
		}
		grRows = append(grRows, row)
	}
	return grRows
}

// retainRoutes marks a peer's Adj-RIB-In for retention during GR.
// RFC 4724: Receiving speaker retains routes from restarting peer.
// An empty families argument preserves the operator's peer-wide retention.
// A supplied allowlist prunes other families now, without storing another set.
// onDown is the explicit GR handoff to the ordinary forwarding DOWN owner;
// standalone commands instead dispatch their own pruned-family withdrawals.
// A command that pruned a family answers once the selected workers withdrew or
// replaced its routes. A refusal then leaves the retention in place.
func (r *RIBManager) retainRoutes(selectorStr string, families []family.Family, onDown bool) (any, error) {
	sel := selector.ParseDefault(selectorStr)
	// Retention is an engine authorization operation. Capture selector matches
	// under the peer lock and settle it before marking any routes retained.
	r.peerMu.RLock()
	var peers []uint64
	for peer := range r.bgpPeers {
		if r.selectsPeer(sel, peer) {
			peers = append(peers, peer)
		}
	}
	r.peerMu.RUnlock()
	for _, peer := range peers {
		r.peerMu.RLock()
		address, known := r.peerAddressLocked(peer)
		r.peerMu.RUnlock()
		if !known {
			continue
		}
		if err := r.sourceLeases.retain(context.Background(), address, peer); err != nil {
			return nil, err
		}
	}
	defer r.settleSourceLeases(peers...)
	// Only a family list removes routes. The affected workers are captured and
	// the source rights held before that (purgeStaleRoutes).
	var receipts []uint64
	var active []*selectedDestination
	if len(families) != 0 {
		for _, peer := range peers {
			receipts = append(receipts, r.sourceLeases.receiptsForPeer(peer)...)
		}
		var err error
		active, err = r.selectedDispatch.sourceDestinations(receipts)
		if err != nil {
			return nil, err
		}
	}
	release := r.sourceLeases.holdSourceOutput(receipts, active)
	defer release()
	aggregates := r.beginAggregatePurge()
	defer aggregates.end()
	r.peerMu.Lock()

	retained := 0
	var affected []uint64
	var sourceKeys []affectedPrefix
	var writes []sentLifecycleWrite
	for peer := range r.bgpPeers {
		if !r.selectsPeer(sel, peer) {
			continue
		}
		r.retainedPeers[peer] = true
		if len(families) != 0 {
			sourceKeys = append(sourceKeys, r.captureScopedSourceKeysLocked(r.bgpPeers[peer])...)
			r.bgpPeers[peer].RetainFamilies(families)
			if !onDown {
				writes = append(writes, r.pruneSentSourceLocked(peer, families)...)
			}
			// On DOWN, keep sent ownership until RS's fenced withdrawal or
			// replacement reaches the destination. GR owns retained families.
			affected = append(affected, peer)
		}
		retained++
	}
	r.peerMu.Unlock()
	r.dispatchSentLifecycle(writes) //nolint:errcheck // The retention stands whatever a neighbor outside the selected dispatch answers; updateRouteRequest logs each refusal
	r.reconcileBestPathBulk(affected)
	r.reconcileSourceKeys(sourceKeys)

	result := map[string]any{"retained-peers": retained}
	if len(affected) == 0 {
		return result, nil
	}
	aggregates.end() // The settlement below can wait for a slow peer.
	for _, peer := range affected {
		receipts = append(receipts, r.sourceLeases.receiptsForPeer(peer)...)
	}
	if err := r.settlePurgedSource(active, receipts, release); err != nil {
		return result, removalUnsettled(err)
	}
	return result, nil
}

// releaseRetainedRoutes clears the retain flag and deletes Adj-RIB-In for matching peers.
// RFC 4724: Called when restart timer expires or GR completes.
// An operator runs it; bgp-gr releases one connection (releasePhysicalSourceCommand).
// It answers once the selected workers withdrew or replaced the routes, and an
// error says that a neighbor can still hold one.
func (r *RIBManager) releaseRetainedRoutes(selectorStr string) (any, error) {
	sel := selector.ParseDefault(selectorStr)
	// The affected workers are captured and the source rights held before the
	// routes go (purgeStaleRoutes).
	r.peerMu.RLock()
	var retained []uint64
	for peer := range r.retainedPeers {
		if r.selectsPeer(sel, peer) {
			retained = append(retained, peer)
		}
	}
	r.peerMu.RUnlock()
	var receipts []uint64
	for _, peer := range retained {
		receipts = append(receipts, r.sourceLeases.receiptsForPeer(peer)...)
	}
	active, err := r.selectedDispatch.sourceDestinations(receipts)
	if err != nil {
		return nil, err
	}
	released := 0
	var purgedPeers []uint64
	var sourceKeys []affectedPrefix
	defer func() { r.settleSourceLeases(purgedPeers...) }()
	release := r.sourceLeases.holdSourceOutput(receipts, active)
	defer release()
	aggregates := r.beginAggregatePurge()
	defer aggregates.end()
	r.peerMu.Lock()
	var writes []sentLifecycleWrite
	for peer := range r.retainedPeers {
		if !r.selectsPeer(sel, peer) {
			continue
		}
		delete(r.retainedPeers, peer)
		if peerRIB := r.bgpPeers[peer]; peerRIB != nil {
			peerAddr := peerRIB.PeerAddr()
			sourceKeys = append(sourceKeys, r.captureScopedSourceKeysLocked(peerRIB)...)
			peerRIB.Release()
			delete(r.bgpPeers, peer)
			r.purgeUnresolvedByOwner(bestPeer{owner: peer, address: peerAddr})
			purgedPeers = append(purgedPeers, peer)
		}
		r.clearPeerRouteMetadataLocked(peer)
		r.stopGRExpiryLocked(r.grState[peer])
		delete(r.grState, peer)
		writes = append(writes, r.pruneSentSourceLocked(peer, nil)...)
		released++
	}
	r.peerMu.Unlock()
	refused := r.dispatchSentLifecycle(writes)

	r.reconcileBestPathBulk(purgedPeers)
	r.reconcileSourceKeys(sourceKeys)

	aggregates.end() // The settlement below can wait for a slow peer.
	for _, peer := range purgedPeers {
		receipts = append(receipts, r.sourceLeases.receiptsForPeer(peer)...)
	}
	refused = errors.Join(refused, r.settlePurgedSource(active, receipts, release))
	result := map[string]any{"released-peers": released}
	if refused != nil {
		return result, removalUnsettled(refused)
	}
	return result, nil
}

// markStaleCommand handles "request bgp rib mark-stale <peer> <restart-time> [level [family]]".
// Marks peer routes as stale and stores GR metadata. Omitting family preserves
// the peer-wide operator command; GR's LLGR transition supplies its own family.
// RFC 4724 Section 4.2: mark routes stale on GR-capable peer session drop.
func (r *RIBManager) markStaleCommand(args []string) (string, any, error) {
	if len(args) < 2 {
		return statusError, "", errMarkStaleRequiresPeerRestartTime
	}

	peerAddr, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("mark-stale: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}
	restartSec, err := strconv.ParseUint(args[1], 10, 16)
	if err != nil {
		return statusError, "", fmt.Errorf("invalid restart-time %q: %w", args[1], err)
	}

	// Stale level: plugin-defined, defaults to 1. Level 0 is fresh (not stale)
	// and rejected to prevent accidental unstaling via a "mark-stale" command.
	staleLevel := uint8(1)
	if len(args) >= 3 {
		lvl, lvlErr := strconv.ParseUint(args[2], 10, 8)
		if lvlErr != nil {
			return statusError, "", fmt.Errorf("invalid stale level %q: %w", args[2], lvlErr)
		}
		if lvl == 0 {
			return statusError, "", errStaleLevelMustBe00
		}
		staleLevel = uint8(lvl)
	}
	var selected family.Family
	if len(args) >= 4 {
		fam, ok := parseFamily(args[3])
		if !ok {
			return statusError, "", fmt.Errorf("mark-stale: unknown family %q", args[3])
		}
		selected = fam
	}

	r.peerMu.Lock()
	if r.stopping {
		r.peerMu.Unlock()
		return statusError, nil, errRIBStopped
	}
	defer r.reconcileFlowSpecs()
	owners := r.sourceOwnersAtAddressLocked(peerAddr)
	defer func() {
		for _, owner := range owners {
			r.reelectAdvertiseStale(owner, selected)
		}
	}()
	defer r.peerMu.Unlock()

	marked := 0
	for _, owner := range owners {
		peerRIB := r.bgpPeers[owner]
		if peerRIB != nil {
			if selected == (family.Family{}) {
				peerRIB.MarkAllStale(staleLevel)
				marked += peerRIB.StaleCount()
			} else {
				peerRIB.ModifyFamilyAll(selected, func(entry *storage.RouteEntry) {
					entry.StaleLevel = staleLevel
					marked++
				})
			}
		}

		// RFC 9494: Propagate stale level to ribOut routes sourced from the restarting peer.
		// Only routes originally received from peerAddr are marked; routes from other
		// peers are left fresh. During LLGR readvertisement, sendRoutes carries
		// meta["stale"] through ForwardUpdate to egress filters.
		// SourcePeer belongs to each destination's advertisement, so two destinations
		// may retain the same native key from different source peers independently.
		r.ribOut.UpdateAll(selected, func(_ uint64, _ family.Family, _ ribOutKey, entry *ribOutEntry) (bool, bool) {
			if entry.SourceOwner != owner {
				return false, false
			}
			entry.StaleLevel = staleLevel
			return true, false
		})
		// A route export policy withholds has no sent copy, and its restore owes
		// the same level.
		r.markPendingOwnerStaleLocked(owner, selected, staleLevel)

		// Cancel existing expiry timer if consecutive restart.
		r.stopGRExpiryLocked(r.grState[owner])

		// Store GR state for status display and conditionally start expiry timer.
		// An operator mark with zero Restart Time arms no timer. The GR plugin
		// uses the source command, which carries each LLGR family's deadline.
		now := time.Now()
		restartTime := uint16(restartSec)
		state := &peerGRState{
			StaleAt:     now,
			RestartTime: restartTime,
			ExpiresAt:   now.Add(time.Duration(restartTime) * time.Second),
		}
		if restartTime > 0 {
			expiryDuration := time.Duration(restartTime)*time.Second + grTimerMargin
			r.startGRExpiryLocked(state, expiryDuration, func() {
				r.autoExpireStale(owner, state)
			})
		}
		r.grState[owner] = state
	}

	logger().Debug("mark-stale", "peer", peerAddr, "marked", marked, "restart-time", uint16(restartSec))

	return statusDone, map[string]any{"marked": marked}, nil
}

// purgeStaleCommand handles "request bgp rib purge-stale <peer> [family [level]]",
// the operator's purge. It leaves a restart cycle that bgp-gr opened to bgp-gr
// (endOperatorCycleLocked).
func (r *RIBManager) purgeStaleCommand(args []string) (string, any, error) {
	return r.purgeStaleRoutes(args, r.endOperatorCycleLocked)
}

// purgeStaleRoutes deletes only stale routes, optionally for a specific family, and
// optionally only those at a stale level or above it. After the deletion it calls
// endCycle for each owner at the address, with peerMu held and with the family of
// args, or nil for every family. endCycle decides whether the restart cycle ends.
// RFC 4724 Section 4.2: purge stale routes on EOR receipt or timer expiry.
// Args: [0]=peer address, [1]=optional family (e.g., "ipv4/unicast"),
// [2]=optional lowest stale level to purge.
func (r *RIBManager) purgeStaleRoutes(args []string, endCycle func(owner uint64, selected *family.Family)) (string, any, error) {
	if len(args) < 1 {
		return statusError, "", errPurgeStaleRequiresPeer
	}

	peerAddr, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("purge-stale: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}
	// An absent second argument purges every family the peer holds. A present
	// one is resolved here, before the lock: a name no family carries used to
	// fall through the loop below and report success over nothing purged, so
	// the operator was told the stale routes were gone.
	familyFilter := ""
	var selected *family.Family
	if len(args) >= 2 {
		familyFilter = args[1]
		fam, ok := parseFamily(familyFilter)
		if !ok {
			return statusError, "", fmt.Errorf("purge-stale: unknown family %q", familyFilter)
		}
		selected = &fam
	}
	// The engine names a level when only the retention at that level is over: a
	// route below it is still in its ordinary restart time.
	lowest := storage.StaleLevelFresh + 1
	if len(args) >= 3 {
		level, levelErr := strconv.ParseUint(args[2], 10, 8)
		if levelErr != nil {
			return statusError, "", fmt.Errorf("purge-stale: invalid stale level %q: %w", args[2], levelErr)
		}
		if level == 0 {
			return statusError, "", errStaleLevelMustBe00
		}
		lowest = uint8(level)
	}

	// Capture old selected destinations before input removal can erase an
	// unsent winner. No publication or peer lock is held across settlement.
	receipts := r.sourceLeases.receiptsAtAddress(peerAddr)
	active, err := r.selectedDispatch.sourceDestinations(receipts)
	if err != nil {
		return statusError, nil, purgeStaleRefused(peerAddr, err)
	}
	release := r.sourceLeases.holdSourceOutput(receipts, active)
	defer release()
	aggregates := r.beginAggregatePurge()
	defer aggregates.end()
	// peerMu protects sent inventory and GR state. Received INSERT runs outside
	// that lock, so selection and deletion share the PeerRIB storage lock.
	r.peerMu.Lock()

	purged := 0
	owners := r.sourceOwnersAtAddressLocked(peerAddr)

	type staleNLRI struct {
		fam     family.Family
		nlri    []byte
		addPath bool
	}
	var affected []staleNLRI
	var writes []sentLifecycleWrite
	for _, owner := range owners {
		var removed removedReceivedOwners
		peerRIB := r.bgpPeers[owner]
		if peerRIB != nil {
			for _, fam := range physicalSourceFamilies(peerRIB, selected) {
				purged += peerRIB.RemoveFamilyMatching(fam, func(entry storage.RouteEntry) bool {
					return entry.StaleLevel >= lowest
				}, func(raw []byte, message uint64, addPath bool) {
					affected = append(affected, staleNLRI{fam: fam, nlri: raw, addPath: addPath})
					removed.add(fam, raw, addPath, message)
				})
			}
		}
		endCycle(owner, selected)
		writes = append(writes, r.withdrawRemovedSentLocked(owner, removed)...)
	}
	r.peerMu.Unlock()
	refused := r.dispatchSentLifecycle(writes)
	for _, owner := range owners {
		receipts = append(receipts, r.sourceLeases.receiptsForPeer(owner)...)
	}

	batch := r.beginForkedBatch()
	defer batch.end()
	for _, a := range affected {
		change, ok := r.checkBestPathChange(a.fam, a.nlri, a.addPath, nil)
		if ok {
			r.publishElected([]bestChangeEntry{change}, a.fam)
		}
	}
	batch.end()
	aggregates.end() // The settlement below can wait for a slow peer.
	refused = errors.Join(refused, r.settlePurgedSource(active, receipts, release))
	if refused != nil {
		return statusError, nil, purgeStaleRefused(peerAddr, refused)
	}

	logger().Debug("purge-stale", "peer", peerAddr, "purged", purged, "family", familyFilter)

	return statusDone, map[string]any{"purged": purged}, nil
}

// purgeStaleRefused is purge-stale's error when a destination refused the
// withdrawal of a purged path. The paths are already gone from the RIB, so
// running the purge again withdraws nothing: the destination keeps them until
// its session restarts. The reactor's source-policy purge (purgeRetained)
// reports this error, so an import change is never answered as applied while
// a destination still advertises a retained path the new policy rejects.
func purgeStaleRefused(peer netip.Addr, refused error) error {
	return fmt.Errorf("purge-stale removed the retained paths of peer %s, but a destination refused their withdrawal "+
		"and still advertises them until its session restarts: %w; each destination's bus filter must allow "+
		"`bgp:update` from this RIB endpoint", peer, refused)
}

// bestPathStatus returns summary statistics about the best-path computation:
// the peers holding an Adj-RIB-In, and the routes they hold, of the one family
// scope names or of every family. A line narrowed by anything else is counted
// by walking the routes it selects (statusPipeline).
func (r *RIBManager) bestPathStatus(scope statusFamilyScope) any {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	routesOf := func(peerRIB *storage.PeerRIB) int {
		if scope.scoped {
			return peerRIB.FamilyLen(scope.fam)
		}
		return peerRIB.Len()
	}
	totalPeers := 0
	totalRoutes := 0
	for _, peerRIB := range r.bgpPeers {
		totalPeers++
		totalRoutes += routesOf(peerRIB)
	}
	for _, protoPeers := range r.ribInPool {
		for _, peerRIB := range protoPeers {
			totalPeers++
			totalRoutes += routesOf(peerRIB)
		}
	}

	return map[string]any{
		jsonKeyRunning:   true,
		"peers-with-rib": totalPeers,
		"total-routes":   totalRoutes,
	}
}

// gatherCandidatesLocked collects best-path candidates for the route nlriBytes
// names, across all peers, where nlriBytes leads with the sender's 4-byte path
// identifier under addPath (RFC 7911 Section 3). The NLRI is read as an
// announcement: a caller holding a withdrawal's NLRI keys it itself
// (routeIdentity) and calls gatherKeyCandidatesLocked. Caller MUST hold
// peerMu.RLock while gathering peer metadata. The returned snapshots remain
// readable after that lock is released; the caller MUST releaseCandidates
// after its last borrowed-handle read. Elections take their bestPrev shard
// before this peer read admission.
//
// A CIDR family is gathered by PREFIX, and every other family by its route
// key, the NLRI without its path identifier, over every path of every peer in
// either case, so the path identifier never partitions the election.
func (r *RIBManager) gatherCandidatesLocked(fam family.Family, nlriBytes []byte, addPath bool) []*Candidate {
	return r.gatherCandidatesForLocked(fam, nlriBytes, addPath, candidateAdmissionForwarding)
}

// gatherCandidatesForLocked collects best-path candidates for nlriBytes under
// the named admission purpose. Caller MUST hold peerMu.RLock and later call
// releaseCandidates.
func (r *RIBManager) gatherCandidatesForLocked(fam family.Family, nlriBytes []byte, addPath bool, admission candidateAdmission) []*Candidate {
	if !storage.IsCIDRFamily(fam) {
		var scratch [nlrisplit.PrefixKeyScratchSize]byte
		routeKey, ok := routeIdentity(fam, nlriBytes, addPath, false, scratch[:])
		if !ok {
			return nil
		}
		return r.gatherKeyCandidatesForLocked(fam, routeKey, admission)
	}
	_, pfx, ok := parsePrevKey(fam, nlriBytes, addPath)
	if !ok {
		return nil
	}
	return r.gatherPrefixCandidatesForLocked(fam, pfx, admission)
}

// candidateAdmission names the local operation requesting candidate snapshots.
// It is never parsed from peer input or a recovery request. Callers MUST select
// a named purpose; an absent or unknown purpose is an internal programming bug.
type candidateAdmission uint8

const (
	candidateAdmissionUnspecified candidateAdmission = iota
	candidateAdmissionForwarding
	candidateAdmissionRecovery
	candidateAdmissionInspect
)

// requiresResolution distinguishes forwarding-eligible selection (both live
// elections and read-only best-path inspection) from the existing source-owned
// wire-recovery query. Its callers MUST pass a named purpose, rather than infer
// a purpose from peer or transport flags.
func (admission candidateAdmission) requiresResolution() bool {
	switch admission {
	case candidateAdmissionForwarding, candidateAdmissionInspect:
		return true
	case candidateAdmissionRecovery:
		return false
	case candidateAdmissionUnspecified:
		panic("BUG: candidate gather admission is unspecified")
	default:
		panic("BUG: invalid candidate gather admission")
	}
}

// recordsSideEffects reports whether gathering candidates mutates exclusion
// metrics and runtime doctor tracking. Only live forwarding elections record
// side effects; read-only inspection and wire recovery do not.
func (admission candidateAdmission) recordsSideEffects() bool {
	switch admission {
	case candidateAdmissionForwarding:
		return true
	case candidateAdmissionRecovery, candidateAdmissionInspect:
		return false
	case candidateAdmissionUnspecified:
		panic("BUG: candidate gather admission is unspecified")
	default:
		panic("BUG: invalid candidate gather admission")
	}
}

// gatherPrefixCandidatesLocked requests the ordinary forwarding election.
// The caller MUST hold peerMu.RLock and later call releaseCandidates.
func (r *RIBManager) gatherPrefixCandidatesLocked(fam family.Family, pfx netip.Prefix) []*Candidate {
	// RFC 7911 Section 2 and RFC 8277 Section 3.1: compare all paths of the prefix.
	return r.gatherPrefixCandidatesForLocked(fam, pfx, candidateAdmissionForwarding)
}

// gatherPrefixCandidatesForLocked collects every stored path of pfx from every
// peer. Caller MUST hold r.peerMu.RLock and later call releaseCandidates.
//
// RFC 7911 Section 2: "a particular path for an address prefix can be
// identified by the combination of the address prefix and the Path
// Identifier". The identifier names a path; it does not make a second prefix.
//
// RFC 8277 Section 3.1: "the two UPDATEs are received on the same session,
// add-paths is used on that session, and the NLRIs of the two UPDATEs have
// different path identifiers. These two routes MUST be considered to be
// comparable, even if they specify different labels." So the paths one
// ADD-PATH session holds for a prefix are candidates of ONE selection.
//
// Each peer is asked by prefix, never with another session's wire key: a key
// framed for ADD-PATH reads as a different prefix in a peer stored without it.
func (r *RIBManager) gatherPrefixCandidatesForLocked(fam family.Family, pfx netip.Prefix, admission candidateAdmission) []*Candidate {
	requiresResolution := admission.requiresResolution()
	recordSideEffects := admission.recordsSideEffects()
	var candidates []*Candidate
	// Stack-backed: most prefixes have at most a few excluded paths across peers,
	// so keeping unresolved on the stack avoids heap churn on unreachable routes.
	var unresolvedBuf [4]unresolvedCandidate
	unresolved := unresolvedBuf[:0]
	var unresolvedSRv6 []unresolvedCandidate
	var selfExcluded []unresolvedCandidate
	// Loaded ONCE, so every candidate for this prefix is judged against the same
	// set of this speaker's own addresses (rib_self_nexthop.go). A per-candidate
	// load could straddle a session change and admit one route while excluding
	// its equal.
	selfNextHops := r.selfNextHops.Load()
	// Stack-backed: a prefix carries one to a few paths per peer, so the common
	// case appends without allocating. A peer with more paths grows it once.
	var pathsArray [4]storage.PrefixPath
	// Populated on the stack so candidates rejected by next-hop or SRv6 SID
	// admission never heap-allocate a Candidate.
	var scratch Candidate
	// One receive-gate question per admitted path, asked for the whole
	// selection at once: a gate owner in another process answers one command.
	var gate *candidateGate
	if ribevents.ValidationEnabled() {
		gate = acquireCandidateGate()
		defer releaseCandidateGate(gate)
	}
	for owner, peerRIB := range r.bgpPeers {
		peer, known := r.peerAddressLocked(owner)
		if !known {
			continue
		}
		paths, peerAddPath := peerRIB.AppendPrefixPathsRetained(fam, pfx, pathsArray[:0])
		if len(paths) == 0 {
			if recordSideEffects {
				if r.hasAnyUnresolvedOverflow() {
					if peerRIB.Len() == 0 {
						r.purgeUnresolvedByOwner(bestPeer{owner: owner, address: peerRIB.PeerAddr()})
					}
				}
			}
			continue
		}
		for i := range paths {
			path := &paths[i]
			admitted, selfNH := r.candidateAdmittedWithSelf(fam, peerRIB, path.Entry, selfNextHops)
			if !admitted {
				if recordSideEffects && selfNH.IsValid() {
					// Leave displayPrefix empty; reconcilePrefixRoute formats
					// pfx lazily only when the entry is tracked within the cap.
					selfExcluded = append(selfExcluded, unresolvedCandidate{
						owner:    owner,
						peerAddr: peerRIB.PeerAddr(),
						pathID:   path.PathID,
						addPath:  peerAddPath,
						nextHop:  selfNH,
					})
				}
				path.Release()
				continue
			}
			r.extractCandidateInto(&scratch, fam, owner, peer, peerRIB.PeerAddr(), path.Entry)
			scratch.PathID = path.PathID
			scratch.AddPath = peerAddPath
			scratch.entry, scratch.labelHandle = path.Entry, path.Labels
			if requiresResolution {
				// RFC 4271 Section 9.1.2: forwarding feasibility precedes ranking.
				if resolved, looped := r.candidateNextHopResolved(fam, pfx, &scratch); !resolved {
					if recordSideEffects {
						unresolved = append(unresolved, unresolvedCandidate{
							owner:    owner,
							peerAddr: peerRIB.PeerAddr(),
							pathID:   path.PathID,
							addPath:  peerAddPath,
							nextHop:  entryNextHopAddr(fam, path.Entry),
							looped:   looped,
						})
					}
					path.Release()
					continue
				}
				// RFC 9252 Sections 5 and 6: SRv6 Service SID resolvability precedes ranking.
				if sid, resolved, looped := r.candidateSRv6SIDResolved(fam, pfx, nil, &scratch); !resolved {
					if recordSideEffects {
						r.incSRv6UnresolvableExclusions(fam)
						unresolvedSRv6 = append(unresolvedSRv6, unresolvedCandidate{
							owner:    owner,
							peerAddr: peerRIB.PeerAddr(),
							pathID:   path.PathID,
							addPath:  peerAddPath,
							nextHop:  sid,
							looped:   looped,
						})
					}
					path.Release()
					continue
				}
			}
			accepted := scratch
			candidates = append(candidates, &accepted)
			if gate != nil {
				gate.queries = append(gate.queries, ribevents.EligibilityQuery{
					Route: ribevents.ValidationRoute{NetworkInstance: r.networkInstance, Peer: peer, PeerOwner: path.Entry.SourcePeerOwner(), ConnectionID: path.Entry.SourceConnectionID(), Family: fam, Prefix: pfx, PathID: path.PathID},
					MsgID: path.Entry.MsgID,
				})
			}
		}
	}
	if gate != nil {
		candidates = gate.filter(candidates)
	}
	if requiresResolution {
		if len(r.ribInPool[bgpProtocolID]) > 0 {
			var manualUnresolved, manualSRv6, manualSelf []unresolvedCandidate
			candidates, manualUnresolved, manualSRv6, manualSelf = r.appendManualCandidatesLocked(candidates, nil, nil, nil, fam, pfx, selfNextHops, admission)
			unresolved = append(unresolved, manualUnresolved...)
			unresolvedSRv6 = append(unresolvedSRv6, manualSRv6...)
			selfExcluded = append(selfExcluded, manualSelf...)
		}
	}
	if r.vrfLeaks != nil && len(r.vrfLeaks.entries) > 0 {
		candidates, unresolved, unresolvedSRv6, selfExcluded = r.gatherLeakedCandidatesLocked(
			fam, pfx, requiresResolution, recordSideEffects, selfNextHops,
			candidates, unresolved, unresolvedSRv6, selfExcluded,
		)
	}
	candidates, unresolved, unresolvedSRv6, selfExcluded = r.gatherVPNImportedCandidatesLocked(
		fam, pfx, requiresResolution, recordSideEffects, selfNextHops,
		candidates, unresolved, unresolvedSRv6, selfExcluded,
	)
	if recordSideEffects {
		// RFC 4271 Section 9.1.2.1: log each path that mutual recursion newly excludes.
		logNextHopLoops(fam, r.unresolvedNextHops.reconcilePrefixRoute(fam, pfx, unresolved))
		logSRv6SIDLoops(fam, r.unresolvedSRv6SIDs.reconcilePrefixRoute(fam, pfx, unresolvedSRv6))
		r.selfExcludedNextHops.reconcilePrefixRoute(fam, pfx, selfExcluded)
	}
	return candidates
}

// gatherKeyCandidatesLocked requests the ordinary forwarding election.
// The caller MUST hold peerMu.RLock and later call releaseCandidates.
func (r *RIBManager) gatherKeyCandidatesLocked(fam family.Family, routeKey []byte) []*Candidate {
	// RFC 7911 Section 2 and RFC 8277 Section 3.1: compare every path of the route.
	return r.gatherKeyCandidatesForLocked(fam, routeKey, candidateAdmissionForwarding)
}

// gatherKeyCandidatesForLocked collects every stored path of the route routeKey
// names from every peer, for a family whose NLRI is no CIDR prefix. routeKey
// is a routeIdentity result: no path identifier and no label. Caller MUST hold
// r.peerMu.RLock and later call releaseCandidates.
//
// RFC 8277 Section 3.1 compares routes "even if they specify different
// labels": two PEs announcing one RD and prefix under different labels are
// paths of ONE route, so the route key never carries the label.
//
// RFC 7911 Section 2 makes the path identifier a name for one path of a route,
// so it does not make a second route: the paths of one ADD-PATH session, and
// the same route from a session without ADD-PATH, are candidates of ONE
// selection. Each peer is asked by the route key, never with the triggering
// session's wire NLRI, whose four path-id octets no other framing matches.
func (r *RIBManager) gatherKeyCandidatesForLocked(fam family.Family, routeKey []byte, admission candidateAdmission) []*Candidate {
	requiresResolution := admission.requiresResolution()
	recordSideEffects := admission.recordsSideEffects()
	var candidates []*Candidate
	var unresolvedBuf [4]unresolvedCandidate
	unresolved := unresolvedBuf[:0]
	var unresolvedSRv6 []unresolvedCandidate
	var selfExcluded []unresolvedCandidate
	selfNextHops := r.selfNextHops.Load()
	// Stack-backed for the same reason gatherPrefixCandidatesLocked's is.
	var pathsArray [4]storage.PrefixPath
	var nlriBuf [opaqueKeyOctetsInline]byte
	var scratch Candidate
	for owner, peerRIB := range r.bgpPeers {
		peer, known := r.peerAddressLocked(owner)
		if !known {
			continue
		}
		paths, peerAddPath := peerRIB.AppendKeyPathsRetained(fam, routeKey, pathsArray[:0])
		if len(paths) == 0 {
			if recordSideEffects {
				if r.hasAnyUnresolvedOverflow() {
					if peerRIB.Len() == 0 {
						r.purgeUnresolvedByOwner(bestPeer{owner: owner, address: peerRIB.PeerAddr()})
					}
				}
			}
			continue
		}
		for i := range paths {
			path := &paths[i]
			// Validation keys a route by the NLRI its own session sent.
			nlri := framedRouteNLRI(nlriBuf[:0], path.Route, path.PathID, peerAddPath)
			if !r.validationEligible(peer, path.Entry.SourcePeerOwner(), path.Entry.SourceConnectionID(), peerRIB, fam, nlri, path.Entry.MsgID) {
				path.Release()
				continue
			}
			admitted, selfNH := r.candidateAdmittedWithSelf(fam, peerRIB, path.Entry, selfNextHops)
			if !admitted {
				if recordSideEffects && selfNH.IsValid() {
					selfExcluded = append(selfExcluded, unresolvedCandidate{
						owner:         owner,
						peerAddr:      peerRIB.PeerAddr(),
						pathID:        path.PathID,
						addPath:       peerAddPath,
						displayPrefix: path.Route,
						nextHop:       selfNH,
					})
				}
				path.Release()
				continue
			}
			// The exact owner selects metadata; the address is observed data.
			r.extractCandidateInto(&scratch, fam, owner, peer, peerRIB.PeerAddr(), path.Entry)
			scratch.PathID = path.PathID
			scratch.AddPath = peerAddPath
			scratch.Route = path.Route
			scratch.entry, scratch.labelHandle = path.Entry, path.Labels
			if requiresResolution {
				// RFC 4271 Section 9.1.2: forwarding feasibility precedes ranking.
				if resolved, looped := r.candidateNextHopResolved(fam, netip.Prefix{}, &scratch); !resolved {
					if recordSideEffects {
						unresolved = append(unresolved, unresolvedCandidate{
							owner:         owner,
							peerAddr:      peerRIB.PeerAddr(),
							pathID:        path.PathID,
							addPath:       peerAddPath,
							displayPrefix: path.Route,
							nextHop:       entryNextHopAddr(fam, path.Entry),
							looped:        looped,
						})
					}
					path.Release()
					continue
				}
				// RFC 9252 Sections 5 and 6: SRv6 Service SID resolvability precedes ranking.
				if sid, resolved, looped := r.candidateSRv6SIDResolved(fam, netip.Prefix{}, nlri, &scratch); !resolved {
					if recordSideEffects {
						r.incSRv6UnresolvableExclusions(fam)
						unresolvedSRv6 = append(unresolvedSRv6, unresolvedCandidate{
							owner:         owner,
							peerAddr:      peerRIB.PeerAddr(),
							pathID:        path.PathID,
							addPath:       peerAddPath,
							displayPrefix: formatNLRIAsPrefix(fam, nlri, peerAddPath),
							nextHop:       sid,
							looped:        looped,
						})
					}
					path.Release()
					continue
				}
			}
			accepted := scratch
			candidates = append(candidates, &accepted)
		}
	}
	if recordSideEffects {
		// RFC 4271 Section 9.1.2.1: log each path that mutual recursion newly excludes.
		logNextHopLoops(fam, r.unresolvedNextHops.reconcileOpaqueRoute(fam, routeKey, unresolved))
		logSRv6SIDLoops(fam, r.unresolvedSRv6SIDs.reconcileOpaqueRoute(fam, routeKey, unresolvedSRv6))
		r.selfExcludedNextHops.reconcileOpaqueRoute(fam, routeKey, selfExcluded)
	}
	return candidates
}

// releaseCandidates returns snapshots acquired by the gather functions. It MUST
// follow each gather or appendManualCandidatesLocked after the caller finishes
// with the snapshots. The extracted scalar values remain available for the
// show-best reason terminal, but no caller may compare or dereference
// ASPathRef after this release.
func releaseCandidates(candidates []*Candidate) {
	for _, c := range candidates {
		c.entry.Release()
		pool.ReleaseLabels(c.labelHandle)
		c.labelHandle = pool.LabelsRef{}
	}
}

// candidateAdmitted reports whether a stored path may enter the decision
// process at all: the RFC 8212 import denial, RFC 9252 Section 7 SRv6, and
// RFC 4271 Section 5.1.3 self NEXT_HOP exclusions, the same for every family.
func (r *RIBManager) candidateAdmitted(fam family.Family, peerRIB *storage.PeerRIB, entry storage.RouteEntry, selfNextHops *[]netip.Addr) bool {
	admitted, _ := r.candidateAdmittedWithSelf(fam, peerRIB, entry, selfNextHops)
	return admitted
}

// candidateAdmissionExclusion evaluates the store-level candidacy exclusions
// in RFC order and returns the single hiddenReason that excluded the path, or
// hiddenReasonNone when admitted. Both the decision process
// (candidateAdmittedWithSelf) and the show row annotator (markHiddenFacts)
// call this one function so the row and the election cannot disagree (C-4).
func (r *RIBManager) candidateAdmissionExclusion(fam family.Family, peerRIB *storage.PeerRIB, entry storage.RouteEntry, selfNextHops *[]netip.Addr) (hiddenReason, netip.Addr) {
	// RFC 8212 Section 3: an applied import denial excludes the path in place.
	if peerRIB != nil && !peerRIB.SourcePolicyEligible(entry.SourcePolicyEpoch) {
		return hiddenReasonImportPolicyDenied, netip.Addr{}
	}
	// RFC 4364 Section 4.3.1: when a VRF configures route-target allow-ce,
	// CE BGP routes carrying an unauthorized Route Target are excluded from
	// VRF best-path selection and Loc-RIB installation.
	if peerRIB != nil && (fam == family.IPv4Unicast || fam == family.IPv6Unicast) && !r.ceRouteTargetsAllowed(entry) {
		return hiddenReasonImportPolicyDenied, netip.Addr{}
	}
	// RFC 9252 Section 7: "The path having any such Prefix-SID attribute without
	// any valid SRv6 SID information MUST be considered ineligible during the
	// selection of the best path for the corresponding prefix."
	if isSRv6Ineligible(fam, entry) {
		return hiddenReasonSRv6SIDInvalid, netip.Addr{}
	}
	// RFC 4271 Section 5.1.3: "A BGP speaker SHALL NOT install a route with
	// itself as the next hop." A route naming one of this speaker's own
	// addresses tells it to forward through itself, which is a local loop.
	//
	// EXCLUDED FROM THE DECISION PROCESS, not refused at install. Refusing at
	// install would leave the prefix with no route at all whenever the broken
	// path happened to win, even with a sound alternative in the RIB. Removing
	// it from candidacy lets the runner-up win, which is what Section 9.1.2
	// already does with a next hop it cannot resolve, and this is a next hop
	// that resolves to this speaker.
	//
	// Nothing legitimate reaches here with a self next hop. Every candidate is
	// a route another speaker SENT (r.bgpPeers is the Adj-RIB-In), and
	// Section 6.3 calls that address semantically incorrect on arrival. Locally
	// originated routes -- static, connected, redistributed -- never enter this
	// map and so are untouched by this test.
	if selfNextHops != nil && len(*selfNextHops) > 0 {
		if nh := entryNextHopAddr(fam, entry); isSelfNextHop(selfNextHops, nh) {
			return hiddenReasonNextHopSelf, nh
		}
	}
	return hiddenReasonNone, netip.Addr{}
}

// candidateAdmittedWithSelf evaluates candidateAdmissionExclusion and returns
// the excluded self NEXT_HOP address when RFC 4271 Section 5.1.3 rejects the
// path, logging the Section 6.3 warning on the election path.
func (r *RIBManager) candidateAdmittedWithSelf(fam family.Family, peerRIB *storage.PeerRIB, entry storage.RouteEntry, selfNextHops *[]netip.Addr) (bool, netip.Addr) {
	reason, selfNH := r.candidateAdmissionExclusion(fam, peerRIB, entry, selfNextHops)
	if reason == hiddenReasonNone {
		return true, netip.Addr{}
	}
	if reason == hiddenReasonNextHopSelf {
		// RFC 4271 Section 6.3: "the error SHOULD be logged, and the route
		// SHOULD be ignored". A guard that drops a route in silence is how
		// "routes vanish sometimes" gets reported instead of the cause.
		logger().Warn("route excluded from best-path: its next hop is this speaker's own address",
			"code", codeDoctorBGPNextHopSelfExcluded,
			"peer", peerRIB.PeerAddr(), "next-hop", selfNH, "family", fam,
			"rfc", "RFC 4271 Section 5.1.3",
			"action", "route not installed; another path to this prefix is used if one exists",
			"fix", fixShowBGPRIB)
	}
	return false, selfNH
}

// extractCandidate builds a Candidate from the stored attributes of a RouteEntry.
// Extracts attribute values needed for RFC 4271 §9.1.2 comparison.
// owner is the exact containing source store; peerAddr and peerStr are its
// observed address and cached canonical spelling. Passive fixtures can carry
// unrecorded entries: that zero is not promoted into source authority.
func (r *RIBManager) extractCandidate(fam family.Family, owner uint64, peerAddr netip.Addr, peerStr string, entry storage.RouteEntry) *Candidate {
	var c Candidate
	r.extractCandidateInto(&c, fam, owner, peerAddr, peerStr, entry)
	return &c
}

// extractCandidateInto populates dst from the stored attributes of a RouteEntry.
// Populating a caller-owned Candidate avoids a heap allocation when admission
// rejects the candidate before it joins the returned slice.
func (r *RIBManager) extractCandidateInto(dst *Candidate, fam family.Family, owner uint64, peerAddr netip.Addr, peerStr string, entry storage.RouteEntry) {
	*dst = Candidate{
		origin:           candidateOriginFor(entry),
		storeOwner:       owner,
		Family:           fam,
		AcceptOwnEnabled: r.acceptOwn.Load(),
		PeerAddr:         peerStr,
		PeerIP:           peerAddr,
		PeerOwner:        entry.SourcePeerOwner(),
		LocalPref:        100, // RFC 4271 default
		IGPCost:          ^uint64(0),
	}

	// Protocol metadata comes from this exact containing observation. The
	// original entry owner above remains the only source provenance fact.
	if meta := r.peerMeta[owner]; meta != nil {
		dst.PeerASN = meta.PeerASN
		dst.LocalASN = meta.LocalASN
	}

	// The distance to the next hop can wait for an answer of the engine, so it
	// is asked for once the marked read of the route has ended.
	// RFC 7311 Sections 4.1 and 4.2 use the selected family's next hop,
	// including MP_REACH_NLRI, with the received metric kept separate.
	if nextHop := r.readCandidateAttributes(dst, fam, owner, &entry); nextHop.IsValid() {
		if distance := r.igpDistance(nextHop); distance.Resolved {
			dst.IGPCost = distance.Cost
		}
	}
}

// readCandidateAttributes fills dst from the stored attributes of entry, and
// answers with the next hop that entry advertises for fam. It is one marked
// read, so it MUST NOT do anything that can wait.
func (r *RIBManager) readCandidateAttributes(dst *Candidate, fam family.Family, owner uint64, entry *storage.RouteEntry) netip.Addr {
	mark := pool.Mark(attrtable.ReadElection)
	defer mark.End()

	b := entry.Attributes()
	// RFC 7611 Section 3: record ACCEPT_OWN community presence for VPN-IP selection.
	dst.HasAcceptOwn = entryHasAcceptOwn(b)

	if v, ok := b.LocalPref(); ok {
		dst.LocalPref = v
	}

	if entry.HasASPath() {
		dst.ASPathRef = entry.ASPathRef()
		if facts, err := entry.ASPathFacts(); err == nil {
			dst.ASPathLen = facts.Length
			dst.FirstAS = facts.FirstAS
		}
	}

	if origin, ok := b.Origin(); ok {
		dst.Origin = origin
	}

	if v, ok := b.MED(); ok {
		dst.MED = v
	}

	if b.HasOriginatorID() {
		if id, err := b.OriginatorID(); err == nil {
			dst.OriginatorIP = id
		}
	}
	// RFC 4271 Section 9.1.2.2 (f): "prefer the route received from the peer
	// with the lowest BGP Identifier", which RFC 4456 Section 9 (a) replaces
	// with ORIGINATOR_ID when the route carries one. The fallback is therefore
	// the PEER's identifier, RemoteRouterID, and never RouterID: that one is
	// this speaker's own, so every candidate carried it, the step tied on every
	// comparison, and selection fell through to step g).
	if !dst.OriginatorIP.IsValid() {
		if meta := r.peerMeta[owner]; meta != nil && meta.RemoteRouterID != 0 {
			id := meta.RemoteRouterID
			dst.OriginatorIP = netip.AddrFrom4([4]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)})
		}
	}

	// RFC 4456 Section 9: "The CLUSTER_LIST length is zero if a route does not
	// carry the CLUSTER_LIST attribute." Absent leaves the field at its zero
	// value, which is the answer the RFC gives rather than "unknown".
	if b.HasClusterList() {
		// The route carries the attribute, so a failure to read it is a
		// defect of the store rather than a wire condition. Leaving the count at zero would
		// say "no CLUSTER_LIST" and win the step outright, so a value this
		// speaker cannot read saturates and loses it instead.
		dst.ClusterListEntries = clusterListEntriesMax
		if data, err := b.ClusterList(); err == nil {
			dst.ClusterListEntries = clusterListEntries(data)
		}
	}

	// RFC 9494 Section 4.3: "upon receiving a route from that neighbor with the
	// LLGR_STALE community or upon attaching the LLGR_STALE community itself per
	// Section 4.2: * Treat the route as the least preferred in route selection".
	// The level Ze attached is the retention mark StaleLevel; a received
	// LLGR_STALE is ReceivedLLGRStale, kept apart so purge-stale and mark-stale
	// never touch it. Best path sees the higher of the two. The received case
	// binds only "A BGP speaker that has advertised the Long-Lived Graceful
	// Restart Capability to a neighbor", which the GR ingress step checked.
	dst.StaleLevel = storage.AdvertisedStaleLevel(entry.StaleLevel, entry.ReceivedLLGRStale)

	dst.AIGP, dst.HasAIGP = entryAIGP(*entry)
	return entryNextHopAddr(fam, *entry)
}

const (
	kwBoundOwner   = "owner"
	kwBoundSession = "session"
	kwBoundFamily  = "family"

	fixShowRIBStatus      = "ze show rib bgp | status"
	fixRefeedLocalCmd     = "ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>"
	fixRefreshSelectedCmd = "ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>"
)

// boundFamilyRequest carries the validated arguments of the hidden internal
// commands (`request bgp rib refeed-local` and `request bgp rib refresh-selected`):
// `<peer> owner <peer-owner> session <destination-session> family <afi/safi> [prefix <key> ...]`.
type boundFamilyRequest struct {
	peer     netip.Addr
	owner    uint64
	session  uint64
	family   family.Family
	prefixes []advertiseKey
}

// parseBoundFamilyCommand parses `<peer> owner <peer-owner> session <destination-session> family <afi/safi>`.
func parseBoundFamilyCommand(cmdName, fixUsage string, args []string) (boundFamilyRequest, error) {
	refuse := func(detail, why string) (boundFamilyRequest, error) {
		var problem textbuf.Buffer
		problem.Str(cmdName).Str(": ").Str(detail)
		return boundFamilyRequest{}, opererr.New(problem.String(), why, fixUsage)
	}
	const whyGrammar = "Supply a peer IP address followed by owner <nonzero-owner>, session <nonzero-session>, and family <afi/safi>."
	if len(args) != 7 {
		return refuse("expected 7 arguments (<peer> owner <peer-owner> session <destination-session> family <afi/safi>)", whyGrammar)
	}
	peer, err := netip.ParseAddr(args[0])
	if err != nil {
		return refuse("peer address is not a valid IP address", whyGrammar)
	}
	if args[1] != kwBoundOwner {
		return refuse("expected keyword \"owner\" before peer owner", whyGrammar)
	}
	owner, err := strconv.ParseUint(args[2], 10, 64)
	if err != nil {
		return refuse("peer owner must be an unsigned integer", whyGrammar)
	}
	if owner == 0 {
		return refuse("peer owner must be nonzero", whyGrammar)
	}
	if args[3] != kwBoundSession {
		return refuse("expected keyword \"session\" before destination session", whyGrammar)
	}
	session, err := strconv.ParseUint(args[4], 10, 64)
	if err != nil {
		return refuse("destination session must be an unsigned integer", whyGrammar)
	}
	if session == 0 {
		return refuse("destination session must be nonzero", whyGrammar)
	}
	if args[5] != kwBoundFamily {
		return refuse("expected keyword \"family\" before address family", whyGrammar)
	}
	fam, known := family.LookupFamily(args[6])
	if !known {
		var detail textbuf.Buffer
		detail.Str("unknown address family ").Str(args[6])
		return refuse(detail.String(), "The requested address family is not registered.")
	}
	return boundFamilyRequest{
		peer:    peer,
		owner:   owner,
		session: session,
		family:  fam,
	}, nil
}

// parseRefreshSelectedCommand parses `<peer> owner <peer-owner> session <destination-session> family <afi/safi> [prefix <key> ...]`.
func parseRefreshSelectedCommand(args []string) (boundFamilyRequest, error) {
	if len(args) <= 7 {
		return parseBoundFamilyCommand(ribevents.RefreshSelectedCommand, fixRefreshSelectedCmd, args)
	}
	req, err := parseBoundFamilyCommand(ribevents.RefreshSelectedCommand, fixRefreshSelectedCmd, args[:7])
	if err != nil {
		return boundFamilyRequest{}, err
	}
	const whyPrefix = "Supply `prefix <key> [<key> ...]` after `family <afi/safi>`, where each key is a CIDR prefix or hex-encoded native NLRI."
	if args[7] != ribevents.RefreshSelectedPrefixArgument {
		return boundFamilyRequest{}, opererr.New(
			ribevents.RefreshSelectedCommand+": expected keyword \"prefix\" before prefix keys",
			whyPrefix,
			fixRefreshSelectedCmd,
		)
	}
	if len(args) < 9 {
		return boundFamilyRequest{}, opererr.New(
			ribevents.RefreshSelectedCommand+": missing prefix key after \"prefix\"",
			whyPrefix,
			fixRefreshSelectedCmd,
		)
	}
	keys := make([]advertiseKey, 0, len(args)-8)
	for _, token := range args[8:] {
		key, parseErr := parseRefreshSelectedKey(req.family, token)
		if parseErr != nil {
			var problem textbuf.Buffer
			problem.Str(ribevents.RefreshSelectedCommand).Str(": invalid prefix key ").Str(token)
			return boundFamilyRequest{}, opererr.Wrap(parseErr, problem.String(), whyPrefix, fixRefreshSelectedCmd)
		}
		keys = append(keys, key)
	}
	req.prefixes = keys
	return req, nil
}

// parseRefreshSelectedKey parses one prefix key argument for fam: either a
// canonical CIDR prefix for CIDR-keyed families, or hex-encoded native
// advertisement-framed NLRI bytes (matching rpc.SelectedRoute.KeyNLRI).
func parseRefreshSelectedKey(fam family.Family, token string) (advertiseKey, error) {
	if storage.IsCIDRFamily(fam) {
		if pfx, err := netip.ParsePrefix(token); err == nil {
			if fam.AFI == family.AFIIPv4 && pfx.Addr().Is4() {
				return advertiseKey{family: fam, prefix: pfx.Masked()}, nil
			}
			if fam.AFI == family.AFIIPv6 && pfx.Addr().Is6() {
				return advertiseKey{family: fam, prefix: pfx.Masked()}, nil
			}
		}
	}
	raw, err := hex.DecodeString(token)
	if err != nil {
		return advertiseKey{}, errors.New("prefix key must be a valid CIDR prefix or non-empty hex-encoded native NLRI")
	}
	if len(raw) == 0 {
		return advertiseKey{}, errors.New("prefix key must be a valid CIDR prefix or non-empty hex-encoded native NLRI")
	}
	return selectedDispatchKey(fam.String(), raw)
}

// refreshSelectedCommand handles the hidden internal command
// `request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi> [prefix <key> ...]`.
func (r *RIBManager) refreshSelectedCommand(_ string, args []string) (string, any, error) {
	req, err := parseRefreshSelectedCommand(args)
	if err != nil {
		return statusError, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpc.CancellableRequestTimeout)
	defer cancel()
	result, err := r.refreshSelected(ctx, req)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, result, nil
}

// refreshSelected queues a selected refresh for req on the ordinary deciding
// dispatcher and waits for that destination to settle before returning. When
// req.prefixes is non-empty, only those keys are re-offered without BoRR/EoRR, and a
// refresh that waits for the End-of-RIB does not hold the answer (barrierKeys).
func (r *RIBManager) refreshSelected(ctx context.Context, req boundFamilyRequest) (map[string]any, error) {
	if r.selectedDispatch == nil {
		return nil, opererr.New(
			"an ordinary destination has no deciding refresh worker",
			"Selected family refresh requires an active deciding refresh dispatcher.",
			r.advertiseRepair(),
		)
	}
	if !r.currentRefreshSession(req.peer, req.owner, req.session, true) {
		return nil, opererr.New(
			"the captured ordinary destination session is no longer current",
			"Selected refresh must preserve the destination's live captured owner and session.",
			fixShowRIBStatus,
		)
	}
	d := r.selectedDispatch
	var dest *selectedDestination
	var err error
	settle := func() error { return d.barrierDestinations(ctx, []*selectedDestination{dest}) }
	if len(req.prefixes) > 0 {
		settle = func() error { return d.barrierKeys(ctx, dest) }
		dest, err = d.requestPrefixRefreshTarget(req.peer, req.owner, req.session, req.family, req.prefixes)
	} else {
		dest, err = d.requestRefreshTarget(req.peer, req.owner, req.session, req.family)
	}
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"selected family refresh was refused",
			"The deciding dispatcher could not queue a refresh for the captured destination and family.",
			fixShowRIBStatus,
		)
	}
	if err := settle(); err != nil {
		d.mu.Lock()
		fatalErr := d.fatal
		d.mu.Unlock()
		if fatalErr != nil && errors.Is(err, fatalErr) {
			return nil, r.refreshSelectedFatalError(fatalErr)
		}
		return nil, opererr.Wrap(
			err,
			"selected family refresh did not settle",
			"The destination refresh did not finish before the command deadline or its captured session ended.",
			fixShowRIBStatus,
		)
	}
	if len(req.prefixes) == 0 {
		if _, unrecorded := d.unrecordedRefresh(dest, []family.Family{req.family}); unrecorded {
			failure := newRefreshFailure(req.peer, req.family, errSentRoutesUnrecorded)
			return nil, opererr.Wrap(
				failure,
				"selected family refresh ended without its end marker (EoRR)",
				"A route that was sent before the refresh was not recorded in time, so the neighbor keeps the routes it was not sent again.",
				failure.repair(r.networkInstance),
			)
		}
	}
	return map[string]any{
		rowKeyPeer:     req.peer.String(),
		kwBoundOwner:   req.owner,
		kwBoundSession: req.session,
		rowKeyFamily:   req.family.String(),
		"settled":      true,
	}, nil
}

func (r *RIBManager) refreshSelectedFatalError(fatalErr error) error {
	return opererr.Wrap(
		fatalErr,
		"the selected refresh dispatcher failed fatally",
		"The dispatcher stopped deciding output for every destination, so no refresh can settle.",
		r.advertiseRepair(),
	)
}

// refeedLocalCommand handles the hidden internal command
// `request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>`.
func (r *RIBManager) refeedLocalCommand(_ string, args []string) (string, any, error) {
	req, err := parseBoundFamilyCommand(ribevents.RefeedLocalCommand, fixRefeedLocalCmd, args)
	if err != nil {
		return statusError, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpc.CancellableRequestTimeout)
	defer cancel()
	result, err := r.refeedLocal(ctx, req, r.defaultReplaySend())
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, result, nil
}

// clearOutFamilyArg reads the words of `clear bgp rib out` after its selector:
// none, for every family, or `family <afi/safi>`. The family leaf of the
// command model is keyword-only (ze-rib-cmd.yang), so the dispatcher hands the
// plugin the family after its keyword, as the forwarder of
// bgp/plugins/cmd/rib sends it. Any other words are refused: dropping them
// would replay every family for an operator who named one.
func clearOutFamilyArg(words []string) (string, error) {
	if len(words) == 0 {
		return "", nil
	}
	if len(words) != 2 {
		return "", errBgpRibClearOutFamilyGrammar
	}
	if words[0] != kwBoundFamily {
		return "", errBgpRibClearOutFamilyGrammar
	}
	return words[1], nil
}
