// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: relay_authorizer.go -- the class limit over the granted profile
// Related: relay_command.go -- the refusals before a command is dispatched
// Related: relay_grant.go -- the profile a configuration grants

package managed

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The commands of the test device. The names are of no real command, because the
// path registry is one for the whole process.
const (
	relayTestRead     = "show relaytest"
	relayTestReadRed  = "show network instance red relaytest"
	relayTestReadBlue = "show network instance blue relaytest"
	relayTestWrite    = "request relaytest reset"
	relayTestNested   = "show relaynested"
	relayTestPlugin   = "show relayplugin"
	relayTestSession  = "request relaytest shell"
	relayTestDynamic  = "request relaytest console"
	relayTestForward  = "show relayforward"
	// Real ones, because the device knows them by name.
	relayTestEditing = "request config artifact session set"
	relayTestRelay   = "request fleet command run"

	relayTestDevice = "edge-01"
	relayOperateFix = `on the hub: ze request fleet command device edge-01 operate `
)

// relayDevice is a device's dispatcher and the commands that ran on it.
type relayDevice struct {
	dispatcher *plugindispatch.Dispatcher
	ran        []string
}

// newRelayDevice answers a device with a command that reads and answers in the
// instances blue and red, one that changes state, two that read and dispatch
// another one with their own caller (as `system dispatch` does): the changing one,
// and one that sends a command to a further device. One is served by a plugin
// process only, and two hold a session.
func newRelayDevice(t *testing.T) *relayDevice {
	t.Helper()
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "blue", TableID: 1002}, {Name: "red", TableID: 1001}}
	}))
	t.Cleanup(command.EmptyInstanceCommandsForTest())
	command.RegisterInstanceCommand(relayTestRead)

	device := &relayDevice{dispatcher: plugindispatch.NewDispatcher()}
	register := func(path string, readOnly bool, then func(*plugindispatch.CommandContext) (*plugin.Response, error)) {
		require.NoError(t, device.dispatcher.RegisterWithOptions(path,
			func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
				device.ran = append(device.ran, path)
				return then(ctx)
			}, "a test command", plugindispatch.RegisterOptions{ReadOnly: readOnly}))
	}
	answer := func(*plugindispatch.CommandContext) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}
	register(relayTestRead, true, answer)
	register(relayTestWrite, false, answer)
	register(relayTestNested, true, func(ctx *plugindispatch.CommandContext) (*plugin.Response, error) {
		return device.dispatcher.Dispatch(ctx, relayTestWrite)
	})
	register(relayTestForward, true, func(ctx *plugindispatch.CommandContext) (*plugin.Response, error) {
		return device.dispatcher.Dispatch(ctx, relayTestRelay)
	})
	further, err := command.NewStringArg("device", nil, nil, command.ArgOptions{Anchor: "fleet"})
	require.NoError(t, err)
	require.NoError(t, device.dispatcher.RegisterWithOptions(relayTestRelay,
		func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			t.Error("the hub reached a further device")
			return nil, assert.AnError
		}, "a test command", plugindispatch.RegisterOptions{ArgDefs: []command.ArgDef{further}}))
	device.dispatcher.SetSubsystems(relayPluginProcess{device})
	artifact, err := command.NewStringArg("artifact", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "artifact"})
	require.NoError(t, err)
	require.NoError(t, device.dispatcher.RegisterWithOptions(relayTestEditing,
		func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			t.Error("the hub edited a configuration")
			return nil, assert.AnError
		}, "a test command", plugindispatch.RegisterOptions{ArgDefs: []command.ArgDef{artifact}}))

	require.NoError(t, plugindispatch.RegisterInteractiveHandler(relayTestSession, plugindispatch.InteractiveOneShotBounded,
		func(context.Context, plugindispatch.Runtime, plugindispatch.InteractiveRequest, plugindispatch.InteractiveSessionIO) (plugindispatch.InteractiveSessionHandle, error) {
			t.Error("the hub opened a session")
			return nil, assert.AnError
		}))
	t.Cleanup(func() { plugindispatch.UnregisterInteractiveHandler(relayTestSession) })
	require.NoError(t, device.dispatcher.Sessions().RegisterDynamicPluginInteractive(
		"relay-test", relayTestDynamic, plugindispatch.InteractiveOneShotBounded))
	return device
}

