// Design: docs/features/ai-first.md — system readiness checks for agent tooling
// Related: doctor_checks.go — the registration the runner reaches checkListeners through
// Related: checks_helpers.go — shared config-tree navigation helpers
// Related: checks_listener_image.go — the endpoints of a server that names its interfaces, one for each
// Related: probe_device_linux.go — the probe of a UDP socket bound to a device
// Related: probe_instance.go — the probe of a listener in a network instance

// Listener readiness checks: collect every configured listen endpoint
// (schema-discovered plus protocol-specific extractors) and probe that the
// address/port can be bound. The DHCP listen-interface check that sat here is
// owned by internal/plugins/dhcpserver and reaches the runner through the
// doctor check registry.
//
// The codes a probe failure carries are a closed set spelled in this file: one
// for every schema-discovered service, and one per protocol extractor below.
// A listener set the schema cannot derive is reported under its own code,
// doctor-listener-set-unknown, by listenerSetUnknown.
// The listener registry (config.DiscoverListenerServices and the registered
// defaults) carries no code of its own, which is why the registration in
// doctor_checks.go names these constants rather than deriving them.

package doctor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorListenerFailEnv forces selected listener codes to fail in tests.
const doctorListenerFailEnv = "ze.test.doctor.listener-fail-code"

var _ = env.MustRegister(env.EnvEntry{
	Key:         doctorListenerFailEnv,
	Type:        envTypeString,
	Description: "Force selected doctor listener codes to fail (test infrastructure)",
	Private:     true,
})

type serviceListener struct {
	service  string
	network  string
	host     string
	port     string
	code     string
	severity diagnostic.Severity
	// device is the kernel device that the service binds its socket to, and
	// empty when it binds none. On UDP it is an interface, which the service
	// names in place of an address. On TCP it is the VRF device of the network
	// instance that the listener entry names. The probe then binds the device
	// too.
	device string
	// freebind is set for a service that binds with IP_FREEBIND
	// (config.RegisterListenerFreebind): on Linux its address may be absent
	// from the host and still bind, so probeListener binds it with
	// IP_FREEBIND too. Off Linux neither sets the option, and the probe
	// reports an absent address as the service's bind would fail on it.
	freebind bool
	// ownCheck is set for a service whose own doctor check probes its
	// endpoints (config.RegisterListenerOwnDoctorCheck). checkListeners leaves
	// it to that check.
	ownCheck bool
	// setting is the configuration path of the setting that gave host, as the
	// operator types it after `set`, and remote is the address of the far end.
	// Both are empty when no single setting corrects the address
	// (dedupeListeners) or the service names none.
	setting string
	remote  string
	// addressComing says that duplicate address detection still runs on host, and
	// addressConfigured that the interface configuration has it. Either way host is
	// right, although nothing can listen on it now.
	addressComing     bool
	addressConfigured bool
}

var listenerProbe = probeListener

// listenerSchema loads the schema the listener set is derived from. It is a
// variable so a test can make the schema fail to load, or declare no service,
// which a compiled-in schema does not do on its own.
var listenerSchema = config.YANGSchema

var registerListenerDefaultsOnce sync.Once

// collectSchemaListeners returns one probe per endpoint the schema-declared
// ze:listener services bind for this config. When the schema cannot be loaded
// it returns an error and no listeners: there is no other source of the
// listener set, and a guessed list would report the services it misses as
// checked. A schema that loaded and declares no ze:listener service is an
// answer, not a failure: a build whose linked modules carry none has no
// schema-derived listener to probe.
func collectSchemaListeners(tree *config.Tree) ([]serviceListener, error) {
	listeners, _, err := collectSchemaListenersWithFindings(tree, false)
	return listeners, err
}

