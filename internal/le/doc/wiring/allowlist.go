// Design: docs/architecture/core-design.md -- the reviewed wiring exceptions
// Overview: wiring.go -- the check this list exempts symbols from
//
// allowlist.go holds the exported symbols that are deliberately API surface
// with no production caller, and the typed event topics deliberately emitted
// with no subscriber in this tree. Keep it small. Every entry names the path
// and the symbol exactly, and says why the exemption is real rather than
// convenient.

package docwiring

import "sort"

// The files that contribute several exempt symbols each, named once so a
// rename edits one line rather than four.
const (
	grpcServer      = "internal/component/api/grpc/server.go"
	goldenNames     = "internal/test/golden/names.go"
	goldenResponse  = "internal/test/golden/response.go"
	goldenRoutes    = "internal/test/golden/routes.go"
	goldenPortcheck = "internal/test/golden/portcheck.go"
	templcheck      = "internal/test/templcheck/templcheck.go"
	rsvpteEvents    = "internal/plugins/rsvpte/events.go"
	isisEvents      = "internal/plugins/isis/events.go"
	l2tpEvents      = "internal/component/l2tp/events/events.go"
)

// allowKey identifies one exempt declaration.
type allowKey struct {
	Path string
	Name string
}

// wiringAllowlist are the reviewed exceptions.
var wiringAllowlist = map[allowKey]bool{
	// Cross-package test API: plugins (bgp/plugins/role, say) look up their
	// registered attr-mod handler in their own tests.
	{Path: "internal/component/bgp/filterapi/filterapi.go", Name: "AttrModHandlerFor"}: true,

	// Cross-package test API: the push check's own tests (internal/le/push) read
	// a written record back and compare the commit HEAD named when the check
	// ended. Production prints that commit inside the record package (Line).
	{Path: "internal/le/push/record/record.go", Name: "EndCommit"}: true,

	// The repair of a torn primary partition table. Its caller is the reinstall
	// path of plan/post-release/features/spec-appliance-perm-kept-on-reinstall.md
	// ("the writer's steps 2 to 4"), which removes this entry when it lands.
	// Until then no installer calls it, and Grow refuses a torn primary.
	{Path: "internal/core/gptdisk/grow.go", Name: "RewritePrimaryFromBackup"}: true,

	// The writer of a placed image. Its caller is the installer of
	// plan/post-release/features/spec-onie-3-installer.md ("Placement and the
	// run"), which removes this entry when it lands. Until then only the
	// package's own tests write an image with it.
	{Path: "internal/core/gptdisk/place.go", Name: "Perform"}: true,

	// The plan of an update in place, and the two repairs of a partition table
	// that a plan's record names. Their caller is the updater of
	// plan/post-release/features/spec-onie-4-update-in-place.md, which removes
	// these entries when it lands.
	{Path: "internal/core/gptdisk/place.go", Name: "UpdatePlan"}:                   true,
	{Path: "internal/core/gptdisk/place.go", Name: "TableWritePrimaryFromBackup"}:  true,
	{Path: "internal/core/gptdisk/place.go", Name: "TableWriteFinishIntermediate"}: true,

	// The first sector the gokrazy packer gives a boot partition. Its caller is
	// the shift of plan/post-release/features/spec-onie-2-relative-partitions.md
	// ("Run"), which removes this entry when it lands. Until then only the test
	// that compares it with the vendored packer reads it.
	{Path: "internal/core/bootcode/bootcode.go", Name: "PackerBootStartLBA"}: true,

	// The sibling-collision rule needs sibling token names at one tree level.
	// Only the static grammar gate sees the complete YANG command tree.
	// Per-command registration cannot see siblings. This gate-only function has
	// no production caller, and hasProductionReference ignores gate callers.
	{Path: "internal/component/command/grammar/checker.go", Name: "CheckSiblings"}: true,

	// Cross-package test seam: cliio keeps stdin and stdout in unexported
	// package variables. Tests in the command, mrt, analyze, and doctor packages
	// inject memory streams for the "-" path. A one-shot ze uses os.Stdin and
	// os.Stdout.
	{Path: "internal/core/cliio/cliio.go", Name: "SwapStreams"}: true,

	// Cross-package test seam: the terminal gate of every WholeTree action is an
	// unexported package variable in leaction. Tests in the verify and
	// verify/evidence packages run with no terminal and replace it to drive a
	// gated verb. Production reaches the gate only through Area.admit, and no
	// keyword, flag or environment variable reaches the seam.
	{Path: "internal/le/le/action/leaction.go", Name: "SetWholeTreeAdmission"}: true,

	// Audit has the same shape as CheckSiblings. The config claim audit compares
	// the complete config schema with the complete claim union. Only a gate that
	// links the plugin composition root can assemble both. AuditConfigured is
	// the daemon entry point that the doctor check calls.
	{Path: "internal/component/config/claims/claims.go", Name: "Audit"}: true,

	// grpc-go invokes these methods through stats.Handler. The concrete handler
	// is installed in NewGRPCServer, so no production source names the methods.
	{Path: grpcServer, Name: "TagRPC"}:     true,
	{Path: grpcServer, Name: "HandleRPC"}:  true,
	{Path: grpcServer, Name: "TagConn"}:    true,
	{Path: grpcServer, Name: "HandleConn"}: true,

	// internal/test/golden is the golden-capture harness. Tests in the web and
	// lg packages call it, so its entry points must be exported. The package has
	// no production caller or production code. The web golden gate is its only
	// consumer.
	{Path: goldenNames, Name: "AssertCoversDir"}:          true,
	{Path: goldenNames, Name: "AssertCoversNames"}:        true,
	{Path: goldenNames, Name: "AssertUniqueNames"}:        true,
	{Path: goldenResponse, Name: "VersionHeader"}:         true,
	{Path: goldenRoutes, Name: "RoutePatterns"}:           true,
	{Path: goldenRoutes, Name: "RepoFile"}:                true,
	{Path: goldenResponse, Name: "AssertResponseHasBody"}: true,

	// The templ port-fidelity comparison. It reads the pre-port fixtures out of
	// git at a named revision and compares them against the ones on disk. Its
	// callers are one test in each ported package.
	{Path: goldenPortcheck, Name: "AssertPortFidelity"}: true,
	{Path: goldenPortcheck, Name: "PortRef"}:            true,
	{Path: goldenPortcheck, Name: "PortResponse"}:       true,

	// internal/test/templcheck reads a package's generated templ components. It
	// refuses parameters whose field names the compiler cannot check.
	//
	// internal/test/markupcheck reads a package's CAPTURED pages. It reports htmx
	// attributes whose assets are absent from that page's head. Tests in the
	// capturing package call each tool. Each report returns findings instead of
	// taking testing.T, so the package that owns the fixtures sets the floor.
	// Neither tool has a production caller.
	{Path: "internal/test/markupcheck/head.go", Name: "HeadCoverageFindings"}: true,
	{Path: templcheck, Name: "Report"}:                                        true,
	{Path: templcheck, Name: "AssertTyped"}:                                   true,

	// The emit-without-subscribe check (wiring_emit.go) reads the entries below.
	// Each names a typed topic handle by the file and the variable that
	// declares it. Each topic is a protocol notice published for any bus
	// participant to receive, an external plugin process included: a plugin's
	// through its send declarations (its MessageSendDecl list), the L2TP
	// subsystem's as an engine emit. No plugin in this tree receives it, and no
	// feature of Ze waits on it.
	//
	// LDP label bindings: ldpSends (internal/plugins/ldp/register.go).
	{Path: "internal/plugins/ldp/events.go", Name: "LabelBind"}: true,
	// RSVP-TE LSP state and path errors: rsvpteSends, and "the ingress
	// publishes a local path-error event" (docs/guide/rsvp-te.md).
	{Path: rsvpteEvents, Name: "LSPUp"}:   true,
	{Path: rsvpteEvents, Name: "LSPDown"}: true,
	{Path: rsvpteEvents, Name: "PathErr"}: true,
	// VRRP state changes: vrrpSends, and the state-change events of
	// docs/guide/vrrp.md.
	{Path: "internal/plugins/vrrp/telemetry.go", Name: "stateChangeEvent"}: true,
	// IS-IS LSDB changes: "Every LSDB change is published as an lsp-change
	// event" (docs/architecture/isis/isis-6-lsdb.md).
	{Path: isisEvents, Name: "LSPChange"}: true,
	// IS-IS adjacency state: isisSends (internal/plugins/isis/register.go),
	// and "The session-up, session-down and lsp-change events are how other
	// plugins learn of IS-IS adjacency and database changes"
	// (docs/architecture/isis/isis-4-component-config.md, its backticks
	// dropped here). IS-IS itself acts on an adjacency change through the
	// circuit's own transition hook (flooding_wiring.go), not the bus.
	{Path: isisEvents, Name: "SessionUp"}:   true,
	{Path: isisEvents, Name: "SessionDown"}: true,
	// OSPF key-chain exhaustion: ospfSends, and the last-key-expiration event
	// of docs/guide/ospf.md (RFC 5709 Section 3.2).
	{Path: "internal/plugins/ospf/events.go", Name: "LastKeyExpiration"}: true,

	// L2TP tunnel state. The L2TP subsystem is no plugin and declares no sends:
	// its reactor emits these on the engine bus with no sender and no peer
	// address, and deliverEventCaptured (internal/component/plugin/server/
	// dispatch.go) hands such an event to every plugin process subscribed to
	// it, an external one included, which subscribes through
	// SubscribeEventsInput's namespace (docs/architecture/api/process-protocol.md,
	// "Subscription Namespace") or a "*" over the l2tp namespace. The guide
	// says a dead peer's tunnel is torn down with "(l2tp, tunnel-down) emitted
	// with reason keepalive-timeout" (docs/guide/l2tp.md, its backticks
	// dropped here), and the reader contract of both events is
	// docs/architecture/l2tp/subscriber-session-model.md.
	{Path: l2tpEvents, Name: "TunnelUp"}:   true,
	{Path: l2tpEvents, Name: "TunnelDown"}: true,
}

// Allowlist answers every exempt declaration, sorted by path and then by name.
// It is derived from the table above so the migration's comparison against the
// Python half's set reads the list the check itself uses.
func Allowlist() []Symbol {
	out := make([]Symbol, 0, len(wiringAllowlist))
	for key := range wiringAllowlist {
		out = append(out, Symbol{Path: key.Path, Name: key.Name})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Name < out[j].Name
	})
	return out
}
