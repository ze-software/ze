// Design: docs/architecture/fleet-config.md -- what the daemon lends its hub client to run a command of the hub
// Related: managed_owner.go -- managedClientOwner, which starts the client and owns its relay slots
// Related: gnmi_infra.go -- liveAcceptedConfigTree, the configuration the grant is read from
// Related: aaa_lifecycle.go -- liveLocalAuthorizer, the authorizer a relayed command runs under

package hub

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/managed"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
)

// wireManagedRelay lends client what it needs to run a command its hub sends:
// the grant of the running configuration, the dispatcher every surface of the
// daemon uses, the authorizer of the device's own users, and the audit
// recorder for command.relay entries.
func wireManagedRelay(client *managed.ClientConfig, server *pluginserver.Server) {
	client.RelayGrant = liveRelayGrant
	client.Relay = managed.RelayDaemon{
		Dispatcher:      server.Dispatcher,
		Dispatch:        serverDispatcher(server, managedhub.RelaySurface),
		Stream:          serverStreamDispatcher(server),
		Complete:        relayCommandCompleter(server),
		Help:            relayCommandHelper(server),
		LocalAuthorizer: relayLocalAuthorizer,
		Audit: func() audit.Recorder {
			if d := server.Dispatcher(); d != nil {
				return d.AuditRecorder()
			}
			return nil
		},
	}
}

// resolvedRelayGrant is the grant of one accepted configuration.
type resolvedRelayGrant struct {
	tree  *zeconfig.Tree
	grant managed.RelayGrant
	order uint64
}

// lastRelayGrant keeps the grant of the configuration that was asked last. Each
// ping and each relayed command asks, and an accepted configuration never
// changes, so a new one is a new tree. onReload also refreshes it, cancels any
// running commands whose grant was withdrawn, and wakes the heartbeat loop.
var lastRelayGrant atomic.Pointer[resolvedRelayGrant]

// activeClientOwner tracks the running daemon's managedClientOwner so accepted
// reloads can notify it to cancel withdrawn relay grants and wake the ping loop.
var activeClientOwner atomic.Pointer[managedClientOwner]

// liveRelayGrant answers what the configuration the daemon runs now lets the hub
// run. It reads that configuration on each call and is told of no change, so a
// grant that a reload removed admits nothing after that reload. Safe for
// concurrent use.
func liveRelayGrant() managed.RelayGrant {
	tree := liveAcceptedConfigTree()
	if last := lastRelayGrant.Load(); last != nil && last.tree == tree {
		return last.grant
	}
	grant := managed.RelayGrantOf(tree)
	lastRelayGrant.Store(&resolvedRelayGrant{tree: tree, grant: grant})
	return grant
}

// relayLocalAuthorizer answers the authorizer of the device's own committed
// users and profiles, and nil until the daemon accepted them. Reading only
// committedLocalIdentity ensures a Zone 2->3 candidate AAA store staged during
// listener migration cannot escalate or narrow relayed hub commands before
// final commit.
func relayLocalAuthorizer() aaa.Authorizer {
	if committedLocalIdentity.Load() == nil {
		return nil
	}
	return liveCommittedLocalAuthorizer{}
}
