// Design: docs/architecture/testing/interop.md -- a supervisor that restarts Ze inside its container.
// Related: prepare_registry.go -- the registered peer preparation hook this file populates.
// Related: check_gr_marker_order.go -- the checker that reads the exit status and starts Ze again.
// Related: check_packet_capture.go -- the capture that runs before Ze starts.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	grMarkerZeConfig = niBGPZeRuntimeDir + "/ze.conf"
	// grMarkerStopped holds the exit status of Ze from its end to its next start.
	grMarkerStopped = niBGPZeRuntimeDir + "/lab-stopped"
	// grMarkerStart is what the supervisor waits for before it starts Ze again.
	grMarkerStart = niBGPZeRuntimeDir + "/lab-start"

	// grMarkerPackets bounds one capture: every UPDATE in a packet of its own, an
	// acknowledgement for each, and as much again.
	grMarkerPackets        = 4 * grMarkerPrefixes
	grMarkerCaptureSeconds = 600
)

// grMarkerSupervisor starts Ze, and starts it again when the checker asks. Ze asks its
// process supervisor for that with its exit status (rpc.DaemonRestartExitStatus).
//
// The container outlives Ze. Its network namespace ends with it, and the routes in the
// kernel end with the namespace, so a restart of the container would leave nothing of
// what the Forwarding State bit reports.
//
// The status is renamed into place, so the checker never reads half of it. The pause is
// a poll of a file, and no verdict depends on its length.
const grMarkerSupervisor = `while true; do
	status=0
	ze start ` + grMarkerZeConfig + ` || status=$?
	echo "$status" >` + grMarkerStopped + `.new
	mv ` + grMarkerStopped + `.new ` + grMarkerStopped + `
	until [ -f ` + grMarkerStart + ` ]; do sleep 0.2; done
	rm -f ` + grMarkerStart + ` ` + grMarkerStopped + `
done`

// grMarkerCapture records the BGP traffic between Ze and the helper at host. The filter
// compares the last octet of both addresses, because a preparation is not told which
// network the lab selected.
func grMarkerCapture(phase string, host uint8) packetCapture {
	var filter textbuf.Buffer
	filter.Str("ip and tcp port 179 and (ip[15] = ").Uint8(host).Str(" or ip[19] = ").Uint8(host).Byte(')')
	return packetCapture{
		base:    "/tmp/gr-marker-" + phase,
		filter:  filter.String(),
		seconds: grMarkerCaptureSeconds,
		packets: grMarkerPackets,
	}
}

// prepareGRMarkerOrder answers the preparation for the scenario whose helper is at host.
func prepareGRMarkerOrder(host uint8) peerPreparation {
	return func(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
		capture, err := grMarkerCapture(grMarkerFirstPhase, host).prestart()
		if err != nil {
			return nil, err
		}
		if err := superviseZe(peers, capture); err != nil {
			return nil, err
		}
		return peers, nil
	}
}

// superviseZe runs the Ze of peers under grMarkerSupervisor, from a file it can write
// beside. The shell lines of prestart run before Ze does. tini stays PID 1, as the
// image's own entrypoint has it.
func superviseZe(peers []interoplab.PeerConfig, prestart string) error {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if index < 0 {
		return errors.New("a scenario that restarts Ze has no prepared Ze role")
	}
	ze := &peers[index]
	ze.Prestart += "mkdir -p " + niBGPZeRuntimeDir + "\n" +
		"cp " + zeMountedConfig + " " + grMarkerZeConfig + "\n" + prestart
	ze.Arguments = slices.Concat(ze.Arguments, []string{dockerEntrypointFlag, "tini"})
	ze.Command = []string{"--", grRetentionShell, "-c", grMarkerSupervisor}
	return nil
}
