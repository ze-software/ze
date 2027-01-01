// Design: docs/architecture/testing/interop.md -- what the VPP tunnel scenarios need of the Docker host
// Related: vppevidence.go -- runShared, which asks before it looks for an image
// Related: vppevidencememorybuild.go -- runFromMemory, which asks before it makes a container
// Related: daemonkernel.go -- the kernel check that runs before this one
//
// VPP learns the links and routes of Linux through a netlink socket. Ze asks for a
// receive buffer of 64 MiB for it, and refuses to start VPP when the kernel allows
// less. No container can raise that limit, so the lab finds out first.
package testdeployment

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// vppReceiveBufferMin is nlRxBufferSize of internal/component/vpp/startupconf.go,
	// the value below which ze refuses to start VPP.
	vppReceiveBufferMin = 67108864
	// receiveBufferHidden is the answer where the kernel shows the limit to the
	// network namespace of the host alone.
	receiveBufferHidden  = "hidden"
	receiveBufferTimeout = time.Minute
	// ownNetworkOnly is the Docker network of a container that gets no interface.
	ownNetworkOnly      = "none"
	receiveBufferScript = `f=/proc/sys/net/core/rmem_max; if [ -e "$f" ]; then cat "$f"; else echo ` + receiveBufferHidden + `; fi`
)

// needsReceiveBuffer reports whether a scenario is one of the two tunnel scenarios.
func needsReceiveBuffer(name string) bool {
	return name == VPPScenarioIPsecVPPTunnel || name == VPPScenarioMemoryTunnels
}

// checkReceiveBuffer refuses a Docker host whose net.core.rmem_max is too low for a
// tunnel scenario of steps. It reads the limit in a container with a network
// namespace of its own, because that is where ze reads it.
func (v *VPP) checkReceiveBuffer(steps []vppEvidenceRunStep) error {
	for i := range steps {
		if !needsReceiveBuffer(steps[i].name) {
			continue
		}
		answer, err := v.Docker.RunOneShot(v.ctx, interoplab.OneShotContainer{
			Image: interoplab.StaticBinaryImage, Network: ownNetworkOnly,
			Command: []string{"sh", "-c", receiveBufferScript}, Timeout: receiveBufferTimeout,
		})
		if err != nil {
			return fmt.Errorf("read net.core.rmem_max on the Docker host: %w", err)
		}
		// Ze cannot see the limit there either, and then starts VPP without this check.
		if strings.TrimSpace(answer.Stdout) == receiveBufferHidden {
			v.note("net.core.rmem_max is not visible in a container of this host, so neither this lab nor ze checks it")
			return nil
		}
		return receiveBufferFault(answer.Stdout, steps[i].name)
	}
	return nil
}

// receiveBufferFault judges the content of /proc/sys/net/core/rmem_max for scenario.
func receiveBufferFault(answer, scenario string) error {
	found, err := strconv.ParseUint(strings.TrimSpace(answer), 10, 64)
	if err != nil {
		return fmt.Errorf("read net.core.rmem_max on the Docker host: %w", err)
	}
	if found >= vppReceiveBufferMin {
		return nil
	}
	var what, fix textbuf.Buffer
	return opererr.New(
		what.Str("net.core.rmem_max of the Docker host is ").Uint(found).Str(", and ").Str(scenario).
			Str(" needs at least ").Uint(vppReceiveBufferMin).String(),
		"VPP needs a netlink receive buffer of that size to follow the links and routes of Linux, and ze refuses to start VPP below it; the limit belongs to the host, so a container cannot raise it",
		fix.Str("run the scenario in the guest, which sets the limit: ./le test qemu docker-lab lab \"test deployment vpp scenario ").
			Str(scenario).Str("\" timeout 45m").String(),
	)
}
