// VALIDATES: the operator-error scan reads a container.SiblingCommand literal
// as the builtin RPC container.RegisterSiblingCommand registers: its wire
// method from WireMethod, its handler from Handle, and the plain refusal of
// that handler as a site.
// PREVENTS: an RPC a container sibling registers (show network list, show
// interface list) that the runtime registry holds and the scan cannot match,
// and a refusal of its Handle that names no fix returning unnoticed.
package archoperatorerror

import (
	"slices"
	"testing"
)

// siblingTree is a tree of one container sibling package registering its
// command through container.RegisterSiblingCommand.
const siblingTree = "testdata/sibling"

// siblingWireMethod is the wire method the fixture's SiblingCommand names.
const siblingWireMethod = "ze-sibling:show-list"

// TestOperatorErrorReadsASiblingCommand holds the shape of
// internal/plugins/container/network/register.go: a SiblingCommand literal
// passed to container.RegisterSiblingCommand is one RPC registration whose
// handler is Handle, matched by the registry comparison under the container
// plugin that registers the proxy, and its plain refusal is a site.
func TestOperatorErrorReadsASiblingCommand(t *testing.T) {
	inventory, err := Scan(siblingTree)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	matched := 0
	for _, registration := range inventory.Registrations {
		if registration.Kind != KindRPC {
			continue
		}
		if !slices.Contains(registration.Handlers, "handleShow") {
			continue
		}
		if !slices.Equal(registration.WireMethods, []string{siblingWireMethod}) {
			continue
		}
		matched++
	}
	if matched != 1 {
		t.Errorf("RPC registrations of handleShow with wire method %s = %d, want 1: %+v",
			siblingWireMethod, matched, inventory.Registrations)
	}
	if !readByScan(inventory, siblingWireMethod, modulePath+"/internal/plugins/container") {
		t.Errorf("readByScan(%s) = false, want true", siblingWireMethod)
	}
	if site := siteOf(t, inventory.Sites, "handleShow", "sibling refused"); site.Status != StatusPlain {
		t.Errorf("handleShow: status %s, want plain", site.Status)
	}
}
