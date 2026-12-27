// Design: docs/architecture/config/environment.md -- one listener resolver for start, reload, and listen variables
// Design: docs/architecture/hub-architecture.md -- management listener resolution and default-listener bind conflicts
// Related: listener_migrate.go -- buildChanges and reloadSSHListener read resolveServiceListeners
// Related: source_access.go -- planWebStartup and planMCPStartup share resolveServiceListeners
// Related: api_infra.go -- planAPIListenersForStart shares resolveServiceListeners
// Related: lg_transport.go -- lgListenerConfigFrom shares resolveServiceListeners

package hub

import (
	"io"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// Management surface names beyond the six listenerMigrator surfaces.
const (
	svcGNMI       = "gnmi"
	svcPrometheus = "prometheus"

	serviceNamePrometheus = "Prometheus exporter"

	// codeDoctorListenVariableIgnored is registered by internal/component/doctor.
	// Emitted when a listen variable is ignored because the service has entries
	// in two or more network instances.
	codeDoctorListenVariableIgnored = "doctor-listen-variable-ignored"

	defaultListenSSH        = "127.0.0.1:2222"
	defaultListenWeb        = "0.0.0.0:3443"
	defaultListenGNMI       = "0.0.0.0:9339"
	defaultListenMCP        = "127.0.0.1:8080"
	defaultListenPrometheus = "127.0.0.1:9273"
)

// listenerResolveInputs carries the CLI flags and boot-time answers that
// resolveServiceListeners combines with a configuration tree and the process
// environment. Start and reload pass the same boot flags so both answer the
// exact same listener set for any tree.
type listenerResolveInputs struct {
	WebEnabled       bool
	WebListenAddr    string
	MCPAddr          string
	EphemeralSSHAddr string
	ExcludedBlocks   map[string]bool
	Logger           *slog.Logger
	// ReadOnly suppresses logs and live doctor diagnostic mutations when
	// evaluating candidate configurations (for example, in the commit lockout
	// guard).
	ReadOnly bool
}

func defaultEndpoint(addr string) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
	if err != nil {
		panic("BUG: hub: default listener endpoint " + addr + ": " + err.Error())
	}
	return ep
}

func endpointWithInstance(instance, addr string) (vrfnet.Endpoint, error) {
	if instance == "" {
		return vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
	}
	if instance == networkinstance.DefaultName {
		return vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
	}
	scope, err := networkinstance.NamedScope(instance)
	if err != nil {
		return vrfnet.Endpoint{}, err
	}
	return vrfnet.NewEndpoint(scope, addr)
}

func (in listenerResolveInputs) log() *slog.Logger {
	if in.Logger != nil {
		return in.Logger
	}
	return slogutil.Logger("daemon.reload")
}

// managementServiceSpec describes how one management service's listeners are
// resolved from a configuration tree, CLI flags, and environment variables.
type managementServiceSpec struct {
	name                  string
	displayName           string
	blockPath             string
	listPath              string
	defaultListen         string
	listenVar             string
	listenVarStarts       bool
	listenVarSingle       bool
	enabledVar            string
	enabledVarDefaultAddr string
	flagStarts            func(listenerResolveInputs) bool
	flagListen            func(listenerResolveInputs) (name, value string)
	ephemeralSSH          bool
}

var (
	extraManagementServicesMu sync.RWMutex
	extraManagementServices   []managementServiceSpec
)

