// Design: docs/architecture/plugin/plugin-system.md -- Stage 1 declaration validators.
// Design: docs/architecture/api/process-protocol.md -- Stage 1 declaration bounds and text sanitization.
// Related: stage1_checks.go -- the single ordered Stage 1 check table invoking these validators.
// Related: stage1_help.go -- node summary and description bounds.
// Related: stage1_providers.go -- protocol provider bounds and arrival checks.

package stage1

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DefaultCommandTimeout is the default execution timeout for plugin commands
// when no per-command timeout is declared.
const DefaultCommandTimeout = 30 * time.Second

// CommandOwnerBuiltin is the owner a command-name refusal names when the name
// is already held by a core builtin command.
const CommandOwnerBuiltin = "builtin"

// Bounds on declared Stage 1 text and list sizes.
const (
	// MaxSummaryLen bounds one-line summaries (ze:help, pipe descriptions, view descriptions).
	MaxSummaryLen = 256
	// MaxDescriptionLen is command.MaxDescriptionBytes so Stage 1 and
	// `le doc yang-contract help-shape` share one explanation bound.
	MaxDescriptionLen = command.MaxDescriptionBytes

	// MaxPipeKeys bounds the number of keys on a keyed pipe operation.
	MaxPipeKeys = 16
	// MaxPipeKeyLen bounds the byte length of one pipe key token.
	MaxPipeKeyLen = 64

	// MaxDriftSubsystemsPerPlugin bounds drift subsystems declared by one plugin.
	MaxDriftSubsystemsPerPlugin = 16
	// MaxDriftSubsystemNameLen bounds the byte length of a drift subsystem name.
	MaxDriftSubsystemNameLen = 64
	// MaxManualDriftReasonLen bounds the forwarding-impact reason for a manual drift subsystem.
	MaxManualDriftReasonLen = 256

	maxEnrichers = 16
	maxKeyLen    = 128
)

// TextShape says whether a declared text is read as one line or as a
// paragraph. The zero value is the stricter reading, so a text whose shape
// nobody stated is held to the one-line rule.
type TextShape uint8

const (
	// TextOneLine forbids every control character.
	TextOneLine TextShape = iota
	// TextParagraph keeps newlines and forbids every other control character.
	TextParagraph
)

var errCommandNameCannotBeEmpty = errors.New("command name cannot be empty")

// ValidateDrainDecl refuses a Stage 1 drain declaration the daemon cannot
// honor: a negative budget, a budget above the daemon drain ceiling, which
// the daemon would cut short and the supervisor's stop timeout does not
// cover, or a budget with no drain handler to answer the drain. Each refusal
// names the plugin, the budget and the ceiling.
func ValidateDrainDecl(name string, budgetSeconds int, handler bool) error {
	if budgetSeconds < 0 {
		return fmt.Errorf("plugin %q declares drain-budget %d s: a budget is 0 to %d s (the daemon drain ceiling)",
			name, budgetSeconds, rpc.DrainCeilingSeconds)
	}
	if budgetSeconds > rpc.DrainCeilingSeconds {
		return fmt.Errorf("plugin %q declares drain-budget %d s, above the daemon drain ceiling of %d s",
			name, budgetSeconds, rpc.DrainCeilingSeconds)
	}
	if budgetSeconds > 0 && !handler {
		return fmt.Errorf("plugin %q declares drain-budget %d s (daemon drain ceiling %d s) and no drain handler",
			name, budgetSeconds, rpc.DrainCeilingSeconds)
	}
	return nil
}

// ValidateReplayFenceDeclaration refuses a Stage 1 declaration that asks for
// live-forward fencing without also declaring session-ready reporting.
func ValidateReplayFenceDeclaration(name string, input *rpc.DeclareRegistrationInput) error {
	if !input.FencesLiveForwards {
		return nil
	}
	if input.SignalsSessionReady {
		return nil
	}
	return opererr.New("Plugin "+name+" declares fences-live-forwards without signals-session-ready",
		"The replay fence can be released only by the plugin's session-ready report",
		"Declare signals-session-ready true beside fences-live-forwards in the plugin's Stage 1 registration")
}

