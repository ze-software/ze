// Design: docs/architecture/plugin/plugin-system.md -- Stage 1 live daemon checks
// Related: startup.go -- engineStartupSink, onRegistration

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	stage1Subject   = "stage1-table-subject"
	schemaSubject   = "acme"
	schemaSilent    = "beta"
	probeStatus     = "show acme-probe status"
	probeTarget     = "show acme-probe target"
	unservedProblem = `plugin "acme" brings command `
	helpSubject     = "acme"
	helpStatus      = "show acme-help status"
	branchSummary   = `ze:help "Inspect the acme help probe.";`
)

const schemaSubjectText = `module acme-monitor-conf {
    namespace "urn:acme:monitor";
    prefix acme;
    container acme-monitor {
        leaf interval { type uint8; }
    }
}`

const probeCommandsText = `module acme-probe-cmd {
    namespace "urn:acme:probe:cmd";
    prefix probecmd;
    import ze-extensions { prefix ze; }
    container show {
        config false;
        container acme-probe {
            config false;
            ze:help "Inspect the acme probe.";
            container status {
                config false;
                ze:command "probecmd:show-status";
                ze:help "Show the probe status.";
            }
            container target {
                config false;
                ze:command "probecmd:show-target";
                ze:help "Show one probe target.";
                leaf name { type string; }
            }
        }
    }
}`

func schemaSubjectDecl() *rpc.SchemaDecl {
	return &rpc.SchemaDecl{Module: "acme-monitor-conf", Namespace: "urn:acme:monitor", YANGText: schemaSubjectText}
}

func externalBlock(name string) plugin.PluginConfig {
	return plugin.PluginConfig{Name: name, Run: "./" + name}
}

func publishSchemaSubject(t *testing.T) []yang.ExternalModule {
	t.Helper()
	t.Cleanup(yang.ResetPublishedModulesForTest())
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	decl := schemaSubjectDecl()
	modules := []yang.ExternalModule{{
		Plugin: schemaSubject, Module: decl.Module, Namespace: decl.Namespace, Text: decl.YANGText,
	}}
	require.NoError(t, config.PublishExternalModules(modules))
	return modules
}

func probeCommandsModule(name string) yang.ExternalModule {
	return yang.ExternalModule{Plugin: name, Module: "acme-probe-cmd", Namespace: "urn:acme:probe:cmd", Text: probeCommandsText}
}

func probeCommandsDecl() rpc.SchemaDecl {
	module := probeCommandsModule(schemaSubject)
	return rpc.SchemaDecl{Module: module.Module, Namespace: module.Namespace, YANGText: module.Text}
}

func publishProbeCommands(t *testing.T) {
	t.Helper()
	t.Cleanup(yang.ResetPublishedModulesForTest())
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	decl := schemaSubjectDecl()
	modules := []yang.ExternalModule{
		{Plugin: schemaSubject, Module: decl.Module, Namespace: decl.Namespace, Text: decl.YANGText},
		probeCommandsModule(schemaSubject),
	}
	require.NoError(t, config.PublishExternalModules(modules))
}

func declared(names ...string) []rpc.CommandDecl {
	commands := make([]rpc.CommandDecl, 0, len(names))
	for _, name := range names {
		commands = append(commands, rpc.CommandDecl{Name: name})
	}
	return commands
}

func declaring(names ...string) *rpc.DeclareRegistrationInput {
	return &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Schemas:         []rpc.SchemaDecl{*schemaSubjectDecl(), probeCommandsDecl()},
		Commands:        declared(names...),
	}
}

func validStage1Declaration() *rpc.DeclareRegistrationInput {
	return &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Schemas:         []rpc.SchemaDecl{probeCommandsDecl()},
		Commands: []rpc.CommandDecl{
			{Name: probeStatus},
			{Name: probeTarget},
		},
	}
}

func helpModule(branch, status string) rpc.SchemaDecl {
	text := `module acme-help-cmd {
    namespace "urn:acme:help:cmd";
    prefix helpcmd;
    import ze-extensions { prefix ze; }
    container show {
        config false;
        container acme-help {
            config false;
            ` + branch + `
            container status {
                config false;
                ze:command "helpcmd:show-status";
                ` + status + `
            }
        }
    }
}`
	return rpc.SchemaDecl{Module: "acme-help-cmd", Namespace: "urn:acme:help:cmd", YANGText: text}
}