// builtinManagementServices lists every management service Ze resolves
// listeners for, in stable order.
var builtinManagementServices = []managementServiceSpec{
	{
		name:          svcSSH,
		displayName:   serviceNameSSH,
		blockPath:     blockPathSSH,
		listPath:      blockPathSSH + "/server",
		defaultListen: defaultListenSSH,
		ephemeralSSH:  true,
	},
	{
		name:            svcWeb,
		displayName:     serviceNameWeb,
		blockPath:       blockPathWeb,
		listPath:        blockPathWeb + "/server",
		defaultListen:   defaultListenWeb,
		listenVar:       "ze.web.listen",
		listenVarStarts: true,
		enabledVar:      "ze.web.enabled",
		flagStarts:      func(in listenerResolveInputs) bool { return in.WebEnabled },
		flagListen: func(in listenerResolveInputs) (string, string) {
			if in.WebListenAddr != "" {
				return "--web-listen", in.WebListenAddr
			}
			return "", ""
		},
	},
	{
		name:            svcLG,
		displayName:     serviceNameLG,
		blockPath:       blockPathLG,
		listPath:        blockPathLG + "/server",
		defaultListen:   lgDefaultListen,
		listenVar:       "ze.looking-glass.listen",
		listenVarStarts: true,
		enabledVar:      "ze.looking-glass.enabled",
	},
	{
		name:          svcGNMI,
		displayName:   serviceNameGNMI,
		blockPath:     blockPathGNMI,
		listPath:      blockPathGNMI + "/server",
		defaultListen: defaultListenGNMI,
		listenVar:     "ze.gnmi.listen",
		enabledVar:    "ze.gnmi.enabled",
	},
	{
		name:                  svcMCP,
		displayName:           serviceNameMCP,
		blockPath:             blockPathMCP,
		listPath:              blockPathMCP + "/server",
		defaultListen:         defaultListenMCP,
		listenVar:             "ze.mcp.listen",
		listenVarStarts:       true,
		enabledVar:            "ze.mcp.enabled",
		enabledVarDefaultAddr: defaultListenMCP,
		flagListen: func(in listenerResolveInputs) (string, string) {
			if in.MCPAddr != "" {
				return "--mcp", in.MCPAddr
			}
			return "", ""
		},
	},
	{
		name:            svcREST,
		displayName:     serviceNameREST,
		blockPath:       blockPathREST,
		listPath:        blockPathREST + "/server",
		defaultListen:   zeconfig.APIDefaultRESTListen,
		listenVar:       "ze.api-server.rest.listen",
		listenVarSingle: true,
		enabledVar:      "ze.api-server.rest.enabled",
	},
	{
		name:            svcGRPC,
		displayName:     serviceNameGRPC,
		blockPath:       blockPathGRPC,
		listPath:        blockPathGRPC + "/server",
		defaultListen:   zeconfig.APIDefaultGRPCListen,
		listenVar:       "ze.api-server.grpc.listen",
		listenVarSingle: true,
		enabledVar:      "ze.api-server.grpc.enabled",
	},
	{
		name:          svcPrometheus,
		displayName:   serviceNamePrometheus,
		blockPath:     "telemetry/prometheus",
		listPath:      "telemetry/prometheus/server",
		defaultListen: defaultListenPrometheus,
	},
}

// registerManagementServiceSpec registers an additional management service for
// tests and returns a cleanup function that removes it.
func registerManagementServiceSpec(spec managementServiceSpec) func() {
	extraManagementServicesMu.Lock()
	extraManagementServices = append(extraManagementServices, spec)
	extraManagementServicesMu.Unlock()
	return func() {
		extraManagementServicesMu.Lock()
		defer extraManagementServicesMu.Unlock()
		extraManagementServices = slices.DeleteFunc(extraManagementServices, func(s managementServiceSpec) bool {
			return s.name == spec.name
		})
	}
}

func allManagementServiceSpecs() []managementServiceSpec {
	extraManagementServicesMu.RLock()
	defer extraManagementServicesMu.RUnlock()
	out := make([]managementServiceSpec, 0, len(builtinManagementServices)+len(extraManagementServices))
	out = append(out, builtinManagementServices...)
	out = append(out, extraManagementServices...)
	return out
}

func lookupManagementServiceSpec(name string) (managementServiceSpec, bool) {
	for _, spec := range builtinManagementServices {
		if spec.name == name {
			return spec, true
		}
	}
	extraManagementServicesMu.RLock()
	defer extraManagementServicesMu.RUnlock()
	for _, spec := range extraManagementServices {
		if spec.name == name {
			return spec, true
		}
	}
	return managementServiceSpec{}, false
}

// listenVariableIgnored holds active AC-18 doctor warnings keyed by service
// name so `ze show doctor` reports every ignored listen variable.
var listenVariableIgnored struct {
	sync.Mutex
	byService map[string]diagnostic.Diagnostic
}

