// Design: docs/architecture/policyroute/policy-routing.md -- where the kernel has each interface
// Related: hold.go -- outOfPlace, which compares it with the configuration

package policyroute

import (
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// places reads the master of each link. A link of a VRF device without Ze's mark is in the
// default network instance, and so is a port of a bridge that is a member.
func (rm *linuxRuleManager) places() (map[string]linkPlace, error) {
	links, err := nldump.Complete(rm.handle.LinkList)
	if err != nil {
		return nil, fmt.Errorf("list the interfaces: %w", err)
	}
	instances := make(map[int]place)
	for _, link := range links {
		if table, ours := vrfnet.InstanceTable(link); ours {
			instances[link.Attrs().Index] = place{Instance: link.Attrs().Name, Table: table}
		}
	}
	places := make(map[string]linkPlace, len(links))
	for _, link := range links {
		attributes := link.Attrs()
		at := linkPlace{place: instances[attributes.MasterIndex], Up: attributes.Flags&net.FlagUp != 0}
		if own, ok := instances[attributes.Index]; ok {
			at.place, at.Own = own, true
		}
		places[attributes.Name] = at
	}
	return places, nil
}