func verdictNamed(t *testing.T, judgement plugin.DeclarationJudgement, check string) plugin.DeclarationVerdict {
	t.Helper()
	for _, verdict := range judgement.Verdicts {
		if verdict.Check == check {
			return verdict
		}
	}
	t.Fatalf("JudgeDeclaration answered no verdict for the check %q", check)
	return plugin.DeclarationVerdict{}
}

func requireUnserved(t *testing.T, err error, path string) {
	t.Helper()
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the refusal is an operator error: %v", err)
	assert.Equal(t, unservedProblem+`"`+path+`" in module "acme-probe-cmd", `+
		`and declares no command at Stage 1 that reaches it`, refusal.Problem())
	assert.Contains(t, refusal.Fix(), `add "`+path+`" to the commands that plugin "acme" declares at Stage 1`)
}

func otherPlugin(name string) *process.Process {
	return process.NewProcess(externalBlock(name))
}

type fakeDeclaredSpawner struct {
	manager  *process.ProcessManager
	failures map[string]error
	startErr error
	starts   int
	failed   map[string]error
}

func (f *fakeDeclaredSpawner) StartDeclared(context.Context, []plugin.PluginConfig, []string) (map[string]error, error) {
	f.starts++
	return f.failures, f.startErr
}

func (f *fakeDeclaredSpawner) FailDeclared(_ context.Context, name string, cause error) {
	if f.failed == nil {
		f.failed = make(map[string]error)
	}
	f.failed[name] = cause
}

func (f *fakeDeclaredSpawner) GetProcessManager() any { return f.manager }

func heldPlugin(t *testing.T, manager *process.ProcessManager, cfg plugin.PluginConfig) (proc *process.Process, pluginSide net.Conn) {
	t.Helper()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = pluginSide.Close() })
	t.Cleanup(func() { _ = engineSide.Close() })
	proc = process.NewProcess(cfg)
	proc.SetConn(muxPluginConn(t, engineSide))
	if err := manager.Add(cfg.Name, proc); err != nil {
		t.Fatal(err)
	}
	return proc, pluginSide
}

type stage1Case struct {
	failing *rpc.DeclareRegistrationInput
	want    func(t *testing.T, input *rpc.DeclareRegistrationInput) string
}

func mustFail(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err, "the failing declaration passes the validator, so the case proves nothing")
	return err.Error()
}