func resetListenVariableIgnored() {
	listenVariableIgnored.Lock()
	listenVariableIgnored.byService = nil
	listenVariableIgnored.Unlock()
}

func setListenVariableIgnored(service string, diag diagnostic.Diagnostic) {
	listenVariableIgnored.Lock()
	if listenVariableIgnored.byService == nil {
		listenVariableIgnored.byService = make(map[string]diagnostic.Diagnostic)
	}
	listenVariableIgnored.byService[service] = diag
	listenVariableIgnored.Unlock()
}

func clearListenVariableIgnored(service string) {
	listenVariableIgnored.Lock()
	delete(listenVariableIgnored.byService, service)
	listenVariableIgnored.Unlock()
}

func listenVariableIgnoredDiagnostics() []diagnostic.Diagnostic {
	listenVariableIgnored.Lock()
	defer listenVariableIgnored.Unlock()
	if len(listenVariableIgnored.byService) == 0 {
		return nil
	}
	names := make([]string, 0, len(listenVariableIgnored.byService))
	for name := range listenVariableIgnored.byService {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]diagnostic.Diagnostic, 0, len(names))
	for _, name := range names {
		out = append(out, listenVariableIgnored.byService[name])
	}
	return out
}

// resolveAllManagementListeners returns the exact listeners Ze opens for every
// management service under tree and inputs.
func resolveAllManagementListeners(tree *zeconfig.Tree, in listenerResolveInputs) (map[string][]vrfnet.Endpoint, error) {
	specs := allManagementServiceSpecs()
	out := make(map[string][]vrfnet.Endpoint, len(specs))
	for _, spec := range specs {
		eps, err := resolveManagementService(spec, tree, in)
		if err != nil {
			return nil, err
		}
		out[spec.name] = eps
	}
	return out, nil
}

// resolveServiceListeners returns the exact listeners Ze opens for one named
// management service under tree and inputs. An empty slice means the service
// listens nowhere.
func resolveServiceListeners(name string, tree *zeconfig.Tree, in listenerResolveInputs) ([]vrfnet.Endpoint, error) {
	spec, ok := lookupManagementServiceSpec(name)
	// refuse-by-default: guards buildChanges -- an unknown service name has no registered spec and opens no listeners
	if !ok {
		return nil, nil
	}
	return resolveManagementService(spec, tree, in)
}

func resolveManagementService(spec managementServiceSpec, tree *zeconfig.Tree, in listenerResolveInputs) ([]vrfnet.Endpoint, error) {
	if !in.ReadOnly {
		clearListenVariableIgnored(spec.name)
	}
	if in.ExcludedBlocks[spec.blockPath] {
		return nil, nil
	}

	if spec.ephemeralSSH {
		return resolveSSHServiceListeners(tree, in), nil
	}

	container := serviceContainer(tree, spec.blockPath)
	configEnabled := false
	if container != nil {
		if v, ok := container.Get("enabled"); ok && v == "true" {
			configEnabled = true
		}
	}
	explicitEntries := extractExplicitEndpoints(container, spec.listPath)

	// Precedence: CLI listen flag > listen env var > enabled env/flag > config.
	var overrideSource string
	var overrideAddrs []string
	var overrideErr error

	if spec.flagListen != nil {
		if flagName, flagVal := spec.flagListen(in); flagVal != "" {
			overrideSource = flagName
			overrideAddrs = []string{flagVal}
		}
	}

	started := configEnabled
	if spec.flagStarts != nil && spec.flagStarts(in) {
		started = true
	}
	if spec.enabledVar != "" && env.IsEnabled(spec.enabledVar) {
		started = true
	}
	if overrideSource != "" {
		started = true
	}

	if overrideSource == "" && spec.listenVar != "" {
		if raw := env.Get(spec.listenVar); raw != "" {
			if spec.listenVarStarts || started {
				started = true
				overrideSource = spec.listenVar
				overrideAddrs, overrideErr = parseListenOverrideValue(spec, raw)
			}
		}
	}

	if overrideErr != nil {
		return nil, overrideErr
	}

	if overrideSource == "" && spec.enabledVar != "" && spec.enabledVarDefaultAddr != "" && env.IsEnabled(spec.enabledVar) {
		overrideSource = spec.enabledVar
		overrideAddrs = []string{spec.enabledVarDefaultAddr}
		started = true
	}

	if !started {
		return nil, nil
	}

	if overrideSource != "" {
		return applyListenOverride(spec, explicitEntries, overrideSource, overrideAddrs, in)
	}

	if len(explicitEntries) > 0 {
		return explicitEntries, nil
	}

	// If explicit server entries exist in the tree but none were usable (e.g.
	// schema lacked a default), do not substitute the empty-list default.
	if container != nil && len(container.GetListOrdered("server")) > 0 {
		return nil, nil
	}

	return []vrfnet.Endpoint{defaultEndpoint(spec.defaultListen)}, nil
}