// collectSchemaListenersWithFindings resolves schema-declared listeners using
// the shared management listener resolver (config.ResolveManagementServiceListeners)
// for management services and config.CollectListenersWithDefaults for all other
// ze:listener services, returning any AC-17 / AC-18 diagnostics produced during
// management listener resolution.
func collectSchemaListenersWithFindings(tree *config.Tree, daemonConfig bool) ([]serviceListener, []diagnostic.Diagnostic, error) {
	schema, err := listenerSchema()
	if err != nil {
		return nil, nil, fmt.Errorf("cannot load the YANG schema: %w", err)
	}
	registerListenerDefaultsOnce.Do(config.RegisterBuiltinListenerDefaults)

	discovered := config.DiscoverListenerServices(schema)
	schemaServices := make(map[string]config.ListenerService, len(discovered))
	for _, svc := range discovered {
		schemaServices[svc.Name] = svc
	}

	effectiveTree := tree
	if tree != nil && len(discovered) > 0 {
		effectiveTree = tree.Clone()
		config.ApplyConfigPathOverridesReadOnly(effectiveTree, schema)
	}

	endpoints := config.CollectListenersWithDefaults(effectiveTree, schema)
	listeners := make([]serviceListener, 0, len(endpoints))
	for _, ep := range endpoints {
		if config.IsManagementListenerSchemaService(ep.Service) {
			continue
		}
		l := serviceListener{
			service:  ep.Service,
			network:  ep.Protocol,
			host:     ep.IP.String(),
			port:     textbuf.StringUint16(ep.Port),
			code:     codeDoctorListenUnavailable,
			severity: diagnostic.SeverityWarning,
			device:   ep.Device(),
			freebind: ep.Freebind,
			ownCheck: ep.OwnDoctorCheck,
		}
		listeners = append(listeners, l)
	}

	inputs := config.ManagementListenerResolveInputs{ReadOnly: true}
	if daemonConfig {
		inputs = config.DaemonManagementResolveInputs()
		inputs.ReadOnly = true
	}

	var diags []diagnostic.Diagnostic
	specs := config.ManagementServiceSpecs()
	for i := range specs {
		spec := &specs[i]
		if _, inSchema := schemaServices[spec.SchemaServiceName]; !inSchema {
			continue
		}
		res, resolveErr := config.ResolveManagementServiceListeners(spec.Name, effectiveTree, inputs)
		if resolveErr != nil {
			diags = append(diags, managementResolveFinding(spec.DisplayName, resolveErr))
			continue
		}
		if res.Ignored != nil && !daemonConfig {
			diags = append(diags, res.Ignored.Diagnostic())
		}
		for _, ep := range res.Endpoints {
			host, port, splitErr := net.SplitHostPort(ep.Address())
			if splitErr != nil {
				continue
			}
			listeners = append(listeners, serviceListener{
				service:  spec.SchemaServiceName,
				network:  "tcp",
				host:     host,
				port:     port,
				code:     codeDoctorListenUnavailable,
				severity: diagnostic.SeverityWarning,
				device:   ep.Device(),
			})
		}
	}
	return listeners, diags, nil
}

func managementResolveFinding(displayName string, err error) diagnostic.Diagnostic {
	if oe, ok := errors.AsType[*opererr.Error](err); ok {
		var tb textbuf.Buffer
		tb.Str(oe.Problem()).Str(": ").Str(oe.Why())
		return diagnostic.Diagnostic{
			Code:     codeDoctorListenUnavailable,
			Severity: diagnostic.SeverityError,
			Message:  tb.String(),
			Fix:      oe.Fix(),
		}
	}
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     codeDoctorListenUnavailable,
		Severity: diagnostic.SeverityError,
		Message:  tb.Str(displayName).Str(": ").Err(err).String(),
		Fix:      "ze config validate",
	}
}

// collectAllListeners returns every endpoint ze doctor probes for a config: the
// schema-discovered ze:listener services, plus the protocol listeners that have
// no schema entry and come from the extractors below.
//
// The error reports that the schema-discovered half could not be derived (see
// collectSchemaListeners). The extractor half does not depend on the schema, so
// it is returned either way and the caller still probes it.
//
// The findings name each configured interface that gives no endpoint to probe
// and any management listen-variable findings (AC-17 / AC-18).
//
// Separated from checkListeners so the set can be inspected without binding
// sockets. The dependency inventory (doctor_test.go) reads it to prove each row
// it claims is produced by live code.
func collectAllListeners(tree *config.Tree) ([]serviceListener, []diagnostic.Diagnostic, error) {
	return collectAllListenersWithFindings(tree, false)
}

func collectAllListenersWithFindings(tree *config.Tree, daemonConfig bool) ([]serviceListener, []diagnostic.Diagnostic, error) {
	listeners, resolveDiags, schemaErr := collectSchemaListenersWithFindings(tree, daemonConfig)
	listeners = append(listeners, extractBGPListeners(tree)...)
	listeners = append(listeners, extractBFDListeners(tree)...)
	listeners = append(listeners, extractIPsecListeners(tree)...)
	bootFiles, unresolved := tftpListeners(tree)
	listeners = append(listeners, bootFiles...)
	images, unresolvedImages := imageListeners(tree)
	listeners = append(listeners, images...)
	findings := make([]diagnostic.Diagnostic, 0, len(resolveDiags)+len(unresolved)+len(unresolvedImages))
	findings = append(findings, resolveDiags...)
	findings = append(findings, unresolved...)
	findings = append(findings, unresolvedImages...)
	listeners = append(listeners, extractNTPListeners(tree)...)
	return dedupeListeners(listeners), findings, schemaErr
}

