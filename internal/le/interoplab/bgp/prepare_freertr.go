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

// freeRtrShowScript runs one freeRouter command and prints the whole console
// session: the prompt, the echoed command and the answer. The jar answers on
// 127.0.0.1:2323, the listener `tcp2vrf 2323 v1 23 127.0.0.1` in
// freeRtrHardwareConfig opens toward the scenario's telnet server.
//
// The image's nc is BusyBox 1.37 (networking/nc_bloaty.c). Fed from its stdin it
// cannot hold this session. At end of file on stdin it shuts down its sending
// side, on which freeRouter's prtLocTcpRx closes the session and cuts the
// answer, and until that end of file its readwrite loop goes on after the
// router closed. So `-e` hands the connection to a shell instead: it sends the
// command and `exit`, then cat copies what arrives until freeRouter closes.
// Descriptor 5 is the script's own stdout, because nc takes 3 for the
// connection and names 4 for its -o log.
//
// A `show` leaves the waiting `exit` in freeRouter's input, so its session ends
// at once. A `ping` does not: userExec.doPing calls need2stop before each echo,
// which reads all the input that waits and drops what is not a stop key. The
// background subshell therefore sends `exit` again each second, 14 times at
// most, inside the 15 s of `timeout`. It stops once $$ is gone, the shell that
// became cat. It holds neither stderr nor descriptor 5, so the caller never
// waits for it.
//
// Each step execs the next, so `timeout` ends cat itself, which writes nothing
// to stderr: a session that never closes exits 143 and commandError prints the
// part of the session that did arrive.
const freeRtrShowScript = `set -eu
exec 5>&1
exec timeout 15 nc 127.0.0.1 2323 -e sh -c '
printf "%s\nexit\n" "$1"
(
	for repeat in 1 2 3 4 5 6 7 8 9 10 11 12 13 14; do
		sleep 1
		kill -0 $$ || exit 0
		echo exit
	done
) 2>/dev/null 5>&- &
exec cat >&5' sh "$1"`

// freeRtrShow is the container command that runs one freeRouter command, a
// `show` or a `ping`, and prints its session.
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
		Capabilities: []string{capabilityNetAdmin, capabilityNetRaw},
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
