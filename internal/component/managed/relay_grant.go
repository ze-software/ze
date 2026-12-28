// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: relay_profile.go -- judgeRelayProfile, which says whether a name is a usable profile
// Related: relay_command.go -- AdmitRelayCommand, which asks the grant for each command

package managed

import (
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
)

// RelayGrant is the authorization profile this device lets its hub run commands
// under. It names a profile only when ResolveRelayGrant found one, so a grant
// that names none grants nothing. The zero value is a device that has not read
// its grant yet, and it grants nothing either. Immutable, safe for concurrent
// use.
type RelayGrant struct {
	profile string         // empty is a guard: nothing is granted
	refused *opererr.Error // why nothing is granted; nil with a profile, and in the zero value
}

// ResolveRelayGrant reads the grant of a device from clients, the hub client
// blocks of the configuration it runs, in the order written. Only the first
// block counts, because it is the hub this device connects to (DeclaredEndpoint).
// profiles MUST be the names the same configuration may use
// (authz.ProfileNames). A name that is not one of them, or that Ze reserves,
// grants nothing.
func ResolveRelayGrant(clients []plugin.HubClientConfig, profiles []string) RelayGrant {
	if len(clients) == 0 {
		return RelayGrant{refused: opererr.New(
			"this device does not let a hub run commands",
			"its configuration has no bus hub client block, so it follows no hub",
			hubClientMissingFix)}
	}
	declared := &clients[0]
	judged := judgeRelayProfile(declared.Name, declared.RelayProfile, profiles)
	if judged == nil {
		return RelayGrant{profile: declared.RelayProfile}
	}
	problem := judged.Problem()
	if declared.RelayProfile == "" {
		problem = "this device does not let its hub run commands: bus hub client " +
			configtext.QuoteCommandWord(declared.Name) + " has no " + leafRelayProfile
	}
	return RelayGrant{refused: opererr.New(problem, judged.Why(), fixOnHub(declared.Name, judged.Fix()))}
}

// RelayGrantOf reads the grant of a device from tree, the configuration it runs.
// tree MUST hold no deactivated node, as every accepted configuration does. A
// nil tree is a device that has not read its configuration yet, and a hub block
// that cannot be read grants nothing.
func RelayGrantOf(tree *config.Tree) RelayGrant {
	if tree == nil {
		return RelayGrant{}
	}
	hub, err := config.ExtractHubConfig(tree)
	if err != nil {
		return RelayGrant{refused: opererr.Wrap(err,
			"this device does not let a hub run commands: the bus hub block of its configuration cannot be read",
			"that block names the profile the commands of the hub run under",
			"log in to the device, then run: ze config validate")}
	}
	return ResolveRelayGrant(hub.Clients, authz.ProfileNames(tree.ToPluginMap()))
}

// words are the relay-grant and the relay-profile of a grant, as `show fleet |
// status` prints them on the device, in the words `show fleet devices` uses on
// the hub.
func (g RelayGrant) words() (grant, profile string) {
	if name, granted := g.Profile(); granted {
		return managedhub.ManagedRelayGranted.String(), name
	}
	return managedhub.ManagedRelayNotGranted.String(), relayProfileNone
}

// Profile answers the granted profile, and whether there is one.
func (g RelayGrant) Profile() (name string, granted bool) {
	return g.profile, g.profile != ""
}

// refusal answers why a command of the hub may not run, or nil when a profile
// is granted.
func (g RelayGrant) refusal() *opererr.Error {
	if g.profile != "" {
		return nil
	}
	if g.refused != nil {
		return g.refused
	}
	return opererr.New(
		"this device cannot run a command of its hub yet",
		"it has not read from its configuration which commands the hub may run",
		"wait until the device has started, then send the command again")
}
