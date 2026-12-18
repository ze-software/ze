// Design: docs/architecture/diagnostics/debug-filtering.md -- granular debug with named profiles
// Related: profile.go -- profile storage, show.go -- structured display and its text drawings, register.go -- CLI registration
//
// Grammar is verb-first (set/delete/show/clear), matching VyOS syslog-level
// configuration (docs.vyos.io): debug is persistent state edited in debug.zefs,
// not an operational toggle. The daemon `show debug` command (live runtime
// state) is a separate command in yang/ze-debug-cmd.yang.
//
// Every handler here is a local-data handler: it answers its result as a value
// and writes nothing, so the route that called it decides where the answer and
// the refusal go (`docs/architecture/api/commands.md`, "Local-data commands").

package debug

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	debugyang "github.com/ze-software/ze/internal/component/debug/yang"
	"github.com/ze-software/ze/internal/core/duration"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ = env.MustRegister(env.EnvEntry{Key: "ze.debug.store", Type: "string", Description: "Override debug profile store path (default: <config-dir>/debug.zefs)"})

const (
	defaultDebugStore   = "debug.zefs"
	defaultProfile      = "default"
	resultDisabled      = "disabled"
	cmdShowDebugProfile = "show debug profile"
	pipeOpLimit         = "limit"
	limitKeyName        = "name"
	limitKeyModule      = "module"
)

var debugStoreOverride string

// storeRefusal distinguishes a storage failure from an invalid command.
func storeRefusal(err error) command.LocalAnswer {
	return command.LocalRefusal(2, opererr.Wrap(err, "cannot access debug.zefs",
		"Check debug.zefs file permissions and available disk space", "ls -l "+debugStorePath()))
}

// changed answers a successful edit of the stored profile.
func changed(change debugChange) command.LocalAnswer {
	return command.LocalAnswer{Payload: debugChangeAnswer{Change: change}}
}

// saveAndApply persists the profile to the default slot and applies it live.
// It answers the store failure, or nil when the profile was saved.
func saveAndApply(storePath string, p *Profile) error {
	if err := saveProfile(storePath, defaultProfile, p); err != nil {
		return err
	}
	applyProfile(p)
	return nil
}

// The leaves and the modifier group `set debug module` and `delete debug
// module` declare (ze-debug-cmd): the module name, the level and flag leaves
// given by keyword, and the scope group of a kind and a value.
const (
	leafModuleName = "module-name"
	optLevel       = "level"
	optFlag        = "flag"
	optScope       = "scope"
)

// moduleOption is the one option a set or delete debug module command names:
// its keyword, and its values in typed order (one for level and flag, the
// kind and the value for scope).
type moduleOption struct {
	keyword string
	values  []string
}

// runSetModule handles `set debug module <name> [level <l> | flag <f> | scope <k> <v>]`.
// Bare `set debug module <name>` enables debug for the subsystem at the default
// level; the optional keyword adds/sets a level, flag, or scope.
func runSetModule(validated command.ValidatedArgs) command.LocalAnswer {
	module, option, refusal := moduleArgsOf(validated, command.VerbSet)
	if refusal != nil {
		return *refusal
	}
	if module == "" || strings.ContainsAny(module, "/\x00") {
		return invalidSubsystem(module)
	}

	storePath := debugStorePath()
	p := loadOrNewProfile(storePath)
	if !p.HasModule(module) {
		p.toggleModule(module)
	}
	if option != nil {
		if err := setModuleSetting(p, module, *option); err != nil {
			return command.LocalRefusal(1, err)
		}
	}
	if err := saveAndApply(storePath, p); err != nil {
		return storeRefusal(err)
	}
	return changed(debugChange{Subject: subjectModule, Name: module, Result: "enabled"})
}

