// Design: docs/architecture/testing/interop.md -- the freeRouter peer of this suite.
// Related: prepare.go -- scenarioPeers, which adds the peer built here.
// Related: run.go -- suiteFor, which adds the image when a selected scenario runs it.
// Related: ../rsvpte/zenode.go -- FreeRtrScript, the start command both suites run.
package bgp

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/rsvpte"
)

const (
	// peerFreeRtr is a freeRouter, started by a scenario that carries
	// freeRtrSoftwareConfig. It owns its own IP stack and MAC behind the
	// container's eth0, so the address it answers on is the one its own
	// configuration names, never the container's.
	peerFreeRtr       = "freertr"
	freeRtrHostNumber = uint8(45)

	freeRtrHardwareConfig = "freertr-hw.txt"
	freeRtrSoftwareConfig = "freertr-sw.txt"

	// freeRtrConsole is where rsvpte.FreeRtrScript sends the jar's own log.
	freeRtrConsole = "/run/fr/console.txt"
)

// freeRtrShowScript runs one freeRouter command and prints its answer. The jar
// answers on 127.0.0.1:2323, the listener `tcp2vrf 2323 v1 23 127.0.0.1` in
// freeRtrHardwareConfig opens toward the scenario's telnet server.
//
// The descriptor is open for reading and writing, so nc never reads end of
// file on it: freeRouter's prtLocTcpRx closes the session as soon as the client
// stops sending, which would cut the answer short. The `exit` line ends the
// session once the answer is complete, and nc returns when freeRouter closes.
const freeRtrShowScript = `set -eu
input="$(mktemp -u)"
mkfifo "$input"
exec 3<>"$input"
rm "$input"
printf '%s\nexit\n' "$1" >&3
exec timeout 15 nc 127.0.0.1 2323 <&3`

// freeRtrShow is the container command that answers one freeRouter `show`.
func freeRtrShow(command string) []string {
	return []string{"sh", "-c", freeRtrShowScript, "sh", command}
}

// freeRtrPeers answers the freeRouter container of a scenario that carries
// freeRtrSoftwareConfig, and none for a scenario that does not.
func freeRtrPeers(scenario, suffix string) ([]interoplab.PeerConfig, error) {
	software := filepath.Join(scenario, freeRtrSoftwareConfig)
	if !regularFile(software) {
		return nil, nil
	}
	hardware := filepath.Join(scenario, freeRtrHardwareConfig)
	if !regularFile(hardware) {
		return nil, fmt.Errorf("scenario %s holds %s and no %s: freeRouter reads its interfaces from the second file, so add it to the scenario directory",
			filepath.Base(scenario), freeRtrSoftwareConfig, freeRtrHardwareConfig)
	}
	return []interoplab.PeerConfig{{
		Name: peerFreeRtr, Container: containerName(peerFreeRtr, suffix), Image: rsvpte.FreeRtrImage, Host: freeRtrHostNumber,
		Mounts: []interoplab.Mount{
			{Source: hardware, Target: "/etc/freertr/rtr-hw.txt", ReadOnly: true},
			{Source: software, Target: "/etc/freertr/rtr-sw.txt", ReadOnly: true},
		},
		Capabilities: []string{capabilityNetAdmin, "NET_RAW"},
		Command:      []string{"sh", "-c", rsvpte.FreeRtrScript},
		Ready: &interoplab.ReadyProbe{Command: []string{"nc", "-z", "127.0.0.1", "2323"},
			Timeout: 90 * time.Second, Interval: time.Second},
	}}, nil
}

// freeRtrImages declares the freeRouter image when a selected scenario runs it.
// The RSVP-TE suite owns the image, so one Dockerfile and one upstream pin serve
// both suites. Here it is optional: a build that fails fails the scenario that
// needs it, not the rest of this suite.
func freeRtrImages(root string, sources []interoplab.ScenarioSource) ([]interoplab.ImageBuild, error) {
	for _, source := range sources {
		if !regularFile(filepath.Join(source.Directory, freeRtrSoftwareConfig)) {
			continue
		}
		images, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, []string{rsvpte.FreeRtrImage})
		if err != nil {
			return nil, err
		}
		for index := range images {
			images[index].Required = false
		}
		return images, nil
	}
	return nil, nil
}
