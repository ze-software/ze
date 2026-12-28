// Design: docs/architecture/cli/plugin-modes.md -- native installation owners.

package install

// NativeService is the service owner's contribution to native installation.
// Preflight MUST finish before Stop or service changes. Stop MUST finish
// before Install; Uninstall MUST run only when the service is stopped.
// Callers MUST release storage maintenance locks before Install takes ownership.
// Running reports whether ze.service is currently active. ActiveExecutable
// returns the resolved executable path of ze.service's main process, or empty
// when the service is inactive. Preflight answers an *OtherInstallationError when
// the unit starts the Ze of another prefix.
type NativeService interface {
	Available() (bool, error)
	Preflight(binary, configDir string) error
	Stop(binary, configDir string) (StoppedService, error)
	Uninstall(binary, configDir string) int
	PurgeAccount() int
	Running() (bool, error)
	ActiveExecutable() (string, error)

	// UnitStarting answers the path of the unit file on disk that starts the
	// installation of the launcher binary, or "" when no unit does. It reads
	// files alone, so it also answers where no service manager runs.
	UnitStarting(binary string) (string, error)
}

// OtherInstallationError reports that the service on this host belongs to the Ze
// installed under another prefix. The operation that met it knows which command
// leaves that service alone, so it adds the fix.
type OtherInstallationError struct {
	Unit    string // The unit file systemd would load.
	Program string // What that unit starts.
	Binary  string // The launcher the operation is for.
}

func (e *OtherInstallationError) Error() string {
	return "the service unit " + e.Unit + " starts " + e.Program + ", not " + e.Binary
}

// StoppedService retains the prior service state across a binary replacement.
// Install MUST preserve a previously inactive unit. Restore MUST resume only a
// service this stop operation found active, after the prior binary is restored.
type StoppedService interface {
	Install() int
	Restore() error
}

var nativeOwners struct {
	bootstrap func(string) int
	service   NativeService
}

// RegisterBootstrap declares the initializer. Registration MUST precede lookup.
func RegisterBootstrap(handler func(string) int) {
	if handler == nil {
		panic("BUG: nil native bootstrap")
	}
	if nativeOwners.bootstrap != nil {
		panic("BUG: duplicate native bootstrap")
	}
	nativeOwners.bootstrap = handler
}

// Bootstrap answers the registered initializer, or false when it is compiled out.
func Bootstrap() (func(string) int, bool) {
	return nativeOwners.bootstrap, nativeOwners.bootstrap != nil
}

// RegisterService declares the native service owner before command dispatch.
func RegisterService(service NativeService) {
	if service == nil {
		panic("BUG: nil native service")
	}
	if nativeOwners.service != nil {
		panic("BUG: duplicate native service")
	}
	nativeOwners.service = service
}

// Service answers the registered service owner, or false without one linked.
func Service() (NativeService, bool) {
	return nativeOwners.service, nativeOwners.service != nil
}
