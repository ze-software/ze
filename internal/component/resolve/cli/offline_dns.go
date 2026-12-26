// Design: docs/architecture/resolve.md -- offline CLI DNS precedence and local ze.conf lookup
// Design: docs/architecture/config/environment.md -- CLI > env (dot > underscore) > config precedence
// Related: local_servers.go -- explicit --server helper
// Related: internal/core/network/source/nameserver.go -- ParseNameServerSpecs
// Related: internal/core/network/source/refusal.go -- NoServerOfflineCommand refusal

package cli

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	configstorage "github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	internalresolve "github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	envKeySystemNameServer  = "ze.system.name-server"
	envNormSystemNameServer = "ze_system_name_server"

	offlineLayerCLI    = "cli"
	offlineLayerEnv    = "env"
	offlineLayerConfig = "config"

	exampleDNSServerIP       = "192.0.2.53"
	exampleNameServerFlagVal = "192.0.2.53 source-address auto"
)

// OfflineDNSOptions configures offline CLI DNS resolution and refusal rendering.
type OfflineDNSOptions struct {
	// OfflineCommand is the command tail after "ze" for the Section 4 3-way
	// refusal (for example "cli --host router1.example.net").
	OfflineCommand string
	// OfflineAddressCommand is the address-form alternative for the Section 4
	// refusal (for example "ze cli --host 192.0.2.1").
	OfflineAddressCommand string
	// Store optionally supplies an already-open zefs store (for example from
	// ze start --web-only) when locating the standard local ze.conf.
	Store configstorage.Storage
	// ConfigTree optionally supplies an already-parsed configuration tree
	// (for example the configuration checked by offline ze doctor). When
	// non-nil, the config layer reads system name-server entries directly
	// from ConfigTree rather than hunting for a local ze.conf on disk.
	ConfigTree *zeconfig.Tree
	// Logger receives WARN on env key overlaps and INFO on cross-layer
	// overrides. Defaults to slogutil.Logger("resolve") when nil.
	Logger *slog.Logger
}

// OfflineDNSResult holds the winning offline DNS server list and the layer
// ("cli", "env", "config", or "") that supplied it. When no usable server is
// selected, FirstSourcelessConfigured names the first system name-server entry
// in the config layer that lacked a usable source-address.
type OfflineDNSResult struct {
	Servers                   []resolveDNS.Server
	Source                    string
	FirstSourcelessConfigured string
}

// ResolveOfflineNameServers resolves DNS servers for an offline CLI command
// strictly under CLI > env (dot > underscore) > local ze.conf precedence.
//
// It emits a WARN log when both dotted (ze.system.name-server) and underscored
// (ZE_SYSTEM_NAME_SERVER) environment variables are set, and an INFO log when a
// higher-priority layer overrides a lower-priority layer. Hostnames supplied as
// DNS servers are refused with an operator error naming an IP address in its fix.
func ResolveOfflineNameServers(opts OfflineDNSOptions) (OfflineDNSResult, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slogutil.Logger("resolve")
	}

	cliVal, hasCLI := findCLINameServerOverride()
	envVal, hasEnv := findEnvNameServerOverride(logger)
	var cfgServers []resolveDNS.Server
	var firstSourceless string
	if opts.ConfigTree != nil {
		cfgServers, firstSourceless = parseNameServersFromTree(opts.ConfigTree)
	} else {
		cfgServers, firstSourceless = readLocalConfigNameServers(opts.Store)
	}

	if hasCLI {
		specs, err := network.ParseNameServerSpecs(cliVal)
		if err != nil {
			if opErr, ok := errors.AsType[*opererr.Error](err); ok {
				return OfflineDNSResult{}, opErr
			}
			return OfflineDNSResult{}, opererr.Wrap(
				err,
				"invalid --system-name-server value",
				"a DNS server must be a valid IP address (with optional port)",
				`--system-name-server "`+exampleNameServerFlagVal+`"`,
			)
		}
		formatted := network.FormatNameServerSpecs(specs)
		if hasEnv {
			logOfflineLayerOverride(logger, offlineLayerCLI, offlineLayerEnv, formatted)
		}
		if len(cfgServers) > 0 {
			logOfflineLayerOverride(logger, offlineLayerCLI, offlineLayerConfig, formatted)
		}
		return OfflineDNSResult{
			Servers: specsToDNSServers(specs),
			Source:  offlineLayerCLI,
		}, nil
	}

	if hasEnv {
		specs, err := network.ParseNameServerSpecs(envVal)
		if err != nil {
			if opErr, ok := errors.AsType[*opererr.Error](err); ok {
				return OfflineDNSResult{}, opErr
			}
			return OfflineDNSResult{}, opererr.Wrap(
				err,
				"invalid ze.system.name-server value",
				"a DNS server must be a valid IP address (with optional port)",
				`--system-name-server "`+exampleNameServerFlagVal+`"`,
			)
		}
		if len(cfgServers) > 0 {
			formatted := network.FormatNameServerSpecs(specs)
			logOfflineLayerOverride(logger, offlineLayerEnv, offlineLayerConfig, formatted)
		}
		return OfflineDNSResult{
			Servers: specsToDNSServers(specs),
			Source:  offlineLayerEnv,
		}, nil
	}

	if len(cfgServers) > 0 {
		return OfflineDNSResult{
			Servers: cfgServers,
			Source:  offlineLayerConfig,
		}, nil
	}

	return OfflineDNSResult{
		FirstSourcelessConfigured: firstSourceless,
	}, nil
}

