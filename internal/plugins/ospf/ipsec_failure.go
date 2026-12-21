// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- an interface that cannot be protected stays down
// Related: ipsec_install.go -- secure, which refuses the interface and reports it here
// Related: issues.go -- issueQueue, the queue every report takes
// RFC: standards/rfc/short/rfc4552.md -- Section 3, unprotected OSPFv3 packets are discarded

package ospf

import (
	"context"
	"errors"
	"log/slog"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/opererr"
)

// codeOSPFv3IPsecInterfaceDown is the warning raised while OSPFv3 stays down on an
// interface because its IPsec could not be set up. It is cleared once the interface opens
// or its ipsec block is gone.
const codeOSPFv3IPsecInterfaceDown = "doctor-ospfv3-ipsec-interface-down"

var (
	errIPsecNoLinkLocal = errors.New("the interface has no IPv6 link-local address")
	errIPsecXFRMDevice  = errors.New("it is an XFRM interface, and the kernel does not apply the IPsec of OSPFv3 on one; " +
		"the tunnel's own IPsec already protects what goes through it")
)

// interfaceDown answers the error that keeps the interface closed. It logs and raises the
// same problem once: the transport's rescan calls secure again every 30 seconds, and a
// retry that fails the same way tells the operator nothing new. The caller holds i.mu.
func (i *ipsecInstaller) interfaceDown(name string, cause error) error {
	fix := "ze doctor"
	if errors.Is(cause, errIPsecXFRMDevice) {
		fix = "delete ospf address-family ipv6 interfaces interface " + name + " ipsec"
	}
	issue := opererr.Wrap(cause, "OSPFv3 stays down on interface "+name+", because its IPsec could not be set up",
		"the interface has an ipsec block, and without IPsec it would accept OSPF packets that no neighbor protected; "+
			"Ze tries again every 30 seconds, and the cause is",
		fix)
	text := issue.Error()
	if i.failed[name] == text {
		return issue
	}
	i.failed[name] = text
	subject := i.failureSubject(name)
	reportErr := issueQueue.Load().RaiseWarning(codeOSPFv3IPsecInterfaceDown, subject,
		issue.Problem()+": "+cause.Error(), issue.Fix(), ipsecInterfaceDownReportFailed(i.log, subject))
	i.log.LogAttrs(context.Background(), slog.LevelError, issue.Problem(),
		issue.LogAttrs(slog.String("code", codeOSPFv3IPsecInterfaceDown), slog.String("interface", name),
			slog.String("address-family", i.family), issuequeue.Outcome(reportErr))...)
	return issue
}

// clearFailure takes back what interfaceDown reported, if anything. The caller holds i.mu.
func (i *ipsecInstaller) clearFailure(name string) {
	if _, reported := i.failed[name]; !reported {
		return
	}
	delete(i.failed, name)
	subject := i.failureSubject(name)
	failed := ipsecInterfaceDownReportFailed(i.log, subject)
	if err := issueQueue.Load().ClearWarning(codeOSPFv3IPsecInterfaceDown, subject, failed); err != nil {
		failed(err)
	}
}

// failureSubject names the interface and the OSPFv3 instance, because two instances on one
// interface open and fail separately.
func (i *ipsecInstaller) failureSubject(name string) string {
	return name + " address-family " + i.family
}

// ipsecInterfaceDownReportFailed is the failed callback of a codeOSPFv3IPsecInterfaceDown
// raise or clear: the daemon did not take it, so ze doctor can be wrong about the
// interface, and only the log lines hold it.
func ipsecInterfaceDownReportFailed(log *slog.Logger, subject string) func(error) {
	return func(err error) {
		log.Warn("ospf could not tell the daemon whether IPsec keeps an interface down, so ze doctor can be wrong about it",
			"code", codeOSPFv3IPsecInterfaceDown, "subject", subject, "error", err,
			"fix", "ze show log recent | limit component ospf")
	}
}
