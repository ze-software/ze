// Design: docs/architecture/plugin/plugin-system.md -- the Stage 1 check table and its judge
// Related: startup_driver.go -- runStartupHandshake runs the driver-phase checks
// Related: startup.go -- onRegistration runs the sink-phase checks
// Related: ../declaration_judge.go -- the seam JudgeDeclaration fills
//
// stage1_checks.go holds the ONE ordered table of the checks a Stage 1
// declaration must pass. The daemon takes its checks from the table, and
// JudgeDeclaration runs the same entries for a program nobody started, so the
// daemon and a checker cannot disagree about what a valid declaration is.
//
// The validator functions stay where they were. The table refers to them and
// adds what the call sites used to carry: the order, the wrap prefix and the
// log line of each refusal.

package server

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// stage1Phase says where the daemon runs a check. The zero value is invalid,
// so an entry that names no phase is refused by the table's test.
type stage1Phase uint8

const (
	stage1PhaseUnspecified stage1Phase = iota
	// stage1PhaseDriver runs in runStartupHandshake, before the sink sees the
	// declaration.
	stage1PhaseDriver
	// stage1PhaseSink runs in onRegistration, before the declaration is
	// converted and stored.
	stage1PhaseSink
	// stage1PhaseInline is judged by its own statements in onRegistration,
	// after the declaration is converted: the check and the write it guards
	// are one step there, and each failure unwinds the writes above it.
	stage1PhaseInline
	// stage1PhaseReady is a rule the daemon enforces at Stage 5, where a
	// failure is a warning and a refused command, never a refused plugin.
	stage1PhaseReady
)

// sectionStage1 and sectionStage5 are the section titles of
// docs/plugin-development/protocol.md the checks enforce.
const (
	sectionStage1 = rpc.DeclarationSection
	sectionStage5 = "Stage 5: Ready (Plugin to Engine)"
)

// stage1Site is what the process that judges a declaration knows of it beyond
// the declaration and the plugin's name, for the isolated checks that read it.
// The daemon builds it from the operator's block and its command registry
// (engineStartupSink.site); a checker that runs one program in isolation holds
// that program alone (programAlone).
type stage1Site struct {
	// compiledIn says the operator's block runs a plugin compiled into ze,
	// whose YANG modules ze registered at init() and judges when ze is built.
	compiledIn bool
	// compiledIdentity names the compiled registration backing this block
	// (equal to cfg.CompiledIdentity()), so aliased compiled plugins resolve
	// their compiled Registration during isolated checks.
	compiledIdentity string
	// routing is what decides, beside the declaration, which plugin a command
	// line reaches: the builtin names and the commands other plugins
	// registered so far.
	routing commandRouting
}

// programAlone is the site of a checker that runs one external program and no
// daemon: the program is not compiled in, no builtin and no other plugin's
// command is known, so a check judges the declaration alone.
func programAlone() stage1Site {
	return stage1Site{}
}

// site answers what the daemon knows of the declaration of the sink's plugin:
// whether the operator's block runs a compiled-in plugin, and what the command
// registry holds beside the plugin now (CommandRegistry.routingBeside).
func (e *engineStartupSink) site() stage1Site {
	cfg := e.proc.Config()
	site := stage1Site{
		compiledIn:       cfg.IsCompiled(),
		compiledIdentity: cfg.CompiledIdentity(),
	}
	// A server with no dispatcher, or a dispatcher with no command registry,
	// routes no command: no builtin and no other plugin's command can take a
	// node from this plugin, so the site knows none.
	if e.s.dispatcher == nil {
		return site
	}
	held := e.s.dispatcher.Registry()
	if held == nil {
		return site
	}
	site.routing = held.routingBeside(cfg.Name)
	return site
}