func checkListeners(tree *config.Tree, daemonConfig bool) []diagnostic.Diagnostic {
	var tb textbuf.Buffer
	var diags []diagnostic.Diagnostic

	listeners, unresolved, schemaErr := collectAllListenersWithFindings(tree, daemonConfig)
	if schemaErr != nil {
		diags = append(diags, listenerSetUnknown(schemaErr))
	}
	diags = append(diags, unresolved...)
	for i := range listeners {
		l := &listeners[i]
		if l.ownCheck {
			continue
		}
		err := listenerProbe(*l)
		if err == nil {
			continue
		}
		// The daemon's own serving endpoints refuse a second bind. When
		// checking its config, let the service report its own bind failures.
		if daemonConfig && errors.Is(err, syscall.EADDRINUSE) {
			continue
		}
		if errors.Is(err, syscall.EADDRNOTAVAIL) {
			l.addressComing, l.addressConfigured = addressExpected(tree, l)
		}
		diags = append(diags, listenerProbeFinding(&tb, *l, err))
	}

	return diags
}

// addressExpected reports whether duplicate address detection still runs on the
// address l listens on, and whether the interface configuration of tree gives an
// interface that address, both in the network instance of l. Doctor MUST NOT propose
// another address then: before the first start, no configured address is in place.
//
// A configuration this cannot read answers configured: doctor then proposes nothing,
// and the check of that part of the configuration says what is wrong with it.
func addressExpected(tree *config.Tree, l *serviceListener) (coming, configured bool) {
	address, err := netip.ParseAddr(l.host)
	if err != nil {
		return false, false
	}
	instance := networkinstance.DefaultName
	if l.device != "" && l.network != listenerNetworkUDP {
		instance = l.device
	}
	if detecting, err := network.AddressInDetectionInInstance(instance, address); err == nil && detecting {
		return true, false
	}
	root := tree.ToPluginMap()
	instances, err := networkinstance.ParseMap(root)
	// refuse-by-default: guards listenerProbeFinding -- an unread configuration proposes no address
	if err != nil {
		return false, true
	}
	kinds, err := config.ListsUnder("interface")
	// refuse-by-default: guards listenerProbeFinding -- an unread configuration proposes no address
	if err != nil {
		return false, true
	}
	return false, len(networkinstance.AddressesOf(instance, instances, root, kinds).Holders(address)) > 0
}

// listenerProbeFinding is the finding for an endpoint the probe could not
// bind. It carries the refusal the daemon reports for the same bind
// (network.ListenError, which the BGP listener also answers), so ze doctor
// and the daemon name the same cause and fix: CAP_NET_BIND_SERVICE and its
// remedy for a privileged port, the holder of a port in use, the addresses the
// router has for an address no interface holds.
//
// A permission refusal depends on the privileges of the process that bound,
// and the probe runs in whichever process answers the doctor request: the
// daemon, or the operator's own ze doctor when no daemon answered. The finding
// names the process it measured rather than claiming the daemon's answer.
func listenerProbeFinding(tb *textbuf.Buffer, l serviceListener, err error) diagnostic.Diagnostic {
	address := listenerAddress(l)
	endpoint, parseErr := netip.ParseAddrPort(address)
	if parseErr != nil {
		// Every listener comes from a validated address leaf or a literal
		// wildcard, so this is a collector defect: the finding says the
		// probe's answer and that the address did not read back.
		return diagnostic.Diagnostic{
			Code:     l.code,
			Severity: l.severity,
			Message: tb.Reset().Str(l.service).Str(": cannot bind ").Str(l.network).Byte(' ').Str(address).Str(": ").Err(err).
				Str(", and doctor cannot read that address and port back: ").Err(parseErr).String(),
			Fix: "ze config validate",
		}
	}
	site := network.ListenSite{Network: l.network, Endpoint: endpoint, Owner: l.service, AddressSetting: l.setting, AddressComing: l.addressComing, AddressConfigured: l.addressConfigured}
	if l.device != "" {
		place := " on device "
		if l.network != listenerNetworkUDP {
			place = " in network instance "
			site.Instance = l.device // the VRF device has the name of its instance
		}
		site.Owner = tb.Reset().Str(l.service).Str(place).Str(l.device).String()
	}
	if remote, remoteErr := netip.ParseAddr(l.remote); remoteErr == nil {
		// A peer with no address of its own (a range, or none yet) leaves Remote
		// unset, and the refusal then proposes no address.
		site.Remote = remote
	}
	refusal := network.ListenError(site, err)
	tb.Reset().Str(refusal.Problem()).Str(": ").Str(refusal.Why()).Str(": ").Err(err)
	if network.IsPortPermissionRefusal(err) {
		tb.Str(". The probe measured process ").Int(int64(os.Getpid())).Str(" (uid ").Int(int64(os.Getuid())).
			Str("), which is the ze daemon only when the daemon answered this doctor request")
	}
	return diagnostic.Diagnostic{
		Code:     l.code,
		Severity: l.severity,
		Message:  tb.String(),
		Fix:      refusal.Fix(),
	}
}

