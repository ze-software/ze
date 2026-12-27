// Design: docs/architecture/config/environment.md -- one listener resolver for start, reload, doctor, and listen variables
// Design: docs/architecture/doctor-and-health-checks.md -- listener readiness checks using the shared management resolver
// Related: listener.go -- CollectListenersWithDefaults, DiscoverListenerServices
// Related: loader_extract.go -- ExtractServerEntries, APIDefaultRESTListen, APIDefaultGRPCListen

package config

import (
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// Management listener service identifiers, diagnostic codes, and empty-list
// defaults shared by daemon start, live reload, commit lockout, and ze doctor.
const (
	MgmtServiceSSH        = "ssh"
	MgmtServiceWeb        = "web"
	MgmtServiceLG         = "lg"
	MgmtServiceGNMI       = "gnmi"
	MgmtServiceMCP        = "mcp"
	MgmtServiceREST       = "rest"
	MgmtServiceGRPC       = "grpc"
	MgmtServicePrometheus = "prometheus"

	// CodeDoctorListenVariableIgnored is registered by internal/component/doctor.
	// Emitted when a listen variable is ignored because the service configures
	// server entries in two or more network instances (AC-18).
	CodeDoctorListenVariableIgnored = "doctor-listen-variable-ignored"

	// DefaultListenSSH is the empty-list default listener for SSH.
	DefaultListenSSH = "127.0.0.1:2222"
	// DefaultListenWeb is the empty-list default listener for the web server.
	DefaultListenWeb = "0.0.0.0:3443"
	// DefaultListenGNMI is the empty-list default listener for gNMI.
	DefaultListenGNMI = "0.0.0.0:9339"
	// DefaultListenMCP is the empty-list default listener for MCP.
	DefaultListenMCP = "127.0.0.1:8080"
	// DefaultListenPrometheus is the empty-list default listener for Prometheus.
	DefaultListenPrometheus = "127.0.0.1:9273"

	mgmtBlockSSH        = "environment/ssh"
	mgmtBlockWeb        = "environment/web"
	mgmtBlockLG         = "environment/looking-glass"
	mgmtBlockGNMI       = "environment/gnmi"
	mgmtBlockMCP        = "environment/mcp"
	mgmtBlockREST       = "environment/api-server/rest"
	mgmtBlockGRPC       = "environment/api-server/grpc"
	mgmtBlockPrometheus = "telemetry/prometheus"

	mgmtServerListKey = "server"
)

// ManagementListenerResolveInputs carries the CLI flags and boot-time answers
// that ResolveManagementServiceListeners combines with a configuration tree and
// the process environment. Start, reload, commit lockout, and daemon doctor
// pass the same inputs so every door answers the exact same listener set.
type ManagementListenerResolveInputs struct {
	WebEnabled       bool
	WebListenAddr    string
	MCPAddr          string
	EphemeralSSHAddr string
	ExcludedBlocks   map[string]bool
	Logger           *slog.Logger
	// ReadOnly suppresses logs when evaluating candidate configurations or
	// read-only doctor checks.
	ReadOnly bool
}

func (in ManagementListenerResolveInputs) log() *slog.Logger {
	if in.Logger != nil {
		return in.Logger
	}
	return slogutil.Logger("daemon.reload")
}

// ManagementServiceSpec describes how one management service's listeners are
// resolved from a configuration tree, CLI flags, and environment variables.
type ManagementServiceSpec struct {
	Name                  string
	SchemaServiceName     string
	DisplayName           string
	BlockPath             string
	ListPath              string
	DefaultListen         string
	ListenVar             string
	ListenVarStarts       bool
	ListenVarSingle       bool
	EnabledVar            string
	EnabledVarDefaultAddr string
	FlagStarts            func(ManagementListenerResolveInputs) bool
	FlagListen            func(ManagementListenerResolveInputs) (name, value string)
	EphemeralSSH          bool
}

// IgnoredListenVariable describes a listen variable or CLI listen option that
// Ze ignored under AC-18 because the service configures server entries in two
// or more network instances.
type IgnoredListenVariable struct {
	Service     string
	DisplayName string
	Variable    string
	Entries     []string
	Message     string
	Fix         string
}

// Diagnostic lowers an ignored listen variable into a warning diagnostic under
// CodeDoctorListenVariableIgnored.
func (ig IgnoredListenVariable) Diagnostic() diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     CodeDoctorListenVariableIgnored,
		Severity: diagnostic.SeverityWarning,
		Message:  ig.Message,
		Fix:      ig.Fix,
	}
}

