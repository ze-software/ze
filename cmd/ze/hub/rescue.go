// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: main.go -- runYANGConfig records text-refusal exits and invokes ConfigRescue after teardown.

package hub

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/yang"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// EnvConfigRescueMark is the private single-exec handoff variable carrying
// safe refusal metadata from the first process to the second. The second
// process removes it from both OS environment and env cache before starting
// any plugin.
const EnvConfigRescueMark = "ze.internal.config.rescue"

var _ = env.MustRegister(env.EnvEntry{
	Key:         EnvConfigRescueMark,
	Type:        env.TypeString,
	Description: "Internal single-exec handoff mark for starting an earlier configuration",
	Private:     true,
})

// RescueReason identifies which startup text-refusal exit requested the
// earlier accepted configuration.
type RescueReason uint8

const (
	RescueReasonUnspecified RescueReason = iota
	RescueReasonLocalCA
	RescueReasonPluginSchema
	RescueReasonLoadConfig
	RescueReasonPluginHub
	RescueReasonSchemaEvolution
)

// label answers the safe static setting label for a refusal without a
// structured YANG path.
func (r RescueReason) label() string {
	switch r {
	case RescueReasonLocalCA:
		return "pki local-ca"
	case RescueReasonPluginSchema:
		return "plugin schema"
	case RescueReasonPluginHub:
		return "plugin hub"
	case RescueReasonSchemaEvolution:
		return "schema evolution"
	case RescueReasonLoadConfig, RescueReasonUnspecified:
		return ""
	default:
		return ""
	}
}

func (r RescueReason) valid() bool {
	switch r {
	case RescueReasonLocalCA, RescueReasonPluginSchema, RescueReasonLoadConfig,
		RescueReasonPluginHub, RescueReasonSchemaEvolution:
		return true
	case RescueReasonUnspecified:
		return false
	default:
		return false
	}
}

// RescueRequest describes a startup configuration text refusal handed from
// runYANGConfig to ConfigRescue after startup teardown finishes.
// RefusedData stays in memory only and is never serialized into the mark.
type RescueRequest struct {
	ConfigPath  string
	Reason      RescueReason
	Cause       error
	RefusedData []byte
	// Pushed says that the refused text is the one of a pushed file
	// (PushedTry). The stored configuration was not refused, so the launcher
	// starts Ze again without the mark, as an ordinary start.
	Pushed bool
}

// RescueMark carries only safe refusal metadata across the single self-exec.
// It MUST never hold the refused value or a raw source line.
type RescueMark struct {
	ConfigPath  string       `json:"config-path"`
	Reason      RescueReason `json:"reason"`
	SettingPath string       `json:"setting-path,omitempty"`
	Line        int          `json:"line,omitempty"`
}

// RescueLeftOut describes a service block or data-plane feature left out when
// the earlier configuration started.
type RescueLeftOut struct {
	Service string
	Display string
}

// RescueState holds the active rescue state for this daemon process, binding
// the two-answer store handle and confirm window refusal gate to it.
type RescueState struct {
	Mark         RescueMark
	RunningData  []byte
	RunningStamp time.Time
	SourceMode   storage.ConfigSource
	LeftOut      []RescueLeftOut
	RollbackRev  int
}

// HasRunning reports whether earlier configuration bytes have been loaded.
func (s *RescueState) HasRunning() bool {
	return s != nil && len(s.RunningData) > 0
}

// WithRunning returns a copy of s carrying the earlier version bytes and stamp
// loaded from storage.
func (s *RescueState) WithRunning(data []byte, stamp time.Time) *RescueState {
	next := *s
	next.RunningData = append([]byte(nil), data...)
	next.RunningStamp = stamp
	return &next
}

// WithReportDetails returns a copy of s carrying the resolved source mode,
// any blocks or features left out at start, and the rollback revision index of
// the running version (0 when unavailable).
func (s *RescueState) WithReportDetails(sourceMode storage.ConfigSource, leftOut []RescueLeftOut, rollbackRev int) *RescueState {
	next := *s
	next.SourceMode = sourceMode
	next.LeftOut = append([]RescueLeftOut(nil), leftOut...)
	next.RollbackRev = rollbackRev
	return &next
}