// relayPluginProcess serves relayTestPlugin from outside the builtin commands,
// so nothing tells the dispatcher that it only reads.
type relayPluginProcess struct{ device *relayDevice }

func (relayPluginProcess) MaxCommandTokens() int           { return len(strings.Fields(relayTestPlugin)) }
func (relayPluginProcess) HasCommandPath(path string) bool { return path == relayTestPlugin }
func (relayPluginProcess) Freeze()                         {}

func (p relayPluginProcess) FindSubsystemHandler(line string) plugindispatch.SubsystemTarget {
	if p.MatchCommand(line) == "" {
		return nil
	}
	return p
}

func (relayPluginProcess) MatchCommand(line string) string {
	if line == relayTestPlugin {
		return relayTestPlugin
	}
	return ""
}

func (p relayPluginProcess) Handle(context.Context, string, []rpc.PipeOperation) (*plugin.Response, error) {
	p.device.ran = append(p.device.ran, relayTestPlugin)
	return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
}

// relayAdmin is a local authorizer with no configured policy: the built-in
// profiles decide.
var relayAdmin = authz.StoreAuthorizer{}

func grantOf(t *testing.T, profile string, known ...string) RelayGrant {
	t.Helper()
	grant := ResolveRelayGrant([]plugin.HubClientConfig{{Name: relayTestDevice, RelayProfile: profile}}, known)
	_, granted := grant.Profile()
	require.True(t, granted, "the test profile %q is not usable: %v", profile, grant.refusal())
	return grant
}

func relayRequest(class RelayClass, line string) *RelayRequest {
	return &RelayRequest{Line: line, Class: class, Client: relayTestDevice, HubAddress: "192.0.2.60:1791"}
}

// run admits line, dispatches it as the relay does, and answers the error the hub
// gets.
func (d *relayDevice) run(t *testing.T, class RelayClass, line string, grant RelayGrant, local aaa.Authorizer) error {
	t.Helper()
	admitted, refusal := AdmitRelayCommand(relayRequest(class, line), grant, local, d.dispatcher)
	require.Nil(t, refusal, "%s was refused before dispatch", line)
	caller := admitted.Caller()
	require.False(t, caller.RendersResidualChain, "the device must run the pipe chain itself")
	_, err := d.dispatcher.Dispatch(&plugindispatch.CommandContext{
		Username: caller.Username, RemoteAddr: caller.RemoteAddr, Surface: caller.Surface, Authorizer: caller.Authorizer,
	}, line)
	return admitted.Refusal(err)
}

// recordingPolicy allows everything and keeps the name each question used.
type recordingPolicy struct{ asked []string }

func (p *recordingPolicy) record(username string) bool {
	p.asked = append(p.asked, username)
	return true
}

func (p *recordingPolicy) Authorize(username, _, _ string, _ bool) bool { return p.record(username) }

func (p *recordingPolicy) AuthorizeDetail(username, _, _ string, _ bool) (allowed bool, denyingProfile string) {
	return p.record(username), ""
}

func (p *recordingPolicy) AuthorizeCommandArgs(username, _, _ string, _ []string, _ string, _ bool) bool {
	return p.record(username)
}

func (p *recordingPolicy) AuthorizeExplicit(username, _, _ string, _ []string, _ bool) bool {
	return p.record(username)
}

func (p *recordingPolicy) AuthorizeLocalScope(username, _ string, _ []string, _ bool) bool {
	return p.record(username)
}

func (p *recordingPolicy) DeniesFullLine(username string, _, _ []string, _ bool) bool {
	return p.record(username)
}