// ManagementListenerResolution is the authoritative resolved listener set for
// one management service under a configuration tree, CLI flags, and environment.
type ManagementListenerResolution struct {
	Endpoints []vrfnet.Endpoint
	Ignored   *IgnoredListenVariable
}

var (
	extraManagementServicesMu sync.RWMutex
	extraManagementServices   []ManagementServiceSpec

	daemonManagementInputsMu sync.RWMutex
	daemonManagementInputs   ManagementListenerResolveInputs
)

// builtinManagementServices lists every built-in management service Ze resolves
// listeners for, in stable order.
var builtinManagementServices = []ManagementServiceSpec{
	{
		Name:              MgmtServiceSSH,
		SchemaServiceName: "ssh",
		DisplayName:       "SSH server",
		BlockPath:         mgmtBlockSSH,
		ListPath:          mgmtBlockSSH + "/server",
		DefaultListen:     DefaultListenSSH,
		EphemeralSSH:      true,
	},
	{
		Name:              MgmtServiceWeb,
		SchemaServiceName: "web",
		DisplayName:       "web server",
		BlockPath:         mgmtBlockWeb,
		ListPath:          mgmtBlockWeb + "/server",
		DefaultListen:     DefaultListenWeb,
		ListenVar:         "ze.web.listen",
		ListenVarStarts:   true,
		EnabledVar:        "ze.web.enabled",
		FlagStarts:        func(in ManagementListenerResolveInputs) bool { return in.WebEnabled },
		FlagListen: func(in ManagementListenerResolveInputs) (string, string) {
			if in.WebListenAddr != "" {
				return "--web-listen", in.WebListenAddr
			}
			return "", ""
		},
	},
	{
		Name:              MgmtServiceLG,
		SchemaServiceName: "looking-glass",
		DisplayName:       "looking glass",
		BlockPath:         mgmtBlockLG,
		ListPath:          mgmtBlockLG + "/server",
		DefaultListen:     LGDefaultListen,
		ListenVar:         "ze.looking-glass.listen",
		ListenVarStarts:   true,
		EnabledVar:        "ze.looking-glass.enabled",
	},
	{
		Name:              MgmtServiceGNMI,
		SchemaServiceName: "gnmi",
		DisplayName:       "gNMI server",
		BlockPath:         mgmtBlockGNMI,
		ListPath:          mgmtBlockGNMI + "/server",
		DefaultListen:     DefaultListenGNMI,
		ListenVar:         "ze.gnmi.listen",
		EnabledVar:        "ze.gnmi.enabled",
	},
	{
		Name:                  MgmtServiceMCP,
		SchemaServiceName:     MgmtServiceMCP,
		DisplayName:           "MCP server",
		BlockPath:             mgmtBlockMCP,
		ListPath:              mgmtBlockMCP + "/server",
		DefaultListen:         DefaultListenMCP,
		ListenVar:             "ze.mcp.listen",
		ListenVarStarts:       true,
		EnabledVar:            "ze.mcp.enabled",
		EnabledVarDefaultAddr: DefaultListenMCP,
		FlagListen: func(in ManagementListenerResolveInputs) (string, string) {
			if in.MCPAddr != "" {
				return "--mcp", in.MCPAddr
			}
			return "", ""
		},
	},
	{
		Name:              MgmtServiceREST,
		SchemaServiceName: "api-server-rest",
		DisplayName:       "REST API",
		BlockPath:         mgmtBlockREST,
		ListPath:          mgmtBlockREST + "/server",
		DefaultListen:     APIDefaultRESTListen,
		ListenVar:         "ze.api-server.rest.listen",
		ListenVarSingle:   true,
		EnabledVar:        "ze.api-server.rest.enabled",
	},
	{
		Name:              MgmtServiceGRPC,
		SchemaServiceName: "api-server-grpc",
		DisplayName:       "gRPC API",
		BlockPath:         mgmtBlockGRPC,
		ListPath:          mgmtBlockGRPC + "/server",
		DefaultListen:     APIDefaultGRPCListen,
		ListenVar:         "ze.api-server.grpc.listen",
		ListenVarSingle:   true,
		EnabledVar:        "ze.api-server.grpc.enabled",
	},
	{
		Name:              MgmtServicePrometheus,
		SchemaServiceName: "prometheus",
		DisplayName:       "Prometheus exporter",
		BlockPath:         mgmtBlockPrometheus,
		ListPath:          mgmtBlockPrometheus + "/server",
		DefaultListen:     DefaultListenPrometheus,
	},
}

