// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: main.go -- builds startup plans and installs initial policies
// Related: main_reload.go -- rebuilds and atomically swaps policies on reload
// Related: listener_migrate.go -- holds running surface handles and applies swaps

package hub

import (
	"errors"
	"io"
	"sync/atomic"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const (
	blockPathSSH        = "environment/ssh"
	blockPathWeb        = "environment/web"
	blockPathMCP        = "environment/mcp"
	blockPathREST       = "environment/api-server/rest"
	blockPathGRPC       = "environment/api-server/grpc"
	blockPathLG         = "environment/looking-glass"
	blockPathGNMI       = "environment/gnmi"
	blockPathPrometheus = "telemetry/prometheus"

	serviceNameSSH  = "SSH server"
	serviceNameLG   = "looking glass"
	serviceNameGNMI = "gNMI server"

	sourcePathSSH        = "environment ssh"
	sourcePathWeb        = "environment web"
	sourcePathREST       = "environment api-server rest"
	sourcePathGRPC       = "environment api-server grpc"
	sourcePathGNMI       = "environment gnmi"
	sourcePathMCP        = "environment mcp"
	sourcePathLG         = "environment looking-glass"
	sourcePathPrometheus = "telemetry prometheus"
	sourcePathHub        = "bus hub"
)

// sourceAccessUpdatable is implemented by any server whose source-address
// policy can be swapped atomically without rebinding or closing open sessions.
// Declared in always-on hub code so build-tag-gated services (ze_ssh, ze_web,
// ze_rest, ze_grpc, ze_gnmi, ze_mcp, ze_lg, ze_telemetry) satisfy it without
// always-on code importing their packages.
type sourceAccessUpdatable interface {
	SetSourceAccess(*sourceaccess.Policy)
}

// pluginHubSourceAccessTarget is the always-on view of the plugin manager's
// hub acceptor source-access controls.
type pluginHubSourceAccessTarget interface {
	sourceAccessUpdatable
	SourceAccessListenHost() string
}

type telemetrySourceAccessSlot struct {
	reg    *metrics.PrometheusRegistry
	closer io.Closer
	target sourceAccessUpdatable
	reconf Reconfigurable
}

var activeTelemetryExporter atomic.Pointer[telemetrySourceAccessSlot]

// recordActiveTelemetryExporter retains the active Prometheus exporter handle
// returned by metrics.StartExporter so config reloads swap its source-access
// policy without importing the gated exporter package.
func recordActiveTelemetryExporter(closer io.Closer) {
	recordActiveTelemetryExporterWithRegistry(nil, closer)
}

// recordActiveTelemetryExporterWithRegistry retains both the Prometheus
// registry and closer started by the hub before eng.Start so a later protocol
// plugin call to metrics.StartExporter reuses the active listener instead of
// double-binding its port.
func recordActiveTelemetryExporterWithRegistry(reg *metrics.PrometheusRegistry, closer io.Closer) {
	if closer == nil && reg == nil {
		return
	}
	target, _ := closer.(sourceAccessUpdatable)
	reconf, _ := closer.(Reconfigurable)
	activeTelemetryExporter.Store(&telemetrySourceAccessSlot{
		reg:    reg,
		closer: closer,
		target: target,
		reconf: reconf,
	})
}

// clearActiveTelemetryExporter clears the active Prometheus exporter slot. A
// nil closer clears unconditionally (daemon exit); a non-nil closer clears
// only if that exact closer is still installed.
func clearActiveTelemetryExporter(closer io.Closer) {
	if closer == nil {
		activeTelemetryExporter.Store(nil)
		return
	}
	cur := activeTelemetryExporter.Load()
	if cur != nil && cur.closer == closer {
		activeTelemetryExporter.CompareAndSwap(cur, nil)
	}
}

func activeTelemetrySourceAccess() sourceAccessUpdatable {
	slot := activeTelemetryExporter.Load()
	if slot == nil {
		return nil
	}
	return slot.target
}

func activeTelemetryReconfigurable() Reconfigurable {
	slot := activeTelemetryExporter.Load()
	if slot == nil {
		return nil
	}
	return slot.reconf
}

// hubSourceAccessPolicies holds one compiled immutable source-access policy
// per hub-managed service for a single configuration generation.
type hubSourceAccessPolicies struct {
	ssh        *sourceaccess.Policy
	web        *sourceaccess.Policy
	rest       *sourceaccess.Policy
	grpc       *sourceaccess.Policy
	gnmi       *sourceaccess.Policy
	mcp        *sourceaccess.Policy
	lg         *sourceaccess.Policy
	prometheus *sourceaccess.Policy
	pluginHub  *sourceaccess.Policy
	managed    *sourceaccess.Policy
}

// buildHubSourceAccessPolicies compiles source-access policies for every
// hub-managed surface from tree and its policy section. Every surface's lists
// are read regardless of its enabled leaf so flag- and env-started listeners
// enforce the configured lists and policy-only commits update every running
// surface. Fails closed on the first build error.
func buildHubSourceAccessPolicies(tree *zeconfig.Tree, pluginHubListenHost string) (*hubSourceAccessPolicies, error) {
	lookup := zeconfig.PolicyLookup(tree)

	sshCfg, _ := infra.ExtractSSHSettings(tree)
	sshPolicy, err := sourceaccess.Build(sourcePathSSH, sshCfg.AllowFrom, sshCfg.DenyFrom, lookup)
	if err != nil {
		return nil, err
	}

	webCfg, _ := zeconfig.ExtractWebSettings(tree)
	webPolicy, err := sourceaccess.Build(sourcePathWeb, webCfg.AllowFrom, webCfg.DenyFrom, lookup)
	if err != nil {
		return nil, err
	}

	apiCfg, _ := zeconfig.ExtractAPISettings(tree)
	restPolicy, err := sourceaccess.Build(sourcePathREST, apiCfg.RESTAllowFrom, apiCfg.RESTDenyFrom, lookup)
	if err != nil {
		return nil, err
	}
	grpcPolicy, err := sourceaccess.Build(sourcePathGRPC, apiCfg.GRPCAllowFrom, apiCfg.GRPCDenyFrom, lookup)
	if err != nil {
		return nil, err
	}

	gnmiCfg, _ := zeconfig.ExtractGNMISettings(tree)
	gnmiPolicy, err := sourceaccess.Build(sourcePathGNMI, gnmiCfg.AllowFrom, gnmiCfg.DenyFrom, lookup)
	if err != nil {
		return nil, err
	}

	mcpCfg, _ := zeconfig.ExtractMCPSettings(tree)
	mcpPolicy, err := sourceaccess.Build(sourcePathMCP, mcpCfg.AllowFrom, mcpCfg.DenyFrom, lookup)
	if err != nil {
		return nil, err
	}

	lgCfg, _ := zeconfig.ExtractLGSettings(tree)
	lgPolicy, err := sourceaccess.Build(sourcePathLG, lgCfg.AllowFrom, lgCfg.DenyFrom, lookup)
	if err != nil {
		return nil, err
	}

	promAllow, promDeny := zeconfig.ExtractPrometheusSourceAccess(tree)
	promPolicy, err := sourceaccess.Build(sourcePathPrometheus, promAllow, promDeny, lookup)
	if err != nil {
		return nil, err
	}

	hubAllow, hubDeny := zeconfig.ExtractHubSourceAccess(tree)
	pluginHubPolicy, err := pluginipc.BuildHubAcceptorSourceAccess(pluginHubListenHost, hubAllow, hubDeny, lookup)
	if err != nil {
		return nil, err
	}
	managedPolicy, err := sourceaccess.Build(sourcePathHub, hubAllow, hubDeny, lookup)
	if err != nil {
		return nil, err
	}

	return &hubSourceAccessPolicies{
		ssh:        sshPolicy,
		web:        webPolicy,
		rest:       restPolicy,
		grpc:       grpcPolicy,
		gnmi:       gnmiPolicy,
		mcp:        mcpPolicy,
		lg:         lgPolicy,
		prometheus: promPolicy,
		pluginHub:  pluginHubPolicy,
		managed:    managedPolicy,
	}, nil
}

// buildBootHubSourceAccessPolicies compiles each hub-managed surface's
// source-access policy independently for startup seeding of
// listenerMigrator.activeSourceAccess. Unlike buildHubSourceAccessPolicies
// (which fails closed as a whole for strict reloads), a single broken or
// excluded surface leaves only its own slot nil (fail-closed in Compose) while
// preserving every healthy running service's boot policy for reload staging.
func buildBootHubSourceAccessPolicies(tree *zeconfig.Tree, pluginHubListenHost string) *hubSourceAccessPolicies {
	lookup := zeconfig.PolicyLookup(tree)
	out := &hubSourceAccessPolicies{}

	sshCfg, _ := infra.ExtractSSHSettings(tree)
	if p, err := sourceaccess.Build(sourcePathSSH, sshCfg.AllowFrom, sshCfg.DenyFrom, lookup); err == nil {
		out.ssh = p
	}
	webCfg, _ := zeconfig.ExtractWebSettings(tree)
	if p, err := sourceaccess.Build(sourcePathWeb, webCfg.AllowFrom, webCfg.DenyFrom, lookup); err == nil {
		out.web = p
	}
	apiCfg, _ := zeconfig.ExtractAPISettings(tree)
	if p, err := sourceaccess.Build(sourcePathREST, apiCfg.RESTAllowFrom, apiCfg.RESTDenyFrom, lookup); err == nil {
		out.rest = p
	}
	if p, err := sourceaccess.Build(sourcePathGRPC, apiCfg.GRPCAllowFrom, apiCfg.GRPCDenyFrom, lookup); err == nil {
		out.grpc = p
	}
	gnmiCfg, _ := zeconfig.ExtractGNMISettings(tree)
	if p, err := sourceaccess.Build(sourcePathGNMI, gnmiCfg.AllowFrom, gnmiCfg.DenyFrom, lookup); err == nil {
		out.gnmi = p
	}
	mcpCfg, _ := zeconfig.ExtractMCPSettings(tree)
	if p, err := sourceaccess.Build(sourcePathMCP, mcpCfg.AllowFrom, mcpCfg.DenyFrom, lookup); err == nil {
		out.mcp = p
	}
	lgCfg, _ := zeconfig.ExtractLGSettings(tree)
	if p, err := sourceaccess.Build(sourcePathLG, lgCfg.AllowFrom, lgCfg.DenyFrom, lookup); err == nil {
		out.lg = p
	}
	promAllow, promDeny := zeconfig.ExtractPrometheusSourceAccess(tree)
	if p, err := sourceaccess.Build(sourcePathPrometheus, promAllow, promDeny, lookup); err == nil {
		out.prometheus = p
	}
	hubAllow, hubDeny := zeconfig.ExtractHubSourceAccess(tree)
	if p, err := pluginipc.BuildHubAcceptorSourceAccess(pluginHubListenHost, hubAllow, hubDeny, lookup); err == nil {
		out.pluginHub = p
	}
	if p, err := sourceaccess.Build(sourcePathHub, hubAllow, hubDeny, lookup); err == nil {
		out.managed = p
	}
	return out
}

// parsePolicyOnlyTree parses only the top-level policy root from rawConfig,
// skipping every other root so Phase 0 can resolve @address-group references
// before external plugin YANG modules are joined.
func parsePolicyOnlyTree(rawConfig string) (*zeconfig.Tree, error) {
	full, err := zeconfig.YANGSchema()
	if err != nil {
		return nil, err
	}
	policySchema := zeconfig.NewSchema()
	if policyNode := full.Get("policy"); policyNode != nil {
		policySchema.Define("policy", policyNode)
	}
	var tree *zeconfig.Tree
	switch zeconfig.DetectFormat(rawConfig) {
	case zeconfig.FormatHierarchical:
		parser := zeconfig.NewParser(policySchema)
		parser.SkipUnknownRoots()
		tree, err = parser.Parse(rawConfig)
	case zeconfig.FormatSet:
		parser := zeconfig.NewSetParser(policySchema)
		parser.SkipUnknownRoots()
		tree, err = parser.Parse(rawConfig)
	case zeconfig.FormatSetMeta:
		parser := zeconfig.NewSetParser(policySchema)
		parser.SkipUnknownRoots()
		tree, _, err = parser.ParseWithMeta(rawConfig)
	default:
		panic("BUG: invalid detected config format")
	}
	if err != nil {
		return nil, err
	}
	zeconfig.PruneInactive(tree, policySchema)
	return tree, nil
}

// planEarlyHubTransport chooses the plugin hub transport configuration and
// initial source-access policy for Phase 0 (before ReadConfigForStart runs)
// when declared external plugins must be forked to discover their YANG schemas.
//
// When bus/hub declares no allow-from or deny-from lists, Phase 0 uses
// firstPass.Hub as before. When bus/hub declares source-access lists, Phase 0
// compiles the acceptor policy against the raw config's policy root:
//   - if valid, it attaches the policy to HubConfig so NewHubAcceptor installs
//     it BEFORE Accept begins (zero open window);
//   - if invalid (unknown @group, host bits, empty-only group, malformed list),
//     it returns an empty HubConfig so early plugins connect over the automatic
//     ephemeral loopback hub and the configured bus/hub/server port is never
//     bound before ReadConfigForStart drops the bus/hub children block (AC-35).
func planEarlyHubTransport(firstPass *zeconfig.FirstPassResult, rawConfig string) (*zePlugin.HubConfig, *sourceaccess.Policy) {
	if firstPass == nil {
		return &zePlugin.HubConfig{}, nil
	}
	allow, deny := zeconfig.ExtractHubSourceAccess(firstPass.EarlyConfig())
	if allow == nil && deny == nil {
		hubCopy := firstPass.Hub
		return &hubCopy, nil
	}
	var lookup policygroup.Lookup
	if policyTree, err := parsePolicyOnlyTree(rawConfig); err == nil {
		lookup = zeconfig.PolicyLookup(policyTree)
	}
	listenHost := ""
	if len(firstPass.Hub.Servers) > 0 {
		listenHost = firstPass.Hub.Servers[0].Host
	}
	earlyPolicy, err := pluginipc.BuildHubAcceptorSourceAccess(listenHost, allow, deny, lookup)
	if err != nil {
		return &zePlugin.HubConfig{}, nil
	}
	hubCopy := firstPass.Hub
	hubCopy.SourceAccess = earlyPolicy
	return &hubCopy, earlyPolicy
}

// composeHubSourceAccessPolicies intersects prior and next per surface so
// newly bound listeners during a reload migration window never admit a source
// either generation refuses.
func composeHubSourceAccessPolicies(prior, next *hubSourceAccessPolicies) *hubSourceAccessPolicies {
	if prior == nil {
		return nil
	}
	if next == nil {
		return nil
	}
	return &hubSourceAccessPolicies{
		ssh:        sourceaccess.Compose(prior.ssh, next.ssh),
		web:        sourceaccess.Compose(prior.web, next.web),
		rest:       sourceaccess.Compose(prior.rest, next.rest),
		grpc:       sourceaccess.Compose(prior.grpc, next.grpc),
		gnmi:       sourceaccess.Compose(prior.gnmi, next.gnmi),
		mcp:        sourceaccess.Compose(prior.mcp, next.mcp),
		lg:         sourceaccess.Compose(prior.lg, next.lg),
		prometheus: sourceaccess.Compose(prior.prometheus, next.prometheus),
		pluginHub:  sourceaccess.Compose(prior.pluginHub, next.pluginHub),
		managed:    sourceaccess.Compose(prior.managed, next.managed),
	}
}

// webStartupPlan holds the resolved web listener startup decision, including
// its compiled source-access policy and any startup refusal records.
type webStartupPlan struct {
	enabled           bool
	addrs             []string
	endpoints         []vrfnet.Endpoint
	insecure          bool
	certificate       string
	authFollowsConfig bool
	sourceAccess      *sourceaccess.Policy
	down              []serviceNotStarted
}

// endpointAddrs extracts the host:port strings from endpoints in order.
func endpointAddrs(endpoints []vrfnet.Endpoint) []string {
	if len(endpoints) == 0 {
		return nil
	}
	out := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		out = append(out, ep.Address())
	}
	return out
}

