// Design: docs/architecture/fleet-interface.md -- a hub that declares no device serves no fleet page
// Related: register_fleet_ui_estate.go -- the estate part of the same builds
// Related: gnmi_infra.go -- liveAcceptedConfigTree, the configuration the answer is read from
//
// Answers, for a build over a real hub, whether this Ze serves the fleet
// interface: its accepted configuration declares at least one device. The fleet
// routes and the portal menu ask at every request, so a commit that declares the
// first device, or removes the last one, needs no restart. A build with the
// sample estate has no such question and always serves.

//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"sync"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

// fleetDeclaration keeps the answer for the last accepted configuration it
// judged, so a configuration is read once however many requests ask. Safe for
// concurrent use.
type fleetDeclaration struct {
	// judge reads one configuration. It is set before the first request.
	judge func(*zeconfig.Tree) error

	mu sync.Mutex
	// tree is the configuration refusal answers for. Nil before the first.
	tree    *zeconfig.Tree
	refusal error
}

// fleetDeclared is the answer of this hub.
var fleetDeclared = fleetDeclaration{judge: fleetDevicesDeclared}

func init() {
	fleetui.MustRegisterServedQuestion(fleetDeclared.served)
}

// served answers nil while the accepted configuration declares a device, and
// otherwise the operator error of the reason. The accepted tree is read under
// the lock, so a slow request cannot put an older answer over a newer one.
func (declaration *fleetDeclaration) served() error {
	declaration.mu.Lock()
	defer declaration.mu.Unlock()

	tree := liveAcceptedConfigTree()
	if tree == nil {
		return fleetNoConfiguration()
	}
	if tree != declaration.tree {
		declaration.refusal = declaration.judge(tree)
		declaration.tree = tree
	}

	return declaration.refusal
}

// fleetDevicesDeclared answers nil when tree declares a client under
// bus hub server. ExtractHubConfig is what the hub reads its own clients with,
// so the pages and the managed listeners cannot disagree.
func fleetDevicesDeclared(tree *zeconfig.Tree) error {
	hub, err := zeconfig.ExtractHubConfig(tree)
	if err != nil {
		return opererr.Wrap(err, "The list of managed devices cannot be read, so this hub serves no fleet page.",
			"The fleet pages show the devices declared under bus hub server, and that part of the running configuration cannot be read",
			"ze show doctor")
	}

	for index := range hub.Servers {
		if len(hub.Servers[index].Clients) > 0 {
			return nil
		}
	}

	return opererr.New("This hub declares no managed device, so it serves no fleet page.",
		"The fleet pages show the devices declared as a client under bus hub server, and the running configuration declares none.",
		"declare a client in the server block your devices connect to, then commit: "+
			"set bus hub server <server> client <device> secret <secret>, with a secret of 32 characters or more")
}

// fleetNoConfiguration is the refusal of a Ze that has accepted no
// configuration. It says nothing about devices, because the stored
// configuration can declare some.
func fleetNoConfiguration() error {
	return opererr.New("This Ze runs no configuration, so it serves no fleet page.",
		"The web interface was started with --web-only, which starts no daemon, or the daemon is still starting.",
		"ze start --web 3443, or reload the page when the daemon has started")
}
