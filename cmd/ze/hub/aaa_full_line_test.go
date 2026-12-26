// Design: docs/architecture/aaa-tacacs.md -- the second look at the instance form of a command
// Related: aaa_full_line.go -- the second look of each live authorizer
// Related: aaa_lifecycle.go -- the live authorizers, whose first look judges the bare command

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	fullLineUser    = "instance-op"
	fullLineProfile = "instance-profile"
	fullLineBare    = "show testinstance"
	fullLineRed     = "show network instance red testinstance"
	fullLineBlue    = "show network instance blue testinstance"
)

// fullLineStore answers a store whose one profile holds entries over byDefault.
func fullLineStore(byDefault authz.Action, entries ...authz.Entry) *authz.Store {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: fullLineProfile, Run: authz.Section{Default: byDefault, Entries: entries}})
	store.AssignProfiles(fullLineUser, []string{fullLineProfile})
	return store
}

// fullLineDispatcher answers a dispatcher whose one command answers in the
// instances blue and red.
func fullLineDispatcher(t *testing.T) *plugindispatch.Dispatcher {
	t.Helper()
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "blue", TableID: 1002}, {Name: "red", TableID: 1001}}
	}))
	t.Cleanup(command.EmptyInstanceCommandsForTest())
	command.RegisterInstanceCommand(fullLineBare)
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(fullLineBare, func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "the test command", plugindispatch.RegisterOptions{ReadOnly: true}))
	return d
}

// assertFullLine dispatches each line as the test user under authorizer, and asks
// for the stream route, which authorizes a line itself.
func assertFullLine(t *testing.T, d *plugindispatch.Dispatcher, authorizer aaa.Authorizer, want map[string]bool) {
	t.Helper()
	for line, allowed := range want {
		ctx := &plugindispatch.CommandContext{Username: fullLineUser, RemoteAddr: "198.51.100.7:22", Authorizer: authorizer}
		assert.Equal(t, allowed, d.IsAuthorized(ctx, line, true), "stream: %s", line)
		_, err := d.Dispatch(ctx, line)
		if allowed {
			assert.NoError(t, err, line)
			continue
		}
		assert.ErrorIs(t, err, plugindispatch.ErrUnauthorized, line)
	}
}

// liveAuthorizers answers each authorizer a running daemon hands to a session,
// over store: the live policy, the profiles one login resolved, the store of one
// authentication generation, and the installed bundle in front of each.
func liveAuthorizers(t *testing.T, store *authz.Store) map[string]aaa.Authorizer {
	t.Helper()
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, store, nil, ""))
	generation := acceptedLocalIdentity.Load().authzGeneration
	require.NotZero(t, generation)
	swapAAABundle(&aaa.Bundle{Authorizer: liveLocalAuthorizer{}}, nil)
	profiles := []string{fullLineProfile}
	return map[string]aaa.Authorizer{
		"store":                      authz.StoreAuthorizer{Store: store},
		"store bound to a login":     aaa.BindProfiles(authz.StoreAuthorizer{Store: store}, profiles),
		"live local":                 liveLocalAuthorizer{},
		"live local, login profiles": liveLocalProfileAuthorizer{profiles: profiles},
		"accepted generation":        acceptedLocalGenerationAuthorizer{store: store, generation: generation},
		"accepted generation, bound": acceptedLocalGenerationAuthorizer{store: store, generation: generation, profiles: profiles, profilesBound: true},
		"generation fallback":        acceptedLocalGenerationProfileFallback{store: store, generation: generation, profiles: profiles},
		"bundle":                     liveAAABundleAuthorizer{},
		"bundle, login profiles":     liveAAABundleProfileAuthorizer{profiles: profiles},
		"remote login result": aaa.AuthorizerForResult(liveAAABundleAuthorizer{}, aaa.AuthResult{
			Authenticated: true, Source: "radius", Profiles: profiles,
		}),
	}
}