// filterEndpointsByAllowed keeps endpoints whose address appears in allowed,
// preserving each endpoint's network instance and original order.
func filterEndpointsByAllowed(endpoints []vrfnet.Endpoint, allowed []string) []vrfnet.Endpoint {
	if len(endpoints) == 0 {
		return nil
	}
	if len(allowed) == 0 {
		return nil
	}
	keep := make(map[string]struct{}, len(allowed))
	for _, addr := range allowed {
		keep[addr] = struct{}{}
	}
	out := make([]vrfnet.Endpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		if _, ok := keep[ep.Address()]; ok {
			out = append(out, ep)
		}
	}
	return out
}

func asOperErr(err error, service string) *opererr.Error {
	if oe, ok := errors.AsType[*opererr.Error](err); ok {
		return oe
	}
	return opererr.Wrap(err, "the "+service+" listener configuration is invalid",
		"the "+service+" could not resolve its listen addresses",
		"check the configured listen addresses or environment variables")
}

// planWebStartup resolves web startup from CLI flags, environment overrides,
// the config tree, and start-time excluded blocks. A dropped environment/web
// block keeps the web server down regardless of --web, ze.web.listen, or
// ze.web.enabled (AC-33). When web starts, its allow-from and deny-from lists
// are read regardless of enabled (AC-20) and fail closed on any build error.
func planWebStartup(tree *zeconfig.Tree, excludedBlocks map[string]bool, webListenAddr string, webEnabled, insecureWeb bool, configPath string) webStartupPlan {
	if excludedBlocks[blockPathWeb] {
		return webStartupPlan{}
	}

	var plan webStartupPlan
	plan.insecure = insecureWeb
	plan.certificate = env.Get("ze.web.certificate")
	if env.IsEnabled("ze.web.insecure") && !plan.insecure {
		plan.insecure = true
	}

	hasListenOverride := webListenAddr != "" || env.Get("ze.web.listen") != ""
	if webCfg, ok := zeconfig.ExtractWebConfig(tree); ok && !hasListenOverride {
		plan.insecure = webCfg.Insecure
		plan.authFollowsConfig = true
	}

	endpoints, resolveErr := resolveServiceListeners(svcWeb, tree, listenerResolveInputs{
		WebEnabled:     webEnabled,
		WebListenAddr:  webListenAddr,
		ExcludedBlocks: excludedBlocks,
		Logger:         slogutil.Logger("web"),
	})
	if resolveErr != nil {
		plan.down = append(plan.down, notStarted(serviceNameWeb, asOperErr(resolveErr, serviceNameWeb)))
		return plan
	}

	webSettings, hasWebSettings := zeconfig.ExtractWebSettings(tree)
	if hasWebSettings && plan.certificate == "" {
		plan.certificate = webSettings.Certificate
	}

	if len(endpoints) == 0 {
		return plan
	}
	plan.enabled = true
	plan.endpoints = endpoints
	plan.addrs = endpointAddrs(endpoints)

	if hasWebSettings && webSettings.Insecure && !plan.insecure && !plan.authFollowsConfig {
		slogutil.Logger("web").Warn(
			"environment.web insecure not honored: this leaf removes authentication. The block decides web authentication only when it starts the server and names the listen address",
			"code", codeDoctorServiceNotStarted,
			"leaf", "environment.web.insecure",
			"remedy", "set ze.web.insecure=1, or write enabled true in the block and let it name the server address",
		)
	}

	policy, err := sourceaccess.Build(sourcePathWeb, webSettings.AllowFrom, webSettings.DenyFrom, zeconfig.PolicyLookup(tree))
	if err != nil {
		plan.down = append(plan.down, notStarted(serviceNameWeb, blockUnservable(serviceNameWeb, sourcePathWeb, configPath, err)))
		plan.enabled = false
		plan.addrs = nil
		plan.endpoints = nil
		return plan
	}
	plan.sourceAccess = policy
	return plan
}