// RegisterManagementServiceSpec registers an additional management service for
// tests and returns a cleanup function that removes it.
// Safe for concurrent use.
func RegisterManagementServiceSpec(spec ManagementServiceSpec) func() {
	extraManagementServicesMu.Lock()
	extraManagementServices = append(extraManagementServices, spec)
	extraManagementServicesMu.Unlock()
	return func() {
		extraManagementServicesMu.Lock()
		defer extraManagementServicesMu.Unlock()
		extraManagementServices = slices.DeleteFunc(extraManagementServices, func(s ManagementServiceSpec) bool {
			return s.Name == spec.Name
		})
	}
}

// ManagementServiceSpecs returns all built-in and test-registered management
// service specs in stable order.
// Safe for concurrent use.
func ManagementServiceSpecs() []ManagementServiceSpec {
	extraManagementServicesMu.RLock()
	defer extraManagementServicesMu.RUnlock()
	out := make([]ManagementServiceSpec, 0, len(builtinManagementServices)+len(extraManagementServices))
	out = append(out, builtinManagementServices...)
	out = append(out, extraManagementServices...)
	return out
}

// IsManagementListenerSchemaService reports whether schemaServiceName (a
// ListenerService.Name from DiscoverListenerServices or a ListenerEndpoint.Service
// formatted by CollectListenersWithDefaults as "<service>" or "<service> <entry>")
// is resolved by the shared management listener resolver.
// Safe for concurrent use.
func IsManagementListenerSchemaService(schemaServiceName string) bool {
	base, _, _ := strings.Cut(schemaServiceName, " ")
	for i := range builtinManagementServices {
		if builtinManagementServices[i].SchemaServiceName == base {
			return true
		}
	}
	extraManagementServicesMu.RLock()
	defer extraManagementServicesMu.RUnlock()
	for i := range extraManagementServices {
		if extraManagementServices[i].SchemaServiceName != "" && extraManagementServices[i].SchemaServiceName == base {
			return true
		}
	}
	return false
}

// SetDaemonManagementResolveInputs records the running daemon's boot CLI flags
// and excluded blocks so daemon-side doctor checks resolve the exact same
// listeners that the hub opened.
// Safe for concurrent use.
func SetDaemonManagementResolveInputs(in ManagementListenerResolveInputs) {
	daemonManagementInputsMu.Lock()
	ephemeral := daemonManagementInputs.EphemeralSSHAddr
	if in.EphemeralSSHAddr != "" {
		ephemeral = in.EphemeralSSHAddr
	}
	copied := in
	copied.EphemeralSSHAddr = ephemeral
	copied.ExcludedBlocks = maps.Clone(in.ExcludedBlocks)
	copied.Logger = nil
	daemonManagementInputs = copied
	daemonManagementInputsMu.Unlock()
}

// SetDaemonEphemeralSSHAddr updates the running daemon's bound ephemeral SSH
// listener address for daemon-side doctor checks.
// Safe for concurrent use.
func SetDaemonEphemeralSSHAddr(addr string) {
	daemonManagementInputsMu.Lock()
	daemonManagementInputs.EphemeralSSHAddr = addr
	daemonManagementInputsMu.Unlock()
}

// ResetDaemonManagementResolveInputs clears the recorded daemon boot inputs.
// Safe for concurrent use.
func ResetDaemonManagementResolveInputs() {
	daemonManagementInputsMu.Lock()
	daemonManagementInputs = ManagementListenerResolveInputs{}
	daemonManagementInputsMu.Unlock()
}

// DaemonManagementResolveInputs returns a copy of the running daemon's boot
// resolve inputs.
// Safe for concurrent use.
func DaemonManagementResolveInputs() ManagementListenerResolveInputs {
	daemonManagementInputsMu.RLock()
	in := daemonManagementInputs
	in.ExcludedBlocks = maps.Clone(daemonManagementInputs.ExcludedBlocks)
	daemonManagementInputsMu.RUnlock()
	return in
}

func lookupManagementServiceSpec(name string) (ManagementServiceSpec, bool) {
	for i := range builtinManagementServices {
		spec := &builtinManagementServices[i]
		if spec.Name == name {
			return *spec, true
		}
		if spec.SchemaServiceName == name {
			return *spec, true
		}
	}
	extraManagementServicesMu.RLock()
	defer extraManagementServicesMu.RUnlock()
	for i := range extraManagementServices {
		spec := &extraManagementServices[i]
		if spec.Name == name {
			return *spec, true
		}
		if spec.SchemaServiceName != "" && spec.SchemaServiceName == name {
			return *spec, true
		}
	}
	return ManagementServiceSpec{}, false
}

