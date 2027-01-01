// Design: docs/research/vpp-deployment-reference.md -- offline `ze vpp bundle` command registration.
package vpp

import (
	"os"

	"github.com/ze-software/ze/internal/component/command/registry"
)

func init() {
	registry.MustRegisterRootHandler(componentVPP, func(_ *registry.RuntimeContext, args []string) int {
		return runVPPCommand(args, os.Stdout, os.Stderr)
	}, registry.Meta{
		ShortHelp: "Check and run the VPP that ze carries",
		Mode:      "offline",
		Section:   registry.SectionSystem,
		Subs:      "bundle exec, bundle info",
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
}
