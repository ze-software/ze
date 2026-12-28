// Design: docs/research/vpp-deployment-reference.md -- offline `ze vpp runtime` command registration.
package vpp

import (
	"os"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
)

func init() {
	registry.MustRegisterRootHandler(componentVPP, func(_ *registry.RuntimeContext, args []string) int {
		return runVPPCommand(args, os.Stdout, os.Stderr)
	}, registry.Meta{
		ShortHelp: "Verify and run or unpack the bundled VPP runtime",
		Mode:      "offline",
		Section:   registry.SectionSystem,
		Subs:      "runtime exec, runtime unpack",
	})
	registry.RegisterCommandFlags(vppRuntimeExecPath, []registry.FlagSpec{
		{
			Name:        "--config",
			Description: "path to VPP startup configuration file",
			ValueHint:   registry.FlagValueFile,
		},
		{
			Name:        "--start-record",
			Description: "path to atomic VPP start-record metadata file",
			ValueHint:   registry.FlagValueFile,
		},
		{
			Name:        "--bundle-dir",
			Description: "path to VPP bundle directory override",
			ValueHint:   registry.FlagValueFile,
		},
	})
	registry.RegisterCommandFlags(vppRuntimeUnpackPath, []registry.FlagSpec{
		{
			Name:        "--dest",
			Description: "destination program directory for unpacked VPP runtime",
			ValueHint:   registry.FlagValueFile,
		},
	})
	command.RegisterShape([]string{vppRuntimeExecPath}, command.ShapeDoc)
	command.RegisterShape([]string{vppRuntimeUnpackPath}, command.ShapeDoc)
}