// HasOfflineDNSServer reports whether --system-name-server,
// ze.system.name-server / ZE_SYSTEM_NAME_SERVER, or the standard local ze.conf
// currently supplies at least one valid DNS server.
func HasOfflineDNSServer() bool {
	res, err := ResolveOfflineNameServers(OfflineDNSOptions{
		Logger: slog.New(slog.DiscardHandler),
	})
	// refuse-by-default: guards cmdIRR -- returning false keeps --system-name-server in the suggested fix when offline DNS resolution errored
	if err != nil {
		return false
	}
	return len(res.Servers) > 0
}

// ValidateServerIPFlag validates a single DNS server flag value (--server or
// --dns-server) as an IP address (with optional port). Hostnames are refused
// because a DNS server cannot be looked up by name.
func ValidateServerIPFlag(raw, fixCommand string) (resolveDNS.Server, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return resolveDNS.Server{}, opererr.New(
			"DNS server address is empty",
			"specify a DNS server IP address",
			fixCommand,
		)
	}
	if strings.ContainsAny(trimmed, ", \t\n\r") {
		return resolveDNS.Server{}, opererr.New(
			"DNS server "+strconv.Quote(trimmed)+" must be a single IP address",
			"a DNS server flag accepts one IP address (with optional port), never a hostname or list",
			fixCommand,
		)
	}
	specs, err := network.ParseNameServerSpecs(trimmed)
	if err != nil {
		return resolveDNS.Server{}, opererr.New(
			"DNS server "+strconv.Quote(trimmed)+" is not a valid IP address",
			"a DNS server cannot be looked up by name, so only IP addresses (with optional port) are accepted",
			fixCommand,
		)
	}
	if len(specs) != 1 {
		return resolveDNS.Server{}, opererr.New(
			"DNS server "+strconv.Quote(trimmed)+" must be a single IP address",
			"a DNS server flag accepts one IP address (with optional port)",
			fixCommand,
		)
	}
	return resolveDNS.Server{
		Address: specs[0].Address,
		Source:  network.SourceAddressAuto(),
	}, nil
}

// DNSClientAdapter adapts a resolveDNS.Resolver to network.DNSClient. When
// resolver has no active servers, queries return refuseFn(name).
func DNSClientAdapter(resolver *resolveDNS.Resolver, refuseFn network.NoServerRefusalFunc) network.DNSClient {
	return network.DNSClientFunc(func(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if resolver == nil {
			return nil, 0, "", refuseNoServer(refuseFn, name)
		}
		if len(resolver.Servers()) == 0 {
			return nil, 0, "", refuseNoServer(refuseFn, name)
		}
		records, ttl, status, err := resolver.ResolveWithTTLWithin(ctx, name, qtype)
		if err != nil {
			return nil, 0, "", err
		}
		return records, ttl, status.String(), nil
	})
}

// OfflineNoServerRefusal builds the Section 4 3-way refusal callback for an
// offline CLI command that needs DNS when no server is configured.
func OfflineNoServerRefusal(opts OfflineDNSOptions) network.NoServerRefusalFunc {
	return func(target string) *opererr.Error {
		return network.NoServerError(target, network.NoServerSpec{
			Reason:                network.NoServerOfflineCommand,
			OfflineCommand:        opts.OfflineCommand,
			OfflineAddressCommand: opts.OfflineAddressCommand,
		})
	}
}