// mcpStartupPlan holds the resolved MCP listener startup decision, including
// its compiled source-access policy and any startup refusal records.
type mcpStartupPlan struct {
	addrs         []string
	endpoints     []vrfnet.Endpoint
	token         string
	tokenBase     string
	cfg           zeconfig.MCPListenConfig
	cfgOK         bool
	listenOK      bool
	followsConfig bool
	sourceAccess  *sourceaccess.Policy
	down          []serviceNotStarted
}

// planMCPStartup resolves MCP startup from CLI flags, environment overrides,
// the config tree, and start-time excluded blocks. A dropped environment/mcp
// block keeps MCP down regardless of --mcp, ze.mcp.listen, or ze.mcp.enabled
// (AC-33). When MCP starts, its allow-from and deny-from lists are read
// regardless of enabled (AC-20) and fail closed on any build error.
func planMCPStartup(tree *zeconfig.Tree, excludedBlocks map[string]bool, mcpAddr, mcpToken, configPath string) mcpStartupPlan {
	if excludedBlocks[blockPathMCP] {
		return mcpStartupPlan{}
	}

	var plan mcpStartupPlan
	plan.token = mcpToken
	if secret := env.Get("ze.mcp.secret"); secret != "" && plan.token == "" {
		plan.token = secret
	}

	hasEnvOrFlag := mcpAddr != "" || env.Get("ze.mcp.listen") != "" || env.IsEnabled("ze.mcp.enabled")
	plan.followsConfig = !hasEnvOrFlag
	_, mcpListenOK := zeconfig.ExtractMCPConfig(tree)
	plan.listenOK = mcpListenOK

	plan.tokenBase = plan.token
	mcpCfg, mcpCfgOK := zeconfig.ExtractMCPSettings(tree)
	plan.cfg = mcpCfg
	plan.cfgOK = mcpCfgOK
	if mcpCfgOK {
		plan.cfg = zeconfig.MCPEffectiveSettings(mcpCfg, plan.tokenBase)
		plan.token = plan.cfg.Secret
	}

	endpoints, resolveErr := resolveServiceListeners(svcMCP, tree, listenerResolveInputs{
		MCPAddr:        mcpAddr,
		ExcludedBlocks: excludedBlocks,
		Logger:         slogutil.Logger("mcp"),
	})
	if resolveErr != nil {
		plan.down = append(plan.down, notStarted(serviceNameMCP, asOperErr(resolveErr, serviceNameMCP)))
		plan.followsConfig = false
		return plan
	}
	if len(endpoints) == 0 {
		return plan
	}
	plan.endpoints = endpoints
	plan.addrs = endpointAddrs(endpoints)

	policy, err := sourceaccess.Build(sourcePathMCP, plan.cfg.AllowFrom, plan.cfg.DenyFrom, zeconfig.PolicyLookup(tree))
	if err != nil {
		plan.down = append(plan.down, notStarted(serviceNameMCP, blockUnservable(serviceNameMCP, sourcePathMCP, configPath, err)))
		plan.addrs = nil
		plan.endpoints = nil
		return plan
	}
	plan.sourceAccess = policy
	return plan
}