var activeRescue atomic.Pointer[RescueState]

// onRescueEnded, when set, runs after an accepted configuration clears the
// rescue view, state, and confirm window gate.
var onRescueEnded atomic.Pointer[func()]

// SetOnRescueEnded installs or clears the callback invoked when an accepted
// configuration ends the rescue.
func SetOnRescueEnded(fn func()) {
	if fn == nil {
		onRescueEnded.Store(nil)
		return
	}
	onRescueEnded.Store(&fn)
}

// endRescue clears the rescue overlay on store, activeRescue, and the window's
// rescue gate, then notifies onRescueEnded if installed. Callers MUST call
// recordRecoveryIfSettled after endRescue so the newly accepted active version
// becomes the new recovery pointer.
func endRescue(store storage.Storage, window *confirm.Window) {
	storage.ClearRescueRunning(store)
	SetActiveRescue(nil)
	if window != nil {
		window.SetRescueGate(nil)
	}
	if cb := onRescueEnded.Load(); cb != nil && *cb != nil {
		(*cb)()
	}
}

// newRescueGate builds the confirm.RescueGate enforcing the active rescue
// policy for store. Changes are always refused; replacements are allowed on
// stored configurations and refused on explicit files; fleet hub pushes are
// allowed so an accepted push can end the rescue.
func newRescueGate(store storage.Storage) confirm.RescueGate {
	return func(kind confirm.WriteKind) error {
		state := activeRescue.Load()
		if state == nil {
			return nil
		}
		sourceMode := storage.SourceMode(store)
		switch kind {
		case confirm.WriteChange:
			return confirm.WrapRescueRefusal(rescueChangeRefusal(state.Mark, sourceMode))
		case confirm.WriteReplacement:
			if sourceMode == storage.ConfigSourceFile {
				return confirm.WrapRescueRefusal(rescueFileReplacementRefusal(state.Mark))
			}
			return nil
		case confirm.WriteHubPush:
			return nil
		case confirm.WriteKindUnspecified:
			return confirm.ErrWriteKindUnspecified
		default:
			return confirm.ErrWriteKindUnspecified
		}
	}
}

// rescueChangeRefusal builds the operator error for any config change refused
// while Ze runs an earlier configuration. It never mentions the refused value
// or internal terminology.
func rescueChangeRefusal(mark RescueMark, sourceMode storage.ConfigSource) *opererr.Error {
	location := FormatRescueLocation(mark)
	if sourceMode == storage.ConfigSourceFile {
		return opererr.New(
			"the configuration was not changed: Ze runs an earlier configuration",
			"the change would leave out what is in "+mark.ConfigPath+", which Ze refused"+location,
			"correct "+mark.ConfigPath+", then run: ze signal reload",
		)
	}
	name := filepath.Base(mark.ConfigPath)
	return opererr.New(
		"the configuration was not changed: Ze runs an earlier configuration",
		"the change would leave out what is in the stored configuration "+name+", which Ze refused"+location,
		"correct a copy of the text, then run: ze config import --name "+name+" <file>",
	)
}

// rescueFileReplacementRefusal builds the operator error for a replacement
// command refused against an explicit file while Ze runs an earlier
// configuration.
func rescueFileReplacementRefusal(mark RescueMark) *opererr.Error {
	location := FormatRescueLocation(mark)
	return opererr.New(
		"the configuration was not replaced: Ze runs an earlier configuration",
		"the explicit file "+mark.ConfigPath+" holds the operator's edit, which Ze refused"+location,
		"correct "+mark.ConfigPath+", then run: ze signal reload",
	)
}

// updateRescueMarkOnRefusal refreshes activeRescue's Mark metadata when a
// signal reload is refused while running an earlier configuration. It skips
// contention errors so the reported refusal stays truthful.
func updateRescueMarkOnRefusal(configPath string, err error) {
	state := activeRescue.Load()
	if state == nil {
		return
	}
	if errors.Is(err, pluginserver.ErrReloadInProgress) {
		return
	}
	if errors.Is(err, storage.ErrCandidateExists) {
		return
	}
	mark := BuildRescueMark(RescueRequest{
		ConfigPath: configPath,
		Reason:     RescueReasonLoadConfig,
		Cause:      err,
	})
	next := *state
	next.Mark = mark
	SetActiveRescue(&next)
}

