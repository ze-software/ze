// Design: docs/architecture/config/environment.md -- one listener resolver for start, reload, doctor, and listen variables
// Design: docs/architecture/hub-architecture.md -- management listener resolution and default-listener bind conflicts
// Related: internal/component/config/mgmt_listener_resolve.go -- single authoritative management listener resolver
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
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// Management surface names beyond the six listenerMigrator surfaces.
const (
	svcGNMI       = zeconfig.MgmtServiceGNMI
	svcPrometheus = zeconfig.MgmtServicePrometheus

	serviceNamePrometheus = "Prometheus exporter"

	// codeDoctorListenVariableIgnored is registered by internal/component/doctor.
	// Emitted when a listen variable is ignored because the service has entries
	// in two or more network instances.
	codeDoctorListenVariableIgnored = zeconfig.CodeDoctorListenVariableIgnored

	defaultListenSSH        = zeconfig.DefaultListenSSH
	defaultListenWeb        = zeconfig.DefaultListenWeb
	defaultListenGNMI       = zeconfig.DefaultListenGNMI
	defaultListenMCP        = zeconfig.DefaultListenMCP
	defaultListenPrometheus = zeconfig.DefaultListenPrometheus
)

// listenerResolveInputs aliases config.ManagementListenerResolveInputs so the
// hub and ze doctor share one input contract and one resolver function.
type listenerResolveInputs = zeconfig.ManagementListenerResolveInputs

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

// managementServiceSpec describes a test-registered management service adapted
// onto config.ManagementServiceSpec.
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

// registerManagementServiceSpec registers an additional management service for
// tests in the shared config resolver and returns a cleanup function.
func registerManagementServiceSpec(spec managementServiceSpec) func() {
	return zeconfig.RegisterManagementServiceSpec(zeconfig.ManagementServiceSpec{
		Name:                  spec.name,
		DisplayName:           spec.displayName,
		BlockPath:             spec.blockPath,
		ListPath:              spec.listPath,
		DefaultListen:         spec.defaultListen,
		ListenVar:             spec.listenVar,
		ListenVarStarts:       spec.listenVarStarts,
		ListenVarSingle:       spec.listenVarSingle,
		EnabledVar:            spec.enabledVar,
		EnabledVarDefaultAddr: spec.enabledVarDefaultAddr,
		FlagStarts:            spec.flagStarts,
		FlagListen:            spec.flagListen,
		EphemeralSSH:          spec.ephemeralSSH,
	})
}

// listenVariableIgnored holds active AC-18 doctor warnings keyed by service
// name so hub-services-not-started reports ignored listen variables even when
// no config tree loaded in doctor.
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
// management service under tree and inputs via the shared config resolver.
func resolveAllManagementListeners(tree *zeconfig.Tree, in listenerResolveInputs) (map[string][]vrfnet.Endpoint, error) {
	resolved, err := zeconfig.ResolveAllManagementListeners(tree, in)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]vrfnet.Endpoint, len(resolved))
	for name, res := range resolved {
		if !in.ReadOnly {
			syncIgnoredListenVariable(name, res.Ignored)
		}
		out[name] = res.Endpoints
	}
	return out, nil
}

// resolveServiceListeners returns the exact listeners Ze opens for one named
// management service under tree and inputs via the shared config resolver. An
// empty slice means the service listens nowhere.
func resolveServiceListeners(name string, tree *zeconfig.Tree, in listenerResolveInputs) ([]vrfnet.Endpoint, error) {
	res, err := zeconfig.ResolveManagementServiceListeners(name, tree, in)
	if err != nil {
		if !in.ReadOnly {
			clearListenVariableIgnored(name)
		}
		return nil, err
	}
	if !in.ReadOnly {
		syncIgnoredListenVariable(name, res.Ignored)
	}
	return res.Endpoints, nil
}

func syncIgnoredListenVariable(service string, ignored *zeconfig.IgnoredListenVariable) {
	if ignored == nil {
		clearListenVariableIgnored(service)
		return
	}
	setListenVariableIgnored(service, ignored.Diagnostic())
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
		return nil //nolint:nilerr // schema lookup failure falls back to generic bind-failure report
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
