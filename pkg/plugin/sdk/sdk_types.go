// Design: docs/architecture/api/process-protocol.md — re-exported RPC type aliases
// Overview: sdk.go — plugin SDK core
//
// These type aliases re-export canonical types from pkg/plugin/rpc and
// pkg/plugin so that external plugin authors only need to import the sdk
// package. This decouples the public SDK surface from the internal RPC wire
// types — rpc can be restructured without breaking plugin code.
//
// For the canonical type definitions and field documentation, see:
//   pkg/plugin/rpc/types.go
//   pkg/plugin/records.go

package sdk

import (
	"context"
	"time"

	"github.com/ze-software/ze/pkg/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Row is one row of a record answer, as the bytes it appends to a buffer the
// caller owns rather than the bytes it allocates.
type Row = plugin.Row

// Record is one line of a record answer: a row the command produced, or a row
// it rejected while the walk continued.
type Record = plugin.Record

// Records is the walk a command handler answers with instead of the collection,
// so one row at a time reaches the wire.
type Records = plugin.Records

// Registration is the SDK name for the declare-registration input (Stage 1).
type Registration = rpc.DeclareRegistrationInput

// RoutingActivateInput is the input for ze-plugin-callback:routing-activate.
type RoutingActivateInput = rpc.RoutingActivateInput

// RoutingActivateOutput is the output for ze-plugin-callback:routing-activate.
type RoutingActivateOutput = rpc.RoutingActivateOutput

// FailurePolicy is what a plugin asks ze to do when the plugin fails. A plugin
// declares it in Registration.FailurePolicy, and omitting it means "carry on
// without me".
type FailurePolicy = rpc.FailurePolicy

// The three answers a plugin can give about its own failure. FailureRestart is
// also the plugin's consent to being started again: without it, a configuration
// asking to respawn this plugin stops the daemon at startup.
const (
	FailureRestart = rpc.FailureRestart
	FailureIgnore  = rpc.FailureIgnore
	FailureFatal   = rpc.FailureFatal
)

// FamilyDecl declares an address family the plugin handles.
type FamilyDecl = rpc.FamilyDecl

// CommandDecl declares a command the plugin provides.
type CommandDecl = rpc.CommandDecl

// CommandFailureDecl declares one operational failure mode of a command.
type CommandFailureDecl = rpc.CommandFailureDecl

// CommandExampleDecl declares one canonical example invocation of a command.
type CommandExampleDecl = rpc.CommandExampleDecl

// SchemaDecl declares one YANG module the plugin provides; Registration.Schemas
// holds one for each module.
type SchemaDecl = rpc.SchemaDecl

// ParticipantNodeDecl declares a YANG schema node whose configured entries are
// participants on the message bus.
type ParticipantNodeDecl = rpc.ParticipantNodeDecl

// MessageTagDecl declares one tag carried by a bus message or matched by a
// reception filter.
type MessageTagDecl = rpc.MessageTagDecl

// MessageSendDecl declares one message kind a participant may send on the bus.
type MessageSendDecl = rpc.MessageSendDecl

// MessageReceiveDecl declares one message kind a participant is willing to
// receive on the bus.
type MessageReceiveDecl = rpc.MessageReceiveDecl

// BusCatalogEntry describes one message registered on the daemon's bus,
// delivered at Stage 2 configure beside Claims.
type BusCatalogEntry = rpc.BusCatalogEntry

// BusFilterTarget identifies one resolved participant reachable through a
// compiled bus filter rule.
type BusFilterTarget = rpc.BusFilterTarget

// BusFilterRule describes one compiled send or receive rule in a participant's
// bus filter.
type BusFilterRule = rpc.BusFilterRule

// BusParticipantFilter carries one participant's own compiled bus filter,
// delivered at Stage 2 configure and on delivery-graph rebuilds.
type BusParticipantFilter = rpc.BusParticipantFilter

// DeclareCapabilitiesInput is the input for declare-capabilities (Stage 3).
type DeclareCapabilitiesInput = rpc.DeclareCapabilitiesInput

// CapabilityDecl declares a BGP capability for OPEN injection.
type CapabilityDecl = rpc.CapabilityDecl

// ConfigSection is a config section delivered during Stage 2.
type ConfigSection = rpc.ConfigSection

// RegistryCommand is a command in the shared registry (Stage 4).
type RegistryCommand = rpc.RegistryCommand

// UpdateRouteOutput is the output for update-route (runtime).
type UpdateRouteOutput = rpc.UpdateRouteOutput

// ReplayPhase is the lifecycle phase of a session-bound replay transaction.
type ReplayPhase = rpc.ReplayPhase

// ReplayPhase values identify the wire lifecycle phase of a replay transaction.
const (
	ReplayPhaseUnspecified = rpc.ReplayPhaseUnspecified
	ReplayPhasePrepared    = rpc.ReplayPhasePrepared
	ReplayPhaseCommitted   = rpc.ReplayPhaseCommitted
	ReplayPhaseCancelled   = rpc.ReplayPhaseCancelled
)

// ReplayResult carries optional typed replay transaction settlement facts.
type ReplayResult = rpc.ReplayResult

// CurrentExportOfferStatus is the explicit answer status of current-export-offer.
type CurrentExportOfferStatus = rpc.CurrentExportOfferStatus

// CurrentExportOfferStatus values: wire form is "offered", "absent", "unresolved".
const (
	CurrentExportOfferUnspecified = rpc.CurrentExportOfferUnspecified
	CurrentExportOfferOffered     = rpc.CurrentExportOfferOffered
	CurrentExportOfferAbsent      = rpc.CurrentExportOfferAbsent
	CurrentExportOfferUnresolved  = rpc.CurrentExportOfferUnresolved
)

// CurrentExportOfferInput is the input for ze-plugin-callback:current-export-offer.
type CurrentExportOfferInput = rpc.CurrentExportOfferInput

// CurrentExportOfferOutput is the output for ze-plugin-callback:current-export-offer.
type CurrentExportOfferOutput = rpc.CurrentExportOfferOutput

// CurrentExportOfferPayload carries renewed source and route facts for an offer.
type CurrentExportOfferPayload = rpc.CurrentExportOfferPayload

// ExecuteCommandOutput is the output for execute-command (runtime).
type ExecuteCommandOutput = rpc.ExecuteCommandOutput

// PipeOperation is one pipe operation the command declares, handed to its
// ExecuteCommandHandler (runtime).
type PipeOperation = rpc.PipeOperation

// CommandInstance is the network instance a command runs for, handed to its
// ExecuteInstanceCommandHandler (runtime).
type CommandInstance = rpc.CommandInstance

// DispatchCommandOutput is the output for dispatch-command (runtime).
type DispatchCommandOutput = rpc.DispatchCommandOutput

// ConfigDiffSection describes what changed in a single config root (reload).
type ConfigDiffSection = rpc.ConfigDiffSection

// ConfigVerifyOutput is the output for config-verify (reload).
type ConfigVerifyOutput = rpc.ConfigVerifyOutput

// VerifyOrigin carries the trusted committing session origin and hub-resolved
// SessionRoute delivered to plugins during config verification.
type VerifyOrigin = rpc.VerifyOrigin

// SessionRoute is the hub-resolved egress route snapshot for the committing
// session's remote peer address.
type SessionRoute = rpc.SessionRoute

// VerifyWarning is a structured warning returned by a plugin during config
// verification or operation verification.
type VerifyWarning = rpc.VerifyWarning

// ConfigApplyOutput is the output for config-apply (reload).
type ConfigApplyOutput = rpc.ConfigApplyOutput

// ConfigOperationDecl declares operation callback support during Stage 1.
type ConfigOperationDecl = rpc.ConfigOperationDecl

// ConfigOperationType is the plugin's own label for one of its atomic config
// operations. The engine carries it unchanged and never compares it.
type ConfigOperationType = rpc.ConfigOperationType

// OperationVerb says what an operation does to the resource it targets. The
// engine orders by the verb plus the target's ResourceKind, so every operation
// a plugin emits MUST carry one.
type OperationVerb = rpc.OperationVerb

// ConfigOperation is one atomic operation in an ordering-sensitive config transaction.
type ConfigOperation = rpc.ConfigOperation

// ConfigOperationParams carries operation-specific values.
type ConfigOperationParams = rpc.ConfigOperationParams

// ResourceKind identifies the resource an operation targets.
type ResourceKind = rpc.ResourceKind

// ResourceRef is the solver-visible target for an operation.
type ResourceRef = rpc.ResourceRef

// Operation verb values. There is no list of operation labels here: a label
// belongs to the plugin that emits it.
const (
	VerbCreate  = rpc.VerbCreate
	VerbDestroy = rpc.VerbDestroy
	VerbModify  = rpc.VerbModify
)

// Resource kind values.
const (
	ResourceInterface   = rpc.ResourceInterface
	ResourceAddress     = rpc.ResourceAddress
	ResourcePeer        = rpc.ResourcePeer
	ResourceListener    = rpc.ResourceListener
	ResourceStaticRoute = rpc.ResourceStaticRoute
)

// ConfigOperationDecomposeInput is the input for config-operation-decompose.
type ConfigOperationDecomposeInput = rpc.ConfigOperationDecomposeInput

// ConfigOperationDecomposeOutput is the output for config-operation-decompose.
type ConfigOperationDecomposeOutput = rpc.ConfigOperationDecomposeOutput

// ConfigOperationVerifyInput is the input for config-operation-verify.
type ConfigOperationVerifyInput = rpc.ConfigOperationVerifyInput

// ConfigOperationVerifyOutput is the output for config-operation-verify.
type ConfigOperationVerifyOutput = rpc.ConfigOperationVerifyOutput

// ConfigOperationApplyInput is the input for config-operation-apply.
type ConfigOperationApplyInput = rpc.ConfigOperationApplyInput

// ConfigOperationApplyOutput is the output for config-operation-apply.
type ConfigOperationApplyOutput = rpc.ConfigOperationApplyOutput

// ConfigOperationRollbackInput is the input for config-operation-rollback.
type ConfigOperationRollbackInput = rpc.ConfigOperationRollbackInput

// ConfigOperationRollbackOutput is the output for config-operation-rollback.
type ConfigOperationRollbackOutput = rpc.ConfigOperationRollbackOutput

// ConfigOperationCommitInput is the input for config-operation-commit.
type ConfigOperationCommitInput = rpc.ConfigOperationCommitInput

// ConfigOperationCommitOutput is the output for config-operation-commit.
type ConfigOperationCommitOutput = rpc.ConfigOperationCommitOutput

// ConfigCompleteInput identifies the whole-reload completion and its deadline.
type ConfigCompleteInput = rpc.ConfigCompleteInput

// ValidateOpenInput is the input for validate-open (OPEN validation).
type ValidateOpenInput = rpc.ValidateOpenInput

// ValidateOpenOutput is the output for validate-open (OPEN validation).
type ValidateOpenOutput = rpc.ValidateOpenOutput

// ValidateOpenMessage represents one side of the OPEN exchange.
type ValidateOpenMessage = rpc.ValidateOpenMessage

// ValidateOpenCapability is a single capability from an OPEN message.
type ValidateOpenCapability = rpc.ValidateOpenCapability

// PeerReadyInput is the input for peer-ready (may this peer start).
type PeerReadyInput = rpc.PeerReadyInput

// PeerReadyOutput is the output for peer-ready.
type PeerReadyOutput = rpc.PeerReadyOutput

// The answers a PeerReadyHandler gives.
const (
	PeerReadyStart   = rpc.PeerReadyStart
	PeerReadyWait    = rpc.PeerReadyWait
	PeerReadyNeedsAS = rpc.PeerReadyNeedsAS
)

// DecodeNLRIOutput is the output for decode-nlri (plugin→engine).
type DecodeNLRIOutput = rpc.DecodeNLRIOutput

// EncodeNLRIOutput is the output for encode-nlri (plugin→engine).
type EncodeNLRIOutput = rpc.EncodeNLRIOutput

// DecodeMPReachOutput is the output for decode-mp-reach (plugin→engine).
type DecodeMPReachOutput = rpc.DecodeMPReachOutput

// DecodeMPUnreachOutput is the output for decode-mp-unreach (plugin→engine).
type DecodeMPUnreachOutput = rpc.DecodeMPUnreachOutput

// DecodeUpdateOutput is the output for decode-update (plugin→engine).
type DecodeUpdateOutput = rpc.DecodeUpdateOutput

// PipeDecl declares, for one of the plugin's own commands, a pipe alias (an
// Expansion) or a pipe operation its handler runs (an Argument).
type PipeDecl = rpc.PipeDecl

// ProtocolProviderDecl declares that the plugin answers, for one protocol, a
// command another owner opened to protocol providers (Registration.ProtocolProviders).
type ProtocolProviderDecl = rpc.ProtocolProviderDecl

// ProviderViewDecl declares one view a protocol provider adds to the command
// it answers.
type ProviderViewDecl = rpc.ProviderViewDecl

// RedirectEntryDecl is one entry of a leftover-word redirect, a protocol
// provider's (ProtocolProviderDecl.Redirect) or a command's
// (CommandDecl.LeftoverRedirect).
type RedirectEntryDecl = rpc.RedirectEntryDecl

// EnricherDecl declares a show enricher the plugin provides.
type EnricherDecl = rpc.EnricherDecl

// EnrichShowInput is the input for enrich-show (runtime callback).
type EnrichShowInput = rpc.EnrichShowInput

// EnrichShowOutput is the output for enrich-show (runtime callback).
type EnrichShowOutput = rpc.EnrichShowOutput

// DoctorCheckDecl declares a doctor readiness check the plugin provides.
type DoctorCheckDecl = rpc.DoctorCheckDecl

// DoctorCheckPhase determines when a doctor check runs relative to config loading.
type DoctorCheckPhase = rpc.DoctorCheckPhase

// DoctorCheckPhase values: wire form is "pre-config", "missing-config",
// "parsed-config", "post-config", "runtime". A runtime check reads the
// running plugin's live state and runs only on the daemon route (show doctor),
// never in a local ze doctor process.
const (
	DoctorPhasePreConfig     = rpc.DoctorPhasePreConfig
	DoctorPhaseMissingConfig = rpc.DoctorPhaseMissingConfig
	DoctorPhaseParsedConfig  = rpc.DoctorPhaseParsedConfig
	DoctorPhasePostConfig    = rpc.DoctorPhasePostConfig
	DoctorPhaseRuntime       = rpc.DoctorPhaseRuntime
)

// DoctorCheckDiagnostic is a single diagnostic result from a plugin doctor check.
// Its Fix carries the command that clears the problem, alone, drawn on its
// own line by every surface.
type DoctorCheckDiagnostic = rpc.DoctorCheckDiagnostic

// FilterDecl declares a named route filter the plugin offers.
type FilterDecl = rpc.FilterDecl

// FilterFieldRaw is the declarable read for the raw UPDATE body.
const FilterFieldRaw = rpc.FilterFieldRaw

// FilterUpdateInput is the input for filter-update (runtime callback).
type FilterUpdateInput = rpc.FilterUpdateInput

// FilterUpdateOutput is the output for filter-update (runtime callback).
type FilterUpdateOutput = rpc.FilterUpdateOutput

// FilterAction is the typed wire decision for a filter-update response.
type FilterAction = rpc.FilterAction

// FilterAction values: wire form is "accept", "reject", "modify", "withdraw".
const (
	FilterUnspecified = rpc.FilterUnspecified
	FilterAccept      = rpc.FilterAccept
	FilterReject      = rpc.FilterReject
	FilterModify      = rpc.FilterModify
	FilterWithdraw    = rpc.FilterWithdraw
)

// FilterDirection is the typed wire direction for a FilterDecl.
type FilterDirection = rpc.FilterDirection

// FilterDirection values: wire form is "import", "export", "both".
const (
	FilterDirectionUnspecified = rpc.FilterDirectionUnspecified
	FilterImport               = rpc.FilterImport
	FilterExport               = rpc.FilterExport
	FilterBoth                 = rpc.FilterBoth
)

// OnErrorPolicy is the typed failure policy for a FilterDecl.
type OnErrorPolicy = rpc.OnErrorPolicy

// OnErrorPolicy values: wire form is "reject", "accept".
const (
	OnErrorUnspecified = rpc.OnErrorUnspecified
	OnErrorReject      = rpc.OnErrorReject
	OnErrorAccept      = rpc.OnErrorAccept
)

// CapEncoding is the typed payload encoding for a CapabilityDecl.
type CapEncoding = rpc.CapEncoding

// CapEncoding values: wire form is "hex", "b64", "text".
const (
	CapEncodingUnspecified = rpc.CapEncodingUnspecified
	CapEncodingHex         = rpc.CapEncodingHex
	CapEncodingBase64      = rpc.CapEncodingBase64
	CapEncodingText        = rpc.CapEncodingText
)

// InteractiveTerminal describes the terminal requested for an interactive
// session.
type InteractiveTerminal struct {
	Term string
	Cols int
	Rows int
}

// InteractiveRequest carries the validated metadata passed to
// InteractiveOpenHandler.
type InteractiveRequest struct {
	SessionID     string
	Command       string
	Args          []string
	Caller        string
	Surface       string
	RemoteAddress string
	Terminal      *InteractiveTerminal
}

// InteractiveLimits carries the idle and absolute session limits returned on
// interactive-open.
type InteractiveLimits struct {
	IdleTimeout     time.Duration
	AbsoluteTimeout time.Duration
}

// InteractiveExit describes how a plugin-side interactive session ended.
type InteractiveExit struct {
	ExitStatus *int
	Signal     string
	Reason     string
}

// InteractiveOpenHandler opens one plugin-side interactive command session.
// Register callbacks on session before returning its limits.
type InteractiveOpenHandler func(ctx context.Context, session *InteractiveSession, req InteractiveRequest) (InteractiveLimits, error)
