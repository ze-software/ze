// Design: docs/architecture/api/commands.md -- show version list local and daemon RPC
// Related: show.go -- show verb RPC registration
// Related: internal/plugins/local/versions.go -- host-aware version list producer

package show

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/ze-software/ze/internal/component/command"
	cmdregistry "github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	zeversion "github.com/ze-software/ze/internal/core/version"
)

const (
	cmdShowVersionList = "show version list"

	// DaemonRunningYes, DaemonRunningNo, and DaemonRunningUnknown are the exact
	// values reported in the daemon-running column (never a guess).
	DaemonRunningYes     = "yes"
	DaemonRunningNo      = "no"
	DaemonRunningUnknown = "unknown"

	// VPPBundleNone is reported when a Ze version carries no embedded VPP bundle.
	VPPBundleNone = "none"
)

// VersionListRow holds one row of `show version list`.
type VersionListRow struct {
	Release       string `json:"release"`
	Latest        bool   `json:"latest"`
	Selected      bool   `json:"selected"`
	DaemonRunning string `json:"daemon-running"`
	Owner         string `json:"owner"`
	Path          string `json:"path"`
	VPPBundle     string `json:"vpp-bundle"`
	VPPOnDisk     bool   `json:"vpp-on-disk"`
}

// VersionListProducer computes the rows for `show version list`.
// daemonContext is true when serving the daemon RPC and false when serving the
// local CLI route.
type VersionListProducer func(daemonContext bool) ([]VersionListRow, error)

var versionListRegistry = struct {
	sync.RWMutex
	producer VersionListProducer
}{}

func registerShowVersionList() {
	command.MustRegisterLocalMeta(cmdShowVersionList, showVersionListLocal, cmdregistry.Meta{
		ShortHelp: "List installed Ze releases and which one runs",
		Mode:      "offline",
	})
	command.RegisterShape([]string{cmdShowVersionList}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowVersionList}, command.ColumnOrder{
		"release", "latest", "selected", "daemon-running", "owner", "path", "vpp-bundle", "vpp-on-disk",
	})
}

// RegisterVersionListProducer installs the host-aware version list producer
// (registered by internal/plugins/local on distro builds). Passing nil panics.
func RegisterVersionListProducer(producer VersionListProducer) {
	if producer == nil {
		panic("BUG: show: nil version list producer")
	}
	versionListRegistry.Lock()
	versionListRegistry.producer = producer
	versionListRegistry.Unlock()
}

func produceVersionList(daemonContext bool) ([]VersionListRow, error) {
	versionListRegistry.RLock()
	producer := versionListRegistry.producer
	versionListRegistry.RUnlock()
	if producer != nil {
		return producer(daemonContext)
	}
	return defaultVersionList(daemonContext)
}

// handleShowVersionList answers `show version list` on the daemon RPC route.
func handleShowVersionList(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	rows, err := produceVersionList(true)
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(opErr), nil
		}
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"cannot list installed Ze releases",
			"Ze could not inspect the installation directory",
			"ze doctor",
		)), nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"versions": rows},
	}, nil
}

// showVersionListLocal answers `ze show version list` without contacting a
// daemon. It stays a plain local command (not MustRegisterLocalData) so
// `ze cli -c "show version list"` reaches the daemon's host (AC-39).
func showVersionListLocal(_ command.ValidatedArgs) int {
	rows, err := produceVersionList(false)
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return command.PrintLocalAnswer(cmdShowVersionList, command.LocalRefusal(1, opErr))
		}
		return command.PrintLocalAnswer(cmdShowVersionList, command.LocalRefusal(1, opererr.Wrap(
			err,
			"cannot list installed Ze releases",
			"Ze could not inspect the installation directory",
			"ze doctor",
		)))
	}
	return command.PrintLocalAnswer(cmdShowVersionList, command.LocalAnswer{
		Payload: plugin.Map{"versions": rows},
	})
}

// defaultVersionList serves `show version list` when internal/plugins/local is
// not linked (such as ze_appliance / gokrazy builds).
func defaultVersionList(daemonContext bool) ([]VersionListRow, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot locate the running Ze binary",
			"Ze needs its own executable path to find installed releases",
			"ze doctor",
		)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err == nil {
		exe = resolved
	}

	platform, platErr := host.DetectPlatform()
	if platErr == nil && platform != nil && platform.Type == host.PlatformGokrazy {
		return singleDefaultVersionRow(exe, daemonContext)
	}

	if prefix, runningRel, versioned := installlayout.PrefixFromBinary(exe); versioned {
		entries, err := installlayout.ListVersions(installlayout.ZeHome(prefix))
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			selected := env.Get(installlayout.EnvVersion)
			if selected == "" {
				selected = entries[0].Release
			}

			rows := make([]VersionListRow, 0, len(entries))
			for i, entry := range entries {
				daemonState := DaemonRunningUnknown
				if daemonContext && runningRel != "" {
					if entry.Release == runningRel {
						daemonState = DaemonRunningYes
					} else {
						daemonState = DaemonRunningNo
					}
				}
				onDisk, err := vppRuntimeOnDisk(filepath.Join(entry.Dir, "vpp"))
				if err != nil {
					return nil, err
				}
				rows = append(rows, VersionListRow{
					Release:       entry.Release,
					Latest:        i == 0,
					Selected:      entry.Release == selected,
					DaemonRunning: daemonState,
					Owner:         pathOwnerName(entry.Dir),
					Path:          entry.Dir,
					VPPBundle:     VPPBundleNone,
					VPPOnDisk:     onDisk,
				})
			}
			return rows, nil
		}
	}

	return singleDefaultVersionRow(exe, daemonContext)
}

func singleDefaultVersionRow(exe string, daemonContext bool) ([]VersionListRow, error) {
	running := DaemonRunningUnknown
	if daemonContext {
		running = DaemonRunningYes
	}
	vppDir := filepath.Join(filepath.Dir(exe), "vpp")
	if folder, err := programbundle.Folder(); err == nil {
		vppDir = filepath.Join(folder, "vpp")
	}
	onDisk, err := vppRuntimeOnDisk(vppDir)
	if err != nil {
		return nil, err
	}
	return []VersionListRow{{
		Release:       zeversion.Release(),
		Latest:        true,
		Selected:      true,
		DaemonRunning: running,
		Owner:         pathOwnerName(exe),
		Path:          exe,
		VPPBundle:     VPPBundleNone,
		VPPOnDisk:     onDisk,
	}}, nil
}

func vppRuntimeOnDisk(vppProgramDir string) (bool, error) {
	if vppProgramDir == "" {
		return false, nil
	}
	info, err := os.Lstat(filepath.Join(vppProgramDir, programbundle.RuntimeSubdir, programbundle.ManifestFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

func pathOwnerName(path string) string {
	info, err := os.Lstat(path)
	if err != nil {
		return DaemonRunningUnknown
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return DaemonRunningUnknown
	}
	var uidBuf textbuf.Buffer
	uidBuf.Uint(uint64(stat.Uid))
	uidText := uidBuf.String()
	account, err := user.LookupId(uidText)
	if err != nil {
		return uidText
	}
	return account.Username
}
