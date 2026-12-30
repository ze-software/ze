// Design: docs/architecture/cli/plugin-modes.md — provision install plugin registration

// codegen:skip -- CLI command wired via cmd/ze/main.go, not a runtime plugin.

package provision

import (
	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/subdispatch"
)

func init() {
	install.Register("remote", Run, subdispatch.SubMeta{Desc: "Start DHCP+PXE+TFTP provisioning servers for remote device installation"})

	registry.RegisterCommandFlags("install remote", []registry.FlagSpec{
		{Name: "--interface", Description: "Network interface for provisioning", ValueHint: registry.FlagValueText},
		{Name: "--network", Description: "Provisioning network CIDR (e.g. 10.0.0.0/24)", ValueHint: registry.FlagValueText},
		{Name: "--image", Description: "Path to gokrazy disk image", ValueHint: registry.FlagValueFile},
		{Name: "--ssh-username", Description: "Admin username for installed target", ValueHint: registry.FlagValueText},
		{Name: flagSSHPasswordStdin, Description: "Read the target admin password from standard input", ValueHint: registry.FlagValueNone},
		{Name: "--address", Description: "Override server IP (default: first IPv4 on interface)", ValueHint: registry.FlagValueText},
		{Name: "--kernel", Description: "Path to installer kernel (staged to boot directory)", ValueHint: registry.FlagValueFile},
		{Name: "--initrd", Description: "Path to installer initrd (staged to boot directory)", ValueHint: registry.FlagValueFile},
		{Name: "--ipxe-dir", Description: "Directory containing ipxe.pxe and ipxe.efi", ValueHint: registry.FlagValueFile},
		{Name: "--pxe-dir", Description: "PXE serve root resolved against cwd unless absolute", ValueHint: registry.FlagValueFile},
		{Name: "--" + installarg.Flag, Description: "Answer when target disk holds other data: accept, refuse, or ask", ValueHint: registry.FlagValueText},
	})
}