// VALIDATES: AC-15 and AC-22 on the device: every question a command can be asked
// through passes the class limit and then the profile, an instance line follows
// the profile's entry for that instance in both classes, binding profiles again
// keeps the limit, and a command only a plugin serves needs `operate`.
// PREVENTS: a hub whose operator typed `run` changing a device through a question
// the class limit does not cover, or by a second BindProfiles that drops it.
//
// MUTATION: return true first in relayAuthorizer.admits: every "run, changes"
// row and the plugin command. Answer true from DeniesFullLine: the blue rows are
// refused. Answer false from it: the red rows run. Add a BindProfiles to
// relayAuthorizer.
func TestRelayAuthorizerInterfaces(t *testing.T) {
	words := strings.Fields(relayTestWrite)
	questions := map[string]func(limit *relayAuthorizer, readOnly bool) bool{
		"Authorize": func(limit *relayAuthorizer, readOnly bool) bool {
			return limit.Authorize("alice", "", relayTestWrite, readOnly)
		},
		"AuthorizeDetail": func(limit *relayAuthorizer, readOnly bool) bool {
			allowed, _ := limit.AuthorizeDetail("alice", "", relayTestWrite, readOnly)
			return allowed
		},
		"AuthorizeCommandArgs": func(limit *relayAuthorizer, readOnly bool) bool {
			return limit.AuthorizeCommandArgs("alice", "", words[0], words[1:], "*", readOnly)
		},
		"AuthorizeExplicit": func(limit *relayAuthorizer, readOnly bool) bool {
			return limit.AuthorizeExplicit("alice", "", relayTestWrite, words, readOnly)
		},
		"AuthorizeLocalScope": func(limit *relayAuthorizer, readOnly bool) bool {
			return limit.AuthorizeLocalScope("alice", words[0], words[1:], readOnly)
		},
	}
	for name, ask := range questions {
		for state, tc := range map[string]struct {
			class    RelayClass
			readOnly bool
			want     bool
		}{
			"run, reads":       {RelayClassRead, true, true},
			"run, changes":     {RelayClassRead, false, false},
			"operate, changes": {RelayClassOperate, false, true},
			"no class, reads":  {RelayClassUnspecified, true, false},
		} {
			t.Run(name+"/"+state, func(t *testing.T) {
				policy := &recordingPolicy{}
				limit := &relayAuthorizer{profile: policy, class: tc.class, kindOf: func([]string) relayJudgment { return relayJudgmentProfile }}

				assert.Equal(t, tc.want, ask(limit, tc.readOnly))
				if tc.want {
					assert.Equal(t, []string{relayIdentity}, policy.asked, "the profile was asked under another name")
					return
				}
				assert.Empty(t, policy.asked, "the profile was asked about a command the limit refuses")
			})
		}
	}

	t.Run("binding again keeps the limit", func(t *testing.T) {
		limit := &relayAuthorizer{profile: &recordingPolicy{}, class: RelayClassRead}
		assert.Same(t, limit, aaa.BindProfiles(limit, []string{"admin"}))
		for _, method := range []string{"BindProfiles", "BindLocalFallback"} {
			_, present := reflect.TypeOf(limit).MethodByName(method)
			assert.False(t, present, "%s would answer an authorizer without the limit", method)
		}
	})

	t.Run("network instance", func(t *testing.T) {
		device := newRelayDevice(t)
		entries := []authz.Entry{{Number: 10, Action: authz.Deny, Match: "show network instance red"}}
		store := authz.NewStore()
		store.AddProfile(authz.Profile{
			Name: "noc",
			Run:  authz.Section{Default: authz.Allow, Entries: entries},
			Edit: authz.Section{Default: authz.Allow, Entries: entries},
		})
		grant := grantOf(t, "noc", "noc")
		for class, word := range map[RelayClass]string{RelayClassRead: relayWordRead, RelayClassOperate: relayWordOperate} {
			device.ran = nil
			assert.NoError(t, device.run(t, class, relayTestReadBlue, grant, authz.StoreAuthorizer{Store: store}), word)
			assert.Equal(t, []string{relayTestRead}, device.ran, word)

			device.ran = nil
			err := device.run(t, class, relayTestReadRed, grant, authz.StoreAuthorizer{Store: store})
			assert.ErrorIs(t, err, plugindispatch.ErrUnauthorized, "%s: a refusal of the profile must stay the one a local user gets", word)
			assert.Empty(t, device.ran, word)
		}
	})

	t.Run("commands that can change the device", func(t *testing.T) {
		device := newRelayDevice(t)
		grant := grantOf(t, "admin", "admin", "read-only")
		for _, line := range []string{relayTestWrite, relayTestPlugin} {
			device.ran = nil
			err := device.run(t, RelayClassRead, line, grant, relayAdmin)
			require.Error(t, err, line)
			assert.Contains(t, err.Error(), relayOperateFix+`"`+line+`"`)
			assert.Contains(t, err.Error(), "A command that only a plugin declares counts as a change")
			assert.Empty(t, device.ran, line)

			require.NoError(t, device.run(t, RelayClassOperate, line, grant, relayAdmin), line)
			assert.Equal(t, []string{line}, device.ran)
		}
	})
}