// InitOfflineDNS resolves offline DNS servers under CLI > env > config,
// registers a DNS client into network.RegisterDNSClient when at least one
// server exists, and registers the Section 4 offline refusal callback.
// The returned cleanup function restores prior process-wide registrations and
// closes any resolver created by this call.
func InitOfflineDNS(opts OfflineDNSOptions) (func(), error) {
	res, err := ResolveOfflineNameServers(opts)
	if err != nil {
		return func() {}, err
	}

	refuseFn := OfflineNoServerRefusal(opts)
	restoreRefusal := network.RegisterNoServerRefusal(refuseFn)

	var resolver *resolveDNS.Resolver
	var restoreClient func()
	if len(res.Servers) > 0 {
		resolver = resolveDNS.NewResolver(resolveDNS.ResolverConfig{})
		resolver.SetServerEntries(res.Servers)
		restoreClient = network.RegisterDNSClient(DNSClientAdapter(resolver, refuseFn))
	} else {
		restoreClient = network.RegisterDNSClient(nil)
	}

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			restoreClient()
			restoreRefusal()
			if resolver != nil {
				resolver.Close()
			}
		})
	}
	return cleanup, nil
}

// EnsureOfflineDNS initializes offline CLI DNS resolution only when no
// process-wide DNS client is already registered (leaving a running daemon or
// test-installed DNS client untouched).
func EnsureOfflineDNS(opts OfflineDNSOptions) (func(), error) {
	if network.CurrentDNSClient() != nil {
		return func() {}, nil
	}
	return InitOfflineDNS(opts)
}

func refuseNoServer(refuseFn network.NoServerRefusalFunc, name string) error {
	if refuseFn != nil {
		return refuseFn(name)
	}
	return network.NoServerError(name, network.NoServerSpec{
		Reason: network.NoServerOfflineCommand,
	})
}

func findCLINameServerOverride() (string, bool) {
	entries := env.CLIOverrideEntries()
	val := ""
	found := false
	for _, e := range entries {
		if env.Normalize(e.Name) != envNormSystemNameServer {
			continue
		}
		val = e.Value
		found = true
	}
	return val, found
}

func findEnvNameServerOverride(logger *slog.Logger) (string, bool) {
	scan := env.ScanInherited()
	for _, ov := range scan.Overlaps {
		if !isSystemNameServerOverlap(ov) {
			continue
		}
		shadowed := strings.Join(ov.Shadowed, ", ")
		fix := "unset " + strings.Join(ov.Shadowed, " ")
		logger.Warn("overlapping environment variables for "+envKeySystemNameServer+"; using "+ov.WinnerName,
			"code", diagnostic.CodeDoctorEnvKeyOverlap,
			"key", envKeySystemNameServer,
			"winner", ov.WinnerName,
			"shadowed", shadowed,
			"fix", fix)
	}
	for _, d := range scan.Deferred {
		if env.Normalize(d.Name) == envNormSystemNameServer {
			return d.Value, true
		}
	}
	return "", false
}

func isSystemNameServerOverlap(ov env.OverlapFinding) bool {
	if env.Normalize(ov.CanonicalKey) == envNormSystemNameServer {
		return true
	}
	if env.Normalize(ov.WinnerName) == envNormSystemNameServer {
		return true
	}
	for _, s := range ov.Shadowed {
		if env.Normalize(s) == envNormSystemNameServer {
			return true
		}
	}
	return false
}

func logOfflineLayerOverride(logger *slog.Logger, winningLayer, overriddenLayer, value string) {
	logger.Info("setting overridden by higher-priority layer",
		"key", envKeySystemNameServer,
		"winning_layer", winningLayer,
		"overridden_layer", overriddenLayer,
		"value", value)
}

func specsToDNSServers(specs []network.NameServerSpec) []resolveDNS.Server {
	servers := make([]resolveDNS.Server, len(specs))
	for i, s := range specs {
		servers[i] = resolveDNS.Server{
			Address: s.Address,
			Source:  s.Source,
		}
	}
	return servers
}

func readLocalConfigNameServers(store configstorage.Storage) (servers []resolveDNS.Server, firstSourceless string) {
	data := readLocalConfigBytes(store)
	if len(data) == 0 {
		return nil, ""
	}
	return parseNameServersFromConfigBytes(data)
}

func readLocalConfigBytes(store configstorage.Storage) []byte {
	// 1. Explicit --config-file / ze.config.file / ZE_CONFIG_FILE.
	if explicit := strings.TrimSpace(paths.DefaultConfigFile()); explicit != "" {
		resolved, err := internalresolve.DefaultConfig(nil)
		// refuse-by-default: guards ResolveOfflineNameServers -- an unresolved config path supplies zero DNS servers so lookup fails closed
		if err != nil {
			return nil
		}
		if resolved == "" {
			return nil
		}
		dir := filepath.Dir(resolved)
		base := filepath.Base(resolved)
		if data := readRootedConfigFile(dir, base); len(data) > 0 {
			return data
		}
		if store != nil {
			if data, readErr := store.ReadFile(base); readErr == nil {
				return data
			}
		}
		roStore, openErr := configstorage.OpenReadOnly(dir, dir)
		// refuse-by-default: guards ResolveOfflineNameServers -- an absent or unreadable store supplies zero DNS servers so lookup fails closed
		if openErr != nil {
			return nil
		}
		defer func() { _ = roStore.Close() }()
		if data, readErr := roStore.ReadFile(base); readErr == nil {
			return data
		}
		return nil
	}

	// 2. Caller-provided store (for example from ze start --web-only).
	if store != nil {
		if data := readDefaultConfigFromStore(store); len(data) > 0 {
			return data
		}
	}

	// 3. --config-dir / ze.config.dir / ZE_CONFIG_DIR / binary-relative default.
	dir := internalresolve.StoreDir("")
	if dir == "" {
		return nil
	}

	if store == nil {
		if roStore, openErr := configstorage.OpenReadOnly(dir, dir); openErr == nil {
			data := readDefaultConfigFromStore(roStore)
			_ = roStore.Close()
			if len(data) > 0 {
				return data
			}
		}
	}

	return readRootedConfigFile(dir, internalresolve.DefaultConfigName)
}