func liveSinkCases() map[string]stage1Case {
	return map[string]stage1Case{
		"drain": {
			failing: &rpc.DeclareRegistrationInput{ProtocolVersion: rpc.ProtocolVersion, DrainBudget: -1},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, stage1.ValidateDrainDecl(stage1Subject, in.DrainBudget, in.DrainHandler))
			},
		},
		"routing-distance": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion:    rpc.ProtocolVersion,
				RoutingDistanceKey: "INVALID_KEY",
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, stage1.ValidateRoutingDistanceDecl(stage1Subject, in, stage1.ProgramAlone()))
			},
		},
		"resolver-caches": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				ResolverCaches:  []string{"no-such-resolver-cache"},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, stage1.ValidateResolverCacheDecls(stage1Subject, in.ResolverCaches))
			},
		},
		"doctor-checks": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				DoctorChecks:    []rpc.DoctorCheckDecl{{Name: ""}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid doctor check: " + mustFail(t, stage1.ValidateDoctorCheckDecls(in.DoctorChecks))
			},
		},
		"drift-subsystems": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				DriftSubsystems: []string{"Bad Subsystem"},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid drift subsystem: " + mustFail(t, stage1.ValidateDriftSubsystemDecls(in.DriftSubsystems))
			},
		},
		"enrichers": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Enrichers:       []rpc.EnricherDecl{{Command: ""}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid enricher: " + mustFail(t, stage1.ValidateEnricherDecls(in.Enrichers))
			},
		},
		"pipe-aliases": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Pipes:           []rpc.PipeDecl{{Command: "show never declared", Name: ""}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid pipe alias: " + mustFail(t, stage1.ValidatePipeDecls(in.Pipes, in.Commands))
			},
		},
		"answer-shapes": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands:        []rpc.CommandDecl{{Name: "show query answer", Shape: "no-such-shape"}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid answer shape: " + stage1Subject + ": " + mustFail(t, stage1.ValidateShapeDecls(in.Commands))
			},
		},
		"command-declarations": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands:        []rpc.CommandDecl{{Name: "show query answer", DefaultSelector: "peer"}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid command declaration: " + stage1Subject + ": " +
					mustFail(t, stage1.ValidateCommandDeclarations(in.Commands, in.Pipes))
			},
		},
		"protocol-providers": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands:        []rpc.CommandDecl{{Name: "show query answer"}},
				ProtocolProviders: []rpc.ProtocolProviderDecl{{
					Protocol: "query-proto", HiddenCommand: "show query answer",
				}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid protocol provider: " + stage1Subject + ": " +
					mustFail(t, stage1.ValidateProtocolProviderDecls(stage1Subject, in, stage1.ProgramAlone()))
			},
		},
		"help-texts": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Schemas:         []rpc.SchemaDecl{helpModule(branchSummary, `ze:help "a tab\tbreaks completion";`)},
				Commands:        declared(helpStatus),
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, stage1.RefuseUnsummarizedCommandNodes(stage1Subject, in, stage1.ProgramAlone()))
			},
		},
		"command-failures": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands: []rpc.CommandDecl{{
					Name: "show query answer",
					Failures: []rpc.CommandFailureDecl{{
						Message: "a tab\tbreaks failure text",
						Fix:     "ze show status",
					}},
				}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid command failures: " + stage1Subject + ": " + mustFail(t, stage1.ValidateFailureDecls(in.Commands))
			},
		},
		"command-examples": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands: []rpc.CommandDecl{{
					Name: "show query answer",
					Examples: []rpc.CommandExampleDecl{{
						Command: "ze show query answer",
						Summary: "Leading ze prefix is refused.",
					}},
				}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid command examples: " + stage1Subject + ": " + mustFail(t, stage1.ValidateExampleDecls(in.Commands))
			},
		},
		"command-timeouts": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands:        []rpc.CommandDecl{{Name: "show query answer", Timeout: rpc.CommandTimeoutCeilingSeconds + 1}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return "invalid command timeout: " + stage1Subject + ": " + mustFail(t, stage1.ValidateTimeoutDecls(in.Commands))
			},
		},
		"participant-nodes": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion:  rpc.ProtocolVersion,
				ParticipantNodes: []rpc.ParticipantNodeDecl{{SchemaPath: ""}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, registry.CheckParticipantNodeDecls(stage1Subject, in.ParticipantNodes))
			},
		},
		"bus-sends": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Sends:           []rpc.MessageSendDecl{{Message: "missing-namespace"}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, registry.CheckMessageSendDecls(stage1Subject, in.Sends))
			},
		},
		"bus-receives": {
			failing: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Receives:        []rpc.MessageReceiveDecl{{Message: "bad\x1b:msg"}},
			},
			want: func(t *testing.T, in *rpc.DeclareRegistrationInput) string {
				return mustFail(t, registry.CheckMessageReceiveDecls(stage1Subject, in.Receives))
			},
		},
	}
}

// VALIDATES: onRegistration refuses each sink-phase declaration with the text
// it answered before the table existed, and answers the first failed check
// when two fail.
// PREVENTS: the table changing what a plugin reads when the daemon refuses it.
func TestOnRegistrationRefusesWithTheSameText(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	cases := liveSinkCases()
	sinkChecks := []string{"drain", "routing-distance", "resolver-caches", "doctor-checks", "drift-subsystems", "enrichers", "pipe-aliases", "answer-shapes", "command-declarations", "protocol-providers", "help-texts", "command-failures", "command-examples", "command-timeouts", "participant-nodes", "bus-sends", "bus-receives"}

	s, _ := newLifecycleStartupServer(t)
	newSink := func() *engineStartupSink {
		proc := process.NewProcess(plugin.PluginConfig{Name: stage1Subject, Run: "stage1-fixture"})
		return &engineStartupSink{s: s, proc: proc}
	}

	for _, name := range sinkChecks {
		t.Run(name, func(t *testing.T) {
			tc, covered := cases[name]
			require.True(t, covered)

			err := newSink().onRegistration(tc.failing)
			require.Error(t, err)
			assert.Equal(t, tc.want(t, tc.failing), err.Error())
		})
	}

	t.Run("the first failed check answers", func(t *testing.T) {
		both := cases["help-texts"].failing
		both.DrainBudget = -1
		err := newSink().onRegistration(both)
		require.Error(t, err)
		assert.Equal(t, mustFail(t, stage1.ValidateDrainDecl(stage1Subject, both.DrainBudget, both.DrainHandler)), err.Error())
	})
}