// ResolveAllManagementListeners returns the exact listeners Ze opens for every
// management service under tree and inputs.
func ResolveAllManagementListeners(tree *Tree, in ManagementListenerResolveInputs) (map[string]ManagementListenerResolution, error) {
	specs := ManagementServiceSpecs()
	out := make(map[string]ManagementListenerResolution, len(specs))
	for i := range specs {
		res, err := resolveManagementService(specs[i], tree, in)
		if err != nil {
			return nil, err
		}
		out[specs[i].Name] = res
	}
	return out, nil
}

// ResolveManagementServiceListeners returns the exact listeners Ze opens for
// one named management service under tree and inputs. An empty Endpoints slice
// means the service listens nowhere. Accepts either the short service name
// (for example "lg", "rest", "grpc") or the schema service name (for example
// "looking-glass", "api-server-rest", "api-server-grpc").
func ResolveManagementServiceListeners(name string, tree *Tree, in ManagementListenerResolveInputs) (ManagementListenerResolution, error) {
	spec, ok := lookupManagementServiceSpec(name)
	// refuse-by-default: guards ResolveAllManagementListeners -- an unknown service name has no registered spec and opens no listeners
	if !ok {
		return ManagementListenerResolution{}, nil
	}
	return resolveManagementService(spec, tree, in)
}

func resolveManagementService(spec ManagementServiceSpec, tree *Tree, in ManagementListenerResolveInputs) (ManagementListenerResolution, error) {
	if in.ExcludedBlocks[spec.BlockPath] {
		return ManagementListenerResolution{}, nil
	}

	if spec.EphemeralSSH {
		return ManagementListenerResolution{Endpoints: resolveSSHManagementListeners(tree, in)}, nil
	}

	container := managementServiceContainer(tree, spec.BlockPath)
	configEnabled := false
	if container != nil {
		if v, ok := container.Get("enabled"); ok && v == configTrue {
			configEnabled = true
		}
	}
	explicitEntries := extractExplicitMgmtEndpoints(container, spec.ListPath)

	// Precedence: CLI listen flag > derived CLI option > listen env var > enabled env/flag > config.
	var overrideSource string
	var overrideIsCLI bool
	var overrideAddrs []string
	var overrideErr error

	if spec.FlagListen != nil {
		if flagName, flagVal := spec.FlagListen(in); flagVal != "" {
			overrideSource = flagName
			overrideIsCLI = true
			overrideAddrs = []string{flagVal}
		}
	}

	started := configEnabled
	if spec.FlagStarts != nil && spec.FlagStarts(in) {
		started = true
	}
	if spec.EnabledVar != "" && env.IsEnabled(spec.EnabledVar) {
		started = true
	}
	if overrideSource != "" {
		started = true
	}

	if overrideSource == "" && spec.ListenVar != "" {
		if raw := env.Get(spec.ListenVar); raw != "" {
			if spec.ListenVarStarts || started {
				started = true
				overrideIsCLI = env.HasCLI(spec.ListenVar)
				overrideSource = spec.ListenVar
				if overrideIsCLI {
					if cliFlag := env.CLIFlagName(spec.ListenVar); cliFlag != "" {
						overrideSource = cliFlag
					}
				}
				overrideAddrs, overrideErr = parseMgmtListenOverride(spec, overrideSource, raw)
			}
		}
	}

	if overrideErr != nil {
		return ManagementListenerResolution{}, overrideErr
	}

	if overrideSource == "" && spec.EnabledVar != "" && spec.EnabledVarDefaultAddr != "" && env.IsEnabled(spec.EnabledVar) {
		overrideIsCLI = env.HasCLI(spec.EnabledVar)
		overrideSource = spec.EnabledVar
		if overrideIsCLI {
			if cliFlag := env.CLIFlagName(spec.EnabledVar); cliFlag != "" {
				overrideSource = cliFlag
			}
		}
		overrideAddrs = []string{spec.EnabledVarDefaultAddr}
		started = true
	}

	if !started {
		return ManagementListenerResolution{}, nil
	}

	if overrideSource != "" {
		return applyMgmtListenOverride(spec, explicitEntries, overrideSource, overrideIsCLI, overrideAddrs, in)
	}

	if len(explicitEntries) > 0 {
		return ManagementListenerResolution{Endpoints: explicitEntries}, nil
	}

	// If explicit server entries exist in the tree but none were usable (e.g.
	// schema lacked a default), do not substitute the empty-list default.
	if container != nil && len(container.GetListOrdered(mgmtServerListKey)) > 0 {
		return ManagementListenerResolution{}, nil
	}

	return ManagementListenerResolution{Endpoints: []vrfnet.Endpoint{defaultMgmtEndpoint(spec.DefaultListen)}}, nil
}

