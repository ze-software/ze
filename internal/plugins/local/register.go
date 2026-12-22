// Design: docs/architecture/cli/plugin-modes.md — local install/uninstall plugin registration

// codegen:skip -- CLI command wired via cmd/ze/main.go, not a runtime plugin.

package local

import (
	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/cmd/ze/uninstall"
	"github.com/ze-software/ze/internal/component/cmd/show"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/subdispatch"
)

func init() {
	show.RegisterVersionListProducer(listInstalledVersions)

	install.RegisterDefault(RunNativeInstall, subdispatch.SubMeta{Desc: "Initialize this Linux host and set up its service", Options: nativeInstallOptions})
	install.Register("release", RunInstallReleaseHint, subdispatch.SubMeta{Desc: "Verify and extract a release tarball (handled by the launcher)"})
	install.Register("verify-release", RunInstallVerifyRelease, subdispatch.SubMeta{Desc: "Verify a signed release tarball before extraction"})
	install.Register("local", RunInstall, subdispatch.SubMeta{Desc: "Create local config directory for a prefix"})

	uninstall.RegisterDefault(RunBareUninstallRefusal, subdispatch.SubMeta{Desc: "Refuse bare uninstall; specify version <release> or all"})
	uninstall.Register("version", RunUninstallVersion, subdispatch.SubMeta{Desc: "Remove one installed release directory"})
	uninstall.Register("check-version", RunCheckUninstallVersion, subdispatch.SubMeta{Desc: "Validate removal of one installed release for the launcher"})
	uninstall.Register("all", RunUninstallAll, subdispatch.SubMeta{Desc: "Remove every installed release, the launcher, and the service", Options: nativeUninstallOptions})
	uninstall.Register("local", RunUninstall, subdispatch.SubMeta{Desc: "Remove local config directory with --purge"})

	// Flag inventory for shell completion (registration over hardcoding).
	// Mirrors the flag.FlagSet declarations in cmd_install.go and native.go.
	registry.RegisterCommandFlags("install local", []registry.FlagSpec{
		{Name: flagPrefix, Description: "installation prefix (default: interactive selection)", ValueHint: registry.FlagValueFile},
		{Name: flagDryRun, Description: "print what would be done without making changes", ValueHint: registry.FlagValueNone},
	})
	registry.RegisterCommandFlags("install", []registry.FlagSpec{
		{Name: flagPrefix, Description: "installation prefix (default /usr/local)", ValueHint: registry.FlagValueFile},
		{Name: "--no-service", Description: "install for foreground operation", ValueHint: registry.FlagValueNone},
		{Name: flagDryRun, Description: "show paths without changes", ValueHint: registry.FlagValueNone},
	})
	registry.RegisterCommandFlags("install verify-release", []registry.FlagSpec{
		{Name: "--trusted-keys", Description: "OpenSSH authorized_keys file with trusted release keys", ValueHint: registry.FlagValueFile},
	})
	registry.RegisterCommandFlags("uninstall all", []registry.FlagSpec{
		{Name: flagPrefix, Description: "installation prefix (default: the one this ze is installed under)", ValueHint: registry.FlagValueFile},
		{Name: "--no-service", Description: "remove a foreground installation", ValueHint: registry.FlagValueNone},
		{Name: flagYes, Description: "confirm removal", ValueHint: registry.FlagValueNone},
		{Name: flagPurge, Description: "also remove selected state", ValueHint: registry.FlagValueNone},
		{Name: flagDryRun, Description: "show paths without changes", ValueHint: registry.FlagValueNone},
	})
	registry.RegisterCommandFlags("uninstall local", []registry.FlagSpec{
		{Name: flagPrefix, Description: "installation prefix to uninstall from", ValueHint: registry.FlagValueFile},
		{Name: flagPurge, Description: "also remove config directory and database", ValueHint: registry.FlagValueNone},
		{Name: flagDryRun, Description: "print what would be done without making changes", ValueHint: registry.FlagValueNone},
		{Name: flagYes, Description: "skip confirmation prompt", ValueHint: registry.FlagValueNone},
	})
}