// planSSHStartup resolves standalone SSH startup from tree, the dropped-block
// flag, and ze.ssh.ephemeral. When excluded is true, neither configured SSH
// nor the ephemeral loopback fallback starts (AC-33). Fails closed when the
// source-access policy cannot be built.
func planSSHStartup(tree *zeconfig.Tree, excluded, allowEphemeral bool, configPath string) (infra.SSHExtractedConfig, *sourceaccess.Policy, *serviceNotStarted) {
	if excluded {
		return infra.SSHExtractedConfig{}, nil, nil
	}
	var sshCfg infra.SSHExtractedConfig
	if tree != nil {
		sshCfg = infra.ExtractSSHConfig(tree)
	}
	ephemeralFile := env.Get("ze.ssh.ephemeral")
	if !sshCfg.HasConfig && allowEphemeral {
		if ephemeralFile != "" {
			var sshSettings infra.SSHExtractedConfig
			if tree != nil {
				sshSettings, _ = infra.ExtractSSHSettings(tree)
			}
			sshCfg = infra.SSHExtractedConfig{
				Listen:    "127.0.0.1:0",
				AllowFrom: sshSettings.AllowFrom,
				DenyFrom:  sshSettings.DenyFrom,
				HasConfig: true,
			}
		}
	}
	if !sshCfg.HasConfig {
		return sshCfg, nil, nil
	}
	var lookup policygroup.Lookup
	if tree != nil {
		lookup = zeconfig.PolicyLookup(tree)
	}
	policy, err := sourceaccess.Build(sourcePathSSH, sshCfg.AllowFrom, sshCfg.DenyFrom, lookup)
	if err != nil {
		down := notStarted(serviceNameSSH, blockUnservable(serviceNameSSH, sourcePathSSH, configPath, err))
		return infra.SSHExtractedConfig{}, nil, &down
	}
	return sshCfg, policy, nil
}