func resolveSSHManagementListeners(tree *Tree, in ManagementListenerResolveInputs) []vrfnet.Endpoint {
	sshContainer := managementServiceContainer(tree, mgmtBlockSSH)
	if sshContainer != nil {
		enabledLeaf, _ := sshContainer.Get("enabled")
		if enabledLeaf == configTrue {
			explicit := extractExplicitMgmtEndpoints(sshContainer, mgmtBlockSSH+"/server")
			if len(explicit) > 0 {
				return explicit
			}
			// Entries exist in config but none were usable: never substitute default.
			if len(sshContainer.GetListOrdered(mgmtServerListKey)) > 0 {
				return nil
			}
			return []vrfnet.Endpoint{defaultMgmtEndpoint(DefaultListenSSH)}
		}
	}
	if env.Get("ze.ssh.ephemeral") != "" {
		addr := in.EphemeralSSHAddr
		if addr == "" {
			addr = "127.0.0.1:0"
		}
		return []vrfnet.Endpoint{defaultMgmtEndpoint(addr)}
	}
	return nil
}

func defaultMgmtEndpoint(addr string) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
	if err != nil {
		panic("BUG: config: default management listener endpoint " + addr + ": " + err.Error())
	}
	return ep
}

func mgmtEndpointWithInstance(instance, addr string) (vrfnet.Endpoint, error) {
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

func managementServiceContainer(tree *Tree, blockPath string) *Tree {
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

func extractExplicitMgmtEndpoints(container *Tree, listPath string) []vrfnet.Endpoint {
	if container == nil {
		return nil
	}
	if len(container.GetListOrdered(mgmtServerListKey)) == 0 {
		return nil
	}
	entries := ExtractServerEntries(container, listPath)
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

// ListenVariableUnreadable answers the operator error of a service whose listen
// address list comes from an environment variable or CLI option that does not
// parse.
func ListenVariableUnreadable(service, key, value, example string, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"The "+service+" cannot read the addresses it binds: "+key+" holds \""+value+"\".",
		key+" outranks the addresses the config names, and its value is not a list of listen endpoints",
		"Set "+key+" to endpoints such as "+example+", or unset it, then restart ze.")
}

func parseMgmtListenOverride(spec ManagementServiceSpec, source, raw string) ([]string, error) {
	if spec.ListenVarSingle {
		host, port, err := net.SplitHostPort(raw)
		if err != nil {
			return nil, ListenVariableUnreadable(spec.DisplayName, source, raw, spec.DefaultListen, err)
		}
		return []string{net.JoinHostPort(host, port)}, nil
	}
	if spec.Name == MgmtServiceLG {
		parsed, err := ParseCompoundListen(raw)
		if err != nil {
			return nil, LGListenUnreadable(raw, err)
		}
		out := make([]string, 0, len(parsed))
		for _, ep := range parsed {
			out = append(out, ep.String())
		}
		return out, nil
	}
	parsed, err := ParseCompoundListen(raw)
	if err != nil {
		return nil, ListenVariableUnreadable(spec.DisplayName, source, raw, spec.DefaultListen, err)
	}
	out := make([]string, 0, len(parsed))
	for _, ep := range parsed {
		out = append(out, ep.String())
	}
	return out, nil
}

// applyMgmtListenOverride applies the AC-17 / AC-18 listen-variable rule
// against the service's explicit config entries:
//   - 0 config entries: open the override address(es) in the default instance.
//   - entries in 1 instance: replace address/port and KEEP that instance; refuse
//     a loopback address in a named instance; log one Info line naming what was
//     replaced and the instance when !in.ReadOnly.
//   - entries in 2+ instances: ignore the override, keep the config entries,
//     return an IgnoredListenVariable (CodeDoctorListenVariableIgnored), and
//     log one Warn when !in.ReadOnly.
func applyMgmtListenOverride(
	spec ManagementServiceSpec,
	configEntries []vrfnet.Endpoint,
	source string,
	isCLI bool,
	addrs []string,
	in ManagementListenerResolveInputs,
) (ManagementListenerResolution, error) {
	if len(configEntries) == 0 {
		out := make([]vrfnet.Endpoint, 0, len(addrs))
		for _, addr := range addrs {
			ep, err := mgmtEndpointWithInstance("", addr)
			if err != nil {
				return ManagementListenerResolution{}, err
			}
			out = append(out, ep)
		}
		return ManagementListenerResolution{Endpoints: out}, nil
	}

	instances := distinctMgmtInstances(configEntries)
	if len(instances) >= 2 {
		ig := buildIgnoredListenVariable(spec, source, isCLI, configEntries)
		if !in.ReadOnly {
			in.log().Warn(ig.Message,
				"code", CodeDoctorListenVariableIgnored,
				"service", spec.Name,
				"variable", source,
				"entries", ig.Entries,
				"fix", ig.Fix,
			)
		}
		return ManagementListenerResolution{
			Endpoints: slices.Clone(configEntries),
			Ignored:   &ig,
		}, nil
	}

	instance := instances[0]
	if instance != "" {
		for _, addr := range addrs {
			if network.ListenAddrIsLoopback(addr) {
				return ManagementListenerResolution{}, loopbackInNamedInstanceError(spec, source, isCLI, addr, instance)
			}
		}
	}

	out := make([]vrfnet.Endpoint, 0, len(addrs))
	for _, addr := range addrs {
		ep, err := mgmtEndpointWithInstance(instance, addr)
		if err != nil {
			return ManagementListenerResolution{}, err
		}
		out = append(out, ep)
	}
	if !in.ReadOnly {
		instanceLabel := instance
		if instanceLabel == "" {
			instanceLabel = networkinstance.DefaultName
		}
		in.log().Info("listen variable replaced configured addresses",
			"service", spec.Name,
			"variable", source,
			"instance", instanceLabel,
			"replaced", mgmtEndpointTexts(configEntries),
			"effective", mgmtEndpointTexts(out),
		)
	}
	return ManagementListenerResolution{Endpoints: out}, nil
}

func distinctMgmtInstances(entries []vrfnet.Endpoint) []string {
	var seen []string
	for _, entry := range entries {
		dev := entry.Device()
		if !slices.Contains(seen, dev) {
			seen = append(seen, dev)
		}
	}
	return seen
}

func mgmtEndpointTexts(entries []vrfnet.Endpoint) []string {
	out := make([]string, len(entries))
	for i, ep := range entries {
		out[i] = ep.String()
	}
	return out
}

func loopbackInNamedInstanceError(spec ManagementServiceSpec, source string, isCLI bool, addr, instance string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(spec.DisplayName).Str(" cannot listen on loopback address ").Quoted(addr).
		Str(" in network-instance ").Quoted(instance).
		Str(" from ").Str(source)

	var why textbuf.Buffer
	why.Str("Ze gives network-instance ").Quoted(instance).
		Str(" no loopback address, and ").Str(source).
		Str(" keeps the configured network-instance instead of opening the listener in the default router")

	var fix textbuf.Buffer
	switch {
	case isCLI:
		fix.Str("use a non-loopback address in ").Str(source).Str(", or omit ").Str(source)
	case source == spec.EnabledVar && spec.ListenVar != "":
		fix.Str("use a non-loopback address in ").Str(spec.ListenVar).Str(", or unset ").Str(source)
	default:
		fix.Str("use a non-loopback address in ").Str(source).Str(", or unset ").Str(source)
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

func buildIgnoredListenVariable(spec ManagementServiceSpec, source string, isCLI bool, entries []vrfnet.Endpoint) IgnoredListenVariable {
	entryTexts := mgmtEndpointTexts(entries)
	var msg textbuf.Buffer
	msg.Str(source).Str(" is ignored for ").Str(spec.DisplayName).
		Str(" because configured entries span multiple network instances (").
		Str(strings.Join(entryTexts, ", ")).Byte(')')

	var fix textbuf.Buffer
	if isCLI {
		fix.Str("omit ").Str(source)
	} else {
		fix.Str("unset ").Str(source)
	}
	fix.Str(", or configure ").Str(spec.DisplayName).Str(" in one network-instance")

	return IgnoredListenVariable{
		Service:     spec.Name,
		DisplayName: spec.DisplayName,
		Variable:    source,
		Entries:     entryTexts,
		Message:     msg.String(),
		Fix:         fix.String(),
	}
}
