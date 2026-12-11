// Design: docs/architecture/aaa-tacacs.md -- typed command authorization contract
// Related: aaa_lifecycle.go -- the profile-bound wrappers under test

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

// VALIDATES: on a live policy-free hub (accepted identity with a nil store),
// every wrapper a password or public-key session binds judges login profiles
// by the built-in profiles: read-only allows show version and refuses clear
// and an edit; an unknown profile is refused; a session that named no profile
// keeps the policy-free allow-all.
// PREVENTS: the RADIUS Filter-Id fail-open, where liveLocalProfileAuthorizer,
// acceptedLocalGenerationProfileFallback and liveAAABundleProfileAuthorizer
// each answered true for any command once the store was nil, so
// `Filter-Id = read-only` ran every command.
func TestPolicyFreeHubJudgesLoginProfilesByBuiltins(t *testing.T) {
	resetAAABundleForTest(t)
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, nil, ""))
	liveGen := acceptedLocalIdentity.Load().authzGeneration
	// What buildAAABundle installs: the local backend contributes liveLocalAuthorizer.
	swapAAABundle(&aaa.Bundle{Authorizer: liveLocalAuthorizer{}}, nil)

	bind := func(profiles []string) map[string]aaa.Authorizer {
		return map[string]aaa.Authorizer{
			"liveLocalProfileAuthorizer":             liveLocalProfileAuthorizer{profiles: profiles},
			"acceptedLocalGenerationProfileFallback": acceptedLocalGenerationProfileFallback{generation: liveGen, profiles: profiles},
			"liveAAABundleProfileAuthorizer":         liveAAABundleProfileAuthorizer{profiles: profiles},
			"liveAAABundleAuthorizer bound":          aaa.BindProfiles(liveAAABundleAuthorizer{}, profiles),
		}
	}

	for name, wrapper := range bind([]string{"read-only"}) {
		assert.True(t, wrapper.Authorize("radius-user", "", "show version", true), "%s: read-only allows show version", name)
		assert.False(t, wrapper.Authorize("radius-user", "", "clear interface counters all", true), "%s: read-only refuses clear", name)
		assert.False(t, wrapper.Authorize("radius-user", "", "set system host-name edge", false), "%s: read-only refuses an edit", name)
		typed, ok := wrapper.(aaa.CommandArgsAuthorizer)
		require.True(t, ok, "%s must implement aaa.CommandArgsAuthorizer", name)
		assert.False(t, typed.AuthorizeCommandArgs("radius-user", "", "clear", []string{"interface", "counters", "all"}, "", true),
			"%s: read-only refuses clear by its arguments", name)
		assert.True(t, typed.AuthorizeCommandArgs("radius-user", "", "show", []string{"version"}, "", true),
			"%s: read-only allows show by its arguments", name)
	}

	for name, wrapper := range bind([]string{"admin"}) {
		assert.True(t, wrapper.Authorize("radius-user", "", "clear interface counters all", true), "%s: admin allows clear", name)
	}

	for name, wrapper := range bind([]string{"nonsense"}) {
		assert.False(t, wrapper.Authorize("radius-user", "", "show version", true), "%s: an unknown profile grants nothing", name)
	}

	for name, wrapper := range map[string]aaa.Authorizer{
		"liveLocalProfileAuthorizer":             liveLocalProfileAuthorizer{},
		"acceptedLocalGenerationProfileFallback": acceptedLocalGenerationProfileFallback{generation: liveGen},
		"liveAAABundleProfileAuthorizer":         liveAAABundleProfileAuthorizer{},
	} {
		assert.True(t, wrapper.Authorize("local-user", "", "clear interface counters all", true),
			"%s: a session that named no profile keeps the policy-free allow-all", name)
	}
}