func readRootedConfigFile(dir, name string) []byte {
	root, err := os.OpenRoot(dir)
	// refuse-by-default: guards ResolveOfflineNameServers -- an absent or unreadable config directory supplies zero DNS servers so lookup fails closed
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(name)
	// refuse-by-default: guards ResolveOfflineNameServers -- an absent or unreadable config file supplies zero DNS servers so lookup fails closed
	if err != nil {
		return nil
	}
	return data
}

func readDefaultConfigFromStore(store configstorage.Storage) []byte {
	name, err := internalresolve.DefaultConfig(store)
	// refuse-by-default: guards ResolveOfflineNameServers -- an unreadable instance name supplies zero DNS servers so lookup fails closed
	if err != nil {
		return nil
	}
	if name == "" {
		return nil
	}
	data, err := store.ReadFile(name)
	// refuse-by-default: guards ResolveOfflineNameServers -- an absent or unreadable stored config supplies zero DNS servers so lookup fails closed
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return nil
	}
	return data
}

func parseNameServersFromConfigBytes(data []byte) (servers []resolveDNS.Server, firstSourceless string) {
	tree, err := zeconfig.ParseTreeForValidation(string(data))
	// refuse-by-default: guards ResolveOfflineNameServers -- an unparseable config supplies zero DNS servers so lookup fails closed
	if err != nil {
		return nil, ""
	}
	return parseNameServersFromTree(tree)
}

func parseNameServersFromTree(tree *zeconfig.Tree) (servers []resolveDNS.Server, firstSourceless string) {
	if tree == nil {
		return nil, ""
	}
	sys := tree.GetContainer("system")
	if sys == nil {
		return nil, ""
	}
	entries := sys.GetListOrdered("name-server")
	if len(entries) == 0 {
		return nil, ""
	}

	servers = make([]resolveDNS.Server, 0, len(entries))
	for _, entry := range entries {
		addr := sys.ListEntryKey("name-server", entry.Key)
		if addr == "" {
			continue
		}
		specs, specErr := network.ParseNameServerSpecs(addr)
		if specErr != nil {
			continue
		}
		if len(specs) != 1 {
			continue
		}
		if entry.Value == nil {
			if firstSourceless == "" {
				firstSourceless = specs[0].Address
			}
			continue
		}
		rawSrc, hasSrc := entry.Value.Get("source-address")
		if !hasSrc {
			if firstSourceless == "" {
				firstSourceless = specs[0].Address
			}
			continue
		}
		if strings.TrimSpace(rawSrc) == "" {
			if firstSourceless == "" {
				firstSourceless = specs[0].Address
			}
			continue
		}
		src, srcErr := network.ParseSourceAddress(rawSrc)
		if srcErr != nil {
			if firstSourceless == "" {
				firstSourceless = specs[0].Address
			}
			continue
		}
		if src.IsListener() {
			if firstSourceless == "" {
				firstSourceless = specs[0].Address
			}
			continue
		}
		if network.CheckSourceFamily(src, specs[0].Address) != nil {
			if firstSourceless == "" {
				firstSourceless = specs[0].Address
			}
			continue
		}
		servers = append(servers, resolveDNS.Server{
			Address: specs[0].Address,
			Source:  src,
		})
	}
	if len(servers) == 0 {
		return nil, firstSourceless
	}
	return servers, firstSourceless
}

// formatOfflineResolveSubcommand builds the command tail after "ze " for
// offline resolve refusal messages without embedding unprefixed CLI literals.
func formatOfflineResolveSubcommand(sub, flagName, flagValue, op, arg string) string {
	var b textbuf.Buffer
	b.Str("resolve ").Str(sub).Byte(' ').Str(flagName).Byte(' ').Str(flagValue).Byte(' ').Str(op).Byte(' ').Str(arg)
	return b.String()
}
