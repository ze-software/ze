// Design: docs/architecture/api/ipc_protocol.md — plugin RPC types
// Design: docs/architecture/api/commands.md — PipeDecl and the pipe list of execute-command
// RFC: standards/rfc/short/rfc7911.md — ADD-PATH; Section 3 is the NLRIFraming contract below
// Related: message.go — RPC wire message types
// Related: peer_ready.go — the question FilterDecl.PeersWait asks for
//
// Package rpc defines the canonical wire-format types for the ze plugin RPC protocol.
//
// Both the engine (internal/plugin) and the SDK (pkg/plugin/sdk) import these types
// to ensure a single source of truth for the RPC message structures.
//
// RPCs are multiplexed over a single bidirectional connection via MuxConn:
//   - Plugin-initiated: declare-registration, declare-capabilities, ready,
//     update-route, dispatch-command, emit-event, subscribe/unsubscribe-events,
//     decode/encode-nlri, decode-mp-reach, decode-mp-unreach, decode-update
//   - Engine-initiated: configure, share-registry, deliver-event,
//     decode/encode-nlri, execute-command, bye
package rpc

import (
	"encoding/json"
	"iter"
	"time"
)

// Status constants for plugin API responses.
// Defined here so both internal code and pkg/plugin/sdk can use them.
const (
	StatusDone  = "done"
	StatusError = "error"
	StatusOK    = "ok"
	// StatusWarning is a command that completed and states a warning: a
	// route accepted and sent to no peer. The answer's terminator spells it
	// AnswerKindWarning, so a socket consumer reads what an in-process one does.
	StatusWarning = "warning"
)

// Record is one row of an answer as BYTES: a row that has arrived, a row the
// encoder is holding, or the document a short walk collapsed to. Exactly one of
// Item and Fault is set: Item is a row the command produced, Fault is a row the
// command rejected while the walk continued. Both hold JSON, so a consumer that
// forwards a record parses nothing.
//
// A producer MUST NOT write over the bytes of a record it has yielded. A
// consumer of this shape holds the record past the yield that carried it, so a
// generator that refilled one scratch buffer for every row would see the
// records already held change under it.
//
// It is what a row IS once somebody must keep it. A row on its way to the wire
// is a Row instead, which appends into the encoder's buffer and is never kept,
// and HeldRecords is the one hop between the two.
type Record struct {
	Item  json.RawMessage
	Fault json.RawMessage
}

// Row is one row of an answer as the bytes it APPENDS, rather than as the bytes
// it allocates. AppendTo appends the row's JSON to buf and returns the extended
// slice, which is the buffer-ownership shape Ze uses wherever a value reaches a
// wire: the caller owns the buffer and the row writes into it
// (ai/rules/performance.md).
//
// A row type that returned a fresh []byte for each row would put one allocation
// on every row of every walk, and no later work takes it back off. That is the
// single reason this is an appender and not a []byte.
//
// AppendTo MUST append one valid JSON value, and MUST NOT write over the bytes
// already in buf: those are the lines and the rows written before it.
//
// The encoder appends the row before the yield that carried it returns, and
// keeps no reference to the Row afterwards, so a producer MAY hand back one Row
// value for every row of a walk and refill it in place (R-2 of
// spec-record-answers-3-zero-alloc). A CONSUMER that must keep a row takes the
// bytes through HeldRecords instead.
type Row interface {
	AppendTo(buf []byte) []byte
}

// RowRecord is one line of an answer's body as its producer states it: exactly
// one of Item and Fault is set, for the same two meanings Record carries. It is
// what a walk yields, and Record is what that row becomes once the encoder has
// appended it.
//
// The two shapes exist because a row is written once and held rarely. The
// answer writer appends each row into a buffer it owns and writes the line, so
// a streamed row costs no allocation at all (AC-1 of
// spec-record-answers-3-zero-alloc), while a consumer that keeps records past
// the walk needs bytes of their own.
type RowRecord struct {
	Item  Row
	Fault Row
}

// RawRow is a Row whose bytes already exist: a record read off the wire and
// forwarded, a payload a producer marshaled for itself, or a row a test states
// literally. AppendTo copies them into the encoder's buffer, which is the copy
// a record line has always made.
//
// A producer that forwards many rows SHOULD hold ONE RawRow and hand its
// ADDRESS to every RowRecord, refilling it for each row. A pointer travels in
// an interface without an allocation where the slice header itself would need
// one, and the Row contract allows the reuse.
type RawRow []byte

// AppendTo appends the row's bytes to buf and returns the extended slice.
func (r RawRow) AppendTo(buf []byte) []byte { return append(buf, r...) }

// HeldRecords yields each row of rows as the record a consumer can HOLD: the
// bytes that row appends, each into a slice of its own.
//
// The allocation is the price of holding, and it is the reason WriteRecordAnswer
// does not take this route: the answer writer appends every row into buffers it
// owns and keeps none past the line it writes, so a streamed row allocates
// nothing. A consumer that keeps a record past the yield that carried it cannot
// share a buffer the next row refills, because a producer MAY hand back one Row
// value for every row of a walk.
//
// Three consumers must hold, and all three walk the answer whole by design: the
// collapse into one document (CollapseRecords), the in-process answer
// (AnswerFor, internal/component/plugin/dispatch.go), and the pipe chain a
// rendered answer runs its rows through (RenderRecords,
// internal/component/command/render_records.go).
//
// A nil rows is a producer that named an envelope and yielded nothing, which is
// an empty collection rather than a missing answer.
func HeldRecords(rows iter.Seq[RowRecord]) iter.Seq[Record] {
	return func(yield func(Record) bool) {
		if rows == nil {
			return
		}
		for row := range rows {
			var record Record
			switch {
			case row.Fault != nil:
				record.Fault = row.Fault.AppendTo(nil)
			case row.Item != nil:
				record.Item = row.Item.AppendTo(nil)
			}
			if !yield(record) {
				return
			}
		}
	}
}

// Answer is a received answer: what its head declared, and the records that
// follow that head. Every answer has this shape whatever its record count, so a
// reader never branches on how many records arrive.
//
// Records yields each record in arrival order and ends at the terminator. A
// consumer that stops the range stops the walk producing the records, which is
// what bounds `| first 10` over a table nobody wants whole. A consumer MUST
// range it once: an answer read off the socket is the arriving answer rather
// than a collection, so a second range over it yields nothing.
//
// Verdict, Err and Message state how the answer ended. All three MUST be read
// after the range over Records has returned, and on the goroutine that ranged:
// the range is what fills them, so before it ends every answer reads as
// truncated.
//
// An answer arrives from the socket through MuxConn.CallAnswer and from an
// in-process producer through NewAnswer. Both fill the same terminator, so a
// consumer reads one shape whichever transport carried it.
type Answer struct {
	// Type is the head's item type, which states what each record's Item IS:
	// AnswerTypeDocument (one document in one record), AnswerTypeMap (one map
	// of names to values per record) or AnswerTypeTable (one positional row
	// per record, read against Fields).
	Type string
	// Key is the head's envelope name, which the records belong under. It is
	// empty when the head names none.
	Key string
	// Fields is the head's column names, which an AnswerTypeTable answer's rows
	// are read against, in column order.
	Fields  []string
	Records iter.Seq[Record]

	// terminator is the line that ended the answer, and nil when the answer
	// stopped before one arrived. It is the only source of the verdict.
	terminator *AnswerTail
	// err states why the answer stopped without its terminator, and is nil when
	// the terminator arrived or the consumer stopped the range itself.
	err error
}

// Verdict reports the outcome the answer's terminator derives, and
// VerdictTruncated when no terminator arrived. MUST be read after the range
// over Records has returned.
func (a *Answer) Verdict() string { return Verdict(a.terminator) }

// Err reports why the answer stopped before its terminator: the peer's
// not-understood error, an unreadable line, a queue the consumer fell behind,
// or the connection ending. It is nil when the terminator arrived, and nil when
// the consumer stopped the range itself, which Verdict still reports as
// truncated. MUST be read after the range over Records has returned.
func (a *Answer) Err() error { return a.err }

// Message reports the terminator's operational text, stating why a walk
// produced fewer records than it set out to, or none at all. It is empty for a
// walk that ran to its end with nothing to say, and empty when no terminator
// arrived. MUST be read after the range over Records has returned.
//
// It is the text a command's own failure travels in, and the ONLY place that
// failure is stated: the head states no outcome, so a command that failed before
// its first row says so here and nothing can disagree with it. A consumer
// rebuilding the command's outcome reads one string rather than inferring it
// from a count.
func (a *Answer) Message() string {
	if a.terminator == nil {
		return ""
	}
	return a.terminator.Message
}

// Warnings reports the lines a warning terminator stated: what the command
// said about the answer it still gave, one line each, without the newline. It
// is empty for an answer that ended without a warning and when no terminator
// arrived. MUST be read after the range over Records has returned.
func (a *Answer) Warnings() []string {
	if a.terminator == nil || !a.terminator.Warning {
		return nil
	}
	return a.terminator.Warnings
}

// NewAnswer returns the answer an in-process producer hands its consumer, in
// the shape the same answer has when it arrives over the socket.
//
// head is the line a peer would write to OPEN the answer, and only its Type,
// Key and Fields are read. terminator is the line that would END it, and
// only its Count, Faults, Message, Warning and Warnings are read: the counts
// are the WALK's, which the producer knows because it has run the walk, and they are not a count of
// the records that follow. The two disagree for an answer whose short walk was
// collapsed into one document, exactly as they disagree on the wire
// (writeDocumentLines, answer_write.go).
//
// rows is the walk itself, and it MUST NOT start a goroutine: the consumer's
// own range pulls each row (ai/rules/goroutine-lifecycle.md).
//
// The returned answer attaches that terminator when the consumer's range ends
// by exhaustion, so Verdict derives from the counts here exactly as it derives
// from the peer's terminator on the socket. A consumer that stops the range
// early leaves no terminator, and Verdict then reads truncated, which is what
// the socket reports for the same stop. Verdict stays the ONE derivation, so
// the two transports cannot disagree about an outcome.
//
// The consumer's obligations are Answer's: it MUST range over Records to the
// end or stop that range deliberately, and it MUST read Verdict, Err and
// Message after the range has returned.
func NewAnswer(head, terminator AnswerTail, rows iter.Seq[Record]) *Answer {
	answer := &Answer{Type: head.Type, Key: head.Key, Fields: head.Fields}
	answer.Records = terminatedRecords(answer, terminator, rows)
	return answer
}

// terminatedRecords yields each row of an in-process walk and attaches the
// answer's terminator when that walk runs out, which Verdict and Message report
// once the range has returned.
//
// It is bounded by the walk: each pass takes one row or leaves, and it holds
// one row at a time, so a consumer that stops early costs the rows it kept
// rather than the rows the walk could have produced.
//
// A row carrying neither an item nor a fault ends the answer with
// ErrEmptyAnswerRecord and no terminator, which is the refusal the wire
// producer makes for the same row (WriteRecordAnswer, answer_write.go). The
// consumer reads it as a truncated
// answer naming its producer, rather than as a row that carries nothing.
func terminatedRecords(answer *Answer, terminator AnswerTail, rows iter.Seq[Record]) iter.Seq[Record] {
	return func(yield func(Record) bool) {
		if rows != nil {
			for record := range rows {
				if len(record.Fault) == 0 && len(record.Item) == 0 {
					answer.err = ErrEmptyAnswerRecord
					return
				}
				if !yield(record) {
					return
				}
			}
		}
		// The kind is what makes the line a terminator, and it is set here
		// rather than by the producer so no caller can hand back a head.
		terminator.Kind = AnswerKindTerminator
		answer.terminator = &terminator
	}
}

// Plugin->engine runtime RPC method strings. Single source of truth: the
// engine's method registry (internal/component/plugin/server) and the plugin
// SDK (pkg/plugin/sdk) both reference these, so the string a caller sends and
// the string the engine dispatches on cannot drift (unify-rpc-dispatch, AC-4).
// Each maps to exactly one registry entry from which the JSON socket path, the
// in-process Direct path, and (where a typed descriptor is declared) the
// DirectBridge fast-path slot all derive. Codec RPCs (decode-nlri, encode-nlri,
// ...) route through the plugin registry and are not listed here.
const (
	MethodUpdateRoute         = "ze-plugin-engine:update-route"
	MethodDispatchCommand     = "ze-plugin-engine:dispatch-command"
	MethodDispatchCommandArgs = "ze-plugin-engine:dispatch-command-args"
	MethodSubscribeEvents     = "ze-plugin-engine:subscribe-events"
	MethodUnsubscribeEvents   = "ze-plugin-engine:unsubscribe-events"
	MethodEmitEvent           = "ze-plugin-engine:emit-event"
	MethodForwardCached       = "ze-plugin-engine:forward-cached"
	MethodReleaseCached       = "ze-plugin-engine:release-cached"
	MethodRelayStoredRoute    = "ze-plugin-engine:relay-stored-route"
	MethodRouteInstall        = "ze-plugin-engine:route-install"
	MethodRouteRemove         = "ze-plugin-engine:route-remove"
	MethodRouteMetrics        = "ze-plugin-engine:route-metrics"
	MethodInjectWireRoute     = "ze-plugin-engine:inject-wire-route"
	MethodBatchValidate       = "ze-plugin-engine:batch-validate"
	MethodResolveDNS          = "ze-plugin-engine:resolve-dns"
	MethodInteractiveOutput   = "ze-plugin-engine:interactive-output"
	MethodInteractiveExit     = "ze-plugin-engine:interactive-exit"
)

// MethodDeclareRegistration is the Stage 1 startup method, the first request a
// plugin sends and the only one query mode sends
// (docs/architecture/api/process-protocol.md). It is declared here, beside the
// runtime methods rather than inside them, because the startup handshake and a
// query answer are two carriers of one message: the engine's stage driver
// dispatches on this string, the SDK sends it over the hub connection, and a
// plugin started in query mode writes it to stdout.
const MethodDeclareRegistration = "ze-plugin-engine:declare-registration"

// MethodRuntimeReady joins the initializer declared by StartedHandler. It uses
// the ordinary callback queue, never a typed bridge slot that bypasses the loop.
const MethodRuntimeReady = "ze-plugin-callback:runtime-ready"

// MethodParticipantFilter delivers an updated compiled bus filter to a running
// plugin whenever the daemon rebuilds its compiled bus delivery graph.
const MethodParticipantFilter = "ze-plugin-callback:participant-filter"

// MethodRoutingActivate activates a routing protocol plugin that declared
// DeferRoutingActivate at Stage 1, delivered in ascending configured
// rib/distance order after management (interfaces and SSH) is ready.
const MethodRoutingActivate = "ze-plugin-callback:routing-activate"

// Engine->plugin interactive command session callback methods.
const (
	MethodInteractiveOpen   = "ze-plugin-callback:interactive-open"
	MethodInteractiveInput  = "ze-plugin-callback:interactive-input"
	MethodInteractiveResize = "ze-plugin-callback:interactive-resize"
	MethodInteractiveSignal = "ze-plugin-callback:interactive-signal"
	MethodInteractiveClose  = "ze-plugin-callback:interactive-close"
)

