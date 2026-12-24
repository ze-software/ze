// Design: docs/architecture/config/system-update.md -- active update backend registry

package system

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/identity"
	"github.com/ze-software/ze/internal/core/installlayout"
)

// BackendName identifies the active system update backend in status output.
type BackendName string

const (
	BackendZeSelfUpdate   BackendName = "ze-self-update"
	BackendGokrazyAB      BackendName = "gokrazy-ab"
	BackendPackageManaged BackendName = "package-managed"
)

var (
	ErrFirmwareUnsupported = errors.New("firmware update operation unsupported")
	ErrNotConfigured       = errors.New("update backend not configured")
)

// BackendOptions carries runtime-only backend settings from the hub.
type BackendOptions struct {
	GokrazySocketPath string
	IdentityStore     identity.Storage

	// ConfigFilePath is the explicit configuration file authority when the
	// daemon started from a file path; empty for stored or stdin starts.
	ConfigFilePath string
	// ReadConfigBytes reads the authoritative stored configuration bytes
	// read-only; nil for explicit file or stdin starts.
	ReadConfigBytes func() ([]byte, error)
	// ConfigDir is the directory passed as cmd.Dir when invoking the staged
	// binary to validate the active configuration.
	ConfigDir string
	// CLIPlugins holds the recorded --plugin names from the daemon command line.
	CLIPlugins []string

	installMethod     string
	installMethodPath string
	installMethodErr  error
}

// statusUnsupported is the FirmwareResult.Status of an operation the active
// backend does not perform. An operator reads it, so both backends spell it
// the same way.
const statusUnsupported = "unsupported"

// FirmwareResult is the structured result for manual firmware operations.
type FirmwareResult struct {
	Backend           BackendName
	Status            string
	Message           string
	DownloadedVersion string
	AppliedVersion    string
}

func (r FirmwareResult) Map() map[string]any {
	data := make(map[string]any)
	if r.Backend != "" {
		data["backend"] = string(r.Backend)
	}
	if r.Status != "" {
		data["status"] = r.Status
	}
	if r.Message != "" {
		data["message"] = r.Message
	}
	if r.DownloadedVersion != "" {
		data["downloaded-version"] = r.DownloadedVersion
	}
	if r.AppliedVersion != "" {
		data["applied-version"] = r.AppliedVersion
	}
	return data
}

func UnsupportedResult(name BackendName) FirmwareResult {
	return FirmwareResult{
		Backend: name,
		Status:  statusUnsupported,
		Message: "updates managed by gokrazy",
	}
}

// UpdateBackend is the single daemon-facing update backend surface.
type UpdateBackend interface {
	Name() BackendName
	Start(context.Context)
	Stop()
	Status() ExtendedUpdateStatus
	Check(context.Context) (ExtendedUpdateStatus, error)
	Download(context.Context) (FirmwareResult, error)
	Apply(context.Context) (FirmwareResult, error)
	Restart() (FirmwareResult, error)
	Rollback() (FirmwareResult, error)
	History() []UpdateEvent
}

type backendFactory func(UpdateCheckConfig, BackendOptions) (UpdateBackend, error)

var factories = map[BackendName]backendFactory{}

func registerBackend(name BackendName, fn backendFactory) {
	if name == "" {
		panic("BUG: system update backend: empty name")
	}
	if fn == nil {
		slog.Error("system update backend registration: nil factory", "backend", string(name))
		panic("BUG: system update backend: nil factory")
	}
	if _, exists := factories[name]; exists {
		slog.Error("system update backend registration: duplicate factory", "backend", string(name))
		panic("BUG: system update backend: duplicate factory")
	}
	factories[name] = fn
}

// Testable seams for locating the running binary and reading its
// <prefix>/share/ze/install-method marker. Only tests reassign these variables.
var (
	resolveRunningBinary = defaultResolveRunningBinary
	resolveInstallMethod = defaultResolveInstallMethod
)

// defaultResolveRunningBinary returns the symlink-resolved path of the running
// executable.
func defaultResolveRunningBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// defaultResolveInstallMethod reads <prefix>/share/ze/install-method beside the
// running binary. When the binary does not sit in a recognized prefix layout or
// no marker file exists, it returns ("", "", nil). An unknown marker value or
// read failure returns the marker path and a non-nil error so callers fail
// closed.
func defaultResolveInstallMethod() (method, markerPath string, err error) {
	binaryPath, err := resolveRunningBinary()
	if err != nil {
		return "", "", err
	}
	prefix, _, ok := installlayout.PrefixFromBinary(binaryPath)
	// refuse-by-default: guards NewBackend -- binaries outside a recognized <prefix>/bin/ze or <prefix>/lib/ze/<release>/ze layout carry no install-method marker
	if !ok {
		return "", "", nil
	}
	markerPath = installlayout.InstallMethodPath(prefix)
	method, err = installlayout.InstallMethod(prefix)
	if err != nil {
		return "", markerPath, err
	}
	if method == "" {
		return "", "", nil
	}
	return method, markerPath, nil
}

// NewBackend selects and constructs the update backend for a platform. On
// gokrazy it selects gokrazy-ab. On Linux and Darwin it probes
// <prefix>/share/ze/install-method and selects package-managed whenever a
// marker is present or unreadable (fail-closed), and ze-self-update otherwise.
func NewBackend(platform host.PlatformType, cfg UpdateCheckConfig, opts BackendOptions) (UpdateBackend, error) {
	name := BackendZeSelfUpdate
	if platform == host.PlatformGokrazy {
		name = BackendGokrazyAB
	} else {
		method, markerPath, err := resolveInstallMethod()
		if err != nil {
			name = BackendPackageManaged
			opts.installMethodPath = markerPath
			opts.installMethodErr = err
		} else if method != "" {
			name = BackendPackageManaged
			opts.installMethod = method
			opts.installMethodPath = markerPath
		}
	}
	factory, ok := factories[name]
	if !ok {
		return nil, errors.New("system update backend not registered: " + string(name))
	}
	return factory(cfg, opts)
}

var (
	activeBackendMu sync.RWMutex
	activeBackend   UpdateBackend
)

// ActiveBackend returns the backend registered by the daemon, or nil.
func ActiveBackend() UpdateBackend {
	activeBackendMu.RLock()
	defer activeBackendMu.RUnlock()
	return activeBackend
}

// SetActiveBackend registers the daemon's update backend for CLI queries.
func SetActiveBackend(backend UpdateBackend) {
	activeBackendMu.Lock()
	activeBackend = backend
	activeBackendMu.Unlock()
}

// ActiveExtendedUpdateStatus returns the extended status from the active backend.
func ActiveExtendedUpdateStatus() ExtendedUpdateStatus {
	backend := ActiveBackend()
	if backend == nil {
		return ExtendedUpdateStatus{Backend: BackendZeSelfUpdate}
	}
	status := backend.Status()
	if status.Backend == "" {
		status.Backend = backend.Name()
	}
	return status
}