// VALIDATES: spec-vrf-4a AC-13 and R-3: a deny entry for one instance refuses that
// instance and no other through every authorizer a running daemon builds, for a
// dispatched line and for a stream, and an allow entry for the instance form alone
// grants nothing.
// PREVENTS: a wrapper that hands the first look on and drops the second one, which
// would leave the entry without effect on the surface that wrapper serves.
//
// MUTATION: answer false from the DeniesFullLine of any one authorizer of
// aaa_full_line.go, of StoreAuthorizer or of boundStoreAuthorizer (its rows
// allow red). Rename it: its rows refuse blue. Judge `tokens` in place of `bare`
// in Dispatcher.isAuthorized: "the instance form alone" allows red.
func TestInstanceDenyThroughEachAuthorizer(t *testing.T) {
	for name, tc := range map[string]struct {
		store *authz.Store
		want  map[string]bool
	}{
		"deny one instance": {
			fullLineStore(authz.Allow, authz.Entry{Number: 10, Action: authz.Deny, Match: "show network instance red"}),
			map[string]bool{fullLineBare: true, fullLineBlue: true, fullLineRed: false},
		},
		"deny one instance by regex": {
			fullLineStore(authz.Allow, authz.Entry{Number: 10, Action: authz.Deny, Match: "^show network instance red ", Regex: true}),
			map[string]bool{
				fullLineBare: true, fullLineBlue: true, fullLineRed: false,
				"show NETWORK Instance red testinstance": false,
			},
		},
		"allow the instance form alone": {
			fullLineStore(authz.Deny, authz.Entry{Number: 10, Action: authz.Allow, Match: "show network instance red"}),
			map[string]bool{fullLineBare: false, fullLineBlue: false, fullLineRed: false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			resetAAABundleForTest(t)
			d := fullLineDispatcher(t)
			for wrapper, authorizer := range liveAuthorizers(t, tc.store) {
				t.Run(wrapper, func(t *testing.T) {
					assertFullLine(t, d, authorizer, tc.want)
				})
			}
		})
	}
}

// VALIDATES: spec-vrf-4a R-3: an authorizer that cannot answer the second look
// refuses the instance form, alone and behind the installed bundle, and keeps the
// bare command. A bundle retired since the login refuses both.
// PREVENTS: an entry for one instance that nothing reads, with no sign of it.
//
// MUTATION: answer false for an authorizer without the method in
// aaa.DeniesFullLine.
func TestInstanceRefusedByAnAuthorizerThatCannotAnswer(t *testing.T) {
	resetAAABundleForTest(t)
	d := fullLineDispatcher(t)
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, fullLineStore(authz.Allow), nil, ""))
	swapAAABundle(&aaa.Bundle{Authorizer: &unsupportedBundleAuthorizer{}}, nil)
	bareOnly := map[string]bool{fullLineBare: true, fullLineRed: false, fullLineBlue: false}
	bound := aaa.BindProfiles(liveAAABundleAuthorizer{}, []string{fullLineProfile})

	for name, authorizer := range map[string]aaa.Authorizer{
		"alone":  &unsupportedBundleAuthorizer{},
		"bundle": liveAAABundleAuthorizer{},
	} {
		t.Run(name, func(t *testing.T) { assertFullLine(t, d, authorizer, bareOnly) })
	}

	swapAAABundle(nil, nil)
	for name, authorizer := range map[string]aaa.Authorizer{
		"retired bundle":                liveAAABundleAuthorizer{},
		"retired bundle, login profile": bound,
	} {
		t.Run(name, func(t *testing.T) {
			assertFullLine(t, d, authorizer, map[string]bool{fullLineBare: false, fullLineRed: false})
			assert.True(t, aaa.DeniesFullLine(authorizer, fullLineUser, []string{"show", "testinstance"},
				[]string{"show", "network", "instance", "red", "testinstance"}, true))
		})
	}
}

// VALIDATES: the recovery account keeps the instance form while its accepted record
// holds, and loses it with the record.
// PREVENTS: the break-glass login refused in an instance, because its wrapper
// cannot answer the second look, and a login that outlives its account.
//
// MUTATION: remove DeniesFullLine of aaa.acceptedGenerationAuthorizer (the first
// half), or its acceptedLocalUserHolds check (the last assertion).
func TestRecoveryLoginKeepsTheInstanceForm(t *testing.T) {
	resetAAABundleForTest(t)
	d := fullLineDispatcher(t)
	publish := func(hash string) {
		publishAcceptedLocalIdentity(newAcceptedLocalIdentity(
			[]aaa.UserCredential{{Name: fullLineUser, Hash: hash, Profiles: []string{aaa.ReservedRecoveryProfile}}},
			fullLineStore(authz.Deny), nil, ""))
	}
	publish("h1")
	swapAAABundle(&aaa.Bundle{Authorizer: liveLocalAuthorizer{}}, nil)
	users, err := liveAcceptedLocalUsers()
	require.NoError(t, err)
	require.Len(t, users, 1)
	recovery := aaa.AuthorizerForResult(liveAAABundleAuthorizer{}, aaa.AuthResult{
		Authenticated:  true,
		Source:         aaa.SourceLocal,
		Profiles:       []string{aaa.ReservedRecoveryProfile},
		UserGeneration: users[0].UserGeneration,
	})
	assertFullLine(t, d, recovery, map[string]bool{fullLineBare: true, fullLineRed: true})

	publish("h2")
	assertFullLine(t, d, recovery, map[string]bool{fullLineBare: false, fullLineRed: false})
	assert.True(t, aaa.DeniesFullLine(recovery, fullLineUser, []string{"show", "testinstance"},
		[]string{"show", "network", "instance", "red", "testinstance"}, true))
}