// buildAPISourceAccess compiles source-access policies for enabled REST and
// gRPC transports. A transport whose policy fails to build is turned off and
// reported in down (fail closed); the other transport stays unaffected.
func buildAPISourceAccess(tree *zeconfig.Tree, cfg *zeconfig.APIConfig, configPath string) (restPolicy, grpcPolicy *sourceaccess.Policy, down []serviceNotStarted) {
	lookup := zeconfig.PolicyLookup(tree)
	if cfg.RESTOn {
		p, err := sourceaccess.Build(sourcePathREST, cfg.RESTAllowFrom, cfg.RESTDenyFrom, lookup)
		if err != nil {
			down = append(down, notStarted(serviceNameREST, blockUnservable(serviceNameREST, sourcePathREST, configPath, err)))
			cfg.RESTOn = false
			cfg.REST = nil
		} else {
			restPolicy = p
		}
	}
	if cfg.GRPCOn {
		p, err := sourceaccess.Build(sourcePathGRPC, cfg.GRPCAllowFrom, cfg.GRPCDenyFrom, lookup)
		if err != nil {
			down = append(down, notStarted(serviceNameGRPC, blockUnservable(serviceNameGRPC, sourcePathGRPC, configPath, err)))
			cfg.GRPCOn = false
			cfg.GRPC = nil
		} else {
			grpcPolicy = p
		}
	}
	return restPolicy, grpcPolicy, down
}
