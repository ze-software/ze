// Design: docs/architecture/ssh/README.md -- where the router's heartbeat values come from
// Related: service_ssh.go -- sshBuildImpl, which gives this to the SSH server

//go:build ze_ssh

package hub

import (
	"errors"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/infra"
)

var errNoRunningConfig = errors.New("this Ze has no running configuration")

// routerHeartbeat answers the function that reads `system ssh heartbeat` from the
// configuration that the daemon runs at the time of the call, as the login mode is
// read. A commit therefore applies to the next monitored commit.
func routerHeartbeat(owner *configMutationOwner) func() (sshclient.HeartbeatTiming, error) {
	return func() (sshclient.HeartbeatTiming, error) {
		if owner == nil {
			return sshclient.HeartbeatTiming{}, errNoRunningConfig
		}
		if owner.runningConfig == nil {
			return sshclient.HeartbeatTiming{}, errNoRunningConfig
		}
		configured, err := infra.ExtractSSHHeartbeat(owner.runningConfig())
		if err != nil {
			return sshclient.HeartbeatTiming{}, err
		}
		interval, lossLimit := configured.IntervalSeconds, configured.LossLimit
		if interval == 0 {
			interval = sshclient.HeartbeatIntervalDefault
		}
		if lossLimit == 0 {
			lossLimit = sshclient.HeartbeatLossLimitDefault
		}
		return sshclient.NewHeartbeatTiming(interval, lossLimit)
	}
}