// RoutingActivateInput is the input for MethodRoutingActivate.
// When NetworkInstances is empty, the plugin activates all configured
// instances (or the default instance on a non-VRF router), and JSON encoding
// produces exact "{}" bytes.
type RoutingActivateInput struct {
	NetworkInstances []string `json:"network-instances,omitempty"`
}

// UnmarshalJSON enforces network-instance-label syntax for every entry in
// NetworkInstances when present.
func (input *RoutingActivateInput) UnmarshalJSON(data []byte) error {
	type raw RoutingActivateInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if err := ValidateRoutingActivateInstances(decoded.NetworkInstances); err != nil {
		return err
	}
	*input = RoutingActivateInput(decoded)
	return nil
}

// RoutingActivateOutput is the output for MethodRoutingActivate.
type RoutingActivateOutput struct{}

// ProtocolVersion is the plugin protocol version this engine and this SDK
// speak. Version 1 is the first versioned contract: a filter declares the
// route fields it reads and sets, and its filter-update message carries those
// fields by name (docs/architecture/api/process-protocol.md, "Protocol
// version"). A plugin that declares no version is from the text era and is
// refused at Stage 1 (NegotiateProtocolVersion).
const ProtocolVersion = 1

// DeclareRegistrationInput is the input for MethodDeclareRegistration (Stage 1).
type DeclareRegistrationInput struct {
	// ProtocolVersion is the highest plugin protocol version the plugin
	// speaks. The engine answers, in DeclareRegistrationOutput, the version
	// both sides then speak. Zero, the field absent, is refused.
	ProtocolVersion int           `json:"protocol-version,omitempty"`
	Families        []FamilyDecl  `json:"families,omitempty"`
	Commands        []CommandDecl `json:"commands,omitempty"`
	Dependencies    []string      `json:"dependencies,omitempty"`
	// OptionalDependencies and StartAfter are order-only edges, as
	// registry.Registration names them: each orders this plugin after the
	// named one when both run, and loads nothing. The engine reads them, with
	// Dependencies, to order a forked plugin's state delivery
	// (process-protocol.md, "Stage 1").
	OptionalDependencies []string              `json:"optional-dependencies,omitempty"`
	StartAfter           []string              `json:"start-after,omitempty"`
	WantsConfig          []string              `json:"wants-config,omitempty"`
	ConfigOperations     []ConfigOperationDecl `json:"config-operations,omitempty"`
	ConfigCompletion     bool                  `json:"config-completion,omitempty"`
	// SourcePolicyOwner declares retained source state, independently of support.
	SourcePolicyOwner bool `json:"source-policy-owner,omitempty"`
	// SourcePolicy declares the acknowledged source-policy lifecycle handler.
	SourcePolicy bool `json:"source-policy,omitempty"`
	// OriginIntake declares the acknowledged ordinary local-origin mutation handler.
	OriginIntake bool `json:"origin-intake,omitempty"`
	// CurrentSelection declares the independent desired-selection snapshot handler.
	CurrentSelection bool `json:"current-selection,omitempty"`
	// CurrentExportOffer declares the independent current-export-offer handler on the original role connection.
	CurrentExportOffer bool `json:"current-export-offer,omitempty"`
	// OriginAdmissionLookup declares read-only original accepted-record lookup.
	OriginAdmissionLookup bool `json:"origin-admission-lookup,omitempty"`
	// EventSettlement declares acknowledged completion of asynchronous event work.
	EventSettlement bool `json:"event-settlement,omitempty"`
	VerifyBudget    int  `json:"verify-budget,omitempty"` // Estimated verify time in seconds (0 = trivial).
	ApplyBudget     int  `json:"apply-budget,omitempty"`  // Estimated apply time in seconds (0 = trivial).
	// Schemas are the YANG modules the plugin brings, one entry for each
	// module text (SchemaDecl). An external plugin's modules are joined to the
	// schema when ze starts, before the full config parse
	// (docs/plugin-development/schema.md).
	Schemas                []SchemaDecl `json:"schemas,omitempty"`
	WantsValidateOpen      bool         `json:"wants-validate-open,omitempty"`
	CacheConsumer          bool         `json:"cache-consumer,omitempty"`
	CacheConsumerUnordered bool         `json:"cache-consumer-unordered,omitempty"`
	Filters                []FilterDecl `json:"filters,omitempty"`
	// FilterInsertions are the members this plugin asks the config loader to
	// insert into a peer's filter list where the peer's config needs them
	// (FilterInsertion).
	FilterInsertions []FilterInsertion `json:"filter-insertions,omitempty"`
	DoctorChecks     []DoctorCheckDecl `json:"doctor-checks,omitempty"`
	// DriftSubsystems names the dataplane drift subsystems this plugin inspects
	// when the daemon invokes ze-plugin-callback:drift-check.
	DriftSubsystems []string `json:"drift-subsystems,omitempty"`
	// ManualDriftSubsystems names the subset of DriftSubsystems whose check
	// disrupts packet forwarding (for example by holding VPP's worker barrier)
	// and therefore MUST NOT run in automatic or general sweeps (background
	// monitor, show doctor, support archive, or bare show system drift). Each
	// key MUST appear in DriftSubsystems; its value states the forwarding
	// impact shown to the operator (1..256 chars).
	ManualDriftSubsystems map[string]string `json:"manual-drift-subsystems,omitempty"`
	// ResolverCaches names the resolver caches (rpc.ResolverCachePeeringDB,
	// ResolverCacheIRR, ResolverCacheCymru) this plugin holds clients for. The
	// engine asks it to clear each one through MethodResolverCacheClear when
	// the operator runs clear <cache> cache. The Go SDK sets it from
	// OnResolverCacheClear.
	ResolverCaches []string       `json:"resolver-caches,omitempty"`
	Enrichers      []EnricherDecl `json:"enrichers,omitempty"`
	Pipes          []PipeDecl     `json:"pipes,omitempty"`
	// ProtocolProviders are the protocol providers this plugin declares on
	// commands another owner opened to providers (ProtocolProviderDecl), at
	// most ProtocolProvidersMax. A compiled-in plugin registers its providers
	// from init() and sends none here.
	ProtocolProviders []ProtocolProviderDecl `json:"protocol-providers,omitempty"`
	// Claims are exclusive runtime roles this plugin takes over from another
	// plugin's default behavior (e.g. "bgp-peer-up-replay"). The engine unions
	// the claims of every plugin in the startup set and delivers the result to
	// every plugin in ConfigureInput.Claims (Stage 2), so a plugin can stand
	// its own default down BEFORE it can receive any runtime event. Tokens are
	// opaque to the engine: the claiming plugin and the standing-down plugin
	// agree on the spelling.
	Claims []string `json:"claims,omitempty"`

	// ParticipantNodes declares the YANG schema nodes whose configured entries
	// are participants of this plugin's kind on the message bus. Empty means
	// the plugin is a single endpoint participant under /bus/endpoint/<name>.
	ParticipantNodes []ParticipantNodeDecl `json:"participant-nodes,omitempty"`

	// Sends declares the bus messages ("namespace:name" or "cli:<prefix>")
	// this participant may send, with their tags and default destinations.
	Sends []MessageSendDecl `json:"sends,omitempty"`

	// Receives declares the bus messages ("namespace:name") this participant is
	// willing to receive, with default senders and registered tag filters.
	Receives []MessageReceiveDecl `json:"receives,omitempty"`

	// Dissemination declares peer-output roles and their required grants. It
	// creates no attachment; the engine judges the operator's actual blocks.
	Dissemination []DisseminationDecl `json:"dissemination,omitempty"`

	// FailurePolicy is what this plugin asks ze to do when the plugin fails:
	// start it again, carry on without it, or stop the daemon. The declaration
	// is VOLUNTARY, and a plugin that omits it is read as "carry on without
	// me", which is what ze did before a plugin could declare anything.
	//
	// It is also the plugin's statement of whether it may be started again at
	// all, so a configuration whose `respawn` leaf asks for a restart the
	// declaration refuses stops the daemon at startup rather than silently
	// picking a side.
	FailurePolicy FailurePolicy `json:"failure-policy,omitempty"`

	// ExitConfirmsCleanup declares that exit zero follows confirmed cleanup of
	// this engine's resources. The original process owns the declaration.
	// A new process or a diagnostic log cannot confirm an earlier cleanup.
	ExitConfirmsCleanup bool `json:"exit-confirms-cleanup,omitempty"`

	// DrainBudget is the longest time, in seconds, this plugin's drain handler
	// may take before it answers the stop drain (MethodDrain). A plugin
	// declares it only with a drain handler (DrainHandler), and the engine
	// refuses a budget above DrainCeilingSeconds or a budget with no handler
	// at Stage 1, never clamping it. Zero means the plugin takes no part in
	// the drain.
	DrainBudget int `json:"drain-budget,omitempty"`

	// DrainHandler declares that the plugin answers MethodDrain. The Go SDK
	// sets it when OnDrain registered a handler; a plugin written against
	// the wire protocol declares it itself.
	DrainHandler bool `json:"drain-handler,omitempty"`

	// StartedHandler declares post-ready initialization. The plugin MUST answer
	// MethodRuntimeReady only after that initialization succeeds. The Go SDK
	// derives this from OnStarted; an engine MUST join it before its next tier.
	StartedHandler bool `json:"started-handler,omitempty"`

	// SignalsSessionReady declares that this plugin puts routes into a peer's
	// INITIAL routing update and dispatches `plugin session ready` once they
	// are out. A peer that attaches the plugin with `send [ update ]` or
	// `send [ raw ]` and grants it `receive [ state ]` then credits that
	// report to the session. Alone, it holds nothing back: Ze sends its
	// End-of-RIB once its own table is out. With FencesLiveForwards, Ze holds
	// the End-of-RIB and the live changes of the session until the report, or
	// until 150 seconds pass with no progress of the replay.
	//
	// The declaration is VOLUNTARY (owner directive, 2026-09-02) and it is how
	// an EXTERNAL plugin opts in: an external process is in no compile-time
	// registry, so this field is its only route. A plugin that pushes routes on
	// its own schedule leaves it false and owes no report.
	SignalsSessionReady bool `json:"signals-session-ready,omitempty"`

	// FencesLiveForwards opts into the existing per-session hold of live
	// forwards behind initial replay. It MUST be declared only with
	// SignalsSessionReady; the plugin MUST report the captured session token
	// after its replay is out. Neither flag grants receive or send permission.
	FencesLiveForwards bool `json:"fences-live-forwards,omitempty"`

	// RoutingDistanceKey names the rib/distance leaf (e.g., "static", "ospf",
	// "isis", "rsvp-te", or an externally augmented leaf) used to order this
	// plugin's routing configuration apply relative to other routing protocols.
	RoutingDistanceKey string `json:"routing-distance-key,omitempty"`

	// DeferRoutingActivate declares that this plugin defers active routing
	// engagement (route installation, neighbor sockets, circuits, LSP signaling,
	// peer startup) until the engine delivers MethodRoutingActivate. The Go SDK
	// sets this automatically when OnRoutingActivate is registered.
	DeferRoutingActivate bool `json:"defer-routing-activate,omitempty"`
}

// ParticipantNodeDecl declares a YANG schema node whose configured entries are
// participants on the message bus (e.g. BGP peers and groups, or a plugin's own
// config container). A plugin that declares none is the endpoint participant
// /bus/endpoint/<name>.
type ParticipantNodeDecl struct {
	Module          string `json:"module,omitempty"`
	Prefix          string `json:"prefix,omitempty"`
	SchemaPath      string `json:"schema-path,omitempty"`
	SecondaryIPPath string `json:"secondary-ip-path,omitempty"`
}

// MessageTagDecl declares one tag carried by a bus message or matched by a
// reception filter. An empty Values slice means an open tag; a non-empty Values
// slice names the closed set of values.
type MessageTagDecl struct {
	Name   string   `json:"name"`
	Values []string `json:"values,omitempty"`
}

// MessageSendDecl declares one message kind ("namespace:name" or "cli:<prefix>")
// a participant may send on the bus, the tags it carries, and its default
// destinations (empty means broadcast or command owner).
type MessageSendDecl struct {
	Message             string           `json:"message"`
	Tags                []MessageTagDecl `json:"tags,omitempty"`
	DefaultDestinations []string         `json:"default-destinations,omitempty"`
}

// MessageReceiveDecl declares one message kind ("namespace:name") a participant
// is willing to receive on the bus, the default senders it accepts (empty means
// everybody), and any registered tag filters.
type MessageReceiveDecl struct {
	Message string           `json:"message"`
	From    []string         `json:"from,omitempty"`
	Tags    []MessageTagDecl `json:"tags,omitempty"`
}

// BusCatalogEntry describes one message registered on the daemon's bus,
// delivered to every plugin in Stage 2 configure (ConfigureInput.BusCatalog)
// beside Claims.
type BusCatalogEntry struct {
	Message     string           `json:"message"`
	SenderKinds []string         `json:"sender-kinds,omitempty"`
	Tags        []MessageTagDecl `json:"tags,omitempty"`
}

// BusFilterTarget identifies one resolved participant reachable through a
// compiled bus filter rule, carrying its canonical path and optional lookup
// address beside secondary lookup paths.
type BusFilterTarget struct {
	Path           string   `json:"path"`
	EndpointName   string   `json:"endpoint-name,omitempty"`
	Address        string   `json:"address,omitempty"`
	SecondaryPaths []string `json:"secondary-paths,omitempty"`
}

// BusFilterRule describes one compiled send or receive message rule handed to
// a participant in Stage 2 configure or on filter rebuild.
type BusFilterRule struct {
	Message    string              `json:"message"`
	Allowed    bool                `json:"allowed"`
	TargetAll  bool                `json:"target-all,omitempty"`
	TargetNone bool                `json:"target-none,omitempty"`
	Targets    []BusFilterTarget   `json:"targets,omitempty"`
	Tags       map[string][]string `json:"tags,omitempty"`
}

// BusParticipantFilter carries one participant's own compiled bus filter,
// delivered generically at Stage 2 configure and on filter rebuilds.
type BusParticipantFilter struct {
	ParticipantPath string          `json:"participant-path"`
	EndpointName    string          `json:"endpoint-name,omitempty"`
	SendAll         bool            `json:"send-all,omitempty"`
	SendNone        bool            `json:"send-none,omitempty"`
	SendToAll       bool            `json:"send-to-all,omitempty"`
	SendToNone      bool            `json:"send-to-none,omitempty"`
	SendRules       []BusFilterRule `json:"send-rules,omitempty"`
	ReceiveAll      bool            `json:"receive-all,omitempty"`
	ReceiveNone     bool            `json:"receive-none,omitempty"`
	ReceiveFromAll  bool            `json:"receive-from-all,omitempty"`
	ReceiveFromNone bool            `json:"receive-from-none,omitempty"`
	ReceiveRules    []BusFilterRule `json:"receive-rules,omitempty"`
}

// ParticipantFilterInput is the input for MethodParticipantFilter.
type ParticipantFilterInput struct {
	Filter *BusParticipantFilter `json:"participant-filter,omitempty"`
}