// ValidateResolverCacheDecls refuses a Stage 1 declaration naming a resolver
// cache ze does not have, or one cache twice.
func ValidateResolverCacheDecls(name string, caches []string) error {
	for i, cache := range caches {
		if !rpc.KnownResolverCache(cache) {
			return fmt.Errorf("plugin %q declares resolver cache %q, which ze does not have: declare one of %s",
				name, cache, strings.Join(rpc.ResolverCacheNames(), ", "))
		}
		if slices.Contains(caches[:i], cache) {
			return fmt.Errorf("plugin %q declares resolver cache %q twice: declare each cache once", name, cache)
		}
	}
	return nil
}

// ValidateDoctorCheckDecls validates doctor check declarations from Stage 1 registration.
func ValidateDoctorCheckDecls(checks []rpc.DoctorCheckDecl) error {
	const maxChecks = 32
	const maxNameLen = 128
	const maxOrder = 9999
	const maxCodes = 16

	if len(checks) > maxChecks {
		return fmt.Errorf("too many doctor checks: %d (max %d)", len(checks), maxChecks)
	}
	seen := make(map[string]struct{}, len(checks))
	for _, dc := range checks {
		if dc.Name == "" {
			return fmt.Errorf("invalid doctor check name %q (must be 1-%d chars)", dc.Name, maxNameLen)
		}
		if len(dc.Name) > maxNameLen {
			return fmt.Errorf("invalid doctor check name %q (must be 1-%d chars)", dc.Name, maxNameLen)
		}
		if !IsLowerKebab(dc.Name) {
			return fmt.Errorf("invalid doctor check name %q (must be kebab-case)", dc.Name)
		}
		if _, exists := seen[dc.Name]; exists {
			return fmt.Errorf("duplicate doctor check name %q", dc.Name)
		}
		seen[dc.Name] = struct{}{}
		if !dc.Phase.Valid() {
			return fmt.Errorf("invalid doctor check phase %q for %q", dc.Phase, dc.Name)
		}
		if dc.Order < 0 {
			return fmt.Errorf("invalid doctor check order %d for %q (must be 0-%d)", dc.Order, dc.Name, maxOrder)
		}
		if dc.Order > maxOrder {
			return fmt.Errorf("invalid doctor check order %d for %q (must be 0-%d)", dc.Order, dc.Name, maxOrder)
		}
		if len(dc.Codes) == 0 {
			return fmt.Errorf("invalid doctor check codes count %d for %q (must be 1-%d)", len(dc.Codes), dc.Name, maxCodes)
		}
		if len(dc.Codes) > maxCodes {
			return fmt.Errorf("invalid doctor check codes count %d for %q (must be 1-%d)", len(dc.Codes), dc.Name, maxCodes)
		}
		for _, code := range dc.Codes {
			if !strings.HasPrefix(code, "doctor-") {
				return fmt.Errorf("invalid doctor check code %q for %q (must start with \"doctor-\")", code, dc.Name)
			}
		}
	}
	return nil
}

// ValidateDriftSubsystemDecls validates Stage 1 drift-subsystems declarations:
// at most 16 subsystems per plugin, each 1..64 ASCII [a-z0-9-]+ characters,
// with no duplicates within one declaration.
func ValidateDriftSubsystemDecls(subsystems []string) error {
	if len(subsystems) > MaxDriftSubsystemsPerPlugin {
		var tb textbuf.Buffer
		tb.Str("too many drift subsystems: ").Int(int64(len(subsystems))).
			Str(" (max ").Int(MaxDriftSubsystemsPerPlugin).Byte(')')
		return errors.New(tb.String())
	}
	seen := make(map[string]struct{}, len(subsystems))
	for _, sub := range subsystems {
		if sub == "" {
			return errors.New("drift subsystem name must not be empty")
		}
		if len(sub) > MaxDriftSubsystemNameLen {
			var tb textbuf.Buffer
			tb.Str("drift subsystem name ").Str(strconv.Quote(sub)).
				Str(" exceeds max length ").Int(MaxDriftSubsystemNameLen)
			return errors.New(tb.String())
		}
		if !isValidDriftSubsystemName(sub) {
			var tb textbuf.Buffer
			tb.Str("invalid drift subsystem name ").Str(strconv.Quote(sub)).
				Str(" (must match [a-z0-9-]+)")
			return errors.New(tb.String())
		}
		if _, dup := seen[sub]; dup {
			return errors.New("duplicate drift subsystem " + strconv.Quote(sub))
		}
		seen[sub] = struct{}{}
	}
	return nil
}

