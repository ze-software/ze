// Design: docs/architecture/container/network.md -- how the network package takes part in the container plugin
// Related: register_tables.go -- the firewall table reservation
// Related: verify.go -- the parse registered here
// Related: apply.go -- the apply registered here
// Related: attach.go -- the participant registered here
//
// Package network gives a container a network: a bridge per container
// network, one link per attachment, and outbound translation. It runs in the
// container plugin's process and reaches the interface and firewall
// components only through the engine client, so it works internal and
// forked. The container package never imports it: it registers from init().
package network

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/zefs"
)

// registered is the manager the container plugin's process uses.
var registered = newManager()

//nolint:gochecknoinits // registration: the package fills the container plugin's seams and is discovered through the generated imports
func init() {
	slogutil.RegisterSubsystem("container.network", "OCI container bridge networking and NAT")
	// The grant is made from init(), so every process of the ze binary holds
	// it, the forked plugin's and the daemon's alike. It covers the bridges
	// (zcn-NAME) and the host ends the interface component composes
	// (zc-INDEX-SLOT).
	iface.MustGrantOwnedDeviceNames(container.PluginName, devicePrefix)
	// The address record of each network is runtime state of the plugin.
	statestore.RegisterPluginKeys(container.PluginName, zefs.KeyContainerNetworkAddress)
	// The rules read the interface, firewall, policy, and system config: a
	// bridge name or an address the interface config holds, the two backend
	// leaves, policy groups referenced by forward-chain terms, and system
	// name-server entries inherited by containers.
	container.RegisterSiblingConfigRead(interfaceRoot)
	container.RegisterSiblingConfigRead(firewallRoot)
	container.RegisterSiblingConfigRead(policyRoot)
	container.RegisterSiblingConfigRead(systemRoot)
	registered.sweepPending = true
	container.RegisterConfigSibling(participantName, parseSections, registered.apply)
	container.RegisterEngineClientReceiver(registered.receive)
	container.RegisterSiblingEvent(registered.eventListener())
	container.RegisterParticipant(&participant{manager: registered})
	config.RegisterListenerContributor(participantName, containerPortEndpoints)
	container.RegisterSiblingCommand(&container.SiblingCommand{
		Decl:       networkListDecl(),
		WireMethod: wireShowNetworkList,
		Handle:     registered.handleShowNetworkList,
	})
	container.RegisterSiblingCommand(&container.SiblingCommand{
		Decl:       interfaceListDecl(),
		WireMethod: wireShowInterfaceList,
		Handle:     registered.handleShowInterfaceList,
	})
	container.RegisterDetailContributor(participantName, instanceNetworkDetail)
	// The code is explained before the check that names it is declared.
	for _, meta := range diagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: container network diagnostic code " + meta.Code + ": " + err.Error())
		}
	}
	for _, check := range registered.doctorChecks() {
		container.RegisterSiblingDoctorCheck(check)
	}
}