func resolveSSHServiceListeners(tree *zeconfig.Tree, in listenerResolveInputs) []vrfnet.Endpoint {
	cfg := infra.ExtractSSHConfig(tree)
	if cfg.HasConfig {
		if len(cfg.Listeners) > 0 {
			return slices.Clone(cfg.Listeners)
		}
		return []vrfnet.Endpoint{defaultEndpoint(defaultListenSSH)}
	}
	if env.Get("ze.ssh.ephemeral") != "" {
		addr := in.EphemeralSSHAddr
		if addr == "" {
			addr = "127.0.0.1:0"
		}
		return []vrfnet.Endpoint{defaultEndpoint(addr)}
	}
	return nil
}

func serviceContainer(tree *zeconfig.Tree, blockPath string) *zeconfig.Tree {
	if tree == nil {
		return nil
	}
	if blockPath == "" {
		return nil
	}
	cur := tree
	for step := range strings.SplitSeq(blockPath, "/") {
		cur = cur.GetContainer(step)
		// refuse-by-default: guards resolveManagementService -- an absent config container means the service block is not present
		if cur == nil {
			return nil
		}
	}
	return cur
}

func extractExplicitEndpoints(container *zeconfig.Tree, listPath string) []vrfnet.Endpoint {
	if container == nil {
		return nil
	}
	if len(container.GetListOrdered("server")) == 0 {
		return nil
	}
	entries := zeconfig.ExtractServerEntries(container, listPath)
	if len(entries) == 0 {
		return nil
	}
	out := make([]vrfnet.Endpoint, 0, len(entries))
	for _, entry := range entries {
		ep, err := entry.Endpoint()
		if err != nil {
			continue
		}
		out = append(out, ep)
	}
	return out
}

func parseListenOverrideValue(spec managementServiceSpec, raw string) ([]string, error) {
	if spec.listenVarSingle {
		host, port, problem := splitListenHostPort(spec.displayName, spec.listenVar, raw, spec.defaultListen)
		if problem != nil {
			return nil, problem
		}
		return []string{net.JoinHostPort(host, port)}, nil
	}
	if spec.name == svcLG {
		parsed, err := zeconfig.ParseCompoundListen(raw)
		if err != nil {
			return nil, zeconfig.LGListenUnreadable(raw, err)
		}
		out := make([]string, 0, len(parsed))
		for _, ep := range parsed {
			out = append(out, ep.String())
		}
		return out, nil
	}
	parsed, err := zeconfig.ParseCompoundListen(raw)
	if err != nil {
		return nil, listenUnreadable(spec.displayName, spec.listenVar, raw, spec.defaultListen, err)
	}
	out := make([]string, 0, len(parsed))
	for _, ep := range parsed {
		out = append(out, ep.String())
	}
	return out, nil
}

