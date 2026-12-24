// Design: docs/architecture/doctor-and-health-checks.md -- the probe of the BMP receiver addresses
// Related: doctor_runtime.go -- the running receiver's own answer under the same code
// Related: receiver.go -- bindReceiverListeners, the bind this probe repeats

package bmp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"syscall"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// bmpReceiverDoctorCheck binds each configured receiver address before a
// daemon runs the configuration. register.go declares it in the DoctorChecks
// field of the plugin registration, and takes the receiver out of the generic
// listener probe with config.RegisterListenerOwnDoctorCheck, so a busy port
// draws one finding.
var bmpReceiverDoctorCheck = registry.DoctorCheckDef{
	Name:         "bgp-bmp-receiver-listen",
	Phase:        rpc.DoctorPhasePostConfig,
	Order:        2212,
	Dependencies: []string{"bmp-receiver"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorBMPReceiverNotListening},
	Check:        checkBMPReceiverListen,
}

// checkBMPReceiverListen reports each configured receiver address that cannot
// be bound.
//
// It says nothing when the daemon checks its own configuration: the daemon
// holds those ports, so each bind would fail on the receiver itself, and
// bgp-bmp-runtime answers from the listeners it holds.
func checkBMPReceiverListen(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.DaemonConfig {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards bmpReceiverDoctorCheck -- the missing-config phase has no tree, so no receiver is configured
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	environment := tree.GetContainer(configRootEnvironment)
	if environment == nil {
		return nil
	}
	receiver := environment.GetContainer(protocolBMP)
	if receiver == nil {
		return nil
	}
	if enabled, _ := receiver.Get("enabled"); enabled != yangTrue {
		return nil
	}

	var findings []rpc.DoctorCheckDiagnostic
	for _, server := range receiver.GetListOrdered("server") {
		ip, _ := server.Value.Get("ip")
		port, _ := server.Value.Get("port")
		endpoint, err := config.CompleteServerEndpoint(receiverListPath, ip, port)
		if err != nil {
			findings = append(findings, unreadableReceiver(server.Key, err))
			continue
		}
		address := net.JoinHostPort(endpoint.Host, endpoint.Port)
		site, err := netip.ParseAddrPort(address)
		if err != nil {
			findings = append(findings, unreadableReceiver(server.Key, err))
			continue
		}
		if err := probeReceiverAddress(address); err != nil {
			findings = append(findings, receiverNotListening(server.Key, site, err))
		}
	}
	return findings
}

// probeReceiverAddress binds address as bindReceiverListeners does and releases
// it at once.
func probeReceiverAddress(address string) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", address)
	if err != nil {
		return err
	}
	return ln.Close()
}

// receiverNotListening is the finding for an address the kernel refused. An
// address in use is a warning, because this probe cannot tell a running Ze that
// serves the same configuration from another program. A permission refusal
// depends on the process that bound, so it names that one.
func receiverNotListening(server string, site netip.AddrPort, err error) rpc.DoctorCheckDiagnostic {
	refusal := network.ListenError(network.ListenSite{
		Network:  "tcp",
		Endpoint: site,
		Owner:    "BMP receiver server " + server,
	}, err)
	severity := diagnostic.SeverityError
	message := textbuf.New().Str(refusal.Problem()).Str(": ").Str(refusal.Why()).Str(": ").Err(err)
	if errors.Is(err, syscall.EADDRINUSE) {
		severity = diagnostic.SeverityWarning
		message.Str(". A running Ze may hold it for this configuration, and then nothing is wrong. Otherwise monitored routers cannot connect to this address")
	} else {
		message.Str("; monitored routers cannot connect to this address")
	}
	if network.IsPortPermissionRefusal(err) {
		message.Str(". The probe measured process ").Int(int64(os.Getpid())).
			Str(" (uid ").Int(int64(os.Getuid())).Str("), not the ze daemon")
	}
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorBMPReceiverNotListening,
		Severity: string(severity),
		Message:  message.String(),
		Fix:      refusal.Fix(),
	}
}

// unreadableReceiver is the finding for an entry that yields no address to
// bind, which the daemon refuses too.
func unreadableReceiver(server string, err error) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorBMPReceiverNotListening,
		Severity: string(diagnostic.SeverityError),
		Message: textbuf.New().Str("BMP receiver server ").Str(server).
			Str(" has no address to listen on: ").Err(err).String(),
		Fix: "ze config validate",
	}
}