// PipeDecl declares a pipe word for one of the plugin's own commands, the word
// an operator types after the pipe character. It is declared during Stage 1
// registration, and it is one of two kinds, told apart by which of Expansion
// and Argument it states. An entry MUST state exactly one of the two: the
// daemon refuses an entry with both, or with neither, by name.
//
//   - A pipe ALIAS states Expansion: the operator chain the name stands for.
//     The daemon resolves it, because the daemon runs the chain. An alias
//     reshapes an answer: it selects and re-sequences what the command already
//     returned, so the command owes a payload the selection can cut. It takes
//     no argument and it names no other alias.
//   - A pipe OPERATION states Argument: the plugin's handler runs it. The
//     daemon records it as an operation of the command, validates the words
//     typed after it against Argument (and against Keys when Argument is
//     "text" and Keys is non-empty), and hands it to the handler in the Pipe
//     list of ExecuteCommandInput, in the order typed. A name that is a generic
//     operator's (count, first, last, match) is an override, held to the
//     generic's argument kind and answer shape; another generic name is
//     refused.
//
// JSON, an alias: {"command":"show x","name":"brief","expansion":"table"}.
// An operation: {"command":"show x","name":"top-talkers","argument":"count"}.
// A keyed operation: {"command":"show x","name":"limit","argument":"text","keys":["peer"]}.
type PipeDecl struct {
	Command string `json:"command"` // Command path the word sits on (one of this plugin's own declared commands)
	Name    string `json:"name"`    // The word an operator types after the pipe character (kebab-case)
	// Description is the one-line summary completion and help show beside the
	// name. An alias has no second, longer text: the expansion below is the
	// whole of what the name does, and it is reported beside the summary.
	Description string `json:"description,omitempty"`
	Expansion   string `json:"expansion,omitempty"` // An alias: the operator chain the name stands for, as an operator would type it
	// Argument makes the entry an operation, and states what the words typed
	// after the name may be: "none", "optional", "text", "count" (a positive
	// whole number), "fields" (one or more field names) or "path". It is the
	// catalog's closed argument vocabulary, the one a compiled-in command's
	// operation states, and any other spelling is refused.
	Argument string `json:"argument,omitempty"`
	// Keys names the key tokens accepted as the first word of a keyed pipe
	// operation (`| <name> <key> <value>`, such as `| limit peer <sel>`).
	// Permitted only when Argument is "text" (never on an alias or any other
	// argument kind). Bounded to 16 entries, each a unique 1..64-byte lowercase
	// ASCII token matching `[a-z][a-z0-9-]*` (matching ze-plugin-engine.yang).
	Keys []string `json:"keys,omitempty"`
	// KeyValues names the value kind of each key: the check the dispatcher runs
	// on `| <name> <key> <value>` before the command runs. Permitted only where
	// Keys is, and when present it types every key of Keys.
	KeyValues []KeyValueDecl `json:"key-values,omitempty"`
	// ReplacesAnswer marks an operation of the command's own name that is a
	// view: it replaces the command's answer (a counters or totals view)
	// rather than narrowing the data the answer is built from. The daemon
	// hands the command no operation of its own name typed after it, refusing
	// the line with the fixed one, and runs a generic operator typed after it
	// over the view's answer. Permitted only on an operation (never on an
	// alias), and never on an override of a generic operator or on `limit`.
	ReplacesAnswer bool `json:"replaces-answer,omitempty"`
}

// EnricherDecl declares a show enricher the plugin provides.
// Declared during Stage 1 registration; invoked at runtime via callback.
type EnricherDecl struct {
	Command string `json:"command"` // Show command path (e.g., "show subscriber detail")
	Key     string `json:"key"`     // Unique enricher key within command (kebab-case)
}

// EnrichShowInput is the input for ze-plugin-callback:enrich-show.
type EnrichShowInput struct {
	Command string         `json:"command"` // Show command path
	Key     string         `json:"key"`     // Enricher key
	Mode    string         `json:"mode"`    // "detail" or "brief"
	Base    map[string]any `json:"base"`    // Base data map to enrich
}

// EnrichShowOutput is the output for ze-plugin-callback:enrich-show.
type EnrichShowOutput struct {
	Data map[string]any `json:"data,omitempty"` // Enrichment data to merge into base
}

// DoctorCheckDecl declares a doctor readiness check the plugin provides.
// Declared during Stage 1 registration; invoked at runtime via callback.
type DoctorCheckDecl struct {
	Name         string           `json:"name"`                   // Check name (kebab-case, e.g. "rpki-cache-reachable")
	Phase        DoctorCheckPhase `json:"phase"`                  // When to run: pre-config, missing-config, parsed-config, post-config, runtime
	Order        int              `json:"order,omitempty"`        // Ordering within phase (0-9999)
	Dependencies []string         `json:"dependencies,omitempty"` // Other check names that must run first
	Platforms    []string         `json:"platforms,omitempty"`    // Platform filter (empty = "any")
	Codes        []string         `json:"codes"`                  // Diagnostic codes (must have "doctor-" prefix)
}

// DoctorCheckPhase determines when a doctor check runs relative to config loading.
// This is the one declaration of the phase set: internal/core/diagnostic
// aliases it, so a plugin and an in-tree check can name the same phases.
type DoctorCheckPhase string

const (
	DoctorPhasePreConfig     DoctorCheckPhase = "pre-config"
	DoctorPhaseMissingConfig DoctorCheckPhase = "missing-config"
	// DoctorPhaseParsedConfig checks syntax-valid trees before load validation.
	// Checks MUST accept semantically invalid input and MUST NOT apply config.
	DoctorPhaseParsedConfig DoctorCheckPhase = "parsed-config"
	DoctorPhasePostConfig   DoctorCheckPhase = "post-config"
	// DoctorPhaseRuntime checks read the live state of a running daemon.
	// They run only on the daemon route (show doctor): the local ze doctor
	// process holds no live state, so it MUST NOT run them, and it says so
	// instead of reading empty state as healthy. A runtime check MUST only
	// read; it applies nothing.
	DoctorPhaseRuntime DoctorCheckPhase = "runtime"
)

// Valid reports whether the phase is a known doctor check phase.
func (phase DoctorCheckPhase) Valid() bool {
	switch phase {
	case DoctorPhasePreConfig, DoctorPhaseMissingConfig, DoctorPhaseParsedConfig, DoctorPhasePostConfig, DoctorPhaseRuntime:
		return true
	default:
		// Plugin declarations are open; reject an unknown phase without panicking.
		return false
	}
}

// DoctorCheckInput is the input for ze-plugin-callback:doctor-check.
type DoctorCheckInput struct {
	Name string `json:"name"` // Which declared check to run
}

// DoctorCheckDiagnostic is a single diagnostic result from a plugin doctor check.
// Fix is the command or config statement the operator runs to clear the
// problem, alone and with no label (e.g. "show rpki cache" or
// "set bgp rpki cache 192.0.2.1 port 3323"); the renderer draws it on its own
// line after the message. It is empty only when no command fixes the problem.
type DoctorCheckDiagnostic struct {
	Code     string `json:"code"`          // Diagnostic code (e.g. "doctor-rpki-cache-unreachable")
	Severity string `json:"severity"`      // "error", "warning" or "info"; any other value is shown as a warning
	Message  string `json:"message"`       // Human-readable description
	Fix      string `json:"fix,omitempty"` // The fixing command alone, drawn on its own line
}

// DoctorCheckOutput is the output for ze-plugin-callback:doctor-check.
type DoctorCheckOutput struct {
	Diagnostics []DoctorCheckDiagnostic `json:"diagnostics"`
}

// DriftFinding describes a single divergence between intended and actual
// dataplane state reported by ze-plugin-callback:drift-check.
type DriftFinding struct {
	Subject  string `json:"subject"`
	Kind     string `json:"kind"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// DriftCheckInput is the input for ze-plugin-callback:drift-check.
type DriftCheckInput struct {
	Subsystem string `json:"subsystem"`
}

// DriftCheckOutput is the output for ze-plugin-callback:drift-check.
type DriftCheckOutput struct {
	Subsystem string         `json:"subsystem"`
	Status    string         `json:"status"`
	Checked   int            `json:"checked"`
	Drifted   int            `json:"drifted"`
	Truncated bool           `json:"truncated,omitempty"`
	Findings  []DriftFinding `json:"findings"`
	Error     string         `json:"error,omitempty"`
}

// FamilyDecl declares an address family the plugin handles.
//
// AFI and SAFI are RFC 4760 wire-format numbers required to register the
// family in the engine's nlri registry. The Name is "afi/safi" canonical form
// (e.g., "ipv4/unicast"); the engine derives afiStr/safiStr by splitting on "/".
type FamilyDecl struct {
	Name string `json:"name"` // e.g., "ipv4/unicast"
	Mode string `json:"mode"` // "encode", "decode", or "both"
	AFI  uint16 `json:"afi"`  // RFC 4760 AFI number (e.g., 1 for IPv4)
	SAFI uint8  `json:"safi"` // RFC 4760 SAFI number (e.g., 1 for unicast)
}

// CommandFailureDecl declares one operational failure mode of a command: what
// the operator sees, an optional explanation of why it happens or matters, and
// the exact command or corrective action that fixes it without a leading
// "fix: " prefix (matching opererr.New and DoctorCheckDiagnostic.Fix).
type CommandFailureDecl struct {
	Message string `json:"message"`
	Why     string `json:"why,omitempty"`
	Fix     string `json:"fix"`
}

// CommandExampleDecl declares one canonical example invocation of a command:
// the full command line without a leading "ze " prefix and a single-line
// summary of what it shows or does.
type CommandExampleDecl struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
}

// CommandDecl declares a command the plugin provides.
//
// Name is the path of a ze:command node: one of a -cmd module the plugin
// sends in its Schemas, or one of ze's own modules. An external plugin that
// declares a command with no node is refused at Stage 1 (the
// commands-are-nodes check), because ze judges the words typed after a
// command against the leaves of its node; a compiled-in plugin is held to the
// same rule when ze is built (docs/plugin-development/commands.md).
//
// Shape, Columns and AddressFields state what the command's ANSWER holds. All
// three are optional, and absent means the command declares nothing, which is
// what every plugin written before they existed sends. The engine then derives
// the shape from the payload in hand, as it always has.
//
// The node alone declares the command's help, visibility and arguments.
type CommandDecl struct {
	Name        string `json:"name"`
	Completable bool   `json:"completable,omitempty"`

	// Instance declares that the command answers in a network instance: it
	// reads ExecuteCommandInput.Instance and answers for that instance alone.
	// The engine refuses `<verb> network instance <name> <rest>` on a command
	// that does not declare it, so a handler that ignores the instance is never
	// asked for one.
	Instance bool `json:"instance,omitempty"`

	// Shape is the wire spelling of what the answer holds: "doc" for one
	// document or one value, "map" for rows that carry their own keys, "tab"
	// for rows read against column names, "blob" for text or bytes read as
	// they are. It is a string because this package
	// is the plugin contract and the typed value lives under internal/; the
	// engine parses it once, at Stage 1, and refuses any other spelling.
	Shape string `json:"shape,omitempty"`

	// Columns are the answer's JSON keys, in the order a person reads them,
	// lowercase kebab-case. A key no order names still renders, so ordering
	// never adds a column and never drops one. It needs a Shape that has rows.
	Columns []string `json:"columns,omitempty"`

	// AddressFields are the answer's JSON keys whose value holds an IP address
	// or a prefix. The list admits the address operators and limits them to the
	// named fields: it decides whether `| resolve` and `| origin` run and which
	// values they decorate. It needs a Shape.
	AddressFields []string `json:"address-fields,omitempty"`

	// Failures declares the operational ways this command can fail, each with
	// what the operator sees, an optional explanation, and the exact fix.
	// Optional: absent or empty means the command declares no failures.
	Failures []CommandFailureDecl `json:"failures,omitempty"`

	// Examples declares canonical example invocations for this command, each
	// with the command line (without a leading "ze " prefix) and a single-line
	// summary. Optional: absent or empty means the command declares no examples.
	Examples []CommandExampleDecl `json:"examples,omitempty"`

	// Timeout is the command's own bound, in whole seconds: the longest the
	// engine waits for the plugin's answer to one run of it before it ends the
	// call. Zero, the absent key, declares no bound, and the engine applies its
	// default of 30 seconds. The engine refuses a negative bound and one above
	// CommandTimeoutCeilingSeconds at Stage 1, never clamping it.
	Timeout int `json:"timeout,omitempty"`

	// AfterQueuedEvents declares that the command runs after every event that
	// already waits for the plugin when the command arrives. The engine then
	// sends the command once the plugin has handled those events, also when one
	// of them failed. The wait and the answer share the command's Timeout, and a
	// command whose wait reaches it is refused and never sent. Absent means the
	// command can overtake queued events. A plugin MUST NOT dispatch its own
	// command that declares this from an event handler: the wait would include
	// that handler.
	AfterQueuedEvents bool `json:"after-queued-events,omitempty"`

	// DefaultSelector names what one word typed after the command stands for:
	// one key of the command's `| limit` operation (`show l2tp session 7` runs
	// as `| limit id 7`), or "first" for the count of `| first <n>`. Absent,
	// with no DefaultSelectorChoices, declares none, which is right only for a
	// command whose `| limit` operation declares no keys. ValidateCommandDeclarations refuses a value
	// naming neither.
	DefaultSelector string `json:"default-selector,omitempty"`

	// DefaultSelectorChoices names, in order, the `| limit` keys one word typed
	// after the command may be the value of, in place of DefaultSelector: the
	// word becomes the value of the first choice whose kind accepts it (`show
	// rib 10.1.1.1` runs as `| limit longest-match 10.1.1.1`, `show rib
	// 10.0.0.0/8` as `| limit exact 10.0.0.0/8`), and a word no choice accepts
	// is refused, its fix naming the key a choice's kind says the word belongs
	// to, or else the first choice's pipe form. It is the declaration an
	// in-process owner makes with command.SelectByFirstAccepting.
	// ValidateCommandDeclarations refuses it beside DefaultSelector, with fewer
	// than two choices, and with a key that is undeclared, named twice or
	// untyped in key-values.
	DefaultSelectorChoices []SelectorChoiceDecl `json:"default-selector-choices,omitempty"`

	// LeftoverRedirect is the command's leftover-word redirect, in order: the
	// entries a word left over after the command's declared grammar is judged
	// against, the first that takes the word deciding the key the refusal's
	// fix names. It sits beside the default selector, and it is the
	// declaration an in-process owner makes with
	// command.RegisterLeftoverRedirect. ValidateCommandDeclarations refuses
	// more than RedirectEntriesMax entries, a why that is empty, longer than
	// RedirectWhyLenMax or holds a control character, and a key the command's
	// `| limit` operation does not declare.
	LeftoverRedirect []RedirectEntryDecl `json:"leftover-redirect,omitempty"`

	// Interactive declares that this command holds a bidirectional session with
	// input, resize, signals, and ordered output. When true, InteractiveOneShot
	// MUST name a supported one-shot form (InteractiveOneShotBounded).
	Interactive bool `json:"interactive,omitempty"`

	// InteractiveOneShot names the one-shot answer form derived for an
	// interactive command on non-terminal surfaces (e.g. "bounded"). MUST be
	// empty when Interactive is false.
	InteractiveOneShot string `json:"interactive-one-shot,omitempty"`
}