// moduleArgsOf reads the module name and its option from what the model bound
// for `<verb> debug module`: the module-name leaf, the level and flag leaves
// after their keywords, and the scope group's kind and value, which the
// handler parses as a modifier group's owner does. One command sets or
// removes one option, so a second one is refused (refuseTrailingWords), and
// so is a word that none of them takes.
func moduleArgsOf(validated command.ValidatedArgs, verb string) (module string, option *moduleOption, refusal *command.LocalAnswer) {
	bare := validated.PositionalTokens()
	var options []moduleOption
	if level, typed := validated.Keyed(optLevel); typed {
		options = append(options, moduleOption{keyword: optLevel, values: []string{level}})
	}
	if flag, typed := validated.Keyed(optFlag); typed {
		options = append(options, moduleOption{keyword: optFlag, values: []string{flag}})
	}
	if at := slices.IndexFunc(bare, func(word string) bool { return strings.EqualFold(word, optScope) }); at >= 0 {
		if len(bare) < at+3 {
			usage := command.LocalUsage(1, "usage: "+moduleOptionUsage(verb, optScope)+"\n")
			return "", nil, &usage
		}
		options = append(options, moduleOption{keyword: optScope, values: []string{bare[at+1], bare[at+2]}})
		bare = slices.Delete(bare, at, at+3)
	}

	module, named := validated.Keyed(leafModuleName)
	if !named && len(bare) > 0 {
		module, named, bare = bare[0], true, bare[1:]
	}
	if !named {
		usage := command.LocalUsage(1, "usage: "+moduleUsage(verb)+"\n")
		return "", nil, &usage
	}
	if len(bare) > 0 {
		var tb textbuf.Buffer
		tb.Str("unexpected word ").Quoted(bare[0]).Str(" after ").Str(verb).Str(" debug module ").Str(module)
		answer := command.LocalRefusal(1, opererr.New(tb.String(),
			"The command takes a module name and at most one option", moduleUsage(verb)))
		return "", nil, &answer
	}
	if len(options) == 0 {
		return module, nil, nil
	}
	if len(options) > 1 {
		words := make([]string, 0, 6)
		for _, typed := range options {
			words = append(words, typed.keyword)
			words = append(words, typed.values...)
		}
		return "", nil, refuseTrailingWords(words, 1+len(options[0].values), moduleOptionUsage(verb, options[0].keyword))
	}
	return module, &options[0], nil
}

// moduleUsage is the whole grammar of `<verb> debug module`. delete has no
// level to remove.
func moduleUsage(verb string) string {
	if verb == command.VerbDelete {
		return "delete debug module <name> [flag <flag> | scope <kind> <value>]"
	}
	return "set debug module <name> [level <level> | flag <flag> | scope <kind> <value>]"
}

// moduleOptionUsage is the grammar of one option of `<verb> debug module`.
func moduleOptionUsage(verb, keyword string) string {
	var tb textbuf.Buffer
	tb.Str(verb).Str(" debug module <name> ").Str(keyword)
	if keyword == optScope {
		return tb.Str(" <kind> <value>").String()
	}
	return tb.Str(" <").Str(keyword).Str(">").String()
}

// setModuleSetting applies a level/flag/scope option for `set`.
func setModuleSetting(p *Profile, module string, option moduleOption) *opererr.Error {
	switch option.keyword {
	case optLevel:
		level := option.values[0]
		if !slogutil.ValidateLevel(level) {
			var tb textbuf.Buffer
			return opererr.New(tb.Str("invalid level ").Quoted(level).String(),
				"Valid levels are disabled, debug, info, warn and error", moduleOptionUsage(command.VerbSet, optLevel))
		}
		p.SetLevel(module, level)
		return nil
	case optFlag:
		flag := option.values[0]
		if debugyang.HasModule(module) && !debugyang.ValidateFlag(module, flag) {
			var tb textbuf.Buffer
			problem := tb.Str("unknown flag ").Quoted(flag).Str(" for ").Str(module).String()
			why := "This module has no flags"
			fix := "set debug module " + module
			if valid := debugyang.FlagsFor(module); len(valid) > 0 {
				why = "valid flags: " + strings.Join(valid, ", ")
				fix += " flag " + valid[0]
			}
			return opererr.New(problem, why, fix)
		}
		if !p.HasFlag(module, flag) {
			p.toggleFlag(module, flag)
		}
		return nil
	case optScope:
		kind, value := option.values[0], option.values[1]
		if debugyang.HasModule(module) && !debugyang.ValidateScope(module, kind) {
			var tb textbuf.Buffer
			return opererr.New(tb.Str("unknown scope ").Quoted(kind).Str(" for ").Str(module).String(),
				"The module does not accept this scope", moduleOptionUsage(command.VerbSet, optScope))
		}
		if !p.HasScope(module, kind, value) {
			p.toggleScope(module, kind, value)
		}
		return nil
	}
	var tb textbuf.Buffer
	return opererr.New(tb.Str("unknown debug option: ").Str(option.keyword).String(),
		"Set a level, a flag or a scope", moduleUsage(command.VerbSet))
}

