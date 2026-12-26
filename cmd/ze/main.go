// Design: docs/architecture/system-architecture.md -- ze unified entry point
// RFC: standards/rfc/short/rfc5216.md -- EAP-TLS MSK export, which the note below is about
// RFC: standards/rfc/short/rfc9190.md -- EAP-TLS 1.3, the path that needs no opt-in
// RFC: standards/rfc/short/rfc7627.md -- extended master secret, why the export is refused
//
// Single main() for all ze binaries. Build tags control which commands
// register: ze_core (ze, ze-appliance), ze_setup, ze_le (le, which carries
// every harness command as `le test <name>`).
//
// EAP-TLS against a TLS 1.2 peer with no Extended Master Secret: ze is
// FAIL-CLOSED, and the opt-in no longer exists.
//
// RFC 5216 Section 2.3 DEFINES the EAP-TLS MSK as a crypto/tls
// ExportKeyingMaterial result. Go refuses that export on a TLS 1.2 session that
// did not negotiate RFC 7627, so ze cannot authenticate such a peer.
// strongSwan 5.9.14 lands there by DEFAULT, not by limitation: charon ships
// `version_max = 1.2` in /etc/strongswan.d/charon.conf, and its own comment says
// "default to TLS 1.2 until 1.3 is stable for use in EAP". Setting
// `charon.tls.version_max = 1.3` on that same 5.9.14 image reaches an
// established SA, which test/interop-ipsec/scenarios/eap-tls13 proves.
//
// A `go:debug tlsunsafeekm=1` line HERE would once have lifted the refusal, and
// it was written and then removed (Thomas, 2026-08-01). It sets the default for
// every ze binary, so it would weaken the export rule for every user to suit one
// peer version. The GODEBUG name says "unsafe" for a reason: RFC 7627
// Section 6.1 states that an attacker who forces the same master secret on two
// sessions compromises every property that relies on its uniqueness, and names
// the TLS exporter as one of them: it "no longer provides a unique key bound to
// the current session". That exporter is the EAP-TLS MSK.
//
// Go 1.27 then REMOVED the setting (internal/godebugs, table.go, `Removed: 27`),
// which took the environment variable with it. The runtime raises a fatal error
// before main() when a removed key carries its old value, so an operator who now
// sets `tlsunsafeekm` back to its old value stops the daemon rather than reaching
// the peer. Ze therefore tells nobody to set it, here or anywhere else, and it
// does not write the assignment out even to warn about it: a reader can paste a
// string that is on the page (cmd/ze/godebug_guidance_test.go).
//
// An operator who meets such a peer has three answers, and ze names all three in
// the error it logs (internal/core/eap, eapTLS12ExportRefused): move the
// peer to TLS 1.3, add RFC 7627 to its TLS 1.2 stack, or configure another EAP
// method.
//
// TLS 1.3 needs none of this: the export is always available and RFC 9190
// supersedes RFC 5216. Ze implements and prefers that path
// (internal/core/eap, exportEAPTLSMSK selects by negotiated version).

package main

import (
	"os"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/network"
)

var (
	version   = "dev"
	commit    = ""
	buildDate = "unknown"
)

func main() {
	// crashlog.Init points os.Stderr at a pipe that goroutines relay to the real
	// stderr; descriptor 2 itself stays the real stderr, so the runtime's own
	// panic trace always reaches it. What Go code wrote to os.Stderr may still
	// sit in the pipe or the relay queue when the process ends. A deferred
	// flush runs while a panic unwinds, puts os.Stderr back and drains that
	// backlog, so those lines are not lost.
	//
	// The call below it is still owed: os.Exit runs no deferred function, so the
	// ordinary path flushes for itself. Flush acts once, so the pair is safe.
	defer flushCrashlog()

	// Go has run every package initializer, and so every plugin's register.go
	// init(), before main. Nothing registers after this point: a later
	// registering call is refused (registry.Seal), so the binary carries
	// exactly what the source declares.
	registry.Seal()

	// Every HTTPS client with no transport of its own uses the default one. It
	// is changed here because net/http reads it without a lock: no goroutine
	// that sends a request exists yet.
	certpath.EnforceDefaultTransport()

	// Every name lookup goes through Ze's own DNS client, never /etc/resolv.conf.
	// Installed here beside certpath.EnforceDefaultTransport while the process is
	// still single-threaded: http.DefaultTransport and net.DefaultResolver are
	// replaced before any goroutine can dial or resolve.
	network.EnforceNoResolvConf()

	code := dispatchMain(os.Args[1:])
	flushCrashlog()
	// gocritic's exitAfterDefer names the shape above, and it is the intended
	// one: the defer exists for the PANIC path, which os.Exit never reaches.
	os.Exit(code) //nolint:gocritic // exitAfterDefer: the flush on the line above serves this path
}