// CommandTimeoutCeilingSeconds is the largest bound a plugin command may
// declare (CommandDecl.Timeout): one hour, enough for a command that moves a
// large download, such as an image fetch over a slow link. A call the engine
// waits on longer than that holds its caller and its pending request for no
// answer a person still waits for.
const CommandTimeoutCeilingSeconds = 3600

// SchemaDecl declares one YANG module the plugin provides: its name and
// namespace as the text states them, and the text, which holds that one module.
// A plugin that brings several modules (a config module and a command module)
// sends one SchemaDecl for each. Handlers is read only by the subsystem handler
// (internal/component/plugin/server/subsystem.go).
type SchemaDecl struct {
	Module    string   `json:"module"`
	Namespace string   `json:"namespace,omitempty"`
	YANGText  string   `json:"yang-text,omitempty"`
	Handlers  []string `json:"handlers,omitempty"`
}

// FilterInsertion is one member a plugin asks the config loader to insert
// into a peer's filter list: the procedure a feature's config implies (RFC
// 9234 Section 5 for a role), placed by the plugin that owns the feature, so
// no engine or config code names the feature (docs/architecture/api/process-protocol.md,
// "Filter Insertion"). The loader inserts Filter into the Direction list of
// every peer whose resolved config meets the condition, ahead of the
// operator's members in ascending Priority, unless the operator names the
// reference there (plainly, or `inactive:` to run without it). A Required
// insertion refuses any operator reference to it, with Reason as the text the
// operator reads. The condition is exactly one of two: Config, the words of
// a path under the peer's resolved entry, present, or equal to one of Values
// when they are given; or Session, session facts of the peer that every hold
// (the BGP view registers them: ibgp, rs-client, peer-as, ...), judged once
// the facts are known, for a dynamic peer when its OPEN arrives.
type FilterInsertion struct {
	Filter    string              `json:"filter"`             // Chain reference the plugin serves: <plugin>:<filter> or <type>:<instance>
	Direction FilterDirection     `json:"direction"`          // import or export, exactly one
	Priority  int                 `json:"priority"`           // 0-9999: lower runs first among inserted members
	Config    []string            `json:"config,omitempty"`   // Path words under the peer's resolved entry (e.g. role import)
	Values    []string            `json:"values,omitempty"`   // The leaf equals one of these; empty means present
	Session   []FilterSessionFact `json:"session,omitempty"`  // Session facts that all hold, in place of Config
	Scope     FilterScope         `json:"scope,omitempty"`    // Whose condition places the member; empty is the peer itself
	Required  bool                `json:"required,omitempty"` // The operator cannot name, move or deactivate it
	Reason    string              `json:"reason,omitempty"`   // Why it is required; owed when Required
}

// FilterScope names whose condition places an inserted member.
type FilterScope string

const (
	// FilterScopePeer judges the condition on each peer and places the
	// member on that peer's list. It is the wire's absent `scope`.
	FilterScopePeer FilterScope = ""
	// FilterScopeAnyPeer judges the condition on any peer and, while one
	// peer meets it, places the member on every peer's export list: a
	// source-keyed procedure (LLGR egress) acts on routes another peer sent.
	FilterScopeAnyPeer FilterScope = "any-peer"
)

// FilterSessionFact is one fact of a session condition: the fact holds when
// the session has it and, when Values are given, its text form (a flag reads
// "true" or "false", an AS number in decimal) equals one of them.
type FilterSessionFact struct {
	Fact   string   `json:"fact"`             // A session fact some owner registered (ibgp, rs-client, ...)
	Values []string `json:"values,omitempty"` // The fact equals one of these; empty means present
}

// FilterInsertionPriorityMax bounds FilterInsertion.Priority.
const FilterInsertionPriorityMax = 9999

// FilterInsertionSchemaPath answers the schema path, one word per level with
// list keys omitted, of an insertion's Config condition: the words continue a
// peer's entry, `bgp peer`. The declaration judge looks the path up in the
// compiled schema, so a condition names a node the daemon knows.
func FilterInsertionSchemaPath(config []string) []string {
	return append([]string{"bgp", "peer"}, config...)
}

// FilterDecl declares a named route filter the plugin offers.
//
// A declaration names its filter exactly (Name) or covers a family of names
// (NamePattern), never both: a plugin whose filter names are made at run time,
// such as one filter per AS number, declares the pattern. Reads and Sets name
// route fields from the policy vocabulary (docs/architecture/api/process-protocol.md,
// "Filter Declaration"); FilterFieldRaw in Reads asks for the raw UPDATE body.
// What a filter reads is what Ze sends it, and what Ze checks at config load.
type FilterDecl struct {
	Name        string          `json:"name,omitempty"`         // Filter name (config references as <plugin>:<name>)
	NamePattern string          `json:"name-pattern,omitempty"` // RE2 expression a whole filter name matches, in place of Name
	Direction   FilterDirection `json:"direction"`              // import / export / both
	Reads       []string        `json:"reads,omitempty"`        // Route fields the filter reads; "raw" for the UPDATE body
	Sets        []string        `json:"sets,omitempty"`         // Route fields the filter may set
	OnError     OnErrorPolicy   `json:"on-error,omitempty"`     // reject (fail-closed) or accept (fail-open)
	Overrides   []string        `json:"overrides,omitempty"`    // Default filters this filter replaces
	// Readvertise opts an export filter into the stale readvertise rail: when
	// a graceful-restart retention re-advertises its stale routes, the
	// destination's export chain runs only the members whose filter declares
	// it, with the route's "stale" metadata set (RFC 9494 Section 4.3). A
	// filter that does not declare it is not run there. An import-only filter
	// cannot declare it.
	Readvertise bool `json:"readvertise,omitempty"`
	// JudgesFinal runs the filter again over the body an export chain rewrote, so
	// a member behind it cannot undo what it owes the route. The pass reads as raw
	// the route as the chain received it and every other field from the rewritten
	// body, and it may reject, withdraw or set, but a raw answer is refused when
	// that body differs from the chain's input.
	// Every member that declares it runs in the pass, in chain order, so a later
	// one can still undo an earlier one. The answer MUST be safe to repeat on bytes
	// the filter already judged, because a rewritten route runs it again. The
	// stale readvertise rail skips the pass when its one member already ran last. A
	// filter on that rail that does not also declare Readvertise is not run there,
	// except after a policy change, when the whole chain runs. An import-only filter
	// cannot declare it.
	JudgesFinal bool `json:"judges-final,omitempty"`
	// PeersWait holds back the peers whose import chain runs the filter until
	// the plugin says it has the data to judge their routes. The engine asks
	// about each such peer with MethodPeerReady and starts it on
	// PeerReadyStart. No answer means wait, so a plugin that declares it MUST
	// answer that callback. Once it has the data waiting peers lacked, the
	// plugin emits bgp:peer-readiness-changed naming them. An export-only filter
	// cannot declare it: a peer that waits has no route to send.
	PeersWait bool `json:"peers-wait,omitempty"`
}

// FilterFieldRaw is the declarable read that asks for the raw UPDATE body
// (RFC 4271 Section 4.3, without the 19-byte header) in FilterUpdateInput.Raw.
// It is the only read that is not a route field of the policy vocabulary.
const FilterFieldRaw = "raw"

// FilterUpdateTimeout is the deadline of one filter-update exchange, which
// carries a batch of routes (FilterUpdateBatchInput). When it expires the
// engine applies the filter's on-error policy to every route of the batch, so
// a plugin MUST answer the whole batch within it. The routes of one batch,
// up to FilterUpdateBatchMax, share the budget, so an evaluator MUST NOT wait
// on its own data: it answers from what it holds and lets a late answer
// re-judge the route (docs/plugin-development/handlers.md, "Route filters").
const FilterUpdateTimeout = 5 * time.Second

// FilterUpdateBatchMax bounds the routes of one filter-update exchange. The
// engine sends a filter's plugin what is queued for that plugin when the
// exchange starts, up to this many routes, so a lone route goes at once and a
// burst shares one round trip. This is a route-count bound, not a proof that
// the serialized request fits MaxMessageSize: fields can expand beyond the
// raw UPDATE's size. The engine also splits at the encoded frame budget,
// using FilterUpdateInput.JSONSizeBound for the ordinary-path fit proof.
const FilterUpdateBatchMax = 64

// FilterUpdateBatchInput is the input of ze-plugin-callback:filter-update: the
// routes of one exchange, between 1 and FilterUpdateBatchMax, in the order the
// engine queued them. Routes from one source are queued in the order that
// source produced them. Frame-size splitting keeps each queued group in
// contiguous batches, so per-source order holds within and across exchanges.
type FilterUpdateBatchInput struct {
	Routes []FilterUpdateInput `json:"routes"`
}