// VALIDATES: AC-15: a command that reads and dispatches another with its own
// caller is limited for that other command too, and the refusal names the line
// the operator typed.
// PREVENTS: `run "system dispatch command <change>"` changing a device.
//
// MUTATION: return relayJudgmentProfile for RelayClassRead in judge.
func TestRelayNestedCommandIsLimited(t *testing.T) {
	device := newRelayDevice(t)
	err := device.run(t, RelayClassRead, relayTestNested, grantOf(t, "admin", "admin"), relayAdmin)
	require.Error(t, err)
	assert.Contains(t, err.Error(), relayOperateFix+`"`+relayTestNested+`"`)
	assert.Equal(t, []string{relayTestNested}, device.ran, "the command inside ran")
}

// VALIDATES: a command that dispatches `request fleet command` with its own
// caller is refused for it, also under `operate`, which lets every other command
// through to the profile.
// PREVENTS: `operate "system dispatch command request fleet command ..."` going on
// to a second device, which granted its own hub only.
//
// MUTATION: return relayJudgmentProfile for RelayClassOperate in judge before kindOf
// is asked. Drop {"request", "fleet", "command"} from relayCommandPaths.
func TestRelayNestedRelayIsRefused(t *testing.T) {
	device := newRelayDevice(t)
	err := device.run(t, RelayClassOperate, relayTestForward, grantOf(t, "admin", "admin"), relayAdmin)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "it would send a command to another device")
	assert.Equal(t, []string{relayTestForward}, device.ran)
}

// VALIDATES: a refusal hides a secret value of the line, and its fix then says
// that the value is to be typed again. A fix that hides nothing does not say so.
// PREVENTS: a secret in a refusal, and a fix that writes the hidden text to the
// device when it is run as shown.
//
// MUTATION: answer an empty hidden from shownLine: the masked rows. Answer the note
// for every line: the last row.
func TestRelayRefusalSaysAValueIsHidden(t *testing.T) {
	const (
		secret = "hunter2"
		note   = "type the hidden value again in this command; "
	)
	refused := func(judged relayJudgment, line string) *opererr.Error {
		admitted := &RelayCommand{request: *relayRequest(RelayClassRead, line)}
		return admitted.refusalOf(judged)
	}
	words := []string{"show", "relaytest", "password", secret, "|", "save", "out.txt"}
	for name, tc := range map[string]struct {
		refusal *opererr.Error
		fix     string
	}{
		"class": {refused(relayJudgmentClass, relayTestWrite+" password "+secret), note + relayOperateFix},
		"workspace": {
			refused(relayJudgmentWorkspace, "request config artifact key write artifact 7f password "+secret),
			note + "log in to the device, then run: ze request config artifact key write ",
		},
		"session": {refused(relayJudgmentSession, relayTestSession+" password "+secret), note + "log in to the device"},
		"relay":   {refused(relayJudgmentRelay, relayTestRelay+" password "+secret), note + "log in to the device"},
		"save": {
			relayLocalStageRefusal(relayRequest(RelayClassRead, "show relaytest password "+secret+" | save out.txt"), words, 4),
			note + "on the hub: ze request fleet command device edge-01 run ",
		},
		"nothing hidden": {refused(relayJudgmentClass, relayTestWrite), relayOperateFix},
	} {
		t.Run(name, func(t *testing.T) {
			require.NotNil(t, tc.refusal)
			assert.NotContains(t, tc.refusal.Error(), secret)
			assert.True(t, strings.HasPrefix(tc.refusal.Fix(), tc.fix), "the fix is %q", tc.refusal.Fix())
		})
	}
}