// refuseTrailingWords refuses any word after the `used` words one option
// consumes. One command sets one option, so a second option written after the
// first was dropped unreported before this check.
func refuseTrailingWords(args []string, used int, usage string) *command.LocalAnswer {
	if len(args) <= used {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("unexpected word ").Quoted(args[used]).Str(" after ").Join(args[:used], " ")
	answer := command.LocalRefusal(1, opererr.New(tb.String(), "Run one command per option", usage))
	return &answer
}

// runDeleteModule handles `delete debug module <name> [flag <f> | scope <k> <v>]`.
// Bare `delete debug module <name>` disables debug for the subsystem entirely;
// the optional keyword removes just one flag or scope.
func runDeleteModule(validated command.ValidatedArgs) command.LocalAnswer {
	module, option, refusal := moduleArgsOf(validated, command.VerbDelete)
	if refusal != nil {
		return *refusal
	}

	storePath := debugStorePath()
	p := loadOrNewProfile(storePath)
	if !p.HasModule(module) {
		// Idempotent: deleting an already-absent module is a no-op success.
		if err := saveAndApply(storePath, p); err != nil {
			return storeRefusal(err)
		}
		return changed(debugChange{Subject: subjectModule, Name: module, Result: resultDisabled})
	}
	if option == nil {
		p.toggleModule(module) // present -> removes the whole module
		if err := saveAndApply(storePath, p); err != nil {
			return storeRefusal(err)
		}
		return changed(debugChange{Subject: subjectModule, Name: module, Result: resultDisabled})
	}
	if err := deleteModuleSetting(p, module, *option); err != nil {
		return command.LocalRefusal(1, err)
	}
	if err := saveAndApply(storePath, p); err != nil {
		return storeRefusal(err)
	}
	return changed(debugChange{Subject: subjectModule, Name: module, Result: "updated"})
}

// deleteModuleSetting removes a flag/scope option for `delete`. delete
// declares no level leaf, so no level reaches here from the model.
func deleteModuleSetting(p *Profile, module string, option moduleOption) *opererr.Error {
	switch option.keyword {
	case optFlag:
		if p.HasFlag(module, option.values[0]) {
			p.toggleFlag(module, option.values[0])
		}
		return nil
	case optScope:
		if p.HasScope(module, option.values[0], option.values[1]) {
			p.toggleScope(module, option.values[0], option.values[1])
		}
		return nil
	}
	var tb textbuf.Buffer
	return opererr.New(tb.Str("unknown debug option: ").Str(option.keyword).String(),
		"Delete a flag or a scope", moduleUsage(command.VerbDelete))
}

// runSetTimeout handles `set debug timeout <duration>`.
func runSetTimeout(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if len(args) == 0 {
		return command.LocalUsage(1, "usage: set debug timeout <duration>  (e.g. 30m, 1h, 90s, 0; seconds rounded up to minutes)\n")
	}

	minutes, ok := duration.ParseMinutes(args[0])
	if !ok {
		return command.LocalRefusal(1, opererr.New("invalid duration",
			"Use 30m, 1h, 90s, or 0 to disable. Seconds round up to minutes", "set debug timeout 30m"))
	}
	if minutes > 1440 {
		return command.LocalRefusal(1, opererr.New("timeout must be at most 24h (1440m)", "The requested duration exceeds the maximum", "set debug timeout 24h"))
	}

	storePath := debugStorePath()
	p := loadOrNewProfile(storePath)
	p.Timeout = minutes
	if err := saveProfile(storePath, defaultProfile, p); err != nil {
		return storeRefusal(err)
	}

	if minutes == 0 {
		return changed(debugChange{Subject: subjectTimeout, Result: resultDisabled})
	}
	return changed(debugChange{Subject: subjectTimeout, Result: "set", Minutes: minutes})
}

// runShowProfile handles `show debug profile` (list) and
// `show debug profile | limit name <name> [| limit module <prefix>]`
// (inspect one). This is the stored view; the live runtime view is the
// separate daemon `show debug` command.
//
// It reads no positional word: one word typed after the command reaches it as
// `| limit name <word>`, rewritten by the dispatcher from the default selector
// register.go declares, and any other word is refused there. Both keys
// declare the `name` kind, which refuses an empty word, so neither value is
// judged a second time here.
func runShowProfile(validated command.ValidatedArgs) command.LocalAnswer {
	const profileUsage = "show debug profile | limit name <name>"
	var name, subtree string
	for _, op := range validated.PipeOperations() {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return command.LocalRefusal(1, opererr.New("unknown pipe operation "+op.Name,
				"Only limit selects a debug profile", profileUsage))
		}
		if len(op.Args) != 2 {
			return command.LocalRefusal(1, opererr.New("pipe filter limit requires <key> <value>",
				"Give a name or module and its value", profileUsage))
		}
		key := strings.ToLower(op.Args[0])
		val := op.Args[1]
		switch key {
		case limitKeyName:
			if name != "" && name != val {
				var tb textbuf.Buffer
				tb.Str("conflicting profile names ").Quoted(name).Str(" and ").Quoted(val)
				return command.LocalRefusal(1, opererr.New(tb.String(), "Select a single profile", "show debug profile | limit name "+val))
			}
			name = val
		case limitKeyModule:
			if subtree != "" && subtree != val {
				var tb textbuf.Buffer
				tb.Str("conflicting module filters ").Quoted(subtree).Str(" and ").Quoted(val)
				return command.LocalRefusal(1, opererr.New(tb.String(), "Select a single module prefix", profileUsage+" | limit module "+val))
			}
			subtree = val
		default:
			var tb textbuf.Buffer
			tb.Str("unknown limit key ").Quoted(op.Args[0])
			return command.LocalRefusal(1, opererr.New(tb.String(), "Valid keys are name and module", profileUsage))
		}
	}

	if name == "" {
		if subtree != "" {
			return command.LocalRefusal(1, opererr.New("limit module requires a profile name",
				"The module prefix selects entries within one profile", "show debug profile | limit name default | limit module <prefix>"))
		}
		return profileList()
	}
	return showSaved(name, subtree)
}

