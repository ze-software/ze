// Design: docs/architecture/core-design.md -- le's composition, one import per tool.
// Overview: actions.go -- the release verbs this registration exposes.
//
// One package owns one command. Composition imports it from
// internal/le/register.go.
package buildrelease

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	testqemu "github.com/ze-software/ze/internal/le/test/qemu"
)

func init() {
	leroot.Register(area, leroot.GroupWorkflow, Answer, registry.Meta{
		Description: "Build reproducible Ze release archives, packages, Homebrew formula, checksums and signatures from a signed CalVer tag, verify them against CI rebuild hashes, and publish the release.",
		ShortHelp:   "build, draft, verify and publish Ze release artifacts",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeMap)
	testqemu.RegisterVPPTestDebWriter(writeVPPTestDeb)
}

func writeVPPTestDeb(req testqemu.VPPTestDebRequest) error {
	target, err := LookupTarget(osLinux, req.Arch)
	if err != nil {
		return err
	}
	vppLicenses := make([]VPPComponentLicense, 0, len(req.Licences))
	for _, lic := range req.Licences {
		vppLicenses = append(vppLicenses, VPPComponentLicense{
			Component: lic.Component,
			License:   lic.Licence,
		})
	}
	opts := PackageOptions{
		Tag:        req.Tag,
		Target:     target,
		BinaryPath: req.BinaryPath,
		License:    req.License,
		Readme:     req.Readme,
		Launcher:   req.Launcher,
		Completions: PackageCompletions{
			Bash: []byte("# bash completion for ze\n"),
			Zsh:  []byte("#compdef ze\n"),
			Fish: []byte("# fish completion for ze\n"),
		},
		CommitTime:  req.CommitTime,
		IncludeVPP:  true,
		VPPLicenses: vppLicenses,
	}
	return WriteDebPackage(req.DestPath, &opts)
}
