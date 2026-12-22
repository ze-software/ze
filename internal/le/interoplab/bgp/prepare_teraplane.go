// Design: docs/architecture/testing/interop.md -- the Teraplane peer of this suite.
// Related: prepare.go -- scenarioPeers, which adds the peer built here.
// Related: register_teraplane.go -- the scenarios and what each one asserts.
package bgp

import (
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/test/labconfig"
)

const (
	// peerTeraplane is a Teraplane router, started by a scenario that carries
	// labconfig.TeraplaneConfigFile. It runs its own TCP/IP stack behind the container's
	// eth0, so the address it answers on is the one its configuration names.
	peerTeraplane       = "teraplane"
	teraplaneHostNumber = uint8(46)

	// teraplanePrestart takes the lab address off eth0. Teraplane reads frames
	// from the interface beside the Linux kernel, so while the kernel holds the
	// same address it answers Ze's TCP SYN with a reset of its own.
	teraplanePrestart = "ip addr flush dev eth0\n"
)

// teractl is the container command that runs one Teraplane CLI command.
func teractl(arguments ...string) []string {
	return append([]string{"teractl"}, arguments...)
}

// teraplanePeers answers the Teraplane container of a scenario that carries
// labconfig.TeraplaneConfigFile, and none for a scenario that does not.
func teraplanePeers(scenario, suffix string) []interoplab.PeerConfig {
	path := filepath.Join(scenario, labconfig.TeraplaneConfigFile)
	if !regularFile(path) {
		return nil
	}
	return []interoplab.PeerConfig{{
		Name: peerTeraplane, Container: containerName(peerTeraplane, suffix), Image: peerTeraplane, Host: teraplaneHostNumber,
		Mounts:       []interoplab.Mount{{Source: path, Target: "/etc/teraplane/teraplane.conf", ReadOnly: true}},
		Capabilities: []string{capabilityNetAdmin, capabilityNetRaw},
		Prestart:     teraplanePrestart,
		Ready:        &interoplab.ReadyProbe{Command: teractl("show", "bgp"), Timeout: 30 * time.Second, Interval: time.Second},
		DiagnosticCommands: [][]string{
			teractl("show", "bgp"), teractl("show", "interfaces"), teractl("show", "neighbors"), teractl("show", "counters"),
		},
	}}
}
