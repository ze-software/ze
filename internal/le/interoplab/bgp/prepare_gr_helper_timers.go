// Design: docs/architecture/testing/interop.md -- a neighbor whose second start is a graceful restart, and a third speaker.
// Related: prepare_registry.go -- the registered peer preparation hook this file populates.
// Related: prepare_gr_member_as_change_frr.go -- prepareFRRSecondStart, the second configuration of FRR.
// Related: prepare_gr_retention_bird.go -- the second start of BIRD, with -R.
// Related: check_gr_helper_timers.go -- the checker that kills the neighbor and starts it again.
package bgp

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	frrDaemonsPath = "/etc/frr/daemons"
	// grHelperFRRDaemons is where the daemons file of the lab is mounted, because a lab
	// mount is read-only and the second start adds an option.
	grHelperFRRDaemons = "/etc/frr/lab-daemons"

	// grHelperThirdHost is the last octet of the third speaker. No other container of
	// the scenarios that have one uses it.
	grHelperThirdHost uint8 = 15

	// speakerCommandPrefix is the number of words of a speaker's command in front of
	// the arguments of its file: the action, then --connect with the address of Ze.
	speakerCommandPrefix = 5
)

// prepareGRHelperTimersFRR gives FRR its second configuration and starts bgpd with -K
// from then on. -K is what makes FRR set the Forwarding State bit and hold every UPDATE
// until its route selection ends (interop.md, Facts).
func prepareGRHelperTimersFRR(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
	peers, err := prepareFRRSecondStart(peers, rendered, scenarioGRHelperTimersFRR)
	if err != nil {
		return nil, err
	}
	frr := &peers[slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })]
	daemons := slices.IndexFunc(frr.Mounts, func(mount interoplab.Mount) bool { return mount.Target == frrDaemonsPath })
	if daemons < 0 {
		return nil, errors.New(scenarioGRHelperTimersFRR + " mounts no FRR daemons file at " + frrDaemonsPath)
	}
	// prepareFRRSecondStart made this list for FRR alone.
	frr.Mounts[daemons].Target = grHelperFRRDaemons
	frr.Prestart += "cp " + grHelperFRRDaemons + " " + frrDaemonsPath + "\n" +
		"if [ -f " + grMemberASChangeFlag + " ]; then\n" +
		"echo 'bgpd_options=\"-K\"' >>" + frrDaemonsPath + "\n" +
		"fi\n"
	return addThirdSpeaker(peers, rendered)
}

// prepareGRHelperTimersBIRD gives BIRD its second configuration, which it starts with -R.
func prepareGRHelperTimersBIRD(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
	peers, err := prepareGRRetentionBIRD(peers, rendered)
	if err != nil {
		return nil, err
	}
	return addThirdSpeaker(peers, rendered)
}

// addThirdSpeaker adds the speaker of speaker3-args. It is the second speaker with
// another name, address and arguments, so the scenario must have speaker2-args.
func addThirdSpeaker(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerSpeaker2 })
	if index < 0 {
		return nil, errors.New("a scenario with " + speaker3ArgsFile + " has no " + speaker2ArgsFile)
	}
	arguments, err := readArguments(rendered, speaker3ArgsFile)
	if err != nil {
		return nil, err
	}
	if len(arguments) == 0 {
		return nil, errors.New("the scenario is missing " + speaker3ArgsFile)
	}
	third := peers[index]
	if len(third.Command) < speakerCommandPrefix {
		return nil, errors.New("the second speaker has no command to start the third one with")
	}
	suffix, valid := strings.CutPrefix(third.Container, containerName(peerSpeaker2, ""))
	if !valid {
		return nil, errors.New("the second speaker has no lab container name")
	}
	third.Name, third.Container, third.Host = peerSpeaker3, containerName(peerSpeaker3, suffix), grHelperThirdHost
	third.Command = slices.Concat(third.Command[:speakerCommandPrefix], arguments)
	return append(peers, third), nil
}