// TestStage1CommandNodeNeedsANameRegisterAccepts: a declared name that
// CommandRegistry.Register refuses at Stage 5 serves no node, whatever it
// spells: a name with leading or trailing whitespace, a name the name rule
// refuses (upper case), and a name a builtin holds.
//
// VALIDATES: the check counts only a name the dispatcher will route
// (stage1.CommandNameRefusal, the predicate Register applies).
// PREVENTS: a node called served by a name Register drops with a warning,
// which then answers "not registered" while the check passed.
func TestStage1CommandNodeNeedsANameRegisterAccepts(t *testing.T) {
	publishProbeCommands(t)

	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(" "+probeStatus, probeTarget),
		stage1.ProgramAlone()), probeStatus)
	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(probeStatus+" ", probeTarget),
		stage1.ProgramAlone()), probeStatus)
	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring("SHOW ACME-PROBE STATUS", probeTarget),
		stage1.ProgramAlone()), probeStatus)

	held := dispatch.NewCommandRegistry()
	held.AddBuiltin(probeStatus)
	builtin := stage1.Site{Routing: held.RoutingBeside(schemaSubject)}
	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(probeStatus, probeTarget), builtin),
		probeStatus)
	require.NoError(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(probeStatus, probeTarget), stage1.ProgramAlone()),
		"the same declaration is served where no builtin holds the name")
}

// TestStage1CommandNodeGoesToTheLongestCommand: when another plugin
// registered a longer command that reaches a node, the dispatcher routes the
// node there, so the plugin that brought it does not serve it; a shorter
// command of the other plugin leaves the node to the plugin's longer one. The
// registry RoutingBeside reads leaves the plugin's own commands out.
//
// VALIDATES: the check and matchPluginCommand pick the node's command by one
// rule (stage1.LongestReach) over the same names.
// PREVENTS: a check that accepts acme's `show acme-probe` while every
// `show acme-probe status` line reaches the other plugin.
func TestStage1CommandNodeGoesToTheLongestCommand(t *testing.T) {
	publishProbeCommands(t)

	longer := dispatch.NewCommandRegistry()
	longer.Register(otherPlugin("other"), []dispatch.CommandDef{{Name: probeStatus}})
	longer.Register(otherPlugin(schemaSubject), []dispatch.CommandDef{{Name: "show acme-probe"}})
	site := stage1.Site{Routing: longer.RoutingBeside(schemaSubject)}
	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring("show acme-probe"), site), probeStatus)
	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(probeStatus, probeTarget), site), probeStatus)

	shorter := dispatch.NewCommandRegistry()
	shorter.Register(otherPlugin("other"), []dispatch.CommandDef{{Name: "show acme-probe"}})
	// The plugin's own earlier registration, as before a restart, holds no
	// name against it.
	shorter.Register(otherPlugin(schemaSubject), []dispatch.CommandDef{{Name: probeStatus}})
	require.NoError(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(probeStatus, probeTarget),
		stage1.Site{Routing: shorter.RoutingBeside(schemaSubject)}))

	// The dispatcher routes the same line to the same plugin.
	d := dispatch.NewDispatcher()
	d.registry = longer
	matched := d.MatchPluginCommand(probeStatus)
	require.NotNil(t, matched)
	assert.Equal(t, "other", matched.Process.Config().Name)
}

// TestStage1CommandNodesAtTheDaemonReadItsRegistry: the sink's site holds
// what the daemon's command registry holds beside the plugin, so a node
// another plugin's longer command takes is refused in the daemon.
//
// VALIDATES: engineStartupSink.Site feeds the registry to the check.
// PREVENTS: the daemon judging every declaration as a checker does.
func TestStage1CommandNodesAtTheDaemonReadItsRegistry(t *testing.T) {
	publishProbeCommands(t)
	s, _ := newLifecycleStartupServer(t)
	s.dispatcher.Registry().Register(otherPlugin("other"), []dispatch.CommandDef{{Name: probeStatus}})

	sink := &engineStartupSink{s: s, proc: process.NewProcess(externalBlock(schemaSubject))}
	requireUnserved(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring("show acme-probe"), sink.Site()), probeStatus)

	compiledIn := &engineStartupSink{s: s, proc: process.NewProcess(plugin.PluginConfig{Name: schemaSubject, Internal: true})}
	require.NoError(t, stage1.RefuseUnservedCommandNodes(schemaSubject, declaring(), compiledIn.Site()),
		"a compiled-in plugin's modules are judged when ze is built")
}

