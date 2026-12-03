// Design: docs/architecture/config/system-update.md -- package-managed update backend
// Related: backend.go -- BackendPackageManaged selection and resolveInstallMethod seam

package system

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	releasePageURL     = "https://github.com/ze-software/ze/releases"
	fixUpgradeDeb      = "sudo apt install ./ze_<version>_<arch>.deb"
	fixUpgradeRPM      = "sudo dnf install ./ze-<version>-1.<arch>.rpm"
	fixUpgradeHomebrew = "brew upgrade ze"
)

// packageManagedBackend handles systems where Ze was installed through a
// package manager (deb, rpm, homebrew) or where the install-method marker is
// unknown or unreadable. Every mutating or check operation refuses fail-closed
// with an operator error naming the upgrade path or marker repair command.
//
// Safe for concurrent use: every field is immutable after construction.
type packageManagedBackend struct {
	statusText    string
	statusMessage string
	lastError     string
	refusalErr    *opererr.Error
}

func newPackageManagedBackend(_ UpdateCheckConfig, opts BackendOptions) (UpdateBackend, error) {
	method := opts.installMethod
	markerPath := opts.installMethodPath
	probeErr := opts.installMethodErr

	if method == "" {
		if probeErr == nil {
			method, markerPath, probeErr = resolveInstallMethod()
		}
	}

	if probeErr != nil {
		return newPackageManagedErrorBackend(markerPath, probeErr), nil
	}
	return packageManagedBackendForMethod(method, markerPath), nil
}

func packageManagedBackendForMethod(method, markerPath string) *packageManagedBackend {
	switch method {
	case installlayout.InstallMethodDeb:
		return newPackageManagedKnownBackend(
			installlayout.InstallMethodDeb,
			"package-managed installations cannot self-update; download the new .deb package from the GitHub release page ("+releasePageURL+")",
			fixUpgradeDeb,
		)
	case installlayout.InstallMethodRPM:
		return newPackageManagedKnownBackend(
			installlayout.InstallMethodRPM,
			"package-managed installations cannot self-update; download the new .rpm package from the GitHub release page ("+releasePageURL+")",
			fixUpgradeRPM,
		)
	case installlayout.InstallMethodHomebrew:
		return newPackageManagedKnownBackend(
			installlayout.InstallMethodHomebrew,
			"Homebrew-managed installations cannot self-update",
			fixUpgradeHomebrew,
		)
	default:
		var problem textbuf.Buffer
		problem.Str("unknown install method '").Str(method).Str("'")
		if markerPath != "" {
			problem.Str(" in ").Str(markerPath)
		}
		fix := "reinstall Ze from its package"
		if markerPath != "" {
			fix = "reinstall Ze from its package or remove the invalid marker at " + markerPath
		}
		err := opererr.New(
			problem.String(),
			"expected deb, rpm, or homebrew in the install-method marker",
			fix,
		)
		return newPackageManagedErrorBackend(markerPath, err)
	}
}

func newPackageManagedKnownBackend(method, why, fix string) *packageManagedBackend {
	var problem textbuf.Buffer
	problem.Str("self-update refused: Ze was installed via ").Str(method)
	refusal := opererr.New(problem.String(), why, fix)

	var statusText textbuf.Buffer
	statusText.Str("managed by ").Str(method)

	var statusMsg textbuf.Buffer
	statusMsg.Str("updates are managed by ").Str(method).Str("; ").Str(why).Str("; run ").Str(fix)

	return &packageManagedBackend{
		statusText:    statusText.String(),
		statusMessage: statusMsg.String(),
		refusalErr:    refusal,
	}
}

func newPackageManagedErrorBackend(markerPath string, probeErr error) *packageManagedBackend {
	var refusal *opererr.Error
	if opErr, ok := errors.AsType[*opererr.Error](probeErr); ok {
		refusal = opererr.Wrap(
			opErr.Unwrap(),
			"self-update refused: "+opErr.Problem(),
			opErr.Why(),
			opErr.Fix(),
		)
	} else {
		var problem textbuf.Buffer
		problem.Str("self-update refused: cannot read install-method marker")
		if markerPath != "" {
			problem.Byte(' ').Str(markerPath)
		}
		fix := "reinstall Ze from its package or check installation permissions"
		if markerPath != "" {
			fix = "reinstall Ze from its package or remove the unreadable marker at " + markerPath
		}
		refusal = opererr.Wrap(
			probeErr,
			problem.String(),
			"Ze requires a readable install-method marker to determine whether a package manager owns this installation",
			fix,
		)
	}

	return &packageManagedBackend{
		statusText:    "install-method error",
		statusMessage: refusal.Error(),
		lastError:     refusal.Problem(),
		refusalErr:    refusal,
	}
}

func (b *packageManagedBackend) Name() BackendName { return BackendPackageManaged }

func (b *packageManagedBackend) Start(context.Context) {}

func (b *packageManagedBackend) Stop() {}

func (b *packageManagedBackend) Status() ExtendedUpdateStatus {
	return ExtendedUpdateStatus{
		RunningVersion: version.Release(),
		LastError:      b.lastError,
		Backend:        BackendPackageManaged,
		StatusText:     b.statusText,
		Message:        b.statusMessage,
	}
}

func (b *packageManagedBackend) Check(context.Context) (ExtendedUpdateStatus, error) {
	return b.Status(), b.refusalErr
}

func (b *packageManagedBackend) Download(context.Context) (FirmwareResult, error) {
	return b.refusedResult(), b.refusalErr
}

func (b *packageManagedBackend) Apply(context.Context) (FirmwareResult, error) {
	return b.refusedResult(), b.refusalErr
}

func (b *packageManagedBackend) Restart() (FirmwareResult, error) {
	return b.refusedResult(), b.refusalErr
}

func (b *packageManagedBackend) Rollback() (FirmwareResult, error) {
	return b.refusedResult(), b.refusalErr
}

func (b *packageManagedBackend) History() []UpdateEvent { return nil }

func (b *packageManagedBackend) refusedResult() FirmwareResult {
	return FirmwareResult{
		Backend: BackendPackageManaged,
		Status:  statusUnsupported,
		Message: b.statusMessage,
	}
}