// stage1Check is one check of a Stage 1 declaration.
//
// Exactly one of isolated, live and the inline phase says how the check is
// judged. isolated needs the declaration, the plugin's name and the site that
// judges it, which a checker holds as the program alone, so JudgeDeclaration
// runs it for a program in isolation. live needs daemon state, so only the
// daemon runs it, and daemonState says which state.
type stage1Check struct {
	// name is the kebab-case name a report prints.
	name string
	// section is the protocol.md section the check enforces.
	section string
	phase   stage1Phase
	// byRegistration says the driver names the plugin by the registration the
	// process runs (sink.registrationName), the name a filter reference
	// carries, and not by the operator's block (sink.pluginName).
	byRegistration bool
	// isolated judges the declaration for the plugin named plugin, at site,
	// and answers the validator's own error.
	isolated func(plugin string, input *rpc.DeclareRegistrationInput, site stage1Site) error
	// live judges the declaration against the daemon the sink belongs to.
	live func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error
	// daemonState says which daemon state a live or inline check reads. It is
	// the reason a checker gives for not judging the check.
	daemonState string
	// wrap adds the prefix the daemon's answer carries. Nil answers the
	// validator's error unchanged.
	wrap func(plugin string, err error) error
	// refusalLog is the message of the Error line the daemon logs when the
	// check refuses. Empty logs nothing.
	refusalLog string
}