// TestOnRegistrationRefusesChangedSchema: the comparison is reached by the
// Stage 1 of a real sink. Method: publish, build a server, and hand the
// sink's onRegistration a declaration with another module text.
//
// VALIDATES: the schema-unchanged entry of the Stage 1 table runs in
// onRegistration and its refusal is the answer the plugin reads.
// PREVENTS: the comparison existing with no caller in the handshake.
func TestOnRegistrationRefusesChangedSchema(t *testing.T) {
	publishSchemaSubject(t)
	s, _ := newLifecycleStartupServer(t)
	sink := &engineStartupSink{s: s, proc: process.NewProcess(externalBlock(schemaSubject))}

	declaration := validStage1Declaration()
	declaration.Schemas = []rpc.SchemaDecl{*schemaSubjectDecl()}
	declaration.Schemas[0].YANGText += "\n"

	err := sink.onRegistration(declaration)
	require.Error(t, err)
	refusal, operator := errors.AsType[*opererr.Error](err)
	require.True(t, operator, "onRegistration answered another refusal: %v", err)
	assert.Contains(t, refusal.Problem(), `plugin "acme" was started again with other YANG modules`)
	assert.Equal(t, "restart ze", refusal.Fix())
}

// TestEarlyStage1HoldsAtBarrier proves a declared external plugin's Stage 1
// is read before the full parse and the plugin is then held at the barrier:
// the early step answers the module the declaration carries and sends the
// plugin nothing, and the request it kept is the one the plugin's startup
// tier reads next and answers. The plugin waits for its Stage 1 answer, with
// no stage timer on it, and gets that answer on the request it sent.
func TestEarlyStage1HoldsAtBarrier(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cfg := plugin.PluginConfig{Name: "acme-monitor", Run: "acme-monitor-plugin", StageTimeout: 2 * time.Second}
	manager := process.NewProcessManager(nil)
	proc, pluginSide := heldPlugin(t, manager, cfg)
	spawner := &fakeDeclaredSpawner{manager: manager}

	answered := make(chan error, 1)
	go func() {
		pluginConn := rpc.NewConn(pluginSide, pluginSide)
		_, err := pluginConn.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{
			Schemas:  []rpc.SchemaDecl{{Module: "acme-monitor-conf", Namespace: "urn:acme:monitor", YANGText: "module acme-monitor-conf {}"}},
			Families: []rpc.FamilyDecl{{Name: "ipv4/held-private", AFI: 1, SAFI: 246, Mode: "encode"}},
		})
		answered <- err
	}()

	declarations := stage1.HoldDeclaredPlugins(ctx, spawner, []plugin.PluginConfig{cfg}, nil)

	require.Len(t, declarations, 1)
	require.NoError(t, declarations[0].Err)
	assert.Equal(t, "acme-monitor", declarations[0].Plugin)
	require.Len(t, declarations[0].Schemas, 1)
	assert.Equal(t, "acme-monitor-conf", declarations[0].Schemas[0].Module)
	assert.Equal(t, "urn:acme:monitor", declarations[0].Schemas[0].Namespace)
	assert.Equal(t, "module acme-monitor-conf {}", declarations[0].Schemas[0].YANGText)
	assert.Empty(t, spawner.failed, "a plugin that declared is not failed")
	reactor := &startupCompleteRefusalReactor{
		Coordinator: plugin.NewCoordinator(map[string]any{}),
	}
	s, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)
	s.procManager.Store(manager)
	private := family.Family{AFI: family.AFIIPv4, SAFI: 246}
	got, ok := s.HeldConfigFamily("ipv4/held-private")
	require.True(t, ok)
	require.Equal(t, private, got)
	_, ok = s.HeldConfigFamily("ipv4/held-typo")
	require.False(t, ok)
	_, live := family.LookupFamily("ipv4/held-private")
	require.False(t, live, "holding a declaration must not install a runtime family")
	require.Empty(t, s.GetDecodeFamilies())

	// No provider installed this declaration. Even while this connection
	// remains open the final reactor callback must use live families only.
	reactor.onComplete = func() error {
		_, known := s.HeldConfigFamily("ipv4/held-private")
		require.False(t, known)
		return errPostStartupRefusal
	}
	s.signalStartupComplete()
	require.ErrorIs(t, s.WaitForStartupComplete(ctx), errPostStartupRefusal)

	select {
	case err := <-answered:
		t.Fatalf("the early step answered the plugin's Stage 1 (err=%v); the answer belongs to its startup tier", err)
	case <-time.After(150 * time.Millisecond):
	}

	request, err := proc.Conn().ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, rpc.MethodDeclareRegistration, request.Method)
	require.NoError(t, proc.Conn().SendResult(ctx, request.ID, &rpc.DeclareRegistrationOutput{PluginName: "acme-monitor"}))

	select {
	case err := <-answered:
		require.NoError(t, err, "the plugin's Stage 1 call was answered by the tier")
	case <-time.After(5 * time.Second):
		t.Fatal("the plugin never received the answer the tier sent on the kept request")
	}
}