// listenerSetUnknown is the finding for a listener set doctor cannot derive. It
// says which listeners went unchecked, why, and what fixes it, because the
// operator reading it did not choose the build that caused it.
func listenerSetUnknown(cause error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     codeDoctorListenerSetUnknown,
		Fix:      fixRerunDoctor,
		Severity: diagnostic.SeverityError,
		Message: tb.Str("listeners: cannot work out which listen addresses to check: ").Err(cause).
			Str(". No web, SSH, gNMI, API or other schema-declared listener was checked. ").
			Str("The YANG schema is built into ze, so this ze binary is incomplete. ").
			Str("Install a complete ze build, then run: ze doctor").String(),
	}
}

const listenerNetworkUDP = "udp"

func tcpListener(service, host, port, code string) serviceListener {
	return serviceListener{service: service, network: "tcp", host: host, port: port, code: code, severity: diagnostic.SeverityWarning}
}

func udpListener(service, port, code string) serviceListener {
	return serviceListener{service: service, network: listenerNetworkUDP, host: "0.0.0.0", port: port, code: code, severity: diagnostic.SeverityWarning}
}

func probeListener(l serviceListener) error {
	if forcedDoctorCode(l.code, env.Get(doctorListenerFailEnv)) {
		return errors.New("forced listener failure")
	}

	addr := listenerAddress(l)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if l.device == "" {
		return bindProbe(ctx, l.network, addr, l.freebind)
	}
	if l.network == listenerNetworkUDP {
		return bindDeviceProbe(ctx, addr, l.device)
	}
	return bindInstanceProbe(ctx, l.network, addr, l.device)
}

// bindProbe binds addr on network and releases it at once. A freebind
// service is probed with IP_FREEBIND set, as the service binds: an address
// the host does not hold yet then binds, and a port another socket holds
// still fails with EADDRINUSE. Probing it plainly and forgiving
// EADDRNOTAVAIL would hide that conflict, because Linux checks the address
// before the port.
func bindProbe(ctx context.Context, network, addr string, freebind bool) error {
	lc := dnsserver.ListenConfig(freebind)
	if network == listenerNetworkUDP {
		pc, err := lc.ListenPacket(ctx, network, addr)
		if err != nil {
			return err
		}
		return pc.Close()
	}

	ln, err := lc.Listen(ctx, network, addr)
	if err != nil {
		return err
	}
	return ln.Close()
}

func listenerAddress(l serviceListener) string {
	return net.JoinHostPort(l.host, l.port)
}