// stage1Checks is the table, in the order the daemon runs it. The order is
// part of the contract: the first failed check is the reason the plugin reads.
var stage1Checks = []stage1Check{
	{
		// The version is negotiated before anything else: a text-era plugin
		// gets this one refusal and no other (D-2).
		name: "protocol-version", section: sectionStage1, phase: stage1PhaseDriver,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			_, err := rpc.NegotiateProtocolVersion(plugin, input.ProtocolVersion)
			return err
		},
	},
	{
		name: "replay-fence", section: sectionStage1, phase: stage1PhaseDriver,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateReplayFenceDeclaration(plugin, input)
		},
	},
	{
		name: "dissemination", section: sectionStage1, phase: stage1PhaseDriver,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			if err := registry.CheckDisseminationDeclarations(plugin, input.Dissemination); err != nil {
				return err
			}
			return registry.CheckDisseminationEvents(plugin, input.Dissemination)
		},
	},
	{
		// The filters are judged before the sink stores them: a name the
		// vocabulary does not hold, or a chain the declared fields do not fit,
		// fails the plugin here (D-10). The filters, the insertions and the
		// references a loaded config makes to them are judged under the
		// registration the process runs, because the reference's prefix names
		// the plugin and never the operator's block.
		name: "filter-declarations", section: sectionStage1, phase: stage1PhaseDriver,
		byRegistration: true,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return registry.CheckFilterDeclarations(plugin, input.Filters)
		},
	},
	{
		// The auto-insertions are judged by the same static rules config load
		// applies to a compiled-in registration: a reference the plugin does
		// not serve, two directions, no condition, or a required one with no
		// reason fails the plugin here (spec-filter-wire-6-stage-filters AC-2).
		name: "filter-insertions", section: sectionStage1, phase: stage1PhaseDriver,
		byRegistration: true,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return registry.CheckFilterInsertions(plugin, input.Filters,
				registry.OwnedFilterTypes(plugin), input.FilterInsertions)
		},
	},
	{
		// Each condition path is judged against the compiled schema, and a
		// compiled-in plugin's against the config its own module adds (A-10).
		// The schema is what this binary compiles, so the check needs no
		// running daemon.
		name: "filter-insertion-paths", section: sectionStage1, phase: stage1PhaseDriver,
		byRegistration: true,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			module, owned := registry.OwnedYANGModule(plugin)
			return config.CheckFilterInsertionPaths(plugin, module, owned, input.FilterInsertions)
		},
	},
	{
		// A chain reference names the plugin, so a second block running the
		// same plugin's filters would leave every reference to it ambiguous.
		name: "ambiguous-registration", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			return e.s.refuseAmbiguousRegistration(e.proc, input)
		},
		daemonState: "it compares the declaration with the other plugins the daemon runs",
	},
	{
		// A compiled promise must agree before the declared owner starts.
		name: "terminal-cleanup-agreement", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			return e.proc.CheckTerminalCleanupDeclaration(input.ExitConfirmsCleanup)
		},
		daemonState: "it compares an internal process's cleanup declaration with its compiled registration",
	},
	{
		// A route-producing protocol that declared `drained by <plugin>` relies
		// on that plugin declaring both a drain handler and a positive drain
		// budget at Stage 1; without both, daemon stop would skip the protocol
		// drain silently (AC-24).
		name: "drained-by", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			return refuseUndrainedByProtocol(e.registrationName(), input.DrainBudget, input.DrainHandler)
		},
		daemonState: "it compares the declaration with the redistevents protocols whose drain disposition names this plugin",
	},
	{
		// The drain declaration is validated before conversion: a budget the
		// daemon could not honor is refused, never clamped.
		name: "drain", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateDrainDecl(plugin, input.DrainBudget, input.DrainHandler)
		},
	},
	{
		// Routing-distance declarations control boot and live-reload activation
		// order: an invalid or unknown rib/distance key, or defer-routing-activate
		// without a key (outside a compiled dynamic resolver), is refused fail-closed.
		name: "routing-distance", section: sectionStage1, phase: stage1PhaseSink,
		isolated:   validateRoutingDistanceDecl,
		refusalLog: "plugin routing distance declaration refused",
	},
	{
		// A misspelled resolver cache would leave the plugin out of every
		// clear with nothing said.
		name: "resolver-caches", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateResolverCacheDecls(plugin, input.ResolverCaches)
		},
	},
	{
		name: "doctor-checks", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateDoctorCheckDecls(input.DoctorChecks)
		},
		wrap: func(_ string, err error) error {
			return fmt.Errorf("invalid doctor check: %w", err)
		},
	},
	{
		// Interactive commands must declare a supported one-shot form so every
		// non-terminal surface can offer the bounded run; non-interactive
		// commands must not carry a stray one-shot declaration.
		name: "interactive-commands", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateInteractiveDecls(input.Commands)
		},
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid interactive command: %s: %w", plugin, err)
		},
		refusalLog: "plugin interactive command declaration refused",
	},
	{
		name: "drift-subsystems", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateDriftSubsystemDecls(input.DriftSubsystems)
		},
		wrap: func(_ string, err error) error {
			return fmt.Errorf("invalid drift subsystem: %w", err)
		},
	},
	{
		name: "doctor-check-declared-twice", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			return refuseDoctorCheckDeclaredTwice(e.proc.Config().Name,
				registryRow(e.proc.Config()), input.DoctorChecks)
		},
		daemonState: "it compares the declared doctor checks with the registry row the daemon holds for the operator's block",
	},
	{
		// The enricher declarations are validated before proxy registration.
		name: "enrichers", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateEnricherDecls(input.Enrichers)
		},
		wrap: func(_ string, err error) error {
			return fmt.Errorf("invalid enricher: %w", err)
		},
	},
	{
		// The pipe resolver reads the alias registry in this process. A
		// declaration that reaches that registry is live for every operator,
		// so a refusal happens before it. The commands travel with the pipes
		// because an alias may sit only on a command path this same message
		// declares.
		name: "pipe-aliases", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validatePipeDecls(input.Pipes, input.Commands)
		},
		wrap: func(_ string, err error) error {
			return fmt.Errorf("invalid pipe alias: %w", err)
		},
	},
	{
		// A shape decides which operators the command publishes and which it
		// refuses before dispatch, so a declaration is checked against a
		// closed set and a bound before any of it is stored.
		name: "answer-shapes", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateShapeDecls(input.Commands)
		},
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid answer shape: %s: %w", plugin, err)
		},
		refusalLog: "plugin answer shape refused",
	},
	{
		// The per-command members the dispatcher reads to judge the words
		// typed after a command: key-values types a keyed operation's keys,
		// default-selector or default-selector-choices names what one word
		// stands for, and leftover-redirect where a word left over goes. Each
		// is checked against the message and the value-kind registry before
		// any of it is stored.
		name: "command-declarations", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateCommandDeclarations(input.Commands, input.Pipes)
		},
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid command declaration: %s: %w", plugin, err)
		},
		refusalLog: "plugin command declaration refused",
	},
	{
		// A protocol provider answers a command another owner opened to
		// providers, so it is judged before anything is stored: first by the
		// one validator a compiled-in provider passes
		// (command.ValidateProtocolProvider), then by the checks a provider
		// arriving at Stage 1 owes, each for the transport or arrival reason
		// validateProtocolProviderDecls states. What needs the live provider
		// registry is the registration-conflicts step.
		name: "protocol-providers", section: sectionStage1, phase: stage1PhaseSink,
		isolated: validateProtocolProviderDecls,
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid protocol provider: %s: %w", plugin, err)
		},
		refusalLog: "plugin protocol provider refused",
	},
	{
		// A command's help texts reach terminals, HTML pages and JSON.
		// Check the nodes the plugin supplies before storing a declaration.
		name: "help-texts", section: sectionStage1, phase: stage1PhaseSink,
		isolated:   refuseUnsummarizedCommandNodes,
		refusalLog: "plugin help text refused",
	},
	{
		// Declared command failure modes reach daemon help, CLI help, and
		// generated documentation, so bounds, one-line control-character checks,
		// required fields, and uniqueness are enforced before storage.
		name: "command-failures", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateFailureDecls(input.Commands)
		},
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid command failures: %s: %w", plugin, err)
		},
		refusalLog: "plugin command failures refused",
	},
	{
		// Declared canonical command examples reach daemon help, CLI help,
		// generated catalogs, and dispatch validation, so bounds, one-line
		// control-character checks, prefix match, and uniqueness are enforced
		// before storage.
		name: "command-examples", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateExampleDecls(input.Commands)
		},
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid command examples: %s: %w", plugin, err)
		},
		refusalLog: "plugin command examples refused",
	},
	{
		// A command's declared bound is how long the engine waits for its
		// answer, so a negative bound and one above the ceiling are refused
		// before the registry stores it, never clamped.
		name: "command-timeouts", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return validateTimeoutDecls(input.Commands)
		},
		wrap: func(plugin string, err error) error {
			return fmt.Errorf("invalid command timeout: %s: %w", plugin, err)
		},
		refusalLog: "plugin command timeout refused",
	},
	{
		// Participant node declarations name YANG schema paths augmented with
		// the bus grouping, so bounds and control characters are checked before
		// storage.
		name: "participant-nodes", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return registry.CheckParticipantNodeDecls(plugin, input.ParticipantNodes)
		},
		refusalLog: "plugin participant node declaration refused",
	},
	{
		// Bus send declarations name canonical namespace:name (or cli:<prefix>)
		// messages and their tags; malformed names or control characters are
		// refused before storage or catalog registration.
		name: "bus-sends", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return registry.CheckMessageSendDecls(plugin, input.Sends)
		},
		refusalLog: "plugin bus send declaration refused",
	},
	{
		// Bus receive declarations name canonical namespace:name messages,
		// default senders, and tag filters; malformed entries are refused
		// before storage.
		name: "bus-receives", section: sectionStage1, phase: stage1PhaseSink,
		isolated: func(plugin string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			return registry.CheckMessageReceiveDecls(plugin, input.Receives)
		},
		refusalLog: "plugin bus receive declaration refused",
	},
	{
		// A compiled-in plugin running in-daemon or as a separate process MUST
		// declare the same participant nodes, sends, and receives as its
		// compiled registry.Registration (spec R-5).
		name: "bus-declaration-agreement", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			return refuseBusDeclarationDisagreement(e.proc.Config(), input)
		},
		daemonState: "it compares a compiled-in plugin's participant, send and receive declarations with its compiled registration",
		refusalLog:  "plugin bus declaration agreement refused",
	},
	{
		// The plugin has now said what its own failure means, and the
		// configuration said what the operator expects. This is the first
		// moment both are known, so it is where they are checked against each
		// other.
		name: "respawn-agreement", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			return refuseRespawnDisagreement(e.proc.Config().Name, e.proc.Config().Respawn,
				input.FailurePolicy)
		},
		daemonState: "it compares the declared failure policy with the respawn leaf of the operator's config",
		refusalLog:  "plugin respawn refused",
	},
	{
		// A plugin, and so the config schema it brings, changes only when ze
		// restarts (owner ruling): boot joined and published the module each
		// external plugin declared, and a plugin started again must declare
		// that module, or none when it declared none. The check logs and
		// raises its own refusal, under its own doctor code, so the entry
		// declares no log line.
		name: "schema-unchanged", section: sectionStage1, phase: stage1PhaseSink,
		live: func(e *engineStartupSink, input *rpc.DeclareRegistrationInput) error {
			cfg := e.proc.Config()
			if err := refuseChangedSchema(cfg, input.Schemas); err != nil {
				return err
			}
			if cfg.RunsExternalProgram() {
				selected, scoped := e.s.pluginConfigureConfig(e.proc)
				if !scoped {
					schema, err := yang.DefaultLoader()
					if err != nil {
						return err
					}
					selected.schema = schema
				}
				if plan := selected.schema.Projection(cfg.Name); plan != nil {
					return plan.CheckRoots(input.WantsConfig)
				}
			}
			return nil
		},
		daemonState: "it compares the declared YANG modules with the ones the daemon read from the plugin when it started",
	},
	{
		// Every ze:command node of a module the plugin brought is routed to a
		// command it declares, the rule the compiled-in modules are held to
		// when ze is built (refuseUnservedCommandNodes). The daemon reads the
		// modules it published, which schema-unchanged, just before, holds
		// equal to the declared ones, and the commands its registry holds for
		// other plugins; a checker joins the declared modules itself and knows
		// no other plugin, so it judges the declaration alone.
		name: "command-nodes-served", section: sectionStage1, phase: stage1PhaseSink,
		isolated:   refuseUnservedCommandNodes,
		refusalLog: "plugin command module refused",
	},
	{
		// The converse: every command the plugin declares is the path of a
		// ze:command node, of a module it brought or of one compiled into ze,
		// the rule a compiled-in plugin is held to when ze is built
		// (refuseNodelessCommands). A command with no node has no grammar, so
		// every word typed after it would be refused.
		name: "commands-are-nodes", section: sectionStage1, phase: stage1PhaseSink,
		isolated:   refuseNodelessCommands,
		refusalLog: "plugin command with no command node refused",
	},
	{
		name: "dependencies", section: sectionStage1, phase: stage1PhaseInline,
		daemonState: "it looks each declared dependency up among the plugins the daemon configured or loaded and checks that the declared ordering edges do not close a dependency cycle with the selected plugins",
	},
	{
		name: "registration-conflicts", section: sectionStage1, phase: stage1PhaseInline,
		daemonState: "it writes the plugin's rows, pipe aliases, protocol providers, answer shapes and families into the daemon's registries, where another plugin may hold the same name",
	},
	{
		// CommandRegistry.Register applies the name rule at Stage 5. A bad
		// name there is a warning and a recorded command refusal, so the
		// daemon keeps the plugin.
		name: "command-names", section: sectionStage5, phase: stage1PhaseReady,
		isolated: func(_ string, input *rpc.DeclareRegistrationInput, _ stage1Site) error {
			for i := range input.Commands {
				if err := validateCommandName(input.Commands[i].Name); err != nil {
					return err
				}
			}
			return nil
		},
		wrap: func(_ string, err error) error {
			return fmt.Errorf("%w: the daemon keeps the plugin, logs a warning and refuses this command at Stage 5", err)
		},
	},
}