// applyListenOverride applies the AC-17 / AC-18 listen-variable rule against
// the service's explicit config entries:
//   - 0 config entries: open the override address(es) in the default instance.
//   - entries in 1 instance: replace address/port and KEEP that instance; refuse
//     a loopback address in a named instance; log one Info line naming what was
//     replaced and the instance.
//   - entries in 2+ instances: ignore the override, keep the config entries,
//     log one Warn under doctor-listen-variable-ignored, and record a doctor
//     warning finding.
func applyListenOverride(spec managementServiceSpec, configEntries []vrfnet.Endpoint, source string, addrs []string, in listenerResolveInputs) ([]vrfnet.Endpoint, error) {
	if len(configEntries) == 0 {
		out := make([]vrfnet.Endpoint, 0, len(addrs))
		for _, addr := range addrs {
			ep, err := endpointWithInstance("", addr)
			if err != nil {
				return nil, err
			}
			out = append(out, ep)
		}
		return out, nil
	}

	instances := distinctInstances(configEntries)
	if len(instances) >= 2 {
		if !in.ReadOnly {
			recordIgnoredListenVariable(spec, source, configEntries, in.log())
		}
		return slices.Clone(configEntries), nil
	}

	instance := instances[0]
	if instance != "" {
		for _, addr := range addrs {
			if network.ListenAddrIsLoopback(addr) {
				return nil, loopbackInNamedInstanceError(spec.displayName, source, addr, instance)
			}
		}
	}

	out := make([]vrfnet.Endpoint, 0, len(addrs))
	for _, addr := range addrs {
		ep, err := endpointWithInstance(instance, addr)
		if err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	if !in.ReadOnly {
		instanceLabel := instance
		if instanceLabel == "" {
			instanceLabel = networkinstance.DefaultName
		}
		in.log().Info("listen variable replaced configured addresses",
			"service", spec.name,
			"variable", source,
			"instance", instanceLabel,
			"replaced", endpointTexts(configEntries),
			"effective", endpointTexts(out),
		)
	}
	return out, nil
}

func distinctInstances(entries []vrfnet.Endpoint) []string {
	var seen []string
	for _, entry := range entries {
		dev := entry.Device()
		if !slices.Contains(seen, dev) {
			seen = append(seen, dev)
		}
	}
	return seen
}

func loopbackInNamedInstanceError(service, source, addr, instance string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(service).Str(" cannot listen on loopback address ").Quoted(addr).
		Str(" in network-instance ").Quoted(instance).
		Str(" from ").Str(source)

	var why textbuf.Buffer
	why.Str("Ze gives network-instance ").Quoted(instance).
		Str(" no loopback address, and ").Str(source).
		Str(" keeps the configured network-instance instead of opening the listener in the default router")

	var fix textbuf.Buffer
	fix.Str("set ").Str(source).Str(" to a non-loopback address (or unset ").Str(source).Str(")")
	return opererr.New(problem.String(), why.String(), fix.String())
}

func recordIgnoredListenVariable(spec managementServiceSpec, source string, entries []vrfnet.Endpoint, log *slog.Logger) {
	entryTexts := endpointTexts(entries)
	var msg textbuf.Buffer
	msg.Str(source).Str(" is ignored for ").Str(spec.displayName).
		Str(" because configured entries span multiple network instances (").
		Str(strings.Join(entryTexts, ", ")).Byte(')')

	var fix textbuf.Buffer
	fix.Str("unset ").Str(source).Str(", or configure ").Str(spec.displayName).Str(" in one network-instance")

	log.Warn(msg.String(),
		"code", codeDoctorListenVariableIgnored,
		"service", spec.name,
		"variable", source,
		"entries", entryTexts,
		"fix", fix.String(),
	)
	setListenVariableIgnored(spec.name, diagnostic.Diagnostic{
		Code:     codeDoctorListenVariableIgnored,
		Severity: diagnostic.SeverityWarning,
		Message:  msg.String(),
		Fix:      fix.String(),
	})
}

// reportStartBindFailure reports a start-time listener bind failure under
// doctor-service-not-started. When the failing service was using the default
// endpoint of an empty server list and another listener in tree holds that
// same address, the report names both listeners, says which address came from
// an empty server list, and gives the fix (AC-25).
func reportStartBindFailure(log *slog.Logger, console io.Writer, serviceName, servicePath string, tree *zeconfig.Tree, bindErr error) {
	problem := defaultListenerConflictProblem(serviceName, servicePath, tree, bindErr)
	if problem == nil {
		problem = opererr.Wrap(bindErr,
			"the "+serviceName+" could not open its listening socket",
			"another process or listener already holds the address, or the address is unavailable",
			"check configured listen addresses with ze config validate or change "+servicePath+" server entries")
	}
	reportServiceNotStarted(log, console, notStarted(serviceName, problem))
}

func defaultListenerConflictProblem(serviceName, servicePath string, tree *zeconfig.Tree, bindErr error) *opererr.Error {
	if tree == nil {
		return nil
	}
	schema, err := zeconfig.YANGSchema()
	// refuse-by-default: guards reportStartBindFailure -- when schema lookup fails, reportStartBindFailure falls back to the generic bind-failure report
	if err != nil {
		return nil
	}
	endpoints := zeconfig.CollectListenersWithDefaults(tree, schema)
	targetService := listenerServiceNameForPath(servicePath)
	if targetService == "" {
		return nil
	}
	var target *zeconfig.ListenerEndpoint
	for i := range endpoints {
		if endpoints[i].Service == targetService && endpoints[i].FromEmptyList {
			target = &endpoints[i]
			break
		}
	}
	if target == nil {
		return nil
	}
	for i := range endpoints {
		other := &endpoints[i]
		if other.Service == target.Service && other.Path == target.Path {
			continue
		}
		if other.Instance != target.Instance {
			continue
		}
		if other.Port != target.Port {
			continue
		}
		targetHost := listenerEndpointHost(target)
		otherHost := listenerEndpointHost(other)
		if !listenerHostsOverlap(targetHost, otherHost) {
			continue
		}
		var problem textbuf.Buffer
		problem.Str(serviceName).Str(" default listener ").Str(net.JoinHostPort(targetHost, strconv.Itoa(int(target.Port)))).
			Str(" (").Str(target.Path).Str(", from an empty server list) conflicts with ").
			Str(other.Path).Str(" (").Str(net.JoinHostPort(otherHost, strconv.Itoa(int(other.Port)))).Byte(')')

		var why textbuf.Buffer
		why.Str("the ").Str(serviceName).
			Str(" has an empty server list so it binds its default address, which ").
			Str(other.Path).Str(" already uses")

		var fix textbuf.Buffer
		fix.Str("configure an explicit server entry under ").Str(servicePath).
			Str(" on another address or port, or move ").Str(other.Path)

		return opererr.Wrap(bindErr, problem.String(), why.String(), fix.String())
	}
	return nil
}

func listenerServiceNameForPath(servicePath string) string {
	switch servicePath {
	case sourcePathSSH:
		return "ssh"
	case sourcePathWeb:
		return "web"
	case sourcePathLG:
		return "looking-glass"
	case sourcePathMCP:
		return "mcp"
	case sourcePathREST:
		return "api-server-rest"
	case sourcePathGRPC:
		return "api-server-grpc"
	case sourcePathGNMI:
		return "gnmi"
	case sourcePathPrometheus:
		return "prometheus"
	default:
		return ""
	}
}

func listenerEndpointHost(ep *zeconfig.ListenerEndpoint) string {
	if ep == nil {
		return "0.0.0.0"
	}
	if ep.IP == nil {
		return "0.0.0.0"
	}
	if ep.IP.IsUnspecified() {
		if ep.IP.To4() == nil {
			return "::"
		}
		return "0.0.0.0"
	}
	return ep.IP.String()
}

func listenerHostsOverlap(a, b string) bool {
	if a == b {
		return true
	}
	if isWildcardV4(a, b) {
		return !strings.Contains(a, ":") && !strings.Contains(b, ":")
	}
	if isWildcardV6(a, b) {
		return strings.Contains(a, ":") && strings.Contains(b, ":")
	}
	return false
}

func isWildcardV4(a, b string) bool {
	if a == "0.0.0.0" {
		return true
	}
	return b == "0.0.0.0"
}

func isWildcardV6(a, b string) bool {
	if a == "::" {
		return true
	}
	return b == "::"
}