// ValidateManualDriftSubsystemDecls validates Stage 1 manual-drift-subsystems
// declarations: every key must appear in DriftSubsystems and carry a clean
// forwarding-impact description within MaxManualDriftReasonLen bytes.
func ValidateManualDriftSubsystemDecls(subsystems []string, manual map[string]string) error {
	if len(manual) == 0 {
		return nil
	}
	declared := make(map[string]struct{}, len(subsystems))
	for _, sub := range subsystems {
		declared[sub] = struct{}{}
	}
	keys := make([]string, 0, len(manual))
	for sub := range manual {
		keys = append(keys, sub)
	}
	slices.Sort(keys)
	for _, sub := range keys {
		if _, ok := declared[sub]; !ok {
			return errors.New("manual drift subsystem " + strconv.Quote(sub) + " is not declared in drift-subsystems")
		}
		reason := manual[sub]
		if strings.TrimSpace(reason) == "" {
			return errors.New("manual drift subsystem " + strconv.Quote(sub) + " must state a forwarding-impact reason")
		}
		if len(reason) > MaxManualDriftReasonLen {
			var tb textbuf.Buffer
			tb.Str("manual drift subsystem ").Str(strconv.Quote(sub)).
				Str(" reason exceeds max length ").Int(MaxManualDriftReasonLen)
			return errors.New(tb.String())
		}
		if hasControlChar(reason) {
			return errors.New("manual drift subsystem " + strconv.Quote(sub) + " reason contains control characters")
		}
	}
	return nil
}

func hasControlChar(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b < 0x20 {
			return true
		}
		if b == 0x7f {
			return true
		}
	}
	return false
}

// isValidDriftSubsystemName reports whether s consists solely of ASCII [a-z0-9-]+.
func isValidDriftSubsystemName(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			continue
		}
		if c >= '0' && c <= '9' {
			continue
		}
		if c == '-' {
			continue
		}
		return false
	}
	return true
}

// ValidateRoutingDistanceDecl enforces Stage-1 routing-distance rules
// fail-closed with an operator error naming the plugin, invalid key, and fix.
func ValidateRoutingDistanceDecl(pluginName string, input *rpc.DeclareRegistrationInput, site Site) error {
	if input == nil {
		return nil
	}
	if input.RoutingDistanceKey != "" {
		if !registry.ValidRoutingDistanceKey(input.RoutingDistanceKey) {
			return opererr.New(
				"plugin \""+pluginName+"\" declared invalid routing-distance-key \""+input.RoutingDistanceKey+"\"",
				"routing-distance-key must match [a-z][a-z0-9-]* (1..64 bytes) and name a leaf under rib/distance",
				"set routing-distance-key to a valid rib/distance leaf name in Stage 1 declare-registration")
		}
		schema, err := config.YANGSchema()
		if err != nil {
			return opererr.Wrap(err,
				"plugin \""+pluginName+"\" routing-distance-key validation failed: could not load YANG schema",
				"Stage-1 routing-distance-key validation requires the linked YANG schema",
				"check YANG schema registration and retry")
		}
		if schema != nil {
			if node := schema.LookupTokenPath([]string{"rib", "distance"}); node != nil {
				if distNode, ok := node.(*config.ContainerNode); ok {
					child := distNode.Get(input.RoutingDistanceKey)
					if child == nil {
						return opererr.New(
							"plugin \""+pluginName+"\" declared unknown routing-distance-key \""+input.RoutingDistanceKey+"\"",
							"key \""+input.RoutingDistanceKey+"\" is not a leaf under rib/distance in the linked YANG schema (known keys: "+strings.Join(distNode.Children(), ", ")+")",
							"set routing-distance-key to a valid rib/distance leaf or augment rib/distance in the plugin YANG module")
					}
					if child.Kind() != config.NodeLeaf {
						return opererr.New(
							"plugin \""+pluginName+"\" declared non-leaf routing-distance-key \""+input.RoutingDistanceKey+"\"",
							"key \""+input.RoutingDistanceKey+"\" is not a leaf under rib/distance in the linked YANG schema (known keys: "+strings.Join(distNode.Children(), ", ")+")",
							"set routing-distance-key to a valid rib/distance leaf or augment rib/distance in the plugin YANG module")
					}
				}
			}
		}
		return nil
	}
	if input.DeferRoutingActivate {
		if site.CompiledIn {
			id := site.CompiledIdentity
			if id == "" {
				id = pluginName
			}
			if reg := registry.LookupWithoutYANG(id); reg != nil && reg.RoutingDistance.ResolveKey != nil {
				return nil
			}
		}
		return opererr.New(
			"plugin \""+pluginName+"\" declared defer-routing-activate without routing-distance-key",
			"a plugin that defers routing activation must declare which rib/distance leaf orders its activation",
			"declare routing-distance-key matching a leaf under rib/distance in Stage 1 declare-registration")
	}
	return nil
}