func init() {
	plugin.SetDeclarationJudge(JudgeDeclaration)
}

// refusal runs an isolated check for the plugin named name, at site, and
// answers the error the daemon relays to the plugin: the validator's error
// under the check's wrap prefix. logged says whether the refusal is also
// written to the daemon log, which the daemon asks for and a checker does not.
//
// MUST be called only for a check whose isolated function is set.
func (c *stage1Check) refusal(name string, input *rpc.DeclareRegistrationInput, site stage1Site, logged bool) error {
	return c.relayed(name, c.isolated(name, input, site), logged)
}

// relayed turns a validator's error into the daemon's answer: nil stays nil,
// and a refusal is logged when the check declares a log line and wrapped when
// it declares a prefix. The log line carries the validator's own error, as
// the call sites it replaces did.
func (c *stage1Check) relayed(name string, cause error, logged bool) error {
	if cause == nil {
		return nil
	}
	if logged {
		c.logRefusal(name, cause)
	}
	if c.wrap == nil {
		return cause
	}
	return c.wrap(name, cause)
}

func (c *stage1Check) logRefusal(name string, cause error) {
	if c.refusalLog == "" {
		return
	}
	// A refused declaration fails the startup handshake, and the plugin is
	// then recorded as stopped: that is the finding doctor reports for it.
	logger().Error(c.refusalLog, "plugin", name, "error", cause,
		"code", diagnostic.CodeDoctorPluginStopped)
}