type refusedDeclaration struct {
	name   string
	params string
	want   []string
	absent []string
}

var refusedDeclarations = []refusedDeclaration{
	{
		name:   "a former top-level key",
		params: `{"protocol-version":1,"schema":{"module":"acme-conf","namespace":"urn:acme","yang-text":"module acme-conf {}"}}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "schema"`,
			rpc.DeclarationSection,
		},
	},
	{
		name:   "an unknown top-level key",
		params: `{"protocol-version":1,"shade":"blue"}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
	},
	{
		name:   "one copy for each network instance",
		params: `{"protocol-version":1,"per-instance":true}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "per-instance"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
	},
	{
		name:   "an unknown key inside a module entry",
		params: `{"protocol-version":1,"schemas":[{"module":"acme-conf","namespace":"urn:acme","yang-text":"module acme-conf {}","revision":"2026-01-01"}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			rpc.DeclarationSection,
		},
	},
	{
		name:   "former command key help",
		params: `{"protocol-version":1,"commands":[{"name":"show x","help":""}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "help"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key short-help",
		params: `{"protocol-version":1,"commands":[{"name":"show x","short-help":"Old summary"}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "short-help"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key description",
		params: `{"protocol-version":1,"commands":[{"name":"show x","description":"Old explanation"}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "description"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key hidden",
		params: `{"protocol-version":1,"commands":[{"name":"show x","hidden":false}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "hidden"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key args",
		params: `{"protocol-version":1,"commands":[{"name":"show x","args":["target"]}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "args"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key retired-spellings",
		params: `{"protocol-version":1,"commands":[{"name":"show x","retired-spellings":[{"pattern":"old","why":"gone","fix":"show x"}]}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "retired-spellings"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key deprecated-names",
		params: `{"protocol-version":1,"commands":[{"name":"show x","deprecated-names":["show old-x"]}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "deprecated-names"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module", "show old-x"},
	},
}

// TestStage1HandshakeRefusesUndecodableDeclaration proves the startup
// handshake refuses a declaration that carries a key ze does not know, a
// former key ("schema") among them: the handshake fails with the operator
// error naming the plugin and the fix, the plugin reads that same text as its
// Stage 1 answer, and no stage hook runs, so the sink publishes no module.
func TestStage1HandshakeRefusesUndecodableDeclaration(t *testing.T) {
	t.Parallel()

	for _, tc := range refusedDeclarations {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			engineConn, pluginMux := newDriverPipe(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			callErr := make(chan error, 1)
			go func() {
				_, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, json.RawMessage(tc.params))
				callErr <- err
			}()

			sink := &recordingSink{pc: engineConn}
			err := runStartupHandshake(ctx, sink)
			require.Error(t, err)
			_, refused := errors.AsType[*opererr.Error](err)
			assert.True(t, refused, "the refusal is an operator error, got %T: %v", err, err)
			assert.Contains(t, err.Error(), `plugin "widget"`)
			for _, want := range tc.want {
				assert.Contains(t, err.Error(), want)
			}
			for _, absent := range tc.absent {
				assert.NotContains(t, err.Error(), absent, "the refusal names no replacement")
			}
			assert.NotContains(t, err.Error(), "declared no protocol version", "the decoder refuses it, not the version check")

			select {
			case answerErr := <-callErr:
				require.Error(t, answerErr, "the plugin's Stage 1 call is answered with the refusal")
				for _, want := range tc.want {
					assert.Contains(t, answerErr.Error(), want, "the plugin reads the operator's text")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the plugin did not receive the refusal")
			}
			assert.Equal(t, []string{"Conn"}, sink.order, "the refusal is the only answer: OnRegistration never runs, so no module is published")
		})
	}
}
