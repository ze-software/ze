// Design: docs/architecture/doctor-and-health-checks.md -- ze kernel module load local command
// Detail: cmd_kernel_module.go -- command handler, config loading, and structured output
// Related: loader.go -- Load and LoadForStart entry points
//
// Registers the offline `kernel` root command (`ze kernel module load`) and
// its `--config` flag declaration so systemd package units and operators can
// invoke the vendor-kernel module loader without running the daemon.

package loader

import (
	"os"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
)

func init() {
	registry.MustRegisterRootHandler("kernel", func(_ *registry.RuntimeContext, args []string) int {
		return runKernel(args, os.Stdout, os.Stderr, Load)
	}, registry.Meta{
		ShortHelp: "Inspect and load required Linux kernel modules",
		Mode:      "offline",
		Section:   registry.SectionSystem,
		Subs:      "module load",
	})
	registry.RegisterCommandFlags("kernel module load", []registry.FlagSpec{
		{
			Name:        "--config",
			Description: "path to configuration file (default: active stored config)",
			ValueHint:   registry.FlagValueFile,
		},
	})
	command.RegisterShape([]string{kernelModuleLoadPath}, command.ShapeDoc)
}