// refuseDriverChecks runs the driver-phase checks in table order and answers
// the first refusal. pluginName is the operator's block and registrationName
// the registration the process runs; each check says which one names it. No
// driver-phase check reads the site, so they are judged at programAlone, as a
// checker judges them.
func refuseDriverChecks(pluginName, registrationName string, input *rpc.DeclareRegistrationInput) error {
	for i := range stage1Checks {
		check := &stage1Checks[i]
		if check.phase != stage1PhaseDriver {
			continue
		}
		name := pluginName
		if check.byRegistration {
			name = registrationName
		}
		if err := check.refusal(name, input, programAlone(), true); err != nil {
			return err
		}
	}
	return nil
}

// refuseSinkChecks runs the sink-phase checks in table order, against the
// daemon the sink belongs to, and answers the first refusal.
func (e *engineStartupSink) refuseSinkChecks(input *rpc.DeclareRegistrationInput) error {
	name := e.proc.Config().Name
	site := e.site()
	for i := range stage1Checks {
		check := &stage1Checks[i]
		if check.phase != stage1PhaseSink {
			continue
		}
		if check.live != nil {
			if err := check.relayed(name, check.live(e, input), true); err != nil {
				return err
			}
			continue
		}
		if err := check.refusal(name, input, site, true); err != nil {
			return err
		}
	}
	return nil
}

