// Design: docs/architecture/testing/interop.md -- BIRD 3 Graceful Restart recovery preparation.
// Related: prepare_registry.go -- the registered peer preparation hook this file populates.
// Related: check_gr_retention_bird.go -- the checker that stages bird-after.conf and kills/restarts BIRD.
package bgp

import (
	"errors"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	grRetentionBIRDAfterFile     = "bird-after.conf"
	grRetentionBIRDMountedAfter  = "/etc/bird/bird-after.conf"
	grRetentionBIRDRunningConfig = "/run/bird/bird.conf"
	grRetentionBIRDRecoveryFlag  = "/run/bird/restart-recovery"
	grRetentionBIRDControlSocket = "/run/bird/bird.ctl"
	grRetentionShell             = "/bin/sh"
)

// prepareGRRetentionBIRD mounts bird-after.conf read-only into the BIRD
// container and wraps BIRD startup in a shell script so the first container
// start runs BIRD with bird.conf in normal mode and the restart after SIGKILL
// (once the checker has staged bird-after.conf and created the recovery flag)
// runs BIRD with -R (graceful restart recovery mode, setting BGP_GRF_RESTART
// and BGP_GRF_FORWARDING in packets.c bgp_prepare_capabilities).
//
// Using exec leaves bird as PID 1 so docker kill --signal KILL terminates
// BIRD directly without running any signal handler or sending a NOTIFICATION.
func prepareGRRetentionBIRD(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerBIRD })
	if index < 0 {
		return nil, errors.New("bgp-gr-retention-bird has no prepared BIRD role")
	}
	afterPath := filepath.Join(rendered, grRetentionBIRDAfterFile)
	if !regularFile(afterPath) {
		return nil, errors.New("bgp-gr-retention-bird is missing " + grRetentionBIRDAfterFile)
	}
	peer := &peers[index]
	peer.Mounts = append(peer.Mounts, interoplab.Mount{
		Source:   afterPath,
		Target:   grRetentionBIRDMountedAfter,
		ReadOnly: true,
	})
	script := "rm -f " + grRetentionBIRDControlSocket +
		"; if [ -f " + grRetentionBIRDRecoveryFlag + " ]; then" +
		" exec bird -f -R -c " + grRetentionBIRDRunningConfig + ";" +
		" fi;" +
		" cp /etc/bird/bird.conf " + grRetentionBIRDRunningConfig +
		" && exec bird -f -c " + grRetentionBIRDRunningConfig
	peer.Arguments = append(peer.Arguments, dockerEntrypointFlag, grRetentionShell)
	peer.Command = []string{"-c", script}
	return peers, nil
}