// ValidateEnricherDecls validates Stage 1 show-enricher declarations.
func ValidateEnricherDecls(enrichers []rpc.EnricherDecl) error {
	if len(enrichers) > maxEnrichers {
		return fmt.Errorf("too many enrichers: %d (max %d)", len(enrichers), maxEnrichers)
	}
	type cmdKey struct{ command, key string }
	seen := make(map[cmdKey]struct{}, len(enrichers))
	for _, e := range enrichers {
		if e.Command == "" {
			return fmt.Errorf("enricher command must not be empty")
		}
		// The doctor record keeps a failing enricher's command bounded
		// (recordEnricherFailure); a command past that bound would be cut, and
		// two commands with one prefix would share one record, so a success of
		// one clears the other's failure.
		if len(e.Command) > process.DoctorNameMax {
			return fmt.Errorf("enricher command of %d octets is too long (max %d)", len(e.Command), process.DoctorNameMax)
		}
		if e.Key == "" {
			return fmt.Errorf("invalid enricher key %q (must be 1-%d chars)", e.Key, maxKeyLen)
		}
		if len(e.Key) > maxKeyLen {
			return fmt.Errorf("invalid enricher key %q (must be 1-%d chars)", e.Key, maxKeyLen)
		}
		if !IsLowerKebab(e.Key) {
			return fmt.Errorf("invalid enricher key %q (must be kebab-case)", e.Key)
		}
		ck := cmdKey{e.Command, e.Key}
		if _, exists := seen[ck]; exists {
			return fmt.Errorf("duplicate enricher: command=%q key=%q", e.Command, e.Key)
		}
		seen[ck] = struct{}{}
	}
	return nil
}