// VALIDATES: the first client block alone grants, and only a profile the
// configuration may use.
// PREVENTS: a right taken from a block of another hub, from a name nobody defined,
// or from a name Ze reserves for itself.
//
// MUTATION: range over clients in ResolveRelayGrant; drop the names from the call
// of judgeRelayProfile.
func TestResolveRelayGrant(t *testing.T) {
	names := []string{"admin", "read-only"}
	block := func(name, profile string) plugin.HubClientConfig {
		return plugin.HubClientConfig{Name: name, RelayProfile: profile}
	}
	for name, tc := range map[string]struct {
		clients []plugin.HubClientConfig
		profile string
		says    string
	}{
		"granted":            {[]plugin.HubClientConfig{block("edge-01", "read-only"), block("edge-02", "admin")}, "read-only", ""},
		"second block alone": {[]plugin.HubClientConfig{block("edge-01", ""), block("edge-02", "admin")}, "", "has no relay-profile"},
		"unknown name":       {[]plugin.HubClientConfig{block("edge-01", "ops")}, "", `"ops" is not an authorization profile`},
		"reserved name":      {[]plugin.HubClientConfig{block("edge-01", aaa.ReservedRecoveryProfile)}, "", "relay-profile"},
		"no block":           {nil, "", "does not let a hub run commands"},
	} {
		t.Run(name, func(t *testing.T) {
			grant := ResolveRelayGrant(tc.clients, names)
			profile, granted := grant.Profile()
			assert.Equal(t, tc.profile, profile)
			assert.Equal(t, tc.profile != "", granted)
			refusal := grant.refusal()
			if granted {
				assert.Nil(t, refusal)
				return
			}
			require.NotNil(t, refusal)
			assert.Contains(t, refusal.Problem(), tc.says)
			assert.NotEmpty(t, refusal.Fix())
		})
	}
	require.NotNil(t, RelayGrant{}.refusal(), "a grant nobody resolved must refuse")
}