// dedupeListeners keeps one entry for each endpoint of a service. An endpoint
// that several peers ask for keeps no setting: correcting one peer leaves the
// others, so the finding names no single command for it.
func dedupeListeners(listeners []serviceListener) []serviceListener {
	var tb textbuf.Buffer
	seen := make(map[string]int, len(listeners))
	result := make([]serviceListener, 0, len(listeners))
	for i := range listeners {
		l := listeners[i]
		if l.code == "" {
			l.code = codeDoctorListenUnavailable
		}
		if l.severity == "" {
			l.severity = diagnostic.SeverityWarning
		}
		key := tb.Reset().Str(l.service).Byte(0).Str(l.network).Byte(0).Str(l.host).Byte(0).Str(l.port).Byte(0).Str(l.code).
			Byte(0).Str(l.device).String()
		if at, found := seen[key]; found {
			if result[at].setting != l.setting {
				result[at].setting = ""
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, l)
	}
	return result
}

func extractBGPListeners(tree *config.Tree) []serviceListener {
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}

	var listeners []serviceListener
	for _, block := range blocks {
		for _, p := range block.Tree.GetListOrdered("peer") {
			listeners = appendBGPListener(listeners, block, block.OperatorPath+" peer "+p.Key, nil, p.Value)
		}
		for _, g := range block.Tree.GetListOrdered("group") {
			group := block.OperatorPath + " group " + g.Key
			if remoteIP, _ := nestedValue(g.Value, "connection", "remote", "ip"); remoteIP == "dynamic" {
				listeners = appendBGPListener(listeners, block, group, nil, g.Value)
			}
			for _, p := range g.Value.GetListOrdered("peer") {
				listeners = appendBGPListener(listeners, block, group+" peer "+p.Key, g.Value, p.Value)
			}
		}
	}
	return listeners
}

// appendBGPListener appends the listener that node, the peer or group at path of
// block, asks for. A peer of a group also reads what parent, the group, sets.
func appendBGPListener(listeners []serviceListener, block config.BGPBlock, path string, parent, node *config.Tree) []serviceListener {
	if accept, ok := inheritedValue(parent, node, "connection", "local", "accept"); ok && accept == "false" {
		return listeners
	}

	host, ok := inheritedValue(parent, node, "connection", "local", "ip")
	if !ok || host == "" || host == "auto" {
		return listeners
	}

	port, _ := inheritedValue(parent, node, "connection", "local", "port")
	if port == "" {
		port, _ = inheritedValue(parent, node, "connection", "remote", "port")
	}
	if port == "" {
		port = "179"
	}

	l := tcpListener("bgp", host, port, diagnostic.CodeDoctorBGPListen)
	l.device = block.Instance
	l.setting = path + " connection local ip"
	l.remote, _ = inheritedValue(parent, node, "connection", "remote", "ip")
	return append(listeners, l)
}

func extractBFDListeners(tree *config.Tree) []serviceListener {
	bfd := tree.GetContainer("bfd")
	if !configEnabled(bfd, true) {
		return nil
	}
	return []serviceListener{udpListener("bfd", "3784", codeDoctorBFDPort)}
}

func extractIPsecListeners(tree *config.Tree) []serviceListener {
	// One predicate, three readers (owner decision 6, 2026-08-14). An empty
	// `vpn { ipsec { } }` describes no tunnel, so ze binds neither UDP port for
	// it and doctor probes neither.
	if !kernelcap.IPsecInUse(tree) {
		return nil
	}
	return []serviceListener{
		udpListener("ipsec", "500", codeDoctorIPsecListen),
		udpListener("ipsec", "4500", codeDoctorIPsecListen),
	}
}

// tftpListeners returns one endpoint for each listen-interface of an enabled
// TFTP server: port 69 on the kernel device, which is what the server binds. It
// binds no address, so a device that holds only IPv6 addresses, or none yet, is
// an endpoint like any other, and only a device this host does not have gives a
// finding.
func tftpListeners(tree *config.Tree) ([]serviceListener, []diagnostic.Diagnostic) {
	return namedInterfaceListeners(tree, interfaceServer{
		block:   "tftp-server",
		subject: "the TFTP server",
		code:    codeDoctorTFTPListen,
		advice: "Clients on that network cannot fetch a boot file. " +
			"Create the interface, or name another interface in its place",
		endpoint: func(_ *config.Tree, device string) (serviceListener, error) {
			_, err := imageDeviceIPv4(device)
			if err != nil && !errors.Is(err, errNoIPv4Address) {
				return serviceListener{}, err
			}
			l := udpListener("tftp", "69", codeDoctorTFTPListen)
			l.device = device
			return l, nil
		},
	})
}

func extractNTPListeners(tree *config.Tree) []serviceListener {
	ntp := getContainerPath(tree, "environment", "ntp")
	if !configEnabled(ntp, false) {
		return nil
	}
	return []serviceListener{udpListener("ntp", "123", codeDoctorNTPListen)}
}

func forcedDoctorCode(code, configured string) bool {
	if configured == "" {
		return false
	}
	for item := range strings.SplitSeq(configured, ",") {
		if strings.TrimSpace(item) == code {
			return true
		}
	}
	return false
}