// ValidatePipeDecls validates the pipe declarations of Stage 1 registration,
// aliases and operations alike. It reads the shape of each declaration, and it
// confirms the plugin declared the command path the word sits on in the same
// message. Whether a NAME is already taken is decided by the alias registry
// and the pipe filter registry, which are the only holders of that answer.
func ValidatePipeDecls(pipes []rpc.PipeDecl, commands []rpc.CommandDecl) error {
	const maxPipes = 32
	const maxNameLen = 64

	if len(pipes) > maxPipes {
		return fmt.Errorf("too many pipe aliases: %d (max %d)", len(pipes), maxPipes)
	}
	declared := make(map[string]struct{}, len(commands))
	for i := range commands {
		c := &commands[i]
		if path := CommandPathKey(c.Name); path != "" {
			declared[path] = struct{}{}
		}
	}
	for i := range pipes {
		p := &pipes[i]
		if strings.TrimSpace(p.Command) == "" {
			return fmt.Errorf("pipe alias %q declares no command path", p.Name)
		}
		if p.Name == "" {
			return fmt.Errorf("invalid pipe alias name %q (must be 1-%d chars)", p.Name, maxNameLen)
		}
		if len(p.Name) > maxNameLen {
			return fmt.Errorf("invalid pipe alias name %q (must be 1-%d chars)", p.Name, maxNameLen)
		}
		if !IsLowerKebab(p.Name) {
			return fmt.Errorf("invalid pipe alias name %q (must be kebab-case)", p.Name)
		}
		expands := strings.TrimSpace(p.Expansion) != ""
		var argKind command.PipeArgKind
		if p.Argument != "" {
			if expands {
				return fmt.Errorf("pipe word %q on %q states both an expansion and an argument; "+
					"an alias states its expansion, an operation its argument", p.Name, p.Command)
			}
			var known bool
			argKind, known = command.PipeArgKindNamed(p.Argument)
			if !known {
				return fmt.Errorf("pipe operation %q on %q states argument %q "+
					"(must be one of none, optional, text, count, fields, path)", p.Name, p.Command, p.Argument)
			}
		} else if !expands {
			return fmt.Errorf("pipe alias %q on %q expands to nothing, and states no argument "+
				"that would make it an operation", p.Name, p.Command)
		}
		if err := validatePipeKeys(p, argKind); err != nil {
			return err
		}
		if p.ReplacesAnswer && p.Argument == "" {
			return fmt.Errorf("pipe alias %q on %q declares replaces-answer, which is permitted only on pipe operations",
				p.Name, ClampDeclared(p.Command))
		}
		if err := ValidateDeclaredText(p.Description, MaxSummaryLen, TextOneLine); err != nil {
			return fmt.Errorf("pipe alias %q declares an invalid description: %w", p.Name, err)
		}
		if _, owned := declared[CommandPathKey(p.Command)]; !owned {
			return fmt.Errorf("pipe alias %q sits on %q, a command this plugin does not declare", p.Name, p.Command)
		}
		if _, child := declared[CommandPathKey(p.Command+" "+p.Name)]; child {
			view := command.ViewPipeOperation
			if p.Argument == "" {
				view = command.ViewPipeAlias
			}
			return command.ViewChildClash(CommandPathKey(p.Command), strings.ToLower(p.Name), view)
		}
	}
	return nil
}

