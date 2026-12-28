// Design: docs/architecture/testing/ci-format.md — the compiled observer API
// Overview: plugin_fixture_gr_sender_facts.go -- conventional GR sender facts.
//
// The registration half of the graceful-restart sender-fact observers. It is a
// file of its own because the registration is the whole of its content, which is
// what `register` files in this repository are for.

package fixture

import "github.com/ze-software/ze/pkg/plugin/sdk"

func init() {
	Register("plugin/gr-peer-restart-time-drives-timer", grSenderFactsDriver(grPeerRestartTimeDrivesTimer), StopsDaemon)
	Register("plugin/gr-peer-families-drive-mark-stale", grSenderFactsDriver(grPeerFamiliesDriveMarkStale), StopsDaemon)
	Register("plugin/llgr-transition", llgrLifecycle("transition"), StopsDaemon)
	Register("plugin/llgr-rib-stale", llgrLifecycle("eor"), StopsDaemon)
	Register("plugin/llgr-readvertise", llgrLifecycle("wire"), StopsDaemon)
	Register("plugin/llgr-peer-stale-time-drives-timer", llgrLifecycle("timer"), StopsDaemon)
	Register("plugin/llgr-stale-community-preserved",
		plugin15Observe("llgr-stale-preserved-test", &sdk.Registration{}, llgrStaleCommunityPreserved), StopsDaemon)
	Register("plugin/llgr-attach-no-export-non-owner", llgrAttachNonOwner, StopsDaemon)
	Register("plugin/llgr-pending-desired-restore", llgrPendingRestore, StopsDaemon)
	Register("plugin/llgr-stale-replay-to-late-client",
		plugin15Observe("llgr-late-client-test", &sdk.Registration{}, llgrLateClient), StopsDaemon)
	Register("plugin/llgr-stale-replay-to-late-client-covered",
		plugin15Observe("llgr-late-client-covered-test", &sdk.Registration{}, llgrLateClientCovered), StopsDaemon)
}