// SetActiveRescue records or clears the active rescue state for this process.
func SetActiveRescue(state *RescueState) {
	activeRescue.Store(state)
}

// ActiveRescue returns the active rescue state for this process, or nil during
// a normal start.
func ActiveRescue() *RescueState {
	return activeRescue.Load()
}

// ConfigRescue, when set by cmd/ze, receives startup text-refusal requests
// from runYANGConfig once cleanup has returned without a waiting stop signal.
//
// MUST be set before Run or RunWithManagedClient is called, and never after.
var ConfigRescue func(req RescueRequest)

// newRescueRequest builds a RescueRequest when cause is a configuration text
// refusal eligible for starting an earlier configuration. It returns nil for
// stdin, nil causes, host verdicts on any text but a pushed one, and starts owned
// by ConfigRefused (the first configuration a managed device fetched).
func newRescueRequest(configPath string, reason RescueReason, cause error) *RescueRequest {
	if cause == nil {
		return nil
	}
	if configPath == "-" {
		return nil
	}
	pushed := activePushedTry.Load() != nil
	// A verdict about this host would refuse an earlier configuration too, so
	// the start ends. A pushed text gives way to the stored configuration, which
	// can hold nothing this host refuses.
	if diagnostic.IsHostVerdict(cause) && !pushed {
		return nil
	}
	// The first configuration a managed device fetched owns its refusal
	// handling in place of starting an earlier configuration.
	if ConfigRefused != nil {
		return nil
	}
	return &RescueRequest{
		ConfigPath: configPath,
		Reason:     reason,
		Cause:      cause,
		Pushed:     pushed,
	}
}

// BuildRescueMark extracts safe refusal metadata from req without ever copying
// a refused value or raw source line.
func BuildRescueMark(req RescueRequest) RescueMark {
	mark := RescueMark{
		ConfigPath: req.ConfigPath,
		Reason:     req.Reason,
	}
	if valErr, ok := errors.AsType[*yang.ValidationError](req.Cause); ok {
		if valErr.LineNumber > 0 {
			mark.Line = valErr.LineNumber
		}
		if valErr.Path != "" {
			mark.SettingPath = valErr.Path
			return mark
		}
	}
	if lineErr, ok := errors.AsType[*zeconfig.LineError](req.Cause); ok {
		if lineErr.Line() > 0 {
			mark.Line = lineErr.Line()
		}
		if field, ok := extractInvalidValueField(lineErr.Message()); ok {
			mark.SettingPath = field
			return mark
		}
	}
	mark.SettingPath = req.Reason.label()
	return mark
}

// extractInvalidValueField extracts only the setting name from parser errors
// formatted as "invalid value for <field>: ...". Any other message returns
// ("", false) so no unexpected text or secret value enters the mark.
func extractInvalidValueField(msg string) (string, bool) {
	const prefix = "invalid value for "
	rest, ok := strings.CutPrefix(msg, prefix)
	if !ok {
		return "", false
	}
	field, _, found := strings.Cut(rest, ":")
	if !found {
		return "", false
	}
	field = strings.TrimSpace(field)
	if field == "" {
		return "", false
	}
	if strings.ContainsAny(field, " \t\r\n\"'") {
		return "", false
	}
	return field, true
}