// UnmarshalJSON avoids per-route json.Unmarshal overhead when no route in the
// batch carries a network-instance key (the default-instance hot path), while
// delegating to FilterUpdateInput.UnmarshalJSON whenever any route may carry
// network-instance or a Unicode-escaped key.
func (batch *FilterUpdateBatchInput) UnmarshalJSON(data []byte) error {
	if !mayContainJSONKey(data, networkInstanceJSONKey) {
		type plainRoute FilterUpdateInput
		var raw struct {
			Routes []plainRoute `json:"routes"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		if raw.Routes == nil {
			batch.Routes = nil
			return nil
		}
		routes := make([]FilterUpdateInput, len(raw.Routes))
		for i := range raw.Routes {
			routes[i] = FilterUpdateInput(raw.Routes[i])
		}
		batch.Routes = routes
		return nil
	}
	type raw FilterUpdateBatchInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*batch = FilterUpdateBatchInput(decoded)
	return nil
}

// FilterUpdateBatchOutput is the output of ze-plugin-callback:filter-update:
// one verdict per route, in request order. A reply holding more or fewer
// verdicts than the request held routes is malformed: the engine applies none
// of it, and each route of the batch takes its filter's on-error.
type FilterUpdateBatchOutput struct {
	Verdicts []FilterUpdateOutput `json:"verdicts"`
}

// FilterUpdateInput is one route of a filter-update exchange.
type FilterUpdateInput struct {
	NetworkInstance string `json:"network-instance,omitempty"` // Network instance name; omitted for default
	Filter          string `json:"filter"`                     // Filter name to invoke
	Direction       string `json:"direction"`                  // "import" or "export"
	Peer            string `json:"peer"`                       // Peer IP address
	PeerAS          uint32 `json:"peer-as"`                    // Peer ASN
	// Fields holds the route fields the filter declared it reads (the Reads
	// of its FilterDecl, raw aside), as one JSON object keyed by vocabulary
	// field name, each value in the shape the UPDATE event's attr map uses
	// (docs/plugin-development/protocol.md, "The Route Fields of
	// filter-update"). A declared field the route does not carry is left out.
	// It is absent when the filter declared no route field.
	Fields json.RawMessage `json:"fields,omitempty"`
	// Raw is the raw BGP UPDATE body (RFC 4271 Section 4.3, without the 19-byte
	// header) delivered when the filter declared the FilterFieldRaw read. A []byte field so
	// encoding/json base64-encodes it on the wire (newline-safe, ~33% expansion)
	// instead of the former hex string (2x) with hand-rolled encode/decode -- see
	// InjectWireRouteInput.UpdateBody for the same idiom.
	Raw []byte `json:"raw,omitempty"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *FilterUpdateInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw FilterUpdateInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = FilterUpdateInput(decoded)
	return nil
}

// FilterUpdateOutput is the verdict on one route of a filter-update exchange.
type FilterUpdateOutput struct {
	Action FilterAction `json:"action"` // Typed decision; wire form is "accept"/"reject"/"modify"/"withdraw"
	// Raw is a full raw UPDATE-body replacement (only for action=modify with
	// raw). []byte so encoding/json base64-encodes it on the wire (see the input
	// field above).
	Raw []byte `json:"raw,omitempty"`
	// Sets holds the route fields the filter changes, on action=modify
	// (docs/plugin-development/protocol.md, "The Sets of a filter-update
	// answer"). Each names a field the filter declared in its Sets; a set of
	// an undeclared or unsettable field, an action the field does not take, or
	// a value of the wrong shape fails the route under the filter's on-error,
	// and none of that route's sets apply.
	Sets []FilterSet `json:"sets,omitempty"`

	// Teardown requests the engine terminate the BGP session after the import
	// filter chain, sending a NOTIFICATION with the given code/subcode. Honored
	// only for import (received) UPDATEs; ignored on export. The route itself is
	// dropped (treated as reject). NotifyCode/NotifySubcode default to
	// Cease / Connection Rejected (RFC 4486) when zero.
	Teardown      bool  `json:"teardown,omitempty"`
	NotifyCode    uint8 `json:"notify-code,omitempty"`
	NotifySubcode uint8 `json:"notify-subcode,omitempty"`

	// Error, when set, says the filter could not judge this route: the engine
	// applies the filter's on-error to this route alone and reads nothing else
	// of the verdict. The other routes of the batch keep their own verdicts.
	// Both transports honor Error before action, sets, raw ownership or teardown.
	Error string `json:"error,omitempty"`
}

// FilterSet is one change a filter answers for one route: the vocabulary
// field it changes, how, and the value in the field's shape (a JSON number
// for local-preference, med and aigp, a community string such as "65000:100"
// for community, large-community and extended-community, a name for origin,
// an IPv4 address for next-hop, and null for a med remove). The as-path, prefix and family fields carry the named intents
// Ze resolves with state the plugin lacks: an as-path prepend count, the
// remove-private mode "private" or "private-peer-as", an announced prefix in
// the UPDATE event's NLRI shape, and a family name.
type FilterSet struct {
	Field  string          `json:"field"`
	Action FilterSetAction `json:"action"`
	Value  json.RawMessage `json:"value"`
}

// FilterSetAction names how a FilterSet changes its field. The set is open:
// it arrives from a plugin, so a value outside the constants fails the route.
type FilterSetAction string

const (
	// FilterSetActionSet replaces the value (local-preference, med).
	FilterSetActionSet FilterSetAction = "set"
	// FilterSetActionIncrement adds to the current value, or to the
	// configured default when the route carries none (local-preference, med).
	FilterSetActionIncrement FilterSetAction = "increment"
	// FilterSetActionDecrement subtracts from it, the same way.
	FilterSetActionDecrement FilterSetAction = "decrement"
	// FilterSetActionAdd adds one value to a list field (community,
	// large-community, extended-community).
	FilterSetActionAdd FilterSetAction = "add"
	// FilterSetActionRemove removes one value from a list field (community,
	// large-community, extended-community), MULTI_EXIT_DISC on import (med),
	// private AS numbers from the AS path (as-path), one announced prefix
	// (prefix), or every section of one family (family).
	FilterSetActionRemove FilterSetAction = "remove"
	// FilterSetActionPrepend prepends a count of local AS copies (as-path).
	FilterSetActionPrepend FilterSetAction = "prepend"
)

// ConfigSection is a single config section delivered to the plugin.
type ConfigSection struct {
	Root string `json:"root"` // Config root name (e.g., "bgp")
	Data string `json:"data"` // JSON-encoded config data
	// Resolved replaces this root's projected values. A projected root MUST
	// carry a JSON array, including [] to clear all previous values.
	Resolved string `json:"resolved,omitempty"`
	// NetworkInstance names the network instance whose block this section
	// holds. Root then crosses the list of instances with "*", as the plugin
	// declared it. Empty means a section of the default instance. A receiver
	// finds a section by Root and NetworkInstance together (SectionKey).
	NetworkInstance string `json:"network-instance,omitempty"`
	// Table is the kernel routing table of NetworkInstance in the new
	// configuration, or in the previous one when the instance is gone. A
	// commit can change the table and remove the block together, so a plugin
	// withdraws its routes from the table it installed them in, not from this
	// one.
	Table uint32 `json:"table,omitempty"`
	// Interfaces names the interfaces of NetworkInstance, sorted.
	Interfaces []string `json:"interface,omitempty"`
}

// ConfigureInput is the input for ze-plugin-callback:configure (Stage 2).
type ConfigureInput struct {
	Sections []ConfigSection `json:"sections"`

	// Claims is the union of the exclusive runtime roles claimed by the plugins
	// in this daemon's startup set (see DeclareRegistrationInput.Claims). It is
	// delivered on the Stage-2 configure callback -- part of the sequential
	// startup handshake -- which is strictly before Stage 5 (ready) and
	// therefore strictly before the reactor starts peers. A plugin whose
	// default behavior another plugin has claimed can stand that default down
	// here with no timing window against session establishment.
	//
	// An empty or absent list means "nothing is claimed": every plugin keeps
	// its own default. That is the fail-closed direction (see
	// ai/rules/evidence.md) -- for peer-up replay, running both the
	// owner's replay and the default self-replay produces a duplicate BGP
	// UPDATE, which is idempotent at the receiver, whereas standing down for an
	// owner that never runs loses routes outright.
	Claims []string `json:"claims,omitempty"`

	// BusCatalog carries the settled catalog of messages registered on the
	// daemon's bus (compiled-in and declared external sends), delivered at
	// Stage 2 beside Claims so every plugin sees the complete message set
	// before Stage 5 ready.
	BusCatalog []BusCatalogEntry `json:"bus-catalog,omitempty"`

	// ParticipantFilter carries this participant's own compiled bus filter
	// (allowed sends/receives and resolved target paths with remote addresses),
	// delivered generically at Stage 2 and refreshed on filter rebuild.
	ParticipantFilter *BusParticipantFilter `json:"participant-filter,omitempty"`
}

// DeclareCapabilitiesInput is the input for ze-plugin-engine:declare-capabilities (Stage 3).
//
// It names no wire shape. One answer has one encoding, so a command answer is a
// head, its records and a terminator on every connection in both directions
// (WriteRecordAnswer, answer_write.go), and there is nothing left for a peer to
// ask for.
type DeclareCapabilitiesInput struct {
	Capabilities []CapabilityDecl `json:"capabilities"`
}

// CapabilityDecl declares a BGP capability for OPEN injection.
type CapabilityDecl struct {
	NetworkInstance string      `json:"network-instance,omitempty"`
	Code            uint8       `json:"code"`
	Encoding        CapEncoding `json:"encoding,omitempty"` // hex / b64 / text
	Payload         string      `json:"payload,omitempty"`
	Peers           []string    `json:"peers,omitempty"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (decl *CapabilityDecl) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw CapabilityDecl
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*decl = CapabilityDecl(decoded)
	return nil
}

// RegistryCommand is a command in the shared registry (Stage 4).
type RegistryCommand struct {
	Name     string `json:"name"`
	Plugin   string `json:"plugin"`
	Encoding string `json:"encoding,omitempty"`
}

// ShareRegistryInput is the input for ze-plugin-callback:share-registry (Stage 4).
type ShareRegistryInput struct {
	Commands []RegistryCommand `json:"commands"`
}

// DeliverEventInput is the input for ze-plugin-callback:deliver-event (runtime).
type DeliverEventInput struct {
	Event string `json:"event"`
}

// EncodeNLRIInput is the input for ze-plugin-callback:encode-nlri (engine→plugin)
// and ze-plugin-engine:encode-nlri (plugin→engine).
type EncodeNLRIInput struct {
	Family string   `json:"family"`
	Args   []string `json:"args,omitempty"`
}

// EncodeNLRIOutput is the output for ze-plugin-engine:encode-nlri (plugin→engine).
type EncodeNLRIOutput struct {
	Hex string `json:"hex"`
}

// DecodeNLRIInput is the input for ze-plugin-callback:decode-nlri (engine→plugin)
// and ze-plugin-engine:decode-nlri (plugin→engine).
type DecodeNLRIInput struct {
	Family string `json:"family"`
	Hex    string `json:"hex"`
	// AddPath states whether each NLRI in Hex carries a 4-octet Path Identifier
	// ahead of it. RFC 7911 Section 3: "the NLRI encoding MUST be extended by
	// prepending the Path Identifier field, which is of four octets." The octets
	// do not say so themselves, so the negotiation result crosses with them.
	AddPath bool `json:"add-path,omitempty"`
	// Withdraw selects MP_UNREACH withdrawal semantics. False or absent retains
	// announcement semantics; the action MUST come from the enclosing message.
	Withdraw bool `json:"withdraw,omitempty"`
}

// DecodeNLRIOutput is the output for ze-plugin-engine:decode-nlri (plugin→engine).
type DecodeNLRIOutput struct {
	JSON json.RawMessage `json:"json"`
}

// DecodeMPReachInput is the input for ze-plugin-engine:decode-mp-reach (plugin→engine).
// Hex is the MP_REACH_NLRI attribute value (after TLV header): AFI(2)+SAFI(1)+NHLen(1)+NH+Reserved+NLRI.
type DecodeMPReachInput struct {
	Hex     string `json:"hex"`
	AddPath bool   `json:"add-path,omitempty"`
}

// DecodeMPReachOutput is the output for ze-plugin-engine:decode-mp-reach (plugin→engine).
type DecodeMPReachOutput struct {
	Family  string          `json:"family"`
	NextHop string          `json:"next-hop,omitempty"`
	NLRI    json.RawMessage `json:"nlri"`
}

// DecodeMPUnreachInput is the input for ze-plugin-engine:decode-mp-unreach (plugin→engine).
// Hex is the MP_UNREACH_NLRI attribute value (after TLV header): AFI(2)+SAFI(1)+Withdrawn.
type DecodeMPUnreachInput struct {
	Hex     string `json:"hex"`
	AddPath bool   `json:"add-path,omitempty"`
}

// DecodeMPUnreachOutput is the output for ze-plugin-engine:decode-mp-unreach (plugin→engine).
type DecodeMPUnreachOutput struct {
	Family string          `json:"family"`
	NLRI   json.RawMessage `json:"nlri"`
}

// DecodeUpdateInput is the input for ze-plugin-engine:decode-update (plugin→engine).
// Hex is the UPDATE message body (after 19-byte BGP header): Withdrawn+Attrs+NLRI.
type DecodeUpdateInput struct {
	Hex     string `json:"hex"`
	AddPath bool   `json:"add-path,omitempty"`
}

// DecodeUpdateOutput is the output for ze-plugin-engine:decode-update (plugin→engine).
// JSON contains the ze-bgp format UPDATE, same structure as deliver-event.
type DecodeUpdateOutput struct {
	JSON string `json:"json"`
}

// ExecuteCommandInput is the input for ze-plugin-callback:execute-command.
//
// Pipe is the command's own share of the pipe chain the operator typed: the
// operations the command declares (a PipeDecl with an Argument), in the order
// typed, each with its decoded argument words. The engine runs every other
// operation of the chain over the answer, so the handler computes with this
// list and answers data. It is never folded into Args. Absent (nil) means the
// line declared none: `"pipe":[{"name":"top-talkers","args":["5"]}]`.
//
// Instance is the network instance the operator named, taken out of the line
// (`show network instance red rib` runs the command `show rib` with Instance
// red). Absent means the bare command. Only a command that declares
// CommandDecl.Instance is sent one, and its handler MUST answer for it alone.
// InstanceTable is the number of that instance's route table, because a plugin
// in a process of its own holds no list of the instances.
type ExecuteCommandInput struct {
	Serial   string          `json:"serial"`
	Command  string          `json:"command"`
	Args     []string        `json:"args,omitempty"`
	Peer     string          `json:"peer,omitempty"`
	Pipe     []PipeOperation `json:"pipe,omitempty"`
	Instance string          `json:"instance,omitempty"`

	InstanceTable uint32 `json:"instance-table,omitempty"`
}

// CommandInstance is the network instance a command runs for: the name the
// operator typed and the number of its route table. The zero value is the bare
// command.
type CommandInstance struct {
	Name    string
	TableID uint32
}

// NamedInstance answers the network instance the request names.
func (in *ExecuteCommandInput) NamedInstance() CommandInstance {
	return CommandInstance{Name: in.Instance, TableID: in.InstanceTable}
}

// PipeOperation is one declared pipe operation handed to a command's handler:
// the name typed after the pipe and its argument words, decoded (quotes
// removed), in the order typed. Args is nil when the operation was typed with
// no argument, never an empty list.
type PipeOperation struct {
	Name string   `json:"name"`
	Args []string `json:"args,omitempty"`
}

// ExecuteCommandOutput is the output for ze-plugin-callback:execute-command.
type ExecuteCommandOutput struct {
	Status       string                      `json:"status"` // The actual answer verdict.
	Data         json.RawMessage             `json:"data,omitempty"`
	RecordAnswer *ExecuteCommandRecordAnswer `json:"record-answer,omitempty"` // Original record terminator on a value call.
}

// UpdateRouteInput is the input for ze-plugin-engine:update-route.
type UpdateRouteInput struct {
	NetworkInstance string `json:"network-instance,omitempty"`
	// OriginAdmissionID names a record on this authenticated accepting connection.
	// Zero is the explicit API/local rail; nonzero MUST pass independent lookup.
	OriginAdmissionID uint64 `json:"origin-admission-id,omitempty"`
	// PeerMarker is empty for a route command, or borr/eorr for one constrained
	// replay marker. Its presence requires MarkerFamily and the complete original
	// destination tuple; Command, Meta and source provenance MUST then be absent.
	PeerMarker   string `json:"peer-marker,omitempty"`
	MarkerFamily string `json:"marker-family,omitempty"`
	// DestinationOwner and DestinationSession are optional narrowing constraints,
	// never source/SENT ownership or send authority. Both MUST be supplied or
	// both omitted. A stale tuple is refused, never rebound by address.
	DestinationOwner   uint64 `json:"destination-owner,omitempty"`
	DestinationSession uint64 `json:"destination-session,omitempty"`
	// DeadlineMS opts the framed request into acknowledged cancellation. Zero
	// retains the legacy caller contract; it never represents origin admission.
	DeadlineMS   int64          `json:"deadline-ms,omitempty"`
	PeerSelector string         `json:"peer-selector,omitempty"`
	Command      string         `json:"command,omitempty"`
	Meta         map[string]any `json:"meta,omitempty"` // Optional route metadata; plumbed to CommandContext.Meta.
	// SourcePolicyEpoch is the original received provenance for retained replay.
	// Zero is unrecorded, never a request to use the source's current epoch.
	SourcePolicyEpoch uint64 `json:"source-policy-epoch"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *UpdateRouteInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw UpdateRouteInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = UpdateRouteInput(decoded)
	return nil
}

// UpdateRouteOutput is the output for ze-plugin-engine:update-route.
type UpdateRouteOutput struct {
	Announced  uint32           `json:"announced"`
	Withdrawn  uint32           `json:"withdrawn"`
	Warnings   []string         `json:"warnings,omitempty"`
	Admissions []RouteAdmission `json:"admissions,omitempty"`
	// Failure preserves the command's cause beside any earlier completed counts.
	// Transport failures remain RPC errors and carry no invented receipt.
	Failure string `json:"failure,omitempty"`
	// FailureCause classifies Failure for a caller that tracks delivery. It is
	// nonzero only beside a Failure, and zero leaves the outcome unknown.
	FailureCause UpdateRouteFailureCause `json:"failure-cause,omitempty"`
	// FilterTimedOut says that a plugin's export filter did not answer the engine
	// in time (FilterUpdateTimeout) while it judged the routes of a refresh. It is
	// set with or without a Failure: a filter whose on-error is accept lets the
	// route out. The caller asks later offers of that refresh to skip the filters.
	FilterTimedOut bool `json:"filter-timed-out,omitempty"`
	// LastUpdateID is set by an accepted BoRR that is bound to one destination
	// session. It is the message ID of the last UPDATE with a sent event that left
	// on that connection before the BoRR, whoever wrote it. Every route sent ahead of
	// the BoRR is in that event or in an earlier one, so a caller that builds its Adj-RIB-Out from
	// sent events MUST apply that event before it reads the routes of the refresh.
	// Zero says that no such UPDATE left, or that the peer was owed no BoRR.
	LastUpdateID uint64 `json:"last-update-id,omitempty"`
	// ReplayResult carries optional typed replay transaction phase and settlement
	// facts for a session-bound replay control. It is refused beside a FailureCause.
	ReplayResult *ReplayResult `json:"replay-result,omitempty"`
}

// ForwardCachedInput is the input for ze-plugin-engine:forward-cached.
// Bypasses the text-command tokenise path used by update-route.
// Destinations are peer IP addresses (strings); the engine parses them once
// at the reactor boundary. Plugin name is taken from the caller process.
type ForwardCachedInput struct {
	targetsPresent  bool            // Records an explicit empty/null raw constraint so it cannot become unbound.
	NetworkInstance string          `json:"network-instance,omitempty"`
	Targets         []ForwardTarget `json:"targets,omitempty"`
	DeadlineMS      int64           `json:"deadline-ms,omitempty"`
	IDs             []uint64        `json:"ids"`
	Destinations    []string        `json:"destinations"`
}

// ReleaseCachedInput is the input for ze-plugin-engine:release-cached.
// Acks the listed IDs for the calling plugin without forwarding to peers.
type ReleaseCachedInput struct {
	NetworkInstance string   `json:"network-instance,omitempty"`
	IDs             []uint64 `json:"ids"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *ReleaseCachedInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw ReleaseCachedInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = ReleaseCachedInput(decoded)
	return nil
}

// NLRIFraming records how a StoredRoute's NLRI bytes are framed, so the
// engine can rebuild the framing the source session used instead of guessing it
// from the bytes.
//
// RFC 7911 Section 3 makes the framing a property of the SESSION, not of the
// bytes: "the NLRI encoding MUST be extended by prepending the Path Identifier
// field, which is of four octets". A stored prefix and a stored
// path-identifier-plus-prefix are both well-formed byte strings, and nothing in
// either one says which of the two it is.
//
// The zero value is NLRIFramingUnrecorded, and that is load-bearing. StoredRoute
// crosses a JSON IPC boundary to forked plugins, so a producer built before this
// field existed omits it, and an omitted JSON value decodes to the zero value. A
// path identifier of 0 is legal (RFC 7911 Section 3 reserves no value), so a
// bare PathID of 0 would read as a valid identifier rather than as "this
// producer does not know". The framing marker is what separates the two.
type NLRIFraming uint8

const (
	// NLRIFramingUnrecorded means the producer did not record the framing. The
	// engine MUST refuse to relay such a route under a source context that
	// declares ADD-PATH: emitting a bare prefix there corrupts the destination,
	// and inventing an identifier of 0 silently merges paths.
	NLRIFramingUnrecorded NLRIFraming = iota
	// NLRIFramingPrefixOnly means NLRI holds RFC 4271 NLRI bytes with no path
	// identifier, and PathID carries the RFC 7911 identifier the source used. It
	// is 0 when the source session negotiated no ADD-PATH, which is the value an
	// NLRI iterator reports for such a session.
	NLRIFramingPrefixOnly
	// NLRIFramingSourceWire means NLRI holds the NLRI bytes exactly as the
	// source framed them, path identifiers included. PathID is not consulted.
	// The JSON ingest path of bgp-adj-rib-in (handleReceived, a forked plugin)
	// stores a whole NLRI section of a family other than plain unicast and
	// multicast this way, and relay recovery relays a survivor's NLRI as received.
	// The bridge ingest path splits every family into its routes and stores each
	// NLRIFramingPrefixOnly.
	NLRIFramingSourceWire
)

// nlriFramingNames maps each framing to its JSON wire token. Kebab-case, as
// every other enum on this contract is.
var nlriFramingNames = [...]string{
	NLRIFramingUnrecorded: "",
	NLRIFramingPrefixOnly: "prefix-only",
	NLRIFramingSourceWire: "source-wire",
}

// String returns the wire token, for diagnostics. Code MUST compare the typed
// value, never this string.
func (f NLRIFraming) String() string {
	if int(f) >= len(nlriFramingNames) {
		return ""
	}
	return nlriFramingNames[f]
}

// MarshalText emits the wire token, so the JSON contract stays readable for the
// author of a forked plugin.
func (f NLRIFraming) MarshalText() ([]byte, error) {
	return []byte(f.String()), nil
}

// UnmarshalText accepts a wire token. A token this build does not know decodes
// to NLRIFramingUnrecorded rather than failing the frame: "the producer named a
// framing we cannot honor" and "the producer named none" call for the same
// fail-closed handling at the relay, and rejecting the frame would lose every
// route in the chunk instead of the one route that cannot be encoded.
func (f *NLRIFraming) UnmarshalText(text []byte) error {
	for i, name := range nlriFramingNames {
		if name != "" && name == string(text) {
			*f = NLRIFraming(i) //nolint:gosec // i indexes nlriFramingNames, a 3-entry array
			return nil
		}
	}
	*f = NLRIFramingUnrecorded
	return nil
}

// StoredRoute is one route a plugin holds as raw wire bytes and asks the engine
// to relay on its behalf (adj-rib-in peer-up replay).
//
// It is deliberately NOT a cache id: forward-cached relays an UPDATE the engine
// still holds in recentUpdates, whereas a stored route outlives that cache (the
// consumer-ack valve drops entries within minutes) and is the only copy left when
// a peer establishes long after the UPDATE arrived.
//
// SourcePeer is the peer the route was LEARNED from. The engine needs it to pick
// the same egress transform a live forward would use -- AS_PATH prepend decisions,
// the RFC 9234 role/OTC step and export policy all key off the source. Dropping it
// (as the older "update hex ... add" replay command did) is what let the replay and
// forward rails diverge.
//
// Attr, NextHop and NLRI are the stored wire bytes. Attr is the path-attribute
// section the producer holds: it can still carry the MP_REACH_NLRI and
// MP_UNREACH_NLRI of the received UPDATE, which the engine leaves out, and it
// can lack NEXT_HOP, which the engine adds from NextHop. NextHop is the next-hop
// field in wire form. NLRI is this route's own NLRI bytes. JSON carries each as
// base64 and leaves Attr and NextHop out when they are empty.
//
// Every holder reads the three slices and MUST NOT write into them. The input of
// a call borrows them: over the DirectBridge the receiver MUST copy what it keeps
// before it returns, and the caller MUST keep the bytes unchanged until then. A
// route that a call returns owns its bytes, so its producer MUST NOT reuse them.
type StoredRoute struct {
	SourceNetworkInstance string `json:"source-network-instance,omitempty"`
	SourcePeer            string `json:"source-peer"`
	// SourceOwner and SourceReceipt are unchanged original received facts.
	// They acquire no lease: the engine verifies them against its issuing record.
	// Both zero are explicit observation/manual data, never a current-source lookup.
	SourceOwner   uint64 `json:"source-owner,string"`
	SourceReceipt uint64 `json:"source-receipt,string"`
	// SourceConnectionID is original ingress, never destination-session. On an
	// announce the engine verifies it against SourceReceipt. A receipt-free
	// withdrawal can constrain only acknowledged output of this owner/physical.
	SourceConnectionID uint64 `json:"source-connection-id,string"`
	Family             string `json:"family"`
	Attr               []byte `json:"attr,omitempty"`
	NextHop            []byte `json:"next-hop,omitempty"`
	NLRI               []byte `json:"nlri"`
	// MsgID is the original received UPDATE generation, independent of any
	// temporary message-cache identifier the relay allocates.
	MsgID uint64 `json:"msg-id,omitempty"`
	// SourcePolicyEpoch is original admission provenance, never the replay epoch.
	// Zero is unrecorded and MUST NOT be replaced with the current source epoch.
	SourcePolicyEpoch uint64 `json:"source-policy-epoch"`
	// Withdraw explicitly removes a path no longer held by the receive store.
	// Attr and NextHop are then unused; NLRI still names the path.
	Withdraw bool `json:"withdraw,omitempty"`
	// InitialUpdate marks the route as part of the destination's initial
	// routing update: a peer-up replay. While a process still owes that peer
	// its share of the update, the engine holds the peer's LIVE forwards and
	// lets a route marked here pass, so the replay reaches the peer before any
	// later change to the same prefix. A live change MUST leave it false.
	InitialUpdate bool `json:"initial-update,omitempty"`
	// ValidationChange marks a relay made because the import validation of the
	// path changed. The engine leaves it off the wire when a peer-up replay
	// already sent the destination the same received UPDATE with the same bytes.
	// A relay that answers a refresh MUST leave it false: it is then always
	// written.
	ValidationChange bool `json:"validation-change,omitempty"`
	// PathID is the RFC 7911 Path Identifier the source session used for this
	// route. It is meaningful only when NLRIFraming is NLRIFramingPrefixOnly.
	PathID uint32 `json:"path-id,omitempty"`
	// NLRIFraming says how NLRI is framed. Its zero value refuses the relay
	// under an ADD-PATH source, which is what a producer built before this field
	// existed gets.
	NLRIFraming NLRIFraming `json:"nlri-framing,omitempty"`
}

// UnmarshalJSON enforces the wire source-network-instance contract on decode.
func (route *StoredRoute) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstanceKey(data, sourceNetworkInstanceJSONKey)
	if err != nil {
		return err
	}
	type raw StoredRoute
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.SourceNetworkInstance = instance
	*route = StoredRoute(decoded)
	return nil
}

// RelayStoredRouteInput is the input for ze-plugin-engine:relay-stored-route.
// One call carries a whole peer-up replay: every stored route destined for a
// single newly-established peer, so a replay costs one RPC rather than one per
// route. Destination is that peer's IP address string; the engine resolves it at
// the reactor boundary exactly as forward-cached does.
type RelayStoredRouteInput struct {
	constraintsPresent bool          // Remembers an explicitly attempted bound raw shape.
	NetworkInstance    string        `json:"network-instance,omitempty"`
	DestinationOwner   uint64        `json:"destination-owner,string,omitempty"`
	DestinationSession uint64        `json:"destination-session,string,omitempty"`
	DeadlineMS         int64         `json:"deadline-ms,omitempty"`
	Destination        string        `json:"destination"`
	Routes             []StoredRoute `json:"routes"`
}

// RouteInstallEntry is one route a forked route-installing plugin (OSPF, IS-IS,
// ...) inserts into the engine's process-wide Loc-RIB. It carries the fields of
// locrib.Path in wire-portable form.
//
// Protocol is the redistevents protocol NAME (e.g. "ospf", "isis"), NOT the
// numeric ProtocolID: ProtocolIDs are allocated per-process by registration
// order, so the engine re-resolves the name to its own ID. AFI/SAFI are the
// numeric family identifiers (stable across processes). Prefix/NextHop/
// BackupNextHop are netip string forms; empty NextHop means "directly connected".
type RouteInstallEntry struct {
	Protocol string `json:"protocol"`
	AFI      uint16 `json:"afi"`
	SAFI     uint8  `json:"safi"`
	Prefix   string `json:"prefix"`
	Instance uint32 `json:"instance"`
	// TableID is the route table the route belongs to: 254 is the main table,
	// and 1000 to 1999 are the tables of network instances. Every entry names
	// one. The engine refuses a batch that holds an entry without it.
	TableID uint32 `json:"table-id"`
	// NextHopTableID is the table the next hop, and every ECMP member, is
	// looked up in. Zero, or an absent field, means the route's own table.
	NextHopTableID uint32 `json:"next-hop-table-id,omitempty"`
	NextHop        string `json:"next-hop,omitempty"`
	// Interface is the outgoing device name for NextHop and Weight is NextHop's
	// share of the group ECMP completes. A link-state adjacency can name the
	// device even when the gateway lies outside its IP subnet.
	Interface string `json:"interface,omitempty"`
	OnLink    bool   `json:"on-link,omitempty"`
	Weight    uint8  `json:"weight,omitempty"`
	// RouteType is the forwarding action the FIB programs, as the number
	// internal/core/rib/routetype defines: 1 unicast, 6 blackhole,
	// 7 unreachable, 8 prohibit. Zero means the plugin states no action and the
	// FIB installs an ordinary route. A discard route names no next-hop, so
	// without this field a forked plugin's blackhole arrives as a route to
	// nowhere and is dropped.
	RouteType uint8 `json:"route-type,omitempty"`
	// DistanceOverride is this one route's own administrative distance, and is
	// absent for every route that has none. The engine's Loc-RIB ranks a route
	// at the distance `rib { distance { } }` declares for its protocol, so a
	// plugin sends no protocol-wide distance; only a route whose own config
	// names one (a static route's `distance` leaf) carries it here.
	DistanceOverride *uint8   `json:"distance,omitempty"`
	Metric           uint32   `json:"metric"`
	Labels           []uint32 `json:"labels,omitempty"`
	// PathMTU is the minimum downstream frame payload MTU carried by an
	// ingress tunnel route (such as an RSVP-TE ingress LSP), including any
	// imposed label stack. Zero means unset (use the output device MTU).
	PathMTU uint32 `json:"path-mtu,omitempty"`
	// SRv6SID is the service SID selected for this path, in IPv6 text form.
	SRv6SID         string `json:"srv6-sid,omitempty"`
	IsEBGP          bool   `json:"is-ebgp,omitempty"`
	IsBGP           bool   `json:"is-bgp,omitempty"`
	AIGP            uint64 `json:"aigp,omitempty"`
	AIGPPresent     bool   `json:"aigp-present,omitempty"`
	MetricRecursive bool   `json:"metric-recursive,omitempty"`
	// LocalAggregate marks a route the plugin formed itself by aggregating more
	// specific routes. While it stands, the engine selects none of the other
	// routes the same protocol installed for the prefix, whatever their
	// distance or metric. Routes of other protocols keep ranking by distance.
	LocalAggregate bool `json:"local-aggregate,omitempty"`
	// ECMP is the route's own equal-cost next-hop set, for a plugin whose one
	// route names several. Without it a forked plugin's multipath arrives as a
	// single next-hop.
	ECMP               []RouteNextHop `json:"ecmp,omitempty"`
	BackupNextHop      string         `json:"backup-next-hop,omitempty"`
	BackupRepairLabels []uint32       `json:"backup-repair-labels,omitempty"`
	// BackupInterface and BackupOnLink are BackupNextHop's outgoing device and
	// on-link flag, as Interface and OnLink are NextHop's.
	BackupInterface string `json:"backup-interface,omitempty"`
	BackupOnLink    bool   `json:"backup-on-link,omitempty"`
	// Tag, Level and OSPFRouteType are the fields a Loc-RIB import filter may
	// read. Tag is meaningful only when HasTag is set, because 0 is a real tag.
	// Level is the IS-IS level (1 or 2) and OSPFRouteType the OSPF path type
	// as internal/core/rib/policy numbers it (1 intra-area, 2 inter-area,
	// 3 external-1, 4 external-2, 5 nssa-1, 6 nssa-2). Zero, or an older
	// plugin that omits the field, means the route does not carry it.
	Tag           uint32 `json:"tag,omitempty"`
	HasTag        bool   `json:"has-tag,omitempty"`
	Level         uint8  `json:"level,omitempty"`
	OSPFRouteType uint8  `json:"ospf-route-type,omitempty"`
}

// RouteNextHop is one member of a RouteInstallEntry's equal-cost next-hop set:
// a gateway address, an outgoing device, or both, with its share of the group.
// NextHop is the netip string form and is empty for a device-only member.
type RouteNextHop struct {
	NextHop   string `json:"next-hop,omitempty"`
	Interface string `json:"interface,omitempty"`
	OnLink    bool   `json:"on-link,omitempty"`
	Weight    uint8  `json:"weight,omitempty"`
}

// RouteInstallInput is the input for ze-plugin-engine:route-install. Routes are
// applied as a batch in one call so a whole SPF delta needs a single round-trip.
type RouteInstallInput struct {
	Routes []RouteInstallEntry `json:"routes"`
}

// RouteInstallOutput is the output for ze-plugin-engine:route-install.
type RouteInstallOutput struct {
	Installed uint32 `json:"installed"` // routes applied to the engine Loc-RIB
}

// RouteRemoveEntry identifies one route to withdraw from the engine Loc-RIB by
// its (Protocol, AFI/SAFI, Prefix, Instance, TableID) identity. Protocol is the
// name (see RouteInstallEntry).
type RouteRemoveEntry struct {
	Protocol string `json:"protocol"`
	AFI      uint16 `json:"afi"`
	SAFI     uint8  `json:"safi"`
	Prefix   string `json:"prefix"`
	Instance uint32 `json:"instance"`
	TableID  uint32 `json:"table-id"`
}

// RouteRemoveInput is the input for ze-plugin-engine:route-remove.
type RouteRemoveInput struct {
	Routes []RouteRemoveEntry `json:"routes"`
}

// RouteRemoveOutput is the output for ze-plugin-engine:route-remove.
type RouteRemoveOutput struct {
	Removed uint32 `json:"removed"` // routes withdrawn from the engine Loc-RIB
}

// RouteMetricsAddressMax bounds one next-hop resolution batch.
const RouteMetricsAddressMax = 4096

// RouteMetricsInput reads resolved next-hop distances from the engine's
// Loc-RIB for the requested mandatory TableID (254 for the main table, or
// 1000..1999 for a network instance table). A prospective route must name that
// same table. An empty address list requests only the current routing revision.
type RouteMetricsInput struct {
	NetworkInstance string   `json:"network-instance,omitempty"`
	TableID         uint32   `json:"table-id"`
	Addresses       []string `json:"addresses,omitempty"`
	// ProspectiveRoutes, when present, supplies one independent proposed
	// contribution per address. Each distance is computed after that one
	// contribution; the batch never installs routes or combines proposals.
	ProspectiveRoutes []RouteInstallEntry `json:"prospective-routes,omitempty"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *RouteMetricsInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw RouteMetricsInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = RouteMetricsInput(decoded)
	return nil
}

// RouteMetric distinguishes an unresolved hop from a resolved zero-cost path.
// RecursionLoop is true only with Resolved false: the next hop resolves through
// itself (RFC 4271 Section 9.1.2.1).
type RouteMetric struct {
	Cost          uint64 `json:"cost"`
	Resolved      bool   `json:"resolved"`
	Recursive     bool   `json:"recursive"`
	MissingAIGP   bool   `json:"missing-aigp"`
	RecursionLoop bool   `json:"recursion-loop"`
}

// RouteMetricsOutput preserves request order and names the routing revision.
type RouteMetricsOutput struct {
	Revision  uint64        `json:"revision"`
	Distances []RouteMetric `json:"distances,omitempty"`
}

// InjectWireRouteInput is the JSON-codec fallback input for
// ze-plugin-engine:inject-wire-route. The typed DirectBridge slot
// (InjectWireRouteHandler) is the hot path for in-process plugins; this shape
// gives forked/external plugins (with no typed slot) a defined socket path
// instead of an ad-hoc "bridge not available" error. UpdateBody is the BGP
// UPDATE payload (RFC 4271 Section 4.3, without the 19-byte header); it wire-
// encodes as base64 in JSON.
type InjectWireRouteInput struct {
	NetworkInstance string `json:"network-instance,omitempty"`
	TableID         uint32 `json:"table-id"`
	Protocol        string `json:"protocol"`
	PeerKey         string `json:"peer-key"`
	UpdateBody      []byte `json:"update-body"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *InjectWireRouteInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw InjectWireRouteInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = InjectWireRouteInput(decoded)
	return nil
}

// BatchValidateCommand is the existing receive-store command served by the
// configured owner. It names a command, never a configured process instance.
const BatchValidateCommand = "request bgp adj-rib-in batch-validate"

// BatchValidateInput carries the same batch on socket and direct engine RPC.
// The engine forwards it to the exact registered receive-store command owner;
// a process-local manager callback cannot identify a forked receive store.
type BatchValidateInput struct {
	Decisions []ValidationDecision `json:"decisions"`
}

// ResolveDNSInput is the input for ze-plugin-engine:resolve-dns. A plugin that
// needs a name resolved asks the engine rather than building a resolver of its
// own, so one DNS cache serves the whole daemon and `show dns cache` reports
// every query Ze made. Type is the DNS RR type code (RFC 1035 Section 3.2.2:
// A is 1, AAAA is 28).
type ResolveDNSInput struct {
	Name string `json:"name"`
	Type uint16 `json:"type"`
}

// ResolveDNSOutput carries what the engine's resolver learned. Status is the
// answer's response code in the spelling the resolver publishes (NOERROR,
// NXDOMAIN, SERVFAIL, REFUSED); the engine owns that vocabulary and this
// package transports it without a second declaration of the set.
//
// Status is what separates a name that does not exist from a server that could
// not answer: both arrive with no records, and a caller that programs firewall
// state from the answer must not empty it on a server outage.
type ResolveDNSOutput struct {
	Records []string `json:"records,omitempty"`
	TTL     uint32   `json:"ttl"`
	Status  string   `json:"status"`
}

// DispatchCommandInput is the input for ze-plugin-engine:dispatch-command.
// Plugins use this to invoke commands through the engine's command dispatcher,
// enabling inter-plugin communication via the standard routing mechanism.
type DispatchCommandInput struct {
	NetworkInstance    string `json:"network-instance,omitempty"`
	DestinationOwner   uint64 `json:"destination-owner,string,omitempty"`
	DestinationSession uint64 `json:"destination-session,string,omitempty"`
	Command            string `json:"command"`
	// The optional pair binds only commands whose registration opts in.
	PeerOwner    uint64 `json:"peer-owner,string,omitempty"`
	ConnectionID uint64 `json:"connection-id,string,omitempty"`
	DeadlineMS   int64  `json:"deadline-ms,omitempty"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *DispatchCommandInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw DispatchCommandInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = DispatchCommandInput(decoded)
	return nil
}

// DispatchCommandArgsInput is the input for ze-plugin-engine:dispatch-command-args.
// Plugins use this to invoke an exact registered command with pre-tokenized
// arguments, avoiding the command-string tokenizer for internal runtime data.
type DispatchCommandArgsInput struct {
	NetworkInstance string   `json:"network-instance,omitempty"`
	Command         string   `json:"command"`
	Args            []string `json:"args,omitempty"`
	Peer            string   `json:"peer,omitempty"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *DispatchCommandArgsInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw DispatchCommandArgsInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = DispatchCommandArgsInput(decoded)
	return nil
}

// DispatchCommandOutput is the serialized cross-process wire projection of the
// unified in-process command-result envelope (internal/component/plugin.Response)
// for ze-plugin-engine:dispatch-command. It preserves the full {status, data,
// error} shape but carries Data as json.RawMessage rather than a typed payload:
// the receiving process decodes the result without the concrete Go type, so the
// raw-JSON field is mandatory. This is deliberately NOT merged into
// plugin.Response -- it is a distinct transport layer at the process boundary,
// sharing the final command verdict vocabulary. Unlike update-route (which
// extracts only route counters), it preserves the complete response.
type DispatchCommandOutput struct {
	DestinationOwner   uint64          `json:"destination-owner,string,omitempty"`
	DestinationSession uint64          `json:"destination-session,string,omitempty"`
	PeerOwner          uint64          `json:"peer-owner,string,omitempty"`
	ConnectionID       uint64          `json:"connection-id,string,omitempty"`
	DeadlineMS         int64           `json:"deadline-ms,omitempty"`
	Status             string          `json:"status"`         // Final command verdict, including partial or aborted evaluation.
	Data               json.RawMessage `json:"data,omitempty"` // raw JSON response data (single-decode)
	Error              string          `json:"error,omitempty"`
	// Warnings remain beside a partial or failed completed record answer.
	Warnings []string `json:"warnings,omitempty"`
	// RecordAnswer retains the original walk's terminator after collapse.
	// It is untrusted boundary metadata and MUST be validated before use.
	RecordAnswer *ExecuteCommandRecordAnswer `json:"record-answer,omitempty"`

	transportComplete func()
}

// OnTransportComplete carries an accepted action across the in-process bridge
// without adding it to the serialized RPC response.
func (o *DispatchCommandOutput) OnTransportComplete(action func()) {
	if o == nil {
		return
	}
	o.transportComplete = action
}

// TransportComplete runs the accepted action after the RPC transport has
// delivered this output. Repeated calls are harmless.
func (o *DispatchCommandOutput) TransportComplete() {
	if o == nil {
		return
	}
	action := o.transportComplete
	o.transportComplete = nil
	if action != nil {
		action()
	}
}

// EmitEventInput is the input for ze-plugin-engine:emit-event.
// Plugins use this to push events into the engine's delivery pipeline,
// enabling plugin-to-plugin event communication (e.g., RPKI validation events).
type EmitEventInput struct {
	NetworkInstance string `json:"network-instance,omitempty"`
	// AwaitApplied opts into captured-subscriber application/deferred settlement.
	// False preserves ordinary enqueue-only EmitEvent behavior.
	AwaitApplied bool `json:"await-applied,omitempty"`
	// DeadlineMS bounds opt-in work at its recipient. No deadline is inferred
	// from the event payload, process name, or another request.
	DeadlineMS  int64  `json:"deadline-ms,omitempty"`
	Namespace   string `json:"namespace"`    // Event namespace (e.g., "bgp")
	EventType   string `json:"event-type"`   // Event type (e.g., "rpki")
	Direction   string `json:"direction"`    // Direction for subscriber matching (e.g., "received")
	PeerAddress string `json:"peer-address"` // Peer address for subscriber matching
	Event       string `json:"event"`        // Full JSON event string
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *EmitEventInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw EmitEventInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = EmitEventInput(decoded)
	return nil
}

// EmitEventOutput is the output for ze-plugin-engine:emit-event.
type EmitEventOutput struct {
	// Applied and DeadlineMS are explicit completion evidence for the opt-in
	// operation. An older enqueue-only host cannot satisfy this receipt.
	Applied    bool  `json:"applied,omitempty"`
	DeadlineMS int64 `json:"deadline-ms,omitempty"`
	Delivered  int   `json:"delivered"` // Number of subscribers that received the event
}

// SubscribeEventsInput is the input for ze-plugin-engine:subscribe-events.
type SubscribeEventsInput struct {
	Events   []string `json:"events,omitempty"`
	Peers    []string `json:"peers,omitempty"`
	Format   string   `json:"format,omitempty"`
	Encoding string   `json:"encoding,omitempty"` // "json" (default) or "text"
	// Namespace names the event namespace these subscriptions belong to.
	// Empty (the default and the wire-compatible value for every pre-existing
	// caller) resolves to the default namespace registered by the owning
	// protocol component ("bgp" today). A non-empty value lets a plugin
	// subscribe to a non-bgp namespace (e.g. "vpn-ipsec") at startup.
	Namespace string `json:"namespace,omitempty"`
	// Envelope, when true, asks the engine to wrap each delivered event in an
	// EventEnvelope ({namespace, event, payload}) so a plugin subscribed to
	// several event types can discriminate which one arrived without parsing
	// payload-specific fields. Empty/false preserves the bare-payload delivery
	// that every pre-existing consumer relies on.
	Envelope bool `json:"envelope,omitempty"`
}

// EventEnvelope is the JSON shape delivered to a subscriber that opted into
// enveloped delivery (SubscribeEventsInput.Envelope). It wraps the bare event
// payload JSON with its (namespace, event) identity so a multi-subscription
// plugin can tell which event arrived -- impossible for two events that share
// a payload type (e.g. vpn-ipsec sa-up vs sa-down). The envelope rides INSIDE
// the delivered event string, so it is transparent to both the deliver-event
// and deliver-batch wire paths (both carry the event as a JSON string).
type EventEnvelope struct {
	Namespace string          `json:"namespace"`
	Event     string          `json:"event"`
	Payload   json.RawMessage `json:"payload"`
	// Metadata is an optional namespace-owned value. Generic transport MUST
	// preserve it without interpreting its fields; its absence is valid for
	// events that carry no sideband delivery facts.
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

// ParseEventEnvelope unmarshals an enveloped delivered event string produced
// when the subscription opted into SubscribeEventsInput.Envelope. Plugins that
// did not opt in receive the bare payload and must not call this.
func ParseEventEnvelope(event string) (EventEnvelope, error) {
	var env EventEnvelope
	err := json.Unmarshal([]byte(event), &env)
	return env, err
}

// ReadyInput is the input for ze-plugin-engine:ready (Stage 5).
// It carries the negotiated transport and the per-process wire delivery
// parameters applied when Stage 1 Receives declarations activate before
// SignalAPIReady.
type ReadyInput struct {
	Transport string `json:"transport,omitempty"` // "bridge" for internal plugins; pipe closed after ack
	Format    string `json:"format,omitempty"`
	Encoding  string `json:"encoding,omitempty"`
	Envelope  bool   `json:"envelope,omitempty"`
}

// VerifyWarningSeverityInfo and VerifyWarningSeverityRisk are the defined
// severities for VerifyWarning. Unknown severities are logged and treated as
// VerifyWarningSeverityInfo by the transaction coordinator.
const (
	VerifyWarningSeverityInfo = "info"
	VerifyWarningSeverityRisk = "risk"
)

// SessionRoute is the hub-resolved egress route snapshot for the committing
// session's remote peer address. Unresolved fields are omitted when the route
// table cannot determine them; an absent RouteProtocol means nobody could tell
// which protocol owns the route, so each check judges the change by the
// remaining fields as if the route were its own.
type SessionRoute struct {
	EgressInterface string `json:"egress-interface,omitempty"`
	VRF             string `json:"vrf,omitempty"`
	RoutePrefix     string `json:"route-prefix,omitempty"`
	RouteProtocol   string `json:"route-protocol,omitempty"`
	NextHop         string `json:"next-hop,omitempty"`
}

// VerifyOrigin carries the trusted committing session origin and hub-resolved
// SessionRoute delivered to plugins during config verification.
type VerifyOrigin struct {
	Surface         string        `json:"surface,omitempty"`
	RemoteAddr      string        `json:"remote-addr,omitempty"`
	LocalAddr       string        `json:"local-addr,omitempty"`
	NetworkInstance string        `json:"network-instance,omitempty"`
	LocalVerified   bool          `json:"local-verified,omitempty"`
	Confirmed       bool          `json:"confirmed,omitempty"`
	SupportsConfirm bool          `json:"supports-confirm,omitempty"`
	Force           bool          `json:"force,omitempty"`
	SessionRoute    *SessionRoute `json:"session-route,omitempty"`
}

// VerifyWarning is a structured warning returned by a plugin during config
// verification or operation verification.
type VerifyWarning struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // "info" or "risk"; unknown treated as "info"
	Subject  string `json:"subject,omitempty"`
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
}

// ConfigVerifyInput is the input for ze-plugin-callback:config-verify.
// The engine sends the full candidate config sections for the plugin to validate.
type ConfigVerifyInput struct {
	Sections []ConfigSection `json:"sections"`
	Origin   *VerifyOrigin   `json:"origin,omitempty"`
}

// ConfigVerifyOutput is the output for ze-plugin-callback:config-verify.
//
// Capabilities is the plugin's whole capability declaration for the candidate
// configuration, in the shape Stage 3 sends. An accepted transaction installs
// it in place of the plugin's current declaration before any participant
// applies, so a peer the reload adds sends its OPEN with it. Absent (nil) keeps
// the current declaration: a plugin that declares no capabilities, or one that
// predates the field, sends nothing and nothing changes. An empty list removes
// every capability the plugin declared.
type ConfigVerifyOutput struct {
	Status       string                    `json:"status"`                 // "ok" or "error"
	Error        string                    `json:"error,omitempty"`        // Reason for rejection
	Capabilities *DeclareCapabilitiesInput `json:"capabilities,omitempty"` // Candidate declaration; nil keeps the current one
	Warnings     []VerifyWarning           `json:"warnings,omitempty"`     // Structured verification warnings
}

// ConfigDiffSection describes what changed in a single config root, or in the
// block of one network instance below it. When only the table or the interfaces
// of the instance changed, it carries no added, removed or changed config.
type ConfigDiffSection struct {
	Root    string `json:"root"`              // Config root name (e.g., "bgp")
	Added   string `json:"added,omitempty"`   // JSON-encoded added config
	Removed string `json:"removed,omitempty"` // JSON-encoded removed config
	Changed string `json:"changed,omitempty"` // JSON-encoded changed config
	// Resolved replaces this root's projected values. A projected root MUST
	// carry a JSON array, including [] to clear all previous values.
	Resolved string `json:"resolved,omitempty"`
	// NetworkInstance names the network instance whose block this section
	// holds. Root then crosses the list of instances with "*", as the plugin
	// declared it. Empty means a section of the default instance. A receiver
	// finds a section by Root and NetworkInstance together (SectionKey).
	NetworkInstance string `json:"network-instance,omitempty"`
	// Table is the kernel routing table of NetworkInstance in the new
	// configuration, or in the previous one when the instance is gone. A
	// commit can change the table and remove the block together, so a plugin
	// withdraws its routes from the table it installed them in, not from this
	// one.
	Table uint32 `json:"table,omitempty"`
	// Interfaces names the interfaces of NetworkInstance, sorted.
	Interfaces []string `json:"interface,omitempty"`
}

// ConfigApplyInput is the input for ze-plugin-callback:config-apply.
// The engine sends the diff between old and new config for the plugin to apply.
type ConfigApplyInput struct {
	Sections []ConfigDiffSection `json:"sections"`
}

// ConfigApplyOutput is the output for ze-plugin-callback:config-apply.
type ConfigApplyOutput struct {
	Status string `json:"status"`          // "ok" or "error"
	Error  string `json:"error,omitempty"` // Reason for failure
}

// ConfigOperationType is the label one component gives one of its own atomic
// config operations. Wire values are kebab-case so external plugin payloads
// stay stable and readable.
//
// The label is free text. The component that emits an operation owns its
// spelling and dispatches on it; no package here names one, so a config root
// joins the ordering without editing a central enumeration
// (ai/rules/principles.md). What the engine orders by is Verb plus
// Target.Kind, never the label.
type ConfigOperationType string

// OperationSectionRetire names the synthesized Phase 2 pre-teardown retire
// operation sent before Zone 2 tears down removed or table-rebound network
// instances. Plugins may declare it in Stage-1 ConfigOperations; only the core
// orchestrator synthesizes it.
const OperationSectionRetire ConfigOperationType = "section-retire"

// OperationVerb says what an operation does to the resource it targets. It is
// half of the ordering vocabulary, the target's ResourceKind being the other
// half, and it is what replaced the central operation enumeration.
//
// The empty verb means the emitter declared none. It is never read as a
// default: the planner refuses the operation and the transaction aborts, so no
// operation is ordered on a value nobody set (ai/rules/principles.md).
type OperationVerb string

const (
	VerbCreate  OperationVerb = "create"
	VerbDestroy OperationVerb = "destroy"
	VerbModify  OperationVerb = "modify"
)

// ResourceKind identifies the resource an operation targets. It is deliberately
// coarse: component-owned decomposers keep detailed semantics in Params while
// the generic solver uses resource keys for ordering.
//
// The kind is free text on the wire. The four constants below are the kinds a
// first-party decomposer emits today, and a root declaring a kind none of them
// names is ordered by identity like every other (resourceIdentity in
// internal/component/config/transaction/depgraph.go). A constant nothing emits
// is a central enumeration written for a root that never arrived, so it is not
// kept here (ai/rules/principles.md).
type ResourceKind string

const (
	ResourceInterface       ResourceKind = "interface"
	ResourceAddress         ResourceKind = "address"
	ResourcePeer            ResourceKind = "peer"
	ResourceListener        ResourceKind = "listener"
	ResourceStaticRoute     ResourceKind = "static-route"
	ResourceNetworkInstance ResourceKind = "network-instance"
)

// ConfigOperationDecl declares operation callback support during Stage 1.
type ConfigOperationDecl struct {
	Root       string                `json:"root"`
	Decompose  bool                  `json:"decompose,omitempty"`
	Operations []ConfigOperationType `json:"operations,omitempty"`
}

// ResourceRef is the solver-visible target for an operation. All fields are
// values so the payload is safe across internal and external plugin boundaries.
type ResourceRef struct {
	Kind            ResourceKind `json:"kind"`
	Name            string       `json:"name,omitempty"`
	Interface       string       `json:"interface,omitempty"`
	Address         string       `json:"address,omitempty"`
	Peer            string       `json:"peer,omitempty"`
	Port            uint16       `json:"port,omitempty"`
	Prefix          string       `json:"prefix,omitempty"`
	NextHop         string       `json:"next-hop,omitempty"`
	NetworkInstance string       `json:"network-instance,omitempty"`
}

// ConfigOperationParams carries operation-specific values. Component-owned
// decomposers interpret only the fields relevant to their operations.
type ConfigOperationParams struct {
	Name      string          `json:"name,omitempty"`
	Interface string          `json:"interface,omitempty"`
	CIDR      string          `json:"cidr,omitempty"`
	Address   string          `json:"address,omitempty"`
	Peer      string          `json:"peer,omitempty"`
	Port      uint16          `json:"port,omitempty"`
	Prefix    string          `json:"prefix,omitempty"`
	NextHop   string          `json:"next-hop,omitempty"`
	Metric    int             `json:"metric,omitempty"`
	Property  string          `json:"property,omitempty"`
	Value     string          `json:"value,omitempty"`
	OldValue  string          `json:"old-value,omitempty"`
	Spec      json.RawMessage `json:"spec,omitempty"`
	Config    json.RawMessage `json:"config,omitempty"`
	OldConfig json.RawMessage `json:"old-config,omitempty"`
	Changed   json.RawMessage `json:"changed,omitempty"`
}

// ConfigOperation is one atomic operation in an ordering-sensitive config transaction.
//
// Verb, Target, Produces and Consumes are what the engine orders by. Type is
// the emitting component's own label, carried unchanged to the owner that
// applies it. An operation MUST carry a verb: the planner refuses one that
// does not.
type ConfigOperation struct {
	ID       string                `json:"id"`
	Root     string                `json:"root"`
	Owner    string                `json:"owner"`
	Type     ConfigOperationType   `json:"type"`
	Verb     OperationVerb         `json:"verb"`
	Target   ResourceRef           `json:"target"`
	Produces []ResourceRef         `json:"produces,omitempty"`
	Consumes []ResourceRef         `json:"consumes,omitempty"`
	Params   ConfigOperationParams `json:"params,omitzero"`
	// NetworkInstance names the instance whose section of Root the operation
	// applies. Empty means the default instance.
	NetworkInstance string `json:"network-instance,omitempty"`
}

// ConfigOperationDecomposeInput is the input for
// ze-plugin-callback:config-operation-decompose.
type ConfigOperationDecomposeInput struct {
	TransactionID string            `json:"transaction-id"`
	Root          string            `json:"root"`
	Active        ConfigSection     `json:"active"`
	Candidate     ConfigSection     `json:"candidate"`
	Diff          ConfigDiffSection `json:"diff"`
	// DisturbedAddresses carries the local addresses this commit takes off
	// the host. A plugin that binds one of them emits its own stop and its
	// own start, even when its own config did not change and Diff is empty
	// (docs/architecture/config/apply-ordering.md).
	DisturbedAddresses []string `json:"disturbed-addresses,omitempty"`
}

// ConfigOperationDecomposeOutput is the output for config-operation-decompose.
type ConfigOperationDecomposeOutput struct {
	Status     string            `json:"status"`
	Error      string            `json:"error,omitempty"`
	Operations []ConfigOperation `json:"operations,omitempty"`
}

// ConfigOperationVerifyInput is the input for config-operation-verify.
type ConfigOperationVerifyInput struct {
	TransactionID string          `json:"transaction-id"`
	Operation     ConfigOperation `json:"operation"`
	DeadlineMS    int64           `json:"deadline-ms,omitempty"`
	Origin        *VerifyOrigin   `json:"origin,omitempty"`
}

// ConfigOperationVerifyOutput is the output for config-operation-verify.
type ConfigOperationVerifyOutput struct {
	Status   string          `json:"status"`
	Error    string          `json:"error,omitempty"`
	Warnings []VerifyWarning `json:"warnings,omitempty"`
}

// ConfigOperationApplyInput is the input for config-operation-apply.
type ConfigOperationApplyInput struct {
	TransactionID string          `json:"transaction-id"`
	Operation     ConfigOperation `json:"operation"`
	DeadlineMS    int64           `json:"deadline-ms,omitempty"`
}

// ConfigOperationReadiness reports side-effect readiness produced by an operation.
type ConfigOperationReadiness struct {
	Namespace string `json:"namespace"`
	EventType string `json:"event-type"`
	Resource  string `json:"resource,omitempty"`
}

// ConfigOperationApplyOutput is the output for config-operation-apply.
type ConfigOperationApplyOutput struct {
	Status    string                     `json:"status"`
	Error     string                     `json:"error,omitempty"`
	Readiness []ConfigOperationReadiness `json:"readiness,omitempty"`
}

// ConfigOperationRollbackInput is the input for config-operation-rollback.
type ConfigOperationRollbackInput struct {
	TransactionID string            `json:"transaction-id"`
	Operations    []ConfigOperation `json:"operations,omitempty"`
	DeadlineMS    int64             `json:"deadline-ms,omitempty"`
}

// ConfigOperationRollbackOutput is the output for config-operation-rollback.
type ConfigOperationRollbackOutput struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ConfigOperationCommitInput is the input for config-operation-commit.
type ConfigOperationCommitInput struct {
	TransactionID string `json:"transaction-id"`
	DeadlineMS    int64  `json:"deadline-ms,omitempty"`
}

// ConfigOperationCommitOutput is the output for config-operation-commit.
type ConfigOperationCommitOutput struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ConfigCompleteInput settles retained undo only at the whole-reload boundary.
// Accepted is irreversible; false is sent only after restoring configuration.
type ConfigCompleteInput struct {
	TransactionID string `json:"transaction-id"`
	Accepted      bool   `json:"accepted"`
	DeadlineMS    int64  `json:"deadline-ms"`
}

// ConfigCompleteOutput acknowledges actual cleanup, not admission to a queue.
type ConfigCompleteOutput struct {
	TransactionID string `json:"transaction-id"`
	Accepted      bool   `json:"accepted"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
}

// SourcePolicyOperation identifies one acknowledged source-policy transition.
// Its zero value is unspecified and MUST NOT invoke an owner.
type SourcePolicyOperation uint8

const (
	SourcePolicyUnspecified SourcePolicyOperation = iota
	SourcePolicyPrepare
	SourcePolicyApply
	SourcePolicyAbort
	SourcePolicyFinalize
)

// SourcePolicyIdentity captures the original source, not a later incarnation.
// ReceiveFrontier and TemplateGeneration may legitimately be zero.
type SourcePolicyIdentity struct {
	NetworkInstance    string `json:"network-instance,omitempty"`
	Peer               string `json:"peer"`
	PeerOwner          uint64 `json:"peer-owner"`
	SessionGeneration  uint64 `json:"session-generation"`
	PolicyEpoch        uint64 `json:"policy-epoch"`
	ReceiveFrontier    uint64 `json:"receive-frontier"`
	TemplateGeneration uint64 `json:"template-generation"`
}

// SourcePolicyInput is a raw lifecycle request. Owners MUST match the captured
// identity and retain prepare pins until abort or finalize has settled.
// Coordinators MUST use a fresh, monotonically newer target for apply, and
// for an abort after the source's epoch advanced. An abort before the epoch
// advanced (the transaction was prepared and never applied) carries target
// zero, and the owner then only releases its prepare pins: it restamps
// nothing, changes no eligibility and writes nothing downstream.
type SourcePolicyInput struct {
	TransactionID   string                `json:"transaction-id"`
	Operation       SourcePolicyOperation `json:"operation"`
	Source          SourcePolicyIdentity  `json:"source"`
	NextPolicyEpoch uint64                `json:"next-policy-epoch"`
	DeadlineMS      int64                 `json:"deadline-ms"`
}

// SourcePolicyOutput acknowledges owner work and downstream settlement, not
// queue admission. Owners MUST echo the exact request identity and target.
type SourcePolicyOutput struct {
	TransactionID   string                `json:"transaction-id"`
	Operation       SourcePolicyOperation `json:"operation"`
	Source          SourcePolicyIdentity  `json:"source"`
	NextPolicyEpoch uint64                `json:"next-policy-epoch"`
	Status          string                `json:"status"`
	Error           string                `json:"error,omitempty"`
}

// ByeInput is the input for ze-plugin-callback:bye (shutdown).
type ByeInput struct {
	Reason string `json:"reason,omitempty"`
}

// ValidateOpenCapability is a single capability from an OPEN message,
// represented as code + raw value bytes in hex (no TLV envelope).
type ValidateOpenCapability struct {
	Code uint8  `json:"code"`
	Hex  string `json:"hex"`
}

// ValidateOpenMessage represents one side of the OPEN exchange for validation.
type ValidateOpenMessage struct {
	ASN          uint32                   `json:"asn"`
	RouterID     string                   `json:"router-id"`
	HoldTime     uint16                   `json:"hold-time"`
	Capabilities []ValidateOpenCapability `json:"capabilities,omitempty"`
}

// ValidateOpenInput is the input for ze-plugin-callback:validate-open.
// The engine sends both local and remote OPENs for the plugin to validate.
//
// Peer is the peer's configured name, so a plugin looks its config up by the
// key the operator's document holds. Group is the second identity, and a peer
// created from a dynamic group's template has ONLY that one. The engine names
// such a peer "dyn-<addr>" when a connection arrives, and neither that name nor
// its address appears in the config the plugin read. Without Group a plugin
// resolves no config for that peer, and every per-peer decision it makes takes
// its permissive branch.
//
// Group is omitted for a peer that stands alone, so a plugin built against an
// older SDK reads the same message it always read.
//
// Generation orders this OPEN against the state events of the same peer name.
// It is the newest forward generation the engine had issued when it asked,
// and every session generation is issued from that one clock. A down whose
// session-generation is above it was issued after this OPEN was validated; a
// down at or below it was issued before. A removal down is issued as the
// engine deletes the peer, so one still queued when a peer created again
// under the same name validates its OPEN names a generation at or below that
// OPEN's, and a plugin that keyed state on the OPEN keeps it. The removal of
// the peer this OPEN belongs to names a generation above it. Zero only from an
// engine that does not stamp it.
type ValidateOpenInput struct {
	NetworkInstance string `json:"network-instance,omitempty"`
	// Provisional validates an incoming connection that has not been selected.
	// A plugin MUST check policy but MUST NOT publish peer-scoped learned state
	// when true. Selection repeats the exact OPEN pair with false before the
	// connection can publish peer-up or deliver routes. False is selected.
	Provisional bool `json:"provisional"`
	// Repeated gives a process that started after the session came up the OPEN
	// pair of that session, before any of its filters judges a route. The session
	// is up and stays up: a refusal ends nothing, and the engine reports it. A
	// plugin MUST learn from the pair what it learns from a selected one, unless
	// it already learned from an OPEN of this peer whose Generation is the same or
	// newer. Absent from every other request.
	Repeated   bool                `json:"repeated,omitempty"`
	Peer       string              `json:"peer"`
	Group      string              `json:"group,omitempty"`
	Generation uint64              `json:"generation,omitempty"`
	Local      ValidateOpenMessage `json:"local"`
	Remote     ValidateOpenMessage `json:"remote"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *ValidateOpenInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw ValidateOpenInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = ValidateOpenInput(decoded)
	return nil
}

// ValidateOpenOutput is the output for ze-plugin-callback:validate-open.
// A plugin returns Accept=true to allow the session, or Accept=false with
// NOTIFICATION code/subcode to reject it. A rejection whose NotifyCode is zero or
// absent is sent as OPEN Message Error (2) with subcode 0, and its NotifySubcode
// is ignored.
type ValidateOpenOutput struct {
	Accept        bool   `json:"accept"`
	NotifyCode    uint8  `json:"notify-code,omitempty"`
	NotifySubcode uint8  `json:"notify-subcode,omitempty"`
	Reason        string `json:"reason,omitempty"`
}