func showSaved(name, subtree string) command.LocalAnswer {
	storePath := debugStorePath()
	// The default profile always conceptually exists (empty until first set),
	// matching the historical `debug show` view. A named profile that is absent
	// is a user error, so it reports instead of silently showing an empty table.
	var p *Profile
	if name == defaultProfile {
		p = loadOrNewProfile(storePath)
	} else {
		stored, err := listProfiles(storePath)
		if err != nil {
			return storeRefusal(err)
		}
		if !slices.Contains(stored, name) {
			return command.LocalRefusal(1, unknownName("profile", name, stored, "show debug profile | limit name "))
		}
		p, err = loadProfile(storePath, name)
		if err != nil {
			return storeRefusal(err)
		}
	}
	entries := showEntries(p, subtree)
	// A module prefix that selects no module of the profile is refused,
	// naming the profile's modules, so a mistyped prefix is never answered
	// with an empty table.
	if subtree != "" && len(entries) == 0 {
		var fix textbuf.Buffer
		fix.Str("show debug profile | limit name ").Str(name).Str(" | limit module ")
		return command.LocalRefusal(1, unknownName("module prefix", subtree, p.ModuleNames(), fix.String()))
	}
	return command.LocalAnswer{Payload: debugModulesAnswer{Modules: entries}}
}

// namesListed bounds the names an unknown-name refusal lists.
const namesListed = 16

// unknownName words the refusal of a `| limit` value naming nothing this
// plugin holds: the value, the names it does hold (sorted, at most
// namesListed), and the line that selects the first of them (fixPrefix plus
// that name), or the listing when it holds none.
func unknownName(noun, value string, held []string, fixPrefix string) *opererr.Error {
	names := slices.Clone(held)
	slices.Sort(names)
	var tb textbuf.Buffer
	problem := tb.Str("no ").Str(noun).Str(" ").Quoted(value).String()
	if len(names) == 0 {
		return opererr.New(problem, "none is stored", "show debug profile")
	}
	tb.Reset()
	tb.Str("the stored ones are ")
	for i, n := range names[:min(len(names), namesListed)] {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(n)
	}
	if len(names) > namesListed {
		tb.Str(" and ").Int(int64(len(names) - namesListed)).Str(" more")
	}
	return opererr.New(problem, tb.String(), fixPrefix+names[0])
}

// runSaveProfile handles `set debug profile name <name>`: save the current
// default state as a named profile.
func runSaveProfile(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if len(args) == 0 {
		return command.LocalUsage(1, "usage: set debug profile name <name>\n")
	}
	name := args[0]
	storePath := debugStorePath()
	p := loadOrNewProfile(storePath)
	if err := saveProfile(storePath, name, p); err != nil {
		return storeRefusal(err)
	}
	return changed(debugChange{Subject: subjectProfile, Name: name, Result: "saved"})
}

