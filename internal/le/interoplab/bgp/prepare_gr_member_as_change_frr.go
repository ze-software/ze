// Design: docs/architecture/testing/interop.md -- one FRR container that runs the router of one AS, then of another.
// Related: prepare_registry.go -- the registered peer preparation hook this file populates.
// Related: check_gr_member_as_change_frr.go -- the checker that creates the flag file, kills FRR and starts it again.
package bgp

import (
	"errors"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	grMemberASChangeAfterFile = "frr-after.conf"
	// The two configurations are mounted beside the one FRR reads, because a
	// lab mount is read-only and the second start needs another file there.
	grMemberASChangeFirstConfig  = "/etc/frr/lab-first.conf"
	grMemberASChangeSecondConfig = "/etc/frr/lab-second.conf"
	// grMemberASChangeFlag selects the second configuration. It lives in the
	// container's own layer, so it survives the kill.
	grMemberASChangeFlag = "/etc/frr/lab-start-second"
)

func prepareGRMemberASChangeFRR(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
	return prepareFRRSecondStart(peers, rendered, scenarioGRMemberASChangeFRR)
}

// prepareFRRSecondStart makes the FRR container of scenario copy its configuration into
// place at each start: frr.conf at the first, and frr-after.conf once the checker
// created the flag file.
//
// The copy is a Prestart, so FRR still starts through its image's own entrypoint.
// The core's start wrapper is the container's command, and Docker runs it again
// when the killed container starts. FRR 10.7.1 starts over the files a killed one
// left: pid_output (lib/pid_output.c) locks its pid file rather than testing that
// it exists, and vty_serv_un (lib/vty.c) unlinks the old socket first.
func prepareFRRSecondStart(peers []interoplab.PeerConfig, rendered, scenario string) ([]interoplab.PeerConfig, error) {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })
	if index < 0 {
		return nil, errors.New(scenario + " has no prepared FRR role")
	}
	after := filepath.Join(rendered, grMemberASChangeAfterFile)
	if !regularFile(after) {
		return nil, errors.New(scenario + " is missing " + grMemberASChangeAfterFile)
	}
	frr := &peers[index]
	mounts := slices.Clone(frr.Mounts)
	config := slices.IndexFunc(mounts, func(mount interoplab.Mount) bool { return mount.Target == frrConfigPath })
	if config < 0 {
		return nil, errors.New(scenario + " mounts no FRR configuration at " + frrConfigPath)
	}
	mounts[config].Target = grMemberASChangeFirstConfig
	mounts = append(mounts, interoplab.Mount{Source: after, Target: grMemberASChangeSecondConfig, ReadOnly: true})
	frr.Mounts = mounts
	frr.Prestart += "if [ -f " + grMemberASChangeFlag + " ]; then\n" +
		"cp " + grMemberASChangeSecondConfig + " " + frrConfigPath + "\n" +
		"else\n" +
		"cp " + grMemberASChangeFirstConfig + " " + frrConfigPath + "\n" +
		"fi\n"
	return peers, nil
}