// MarshalRescueMark encodes mark as compact JSON.
func MarshalRescueMark(mark RescueMark) (string, error) {
	if mark.ConfigPath == "" {
		return "", errors.New("rescue mark: config path is empty")
	}
	if !mark.Reason.valid() {
		return "", errors.New("rescue mark: invalid rescue reason")
	}
	encoded, err := json.Marshal(mark)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// ParseRescueMark decodes and validates a rescue mark JSON string.
func ParseRescueMark(raw string) (RescueMark, error) {
	var mark RescueMark
	if err := json.Unmarshal([]byte(raw), &mark); err != nil {
		return RescueMark{}, err
	}
	if mark.ConfigPath == "" {
		return RescueMark{}, errors.New("rescue mark: config path is empty")
	}
	if !mark.Reason.valid() {
		return RescueMark{}, errors.New("rescue mark: invalid rescue reason")
	}
	return mark, nil
}

// TakeRescueMark reads the rescue mark from the environment, clears every
// spelling of it from both OS environment and env cache immediately, and
// decodes the payload. It returns (nil, false, nil) when no mark is set.
func TakeRescueMark() (*RescueMark, bool, error) {
	raw := env.Get(EnvConfigRescueMark)
	// Always clear from OS env and cache before any plugin can start.
	if err := env.Unset(EnvConfigRescueMark); err != nil {
		return nil, false, opererr.Wrap(err,
			"could not clear the internal startup handoff mark",
			"no plugin may inherit the handoff mark",
			"unset ZE_INTERNAL_CONFIG_RESCUE and restart ze")
	}
	if raw == "" {
		return nil, false, nil
	}
	mark, err := ParseRescueMark(raw)
	if err != nil {
		return nil, false, opererr.Wrap(err,
			"invalid startup handoff mark in "+EnvConfigRescueMark,
			"Ze refused to start with a malformed handoff mark",
			"unset ZE_INTERNAL_CONFIG_RESCUE and restart ze")
	}
	return &mark, true, nil
}

// BuildRescueEnv builds the environment for the single self-exec from base
// (normally env.StartupEnviron()). It strips any previous rescue mark,
// overrides ZE_USER when dropUser is non-empty, and appends the encoded mark.
func BuildRescueEnv(base []string, mark RescueMark, dropUser string) ([]string, error) {
	encoded, err := MarshalRescueMark(mark)
	if err != nil {
		return nil, err
	}
	next := env.Without(base, EnvConfigRescueMark)
	if dropUser != "" {
		next = env.Without(next, "ze.user")
		next = append(next, "ZE_USER="+dropUser)
	}
	next = append(next, EnvConfigRescueMark+"="+encoded)
	return next, nil
}

// FormatRescueLocation renders the line and setting path of mark without any
// refused value.
func FormatRescueLocation(mark RescueMark) string {
	var tb textbuf.Buffer
	if mark.Line > 0 {
		tb.Str(" at line ").Str(strconv.Itoa(mark.Line))
	}
	if mark.SettingPath != "" {
		tb.Str(" (").Str(mark.SettingPath).Byte(')')
	}
	return tb.String()
}

// NoRescueError builds the operator error printed when Ze refuses the startup
// configuration text and cannot run an earlier configuration.
func NoRescueError(mark RescueMark, why string) *opererr.Error {
	location := FormatRescueLocation(mark)
	target := mark.ConfigPath
	startCmd := "ze start " + mark.ConfigPath
	if mark.ConfigPath == "-" {
		target = "the input"
		startCmd = "ze start -"
	}
	return opererr.New(
		"Ze did not start: "+why,
		"it refused "+mark.ConfigPath+location,
		"correct "+target+", then run: "+startCmd,
	)
}

// stopSignalWaiting peeks stopCh without discarding a queued stop signal.
func stopSignalWaiting(stopCh chan os.Signal) bool {
	if stopCh == nil {
		return false
	}
	select {
	case sig := <-stopCh:
		select {
		case stopCh <- sig:
		default:
		}
		return true
	default:
		return false
	}
}

// recordRecoveryIfSettled moves the recovery pointer of configPath to its
// active version when running normally with no confirmed-commit window open.
func recordRecoveryIfSettled(store storage.Storage, configPath string, window *confirm.Window) error {
	if store == nil {
		return nil
	}
	if configPath == "" {
		return nil
	}
	if configPath == "-" {
		return nil
	}
	if activeRescue.Load() != nil {
		return nil
	}
	if window != nil {
		if window.Trial() != 0 {
			return nil
		}
	}
	_, err := storage.RecordActiveAsRecovery(store, configPath)
	return err
}

// hasFailedDeclaration reports whether any declared external plugin failed to
// send a Stage 1 declaration. An unknown-node refusal beside such a failure is
// not a configuration text refusal.
func hasFailedDeclaration(declarations []stage1.EarlyDeclaration) bool {
	for i := range declarations {
		if declarations[i].Err != nil {
			return true
		}
	}
	return false
}
