// Design: docs/architecture/appliance/build-artifacts.md -- the VPP bundle cache a developer's machine fills by download
// Related: setup.go -- Run visits this step after the tool table.
//
// VPP is optional for a developer: ./ze builds and runs without it. So no
// answer of this step fails a run, and an install run downloads a ready-built
// bundle or says how to compile one. It never starts the compile itself, which
// needs Docker and can take over an hour.

package setup

import (
	"context"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppBundleName = "vpp-bundle"
	// vppInstallCommand downloads the ready-built bundle, when one matches.
	vppInstallCommand = "./le setup install"
	// zeRebuildCommand builds ze again: ./ze keeps an existing bin/ze.
	zeRebuildCommand = "rm -f bin/ze && ./ze version"
)

// vppCached answers why the cache holds no usable VPP bundle for this host and
// checkout, or nil when it holds one.
func (s *Setup) vppCached() error {
	if s.VPPCached != nil {
		return s.VPPCached()
	}
	_, err := appliance.CachedVPPBundle(s.Root, "", "")
	return err
}

// vppPinned answers the download of the ready-built bundle the checkout names,
// or why there is none to download.
func (s *Setup) vppPinned() (func(context.Context) error, error) {
	if s.VPPPinned != nil {
		return s.VPPPinned()
	}
	pinned, err := appliance.PinnedVPPBundle(s.Root, "")
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		_, err := pinned.Download(ctx)
		return err
	}, nil
}

// visitVPPBundle reports whether ./ze can embed VPP, and on an install run
// downloads the ready-built bundle when the checkout names one that matches.
// It answers PRESENT, INSTALLED or SKIPPED, because VPP is optional.
func (s *Setup) visitVPPBundle(report *Report) Outcome {
	if s.goos() != osLinux {
		return Outcome{Name: vppBundleName, State: StateSkipped, Detail: "VPP runs on Linux only"}
	}
	if s.vppCached() == nil {
		return Outcome{Name: vppBundleName, State: StatePresent}
	}
	report.Note("  vpp-bundle: the cache holds no usable VPP for this checkout, so ./ze builds without VPP and forwards with the Linux kernel only.")

	download, pinErr := s.vppPinned()
	if pinErr != nil {
		var why textbuf.Buffer
		report.Note(why.Str("    There is no ready-built VPP to download: ").Err(pinErr).Byte('.').String())
		report.Note("    To compile VPP, which needs Docker and can take over an hour, run:")
		report.Note("    " + appliance.VPPBundleBuildCommand("", ""))
		return Outcome{Name: vppBundleName, State: StateSkipped, Detail: "optional, and not in the cache"}
	}
	if s.Check {
		report.Note("    To download the ready-built VPP, run:")
		report.Note("    " + vppInstallCommand)
		return Outcome{Name: vppBundleName, State: StateSkipped, Detail: "optional, and not in the cache"}
	}

	report.Note("    Downloading the ready-built VPP that " + appliance.VPPBundlePinRel + " names.")
	if err := download(context.Background()); err != nil {
		var why textbuf.Buffer
		report.Note(why.Str("    The download failed: ").Err(err).String())
		report.Note("    Correct what it reports, then run:")
		report.Note("    " + vppInstallCommand)
		return Outcome{Name: vppBundleName, State: StateSkipped, Detail: "optional, and the download failed"}
	}
	report.Note("    A bin/ze built before now has no VPP. To build it again, run:")
	report.Note("    " + zeRebuildCommand)
	return Outcome{Name: vppBundleName, State: StateInstalled}
}
