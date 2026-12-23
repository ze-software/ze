// Design: docs/architecture/cli/command-namespacing.md -- show network instance reads named instances from the kernel
// Related: kernel.go -- kernelLink, which this file fills
// Related: kernel_other.go -- the answer on other systems

package networkinstance

import (
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// readKernelLinks lists the links of the kernel. It reads them itself, because
// this plugin can run in a process that holds no interface component.
func readKernelLinks(_ string) ([]kernelLink, error) {
	links, err := nldump.Complete(netlink.LinkList)
	if err != nil {
		return nil, opererr.Wrap(err, cmdShowNetworkInstance+": the named instances could not be read from the kernel",
			"the kernel did not list its links", "ze show doctor")
	}
	read := make([]kernelLink, 0, len(links))
	for _, link := range links {
		attributes := link.Attrs()
		entry := kernelLink{
			name: attributes.Name, index: attributes.Index, master: attributes.MasterIndex,
			hardwareMAC: attributes.PermHWAddr,
		}
		if len(entry.hardwareMAC) == 0 {
			entry.hardwareMAC = attributes.HardwareAddr
		}
		if table, ours := vrfnet.InstanceTable(link); ours {
			entry.table = table
		}
		switch link.(type) {
		case *netlink.Vlan, *netlink.Macvlan:
			entry.stacked = true
		}
		read = append(read, entry)
	}
	return read, nil
}