// VALIDATES: what the device refuses before it dispatches anything, with the text
// its operator reads.
// PREVENTS: a command that runs because the device could not tell who may run it,
// a file written on the device, a session with nobody to end it, and a relay that
// goes on to a second device.
//
// MUTATION: return nil, nil from any one check of AdmitRelayCommand.
func TestAdmitRelayCommandRefusals(t *testing.T) {
	device := newRelayDevice(t)
	admin := grantOf(t, "admin", "admin")
	for name, tc := range map[string]struct {
		request    *RelayRequest
		grant      RelayGrant
		local      aaa.Authorizer
		dispatcher *plugindispatch.Dispatcher
		problem    string
		fix        string
	}{
		"no grant": {
			relayRequest(RelayClassRead, relayTestRead),
			ResolveRelayGrant([]plugin.HubClientConfig{{Name: relayTestDevice}}, []string{"admin"}), relayAdmin, device.dispatcher,
			"this device does not let its hub run commands", relayHubFix,
		},
		"no class": {
			relayRequest(RelayClassUnspecified, relayTestRead), admin, relayAdmin, device.dispatcher,
			"without saying whether it may change this device", "same version of Ze",
		},
		"unknown class": {
			relayRequest(RelayClass(9), relayTestRead), admin, relayAdmin, device.dispatcher,
			"without saying whether it may change this device", "same version of Ze",
		},
		"no authorizer": {
			relayRequest(RelayClassRead, relayTestRead), admin, nil, device.dispatcher,
			"cannot run a command of its hub yet", "send the command again",
		},
		"authorizer that binds no profile": {
			relayRequest(RelayClassRead, relayTestRead), admin, &recordingPolicy{}, device.dispatcher,
			"cannot run a command of its hub yet", "send the command again",
		},
		"no dispatcher": {
			relayRequest(RelayClassRead, relayTestRead), admin, relayAdmin, nil,
			"cannot run a command of its hub yet", "send the command again",
		},
		"open quote": {
			relayRequest(RelayClassRead, `show "relaytest`), admin, relayAdmin, device.dispatcher,
			"cannot read the command", "correct the quotes",
		},
		"empty": {
			relayRequest(RelayClassRead, "  "), admin, relayAdmin, device.dispatcher,
			"empty command", `run "show version"`,
		},
		"save": {
			relayRequest(RelayClassOperate, relayTestRead+" | json | save out.json"), admin, relayAdmin, device.dispatcher,
			"may not use | save on a device", relayOperateFix + `"show relaytest | json" '|' save out.json`,
		},
		"session": {
			relayRequest(RelayClassOperate, relayTestSession), admin, relayAdmin, device.dispatcher,
			"keeps a session open", "log in to the device, then run: ze " + relayTestSession,
		},
		"session of a plugin": {
			relayRequest(RelayClassOperate, relayTestDynamic), admin, relayAdmin, device.dispatcher,
			"keeps a session open", "log in to the device, then run: ze " + relayTestDynamic,
		},
		"editing session": {
			relayRequest(RelayClassOperate, relayTestEditing+" name edge.conf"), admin, relayAdmin, device.dispatcher,
			"works in the private workspace of one user", "log in to the device, then run: ze " + relayTestEditing,
		},
		"editing session with its value inside": {
			relayRequest(RelayClassOperate, "request config artifact 7f3a session set"), admin, relayAdmin, device.dispatcher,
			"works in the private workspace of one user", "log in to the device, then run: ze request config artifact 7f3a session set",
		},
		"workspace upload": {
			relayRequest(RelayClassOperate, "request config artifact upload begin name edge.conf"), admin, relayAdmin, device.dispatcher,
			"works in the private workspace of one user", "log in to the device, then run: ze request config artifact upload begin name edge.conf",
		},
		"workspace files, run": {
			relayRequest(RelayClassRead, "show config artifact list | json"), admin, relayAdmin, device.dispatcher,
			"works in the private workspace of one user", "log in to the device, then run: ze show config artifact list '|' json",
		},
		"workspace files, operate": {
			relayRequest(RelayClassOperate, "Show Config Artifact list"), admin, relayAdmin, device.dispatcher,
			"works in the private workspace of one user", "log in to the device, then run: ze Show Config Artifact list",
		},
		"workspace delete": {
			relayRequest(RelayClassOperate, "delete config artifact 7f3a"), admin, relayAdmin, device.dispatcher,
			"works in the private workspace of one user", "log in to the device, then run: ze delete config artifact 7f3a",
		},
		"relay command with its value inside": {
			relayRequest(RelayClassOperate, "request fleet edge-07 command run"), admin, relayAdmin, device.dispatcher,
			"send a command to another device", "log in to the device, then run: ze request fleet edge-07 command run",
		},
		"relay command": {
			relayRequest(RelayClassOperate, `Request Fleet Command device edge-07 run "show version"`), admin, relayAdmin, device.dispatcher,
			"send a command to another device", "log in to the device, then run: ze ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			admitted, refusal := AdmitRelayCommand(tc.request, tc.grant, tc.local, tc.dispatcher)
			assert.Nil(t, admitted)
			require.NotNil(t, refusal)
			assert.Contains(t, refusal.Problem(), tc.problem)
			assert.Contains(t, refusal.Fix(), tc.fix)
		})
	}
	assert.Empty(t, device.ran)
}