// JudgeDeclaration judges a Stage 1 declaration for the plugin named name the
// way the daemon does, with no daemon running. It runs every table entry that
// needs no daemon state, at programAlone, and answers one verdict for each, in
// the daemon's order, with every failure and not only the first. The entries
// that need daemon state come back as unjudged, each with the state it needs.
//
// A verdict whose KeepsPlugin is true is a rule the daemon enforces at Stage 5
// with a warning: its failure refuses a command, never the plugin.
//
// Safe for concurrent use: the table is never written after init.
func JudgeDeclaration(name string, declaration *rpc.DeclareRegistrationInput) plugin.DeclarationJudgement {
	var judgement plugin.DeclarationJudgement
	for i := range stage1Checks {
		check := &stage1Checks[i]
		if check.isolated == nil {
			judgement.Unjudged = append(judgement.Unjudged, plugin.UnjudgedCheck{
				Check:   check.name,
				Section: check.section,
				Reason:  check.daemonState,
			})
			continue
		}
		judgement.Verdicts = append(judgement.Verdicts, plugin.DeclarationVerdict{
			Check:       check.name,
			Section:     check.section,
			KeepsPlugin: check.phase == stage1PhaseReady,
			Err:         check.refusal(name, declaration, programAlone(), false),
		})
	}
	return judgement
}

// validateInteractiveDecls refuses any interactive command without a supported
// one-shot form, any non-interactive command carrying a stray one-shot form, and
// an interactive command that declares the instance form: the open handler of a
// plugin is given no network instance (sdk.InteractiveRequest), so its session
// would be the one of the bare command, and nothing would say so.
func validateInteractiveDecls(commands []rpc.CommandDecl) error {
	for i := range commands {
		c := &commands[i]
		if c.Interactive {
			if c.Instance {
				return fmt.Errorf("command %q: instance is not valid when interactive is true: the session handler of a plugin gets no network instance, so it would open the session of the bare command; remove instance from this command's declaration",
					clampDeclared(c.Name))
			}
			if err := rpc.ValidateInteractiveOneShot(c.InteractiveOneShot); err != nil {
				return fmt.Errorf("command %q: %w", clampDeclared(c.Name), err)
			}
			continue
		}
		if c.InteractiveOneShot != "" {
			return fmt.Errorf("command %q: interactive-one-shot %q is only valid when interactive is true",
				clampDeclared(c.Name), clampDeclared(c.InteractiveOneShot))
		}
	}
	return nil
}