// runRestoreProfile handles `set debug active name <name>`: load a named
// profile and apply it live. Applies without overwriting the default slot,
// preserving the historical restore semantics.
func runRestoreProfile(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if len(args) == 0 {
		return command.LocalUsage(1, "usage: set debug active name <name>\n")
	}
	name := args[0]
	storePath := debugStorePath()
	p, err := loadProfile(storePath, name)
	if err != nil {
		return command.LocalRefusal(2, opererr.Wrap(err, "load profile "+name, "The stored profile could not be loaded", "show debug profile"))
	}
	applyProfile(p)
	return changed(debugChange{Subject: subjectProfile, Name: name, Result: "applied"})
}

// runDeleteProfileName handles `delete debug profile name <name>`.
func runDeleteProfileName(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if len(args) == 0 {
		return command.LocalUsage(1, "usage: delete debug profile name <name>\n")
	}
	name := args[0]
	storePath := debugStorePath()
	if err := deleteProfile(storePath, name); err != nil {
		// A name the store does not hold is the operator's typo, not a store
		// failure: answering "deleted" would claim a change that never happened,
		// and the store-failure advice would send them to file permissions.
		if errors.Is(err, fs.ErrNotExist) {
			var tb textbuf.Buffer
			tb.Str("no debug profile named ").Quoted(name)
			return command.LocalRefusal(1, opererr.New(tb.String(), "List the stored profiles to choose a name", "show debug profile"))
		}
		return storeRefusal(err)
	}
	return changed(debugChange{Subject: subjectProfile, Name: name, Result: "deleted"})
}

// profileList answers the names of the stored profiles. The slice is never
// nil, so an empty store answers an empty list rather than JSON null.
func profileList() command.LocalAnswer {
	storePath := debugStorePath()
	names, err := listProfiles(storePath)
	if err != nil {
		return storeRefusal(err)
	}
	if names == nil {
		names = []string{}
	}
	return command.LocalAnswer{Payload: debugProfilesAnswer{Profiles: names}}
}

// runClear handles `clear debug`: reset the default stored profile.
func runClear(command.ValidatedArgs) command.LocalAnswer {
	storePath := debugStorePath()
	p := newProfile()
	if err := saveProfile(storePath, defaultProfile, p); err != nil {
		return storeRefusal(err)
	}
	applyProfile(p)
	return changed(debugChange{Subject: subjectState, Result: "cleared"})
}

func applyProfile(p *Profile) {
	for _, info := range slogutil.Subsystems() {
		slogutil.RestoreLevel(info.Name)
		slogutil.ClearFilter(info.Name)
	}

	// Sort modules shortest-first so more-specific entries override less-specific.
	// E.g. "bgp" applies first, then "bgp.reactor" overrides for that subsystem.
	names := p.ModuleNames()
	for _, module := range names {
		entry := p.Module(module)
		if entry == nil {
			continue
		}
		for _, sub := range slogutil.SubsystemsMatching(module) {
			_ = slogutil.SetLevel(sub, entry.Level)
			if len(entry.Flags) > 0 || len(entry.Scopes) > 0 {
				flags := make([]string, len(entry.Flags))
				for i, f := range entry.Flags {
					flags[i] = f.Name
				}
				scopes := make(map[string]string, len(entry.Scopes))
				for _, s := range entry.Scopes {
					scopes[s.Kind] = s.Value
				}
				slogutil.ConfigureFilter(sub, flags, scopes)
			}
		}
	}
}

func loadOrNewProfile(storePath string) *Profile {
	p, err := loadProfile(storePath, defaultProfile)
	if err != nil {
		return newProfile()
	}
	return p
}

// invalidSubsystem refuses a module name no subsystem can carry, listing the
// subsystems that exist.
func invalidSubsystem(name string) command.LocalAnswer {
	var tb textbuf.Buffer
	problem := tb.Str("unknown subsystem ").Quoted(name).String()
	lines := []string{"valid subsystems:"}
	for _, info := range slogutil.Subsystems() {
		tb.Reset()
		if info.Description == "" {
			lines = append(lines, tb.Str("  ").Str(info.Name).String())
		} else {
			lines = append(lines, tb.Str("  ").PadRight(info.Name, 30).Str(info.Description).String())
		}
	}
	lines = append(lines, "\nhierarchical prefixes also work (e.g., \"bgp\" enables all bgp.* subsystems)")
	return command.LocalRefusal(1, opererr.New(problem, strings.Join(lines, "\n"), "set debug module bgp"))
}

func debugStorePath() string {
	if debugStoreOverride != "" {
		return debugStoreOverride
	}
	if v := env.Get("ze.debug.store"); v != "" {
		return v
	}
	configDir := paths.DefaultConfigDir()
	if configDir == "" {
		return defaultDebugStore
	}
	return filepath.Join(configDir, defaultDebugStore)
}