// validatePipeKeys validates PipeDecl.Keys for one Stage 1 pipe entry.
func validatePipeKeys(p *rpc.PipeDecl, argKind command.PipeArgKind) error {
	if len(p.Keys) == 0 {
		return nil
	}
	if p.Argument == "" {
		return fmt.Errorf("pipe alias %q on %q declares keys, which are permitted only on pipe operations with argument \"text\"",
			p.Name, ClampDeclared(p.Command))
	}
	if argKind != command.ArgText {
		return fmt.Errorf("pipe operation %q on %q declares keys with argument %q (keys require argument \"text\")",
			p.Name, ClampDeclared(p.Command), p.Argument)
	}
	if len(p.Keys) > MaxPipeKeys {
		return fmt.Errorf("pipe operation %q on %q declares %d keys (max %d)",
			p.Name, ClampDeclared(p.Command), len(p.Keys), MaxPipeKeys)
	}
	seen := make(map[string]struct{}, len(p.Keys))
	for _, key := range p.Keys {
		if !isValidPipeKey(key) {
			return fmt.Errorf("pipe operation %q on %q declares invalid key %q (must be 1-%d lowercase ASCII chars [a-z0-9-] starting with [a-z])",
				p.Name, ClampDeclared(p.Command), ClampDeclared(key), MaxPipeKeyLen)
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("pipe operation %q on %q declares duplicate key %q",
				p.Name, ClampDeclared(p.Command), key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// isValidPipeKey reports whether key is a 1..64-byte lowercase ASCII token
// starting with [a-z] and containing only [a-z0-9-].
func isValidPipeKey(key string) bool {
	if key == "" {
		return false
	}
	if len(key) > MaxPipeKeyLen {
		return false
	}
	first := key[0]
	if first < 'a' {
		return false
	}
	if first > 'z' {
		return false
	}
	for i := 1; i < len(key); i++ {
		ch := key[i]
		if ch >= 'a' && ch <= 'z' {
			continue
		}
		if ch >= '0' && ch <= '9' {
			continue
		}
		if ch == '-' {
			continue
		}
		return false
	}
	return true
}

// CommandPathKey is the one spelling of a command path the ownership check
// compares. It matches what the alias registry stores: lowercase, with one
// space between words.
func CommandPathKey(cmd string) string {
	return strings.ToLower(textbuf.Join(strings.Fields(cmd), " "))
}

// ValidateShapeDecls validates the answer-shape declarations the Stage 1
// command declarations carry: the wire spelling of the shape, the column order
// and the address-field list.
func ValidateShapeDecls(commands []rpc.CommandDecl) error {
	const maxColumns = 64
	const maxAddressFields = 16
	const maxFieldNameLen = 64

	for i := range commands {
		c := &commands[i]
		if c.Shape == "" {
			if len(c.Columns) == 0 && len(c.AddressFields) == 0 {
				continue
			}
			return fmt.Errorf("command %q declares answer fields but no answer shape", ClampDeclared(c.Name))
		}
		if CommandPathKey(c.Name) == "" {
			return fmt.Errorf("answer shape %q is declared for no command path", ClampDeclared(c.Shape))
		}
		if _, known := command.ParseAnswerShape(c.Shape); !known {
			return fmt.Errorf("command %q declares answer shape %q, which is not %s",
				ClampDeclared(c.Name), ClampDeclared(c.Shape), command.AnswerShapeSpellings())
		}
		if len(c.Columns) > maxColumns {
			return fmt.Errorf("command %q declares %d columns (max %d)",
				ClampDeclared(c.Name), len(c.Columns), maxColumns)
		}
		if len(c.AddressFields) > maxAddressFields {
			return fmt.Errorf("command %q declares %d address fields (max %d)",
				ClampDeclared(c.Name), len(c.AddressFields), maxAddressFields)
		}
		for _, name := range c.Columns {
			if err := validateDeclaredFieldName(c.Name, "column", name, maxFieldNameLen); err != nil {
				return err
			}
		}
		for _, name := range c.AddressFields {
			if err := validateDeclaredFieldName(c.Name, "address field", name, maxFieldNameLen); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateDeclaredFieldName refuses a declared field name that names nothing,
// runs past the bound, or carries a control character.
func validateDeclaredFieldName(cmd, kind, name string, maxNameLen int) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("command %q declares a %s with no name", ClampDeclared(cmd), kind)
	}
	if err := ValidateDeclaredText(name, maxNameLen, TextOneLine); err != nil {
		return fmt.Errorf("command %q declares an invalid %s %q: %w",
			ClampDeclared(cmd), kind, ClampDeclared(name), err)
	}
	return nil
}

// ValidateTimeoutDecls refuses a command bound the engine cannot honor as
// declared: a negative one, and one above rpc.CommandTimeoutCeilingSeconds.
func ValidateTimeoutDecls(commands []rpc.CommandDecl) error {
	for i := range commands {
		c := &commands[i]
		if c.Timeout < 0 {
			return fmt.Errorf("command %q declares timeout %d s: a bound is 1 to %d s, or absent for the default of %s",
				ClampDeclared(c.Name), c.Timeout, rpc.CommandTimeoutCeilingSeconds, DefaultCommandTimeout)
		}
		if c.Timeout > rpc.CommandTimeoutCeilingSeconds {
			return fmt.Errorf("command %q declares timeout %d s, above the ceiling of %d s",
				ClampDeclared(c.Name), c.Timeout, rpc.CommandTimeoutCeilingSeconds)
		}
	}
	return nil
}

// ValidateFailureDecls validates the operational failure declarations carried
// by Stage 1 command declarations before any registry write.
func ValidateFailureDecls(commands []rpc.CommandDecl) error {
	_, err := command.PluginFailuresFromDecls(commands)
	return err
}

// ValidateExampleDecls validates the canonical example declarations carried by
// Stage 1 command declarations before any registry write.
func ValidateExampleDecls(commands []rpc.CommandDecl) error {
	_, err := command.PluginExamplesFromDecls(commands)
	return err
}

// ValidateDeclaredText refuses a declared text that runs past its bound or
// carries a control character its shape does not allow.
func ValidateDeclaredText(text string, maxLen int, shape TextShape) error {
	if len(text) > maxLen {
		return fmt.Errorf("%d bytes (max %d)", len(text), maxLen)
	}
	for i := range len(text) {
		c := text[i]
		if c == '\n' && shape == TextParagraph {
			continue
		}
		if c >= 0x20 && c != 0x7f {
			continue
		}
		return fmt.Errorf("control character %#02x at byte %d", c, i)
	}
	return nil
}

// ClampDeclared bounds a string from a plugin message before it reaches an
// error message, stopping on a UTF-8 rune boundary.
func ClampDeclared(value string) string {
	const maxReportedLen = 64

	if len(value) <= maxReportedLen {
		return value
	}
	clamped := value[:maxReportedLen]
	for clamped != "" && !utf8.ValidString(clamped) {
		clamped = clamped[:len(clamped)-1]
	}

	var tb textbuf.Buffer
	tb.Str(clamped).Str("...")
	return tb.String()
}

// ValidateCommandDeclarations judges the per-command members of a Stage 1
// message (rpc.ValidateCommandDeclarations), then checks whether each value
// kind named by a key, default-selector choice, or leftover-redirect is
// registered in this build.
func ValidateCommandDeclarations(commands []rpc.CommandDecl, pipes []rpc.PipeDecl) error {
	if err := rpc.ValidateCommandDeclarations(commands, pipes); err != nil {
		return err
	}
	for i := range pipes {
		for _, kv := range pipes[i].KeyValues {
			if _, registered := command.LookupValueKind(kv.Kind); !registered {
				return fmt.Errorf("pipe %q on %q key-values gives key %s the value kind %q, which no package in this build registers (registered: %s)",
					pipes[i].Name, pipes[i].Command, kv.Key, kv.Kind, strings.Join(command.ValueKindNames(), ", "))
			}
		}
	}
	for i := range commands {
		for _, choice := range commands[i].DefaultSelectorChoices {
			if choice.Kind == "" {
				continue
			}
			if _, registered := command.LookupValueKind(choice.Kind); !registered {
				return fmt.Errorf("command %q default-selector-choices gives key %s the value kind %q, which no package in this build registers (registered: %s)",
					commands[i].Name, choice.Key, choice.Kind, strings.Join(command.ValueKindNames(), ", "))
			}
		}
		if err := validateLeftoverRedirectKinds(&commands[i]); err != nil {
			return err
		}
	}
	return nil
}

// validateLeftoverRedirectKinds judges a command's leftover-redirect past what
// rpc.ValidateCommandDeclarations judged from the message alone.
func validateLeftoverRedirectKinds(c *rpc.CommandDecl) error {
	entries := command.RedirectEntriesFromDecls(c.LeftoverRedirect)
	if err := command.ValidateLeftoverRedirect(entries); err != nil {
		return fmt.Errorf("command %q leftover-redirect: %w", ClampDeclared(c.Name), err)
	}
	for i := range entries {
		kind := entries[i].Kind
		if kind == "" {
			continue
		}
		if _, registered := command.LookupValueKind(kind); !registered {
			var problem textbuf.Buffer
			problem.Str("command ").Quoted(ClampDeclared(c.Name)).Str(" leftover-redirect entry ").Int(int64(i + 1)).
				Str(" names the value kind ").Quoted(kind).Str(", which no package in this build registers")
			return opererr.New(problem.String(),
				"the kind recognizes a word left over after the command, and a kind no package registers would take no word",
				"name one of the kinds this build registers: "+strings.Join(command.ValueKindNames(), ", "))
		}
	}
	return nil
}

// ValidateInteractiveDecls refuses any interactive command without a supported
// one-shot form, any non-interactive command carrying a stray one-shot form, and
// an interactive command that declares the instance form: the open handler of a
// plugin is given no network instance (sdk.InteractiveRequest), so its session
// would be the one of the bare command, and nothing would say so.
func ValidateInteractiveDecls(commands []rpc.CommandDecl) error {
	for i := range commands {
		c := &commands[i]
		if c.Interactive {
			if c.Instance {
				return fmt.Errorf("command %q: instance is not valid when interactive is true: the session handler of a plugin gets no network instance, so it would open the session of the bare command; remove instance from this command's declaration",
					ClampDeclared(c.Name))
			}
			if err := rpc.ValidateInteractiveOneShot(c.InteractiveOneShot); err != nil {
				return fmt.Errorf("command %q: %w", ClampDeclared(c.Name), err)
			}
			continue
		}
		if c.InteractiveOneShot != "" {
			return fmt.Errorf("command %q: interactive-one-shot %q is only valid when interactive is true",
				ClampDeclared(c.Name), ClampDeclared(c.InteractiveOneShot))
		}
	}
	return nil
}

// ValidVerbList returns a comma-separated list of valid CLI command verbs
// derived from the command verb registry.
func ValidVerbList() string {
	return textbuf.Join(command.VerbList(), ", ")
}

// ValidateCommandName checks that a command name is well-formed for dispatch.
// A name is one or more single-space-separated tokens; each token is ASCII
// lowercase letters, digits, and interior hyphens. The first token must be a
// known verb (command.Verbs).
func ValidateCommandName(name string) error {
	if name == "" {
		return errCommandNameCannotBeEmpty
	}
	if name != strings.TrimSpace(name) {
		return fmt.Errorf("command name %q has leading or trailing whitespace", name)
	}
	tokens := strings.Split(name, " ")
	for _, tok := range tokens {
		if tok == "" {
			return fmt.Errorf("command name %q contains repeated whitespace", name)
		}
		if err := validateCommandToken(name, tok); err != nil {
			return err
		}
	}
	if !command.IsVerb(tokens[0]) {
		return fmt.Errorf("command name %q has unknown verb %q (valid verbs: %s)", name, tokens[0], ValidVerbList())
	}
	if findings := grammar.CheckName(name); len(findings) > 0 {
		f := findings[0]
		return fmt.Errorf("command name %q violates %s: %s", name, f.Rule, f.Message)
	}
	return nil
}

// validateCommandToken checks a single non-empty command token: ASCII lowercase
// letters, digits, and hyphens only, with no leading or trailing hyphen.
func validateCommandToken(name, tok string) error {
	if tok[0] == '-' {
		return fmt.Errorf("command name %q has a token %q with a leading or trailing hyphen", name, tok)
	}
	if tok[len(tok)-1] == '-' {
		return fmt.Errorf("command name %q has a token %q with a leading or trailing hyphen", name, tok)
	}
	for _, r := range tok {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			// allowed
		default:
			return fmt.Errorf("command name %q contains invalid character %q (only lowercase ASCII letters, digits, hyphens within tokens, and single spaces allowed)", name, string(r))
		}
	}
	return nil
}

// CommandNameRefusal answers why Register refuses the command name, given the
// builtin names no plugin may take and ownerOf returning the existing owner for
// a lower-case command key. refused is false when Register accepts the name.
//
// It is the one rule that decides which declared names reach the dispatcher:
// CommandRegistry.Register applies it at Stage 5, and the Stage 1 check
// command-nodes-served counts only a name it accepts (commandServed), so the
// check never calls a node served by a name the dispatcher would never route.
func CommandNameRefusal(name string, builtins map[string]bool, ownerOf func(lowerKey string) (string, bool)) (refusal, owner string, refused bool) {
	if err := ValidateCommandName(name); err != nil {
		return err.Error(), "", true
	}
	key := strings.ToLower(name)
	var text textbuf.Buffer
	if builtins[key] {
		return text.Str("conflicts with builtin: ").Str(name).String(), CommandOwnerBuiltin, true
	}
	if ownerOf != nil {
		if holder, held := ownerOf(key); held {
			return text.Str("already registered by process: ").Str(holder).String(), holder, true
		}
	}
	return "", "", false
}

// IsLowerKebab reports whether s is a valid lower-kebab-case identifier.
func IsLowerKebab(s string) bool {
	if s == "" {
		return false
	}
	prevHyphen := true
	for i := range len(s) {
		c := s[i]
		if c == '-' {
			if prevHyphen {
				return false
			}
			prevHyphen = true
			continue
		}
		if c >= 'a' && c <= 'z' {
			prevHyphen = false
			continue
		}
		if c >= '0' && c <= '9' {
			prevHyphen = false
			continue
		}
		return false
	}
	return !prevHyphen
}
