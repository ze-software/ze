// Design: docs/architecture/config/syntax.md — config file loading and reactor creation
// Detail: loader_routes.go — BGP route type conversion
// Detail: loader_prefix.go — prefix expansion for route splitting
// Detail: loader_create.go — reactor creation from config tree
// Detail: plugins.go — plugin extraction from config tree

package bgpconfig

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/chaos"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/migration" // init() registers migration function
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// configLogger is the config subsystem logger (lazy initialization).
// Controlled by ze.log.bgp.config environment variable.
// Uses LazyLogger to pick up config file settings applied after init().
var configLogger = slogutil.LazyLogger("bgp.config")

// loadReactor parses config and creates a configured Reactor.
func loadReactor(input string) (*reactor.Reactor, error) {
	result, err := config.LoadConfig(input, "", nil)
	if err != nil {
		return nil, err
	}
	return CreateReactorFromTree(result.Tree, "", "", result.Plugins, nil, false)
}

// CreateReactor creates a Reactor from a config.LoadConfigResult. standalone
// selects self-hosting mode (see reactor.Config.Standalone); production callers
// pass false so the reactor borrows the hub-owned plugin server.
func CreateReactor(cfg *config.LoadConfigResult, configPath string, store storage.Storage, standalone bool) (*reactor.Reactor, error) {
	r, err := CreateReactorFromTree(cfg.Tree, cfg.ConfigDir, configPath, cfg.Plugins, store, standalone)
	if err != nil {
		return nil, err
	}

	// Only a file-configured reactor re-reads its config: Reload and
	// VerifyConfig read the file (createReloadFunc). The tree loader, which
	// reads no file, every reactor already holds (CreateReactorFromTree). Both
	// run one pipeline (reloadPeersFromTree).
	if configPath != "" && configPath != "-" {
		r.SetConfigPath(configPath)
		r.SetReloadFunc(createReloadFunc(store, cfg.CLIPlugins, r.LoadsWhatRan))
		r.SetInstanceFileReloadFunc(createInstanceFileReloadFunc(store, cfg.CLIPlugins, r.LoadsWhatRan))
	}

	return r, nil
}

// LoadReactorWithPlugins parses config with CLI plugins and creates a borrow-mode
// (production) Reactor that expects a hub-injected plugin server before start.
func LoadReactorWithPlugins(store storage.Storage, input, configPath string, cliPlugins []string) (*reactor.Reactor, error) {
	cfg, err := config.LoadConfig(input, configPath, cliPlugins)
	if err != nil {
		return nil, err
	}
	return CreateReactor(cfg, configPath, store, false)
}

// LoadReactorWithPluginsStandalone is LoadReactorWithPlugins for callers that own
// the reactor lifecycle and self-host the plugin server (the le chaos run in-process
// simulation). The reactor creates its own server, signal handler, and starts
// peers inline instead of borrowing a hub-owned server.
func LoadReactorWithPluginsStandalone(store storage.Storage, input, configPath string, cliPlugins []string) (*reactor.Reactor, error) {
	cfg, err := config.LoadConfig(input, configPath, cliPlugins)
	if err != nil {
		return nil, err
	}
	return CreateReactor(cfg, configPath, store, true)
}

// loadReactorFileNoPlugins loads config from file and creates Reactor.
func loadReactorFileNoPlugins(store storage.Storage, path string) (*reactor.Reactor, error) {
	return loadReactorFileWithPlugins(store, path, nil)
}

// loadReactorFileWithPlugins loads config from file and creates a borrow-mode
// (production) Reactor.
func loadReactorFileWithPlugins(store storage.Storage, path string, cliPlugins []string) (*reactor.Reactor, error) {
	return loadReactorFile(store, path, cliPlugins)
}

// loadReactorFile reads the config at path and creates a borrow-mode (production)
// reactor. A standalone reactor comes from LoadReactorWithPluginsStandalone, whose
// callers hold the config text rather than a path.
func loadReactorFile(store storage.Storage, path string, cliPlugins []string) (*reactor.Reactor, error) {
	// A nil store is a loose-file loader, used by offline consumers.
	var data []byte
	var err error

	if store == nil || cliio.IsStdin(path) {
		data, err = cliio.ReadFile(path)
	} else {
		data, err = store.ReadFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	// The runtime validator and the configuration parser read one linked set.
	validator, err := config.YANGValidator()
	if err != nil {
		return nil, err
	}
	plugin.SetYANGValidator(validator)

	cfg, err := config.LoadConfig(string(data), path, cliPlugins)
	if err != nil {
		return nil, err
	}

	return CreateReactor(cfg, path, store, false)
}

// injectChaos wraps the reactor's clock, dialer, and listener with chaos fault injection
// when the coordinator has non-zero chaos seed stored by the hub.
func injectChaos(r *reactor.Reactor, coord registry.CoordinatorAccessor) {
	bs := coord.Bootstrap()
	seed := bs.ChaosSeed
	if seed == 0 {
		return
	}
	rate := bs.ChaosRate
	if rate < 0 {
		rate = 0.1
	}
	resolvedSeed := chaos.ResolveSeed(seed)
	chaosLogger := slogutil.Logger("chaos")
	cfg := chaos.ChaosConfig{Seed: resolvedSeed, Rate: rate, Logger: chaosLogger}
	c, d, l := chaos.NewChaosWrappers(clock.RealClock{}, &network.RealDialer{}, network.RealListenerFactory{}, cfg)
	r.SetClock(c)
	r.SetDialer(d)
	r.SetListenerFactory(l)
	chaosLogger.Info("chaos self-test mode enabled", "seed", resolvedSeed, "rate", rate)
}

// readGRMarker consumes the local restart authorization before setting the restart flags.
// RFC 4724 Section 4.1: reactor uses the expiry to set R bit in OPEN capabilities.
//
// tree is the configuration this start is running, and it answers the second
// half of the Restarting Speaker's signal: whether the forwarding plane kept
// Ze's routes while Ze was down, which is the per-family Forwarding State bit.
// The question goes to the registry rather than to a named forwarding plugin,
// so the engine states no plugin's name (registry.ForwardingStatePreserved).
//
// Both answers are recorded together because the bits mean nothing apart. The
// Forwarding State bit reports on "the previous BGP restart", so a start with
// no marker has nothing to report and the reactor never reads it.
func readGRMarker(r *reactor.Reactor, store storage.Storage, tree map[string]any) {
	if store == nil {
		return
	}
	owner, err := storage.RestartMarkerFor(store)
	if err != nil {
		reportGRMarkerFailure("open", err, grStartupFix)
		return
	}
	consumeGRMarker(r, owner, tree)
}

func consumeGRMarker(r *reactor.Reactor, owner storage.RestartMarkerStorage, tree map[string]any) {
	grant, err := owner.ConsumeRestartMarkerTables(time.Now())
	if err != nil {
		reportGRMarkerFailure("consume", err, grStartupFix)
		return
	}
	if grant.RoutesFailure != nil {
		reportGRRoutesFailure(grant.RoutesFailure)
	}
	expiry := grant.Deadlines[networkinstance.DefaultTableID]
	if expiry.IsZero() {
		return
	}
	preserved := registry.ForwardingStatePreserved(tree)
	r.SetRestartUntil(expiry)
	r.SetForwardingPreserved(preserved)
	slogutil.Logger("bgp.gr").Info("GR restart marker found", "expires", expiry, "forwarding-preserved", preserved)
}

const grStartupFix = "ze show errors"

// reportGRMarkerFailure records the rejected storage operation and its cause.
func reportGRMarkerFailure(operation string, err error, fix string) {
	var message textbuf.Buffer
	message.Str("BGP could not ").Str(operation).Str(" its graceful restart marker: ").Err(err)
	if operation == "prepare" {
		message.Str(". Correct the filesystem failure and restart the capability provider before retrying the original request.")
	} else {
		message.Str(". BGP started cold. Inspect the reported filesystem failure. The next graceful restart capability declaration retries the local reservation.")
	}
	problem := message.String()
	slogutil.Logger("bgp.gr").Warn(problem, "code", reactor.CodeDoctorBGPGRMarker, "fix", fix)
	report.RaiseErrorFix(reportSourceBGP, reactor.CodeDoctorBGPGRMarker, "GR marker "+operation, report.FitMessage(problem), fix)
}

// reportGRRoutesFailure records a failure of the retained-routes file alone.
// The restart marker is good, so neither the restart nor the start is refused.
func reportGRRoutesFailure(err error) {
	var message textbuf.Buffer
	message.Str("BGP could not use the file of routes it retains across a restart: ").Err(err)
	message.Str(". The graceful restart continues, and a route of another protocol can replace a retained BGP route before BGP selects routes again. Correct the filesystem failure before the next planned restart.")
	problem := message.String()
	slogutil.Logger("bgp.gr").Warn(problem, "code", reactor.CodeDoctorBGPGRMarker, "fix", grStartupFix)
	report.RaiseErrorFix(reportSourceBGP, reactor.CodeDoctorBGPGRMarker, "GR retained routes", report.FitMessage(problem), grStartupFix)
}

// formatResponseData converts a command response Data value to a JSON string.
// Its one caller passes plugin.Response.Data, which is a plugin.ResponseData:
// every payload is a map, a slice, or a struct, so the value is always encoded
// rather than passed through.
func formatResponseData(data any) string {
	if data == nil {
		return ""
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", data)
	}
	return string(b)
}

// collectPrefixWarnings gathers BGP-sourced prefix warnings for the login banner.
// Reads from the report bus instead of per-peer state. Two kinds: stale prefix
// data (raised at peer add via report.RaiseWarning) and active threshold
// exceeded (raised by Session.applyPrefixCheck on the upward edge).
//
// If exactly one warning exists, the specific detail is shown.
// If more than one, a count is shown with the command to investigate.
//
// Malformed prefix-threshold subjects (missing the composite "<addr>/<family>"
// form) are skipped with a debug log rather than producing visually broken
// banner lines. Producers in this codebase always use the composite form;
// the skip handles future producers and protects the operator UI.
func collectPrefixWarnings(rl plugin.ReactorIntrospector) []LoginWarning {
	peerNames := buildPeerNameLookup(rl)
	issues := report.Warnings()

	var warnings []LoginWarning
	for i := range issues {
		issue := &issues[i]
		if issue.Source != reportSourceBGP {
			continue
		}
		switch issue.Code {
		case reactor.CodeDoctorBGPPrefixStale:
			label := peerLabelFromSubject(issue.Subject, peerNames)
			var tb textbuf.Buffer
			warnings = append(warnings, LoginWarning{
				Message: tb.Str(label).Str(" has stale prefix data (updated ").Str(detailString(issue.Detail, "updated")).Byte(')').String(),
				Command: tb.Reset().Str("set bgp peer ").Str(issue.Subject).Str(" prefix").String(),
			})
		case reactor.CodeDoctorBGPPrefixThreshold:
			peerAddr, fam, ok := splitThresholdSubject(issue.Subject)
			if !ok {
				configLogger().Debug("skipping malformed prefix-threshold subject in banner",
					"subject", issue.Subject)
				continue
			}
			label := peerLabelFromSubject(peerAddr, peerNames)
			var tb textbuf.Buffer
			warnings = append(warnings, LoginWarning{
				Message: tb.Str(label).Byte(' ').Str(fam).Str(" prefix count exceeds warning threshold").String(),
			})
		}
	}

	if len(warnings) == 0 {
		return nil
	}
	if len(warnings) == 1 {
		return warnings
	}
	return []LoginWarning{{
		Message: textbuf.IntStr(int64(len(warnings)), " warnings"),
		Command: "show warnings",
	}}
}

// buildPeerNameLookup walks the reactor peers once to build a peer-address-to-
// peer map, used to enrich bus warnings (which only carry the peer address)
// with the human-readable peer name from config. Stores PeerInfo by value
// (not pointer) so the map's lifetime does not depend on the lifetime of the
// slice returned by rl.Peers().
func buildPeerNameLookup(rl plugin.ReactorIntrospector) map[string]plugin.PeerInfo {
	if rl == nil {
		return nil
	}
	peers := rl.Peers()
	out := make(map[string]plugin.PeerInfo, len(peers))
	for i := range peers {
		out[peers[i].Address.String()] = peers[i]
	}
	return out
}

// peerLabelFromSubject returns a human-readable peer label given the peer
// address from a bus subject and the name lookup map. Falls back to the
// raw address when the peer is not found in the lookup (e.g., already removed).
func peerLabelFromSubject(addr string, lookup map[string]plugin.PeerInfo) string {
	if p, ok := lookup[addr]; ok {
		return peerLabel(&p)
	}
	var tb textbuf.Buffer
	return tb.Str("peer ").Str(addr).String()
}

// splitThresholdSubject parses the composite subject "<addr>/<afi>/<safi>"
// into peer address and family string. Returns ok=false when the format
// does not match (no "/", or "/" at start or end). Callers must check ok
// before using the returned values; malformed subjects should be skipped
// rather than producing broken UI text.
func splitThresholdSubject(subject string) (peerAddr, family string, ok bool) {
	idx := strings.Index(subject, "/")
	if idx <= 0 || idx == len(subject)-1 {
		return subject, "", false
	}
	return subject[:idx], subject[idx+1:], true
}

// detailString returns the string value of detail[key], or "" if missing or
// not a string. Used for safe extraction of bus-detail fields in user-facing text.
func detailString(detail map[string]any, key string) string {
	if detail == nil {
		return ""
	}
	v, ok := detail[key]
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// peerLabel returns a human-readable label for a peer (name or IP + AS).
// A dynamic peer whose AS is not yet negotiated is labeled "(AS unknown)".
func peerLabel(p *plugin.PeerInfo) string {
	var b textbuf.Buffer
	b.Str("peer ")
	if p.Name == "" {
		b.Addr(p.Address)
	} else {
		b.Str(p.Name)
	}
	b.Str(" (AS")
	if peerAS, known := p.PeerAS.ASN(); known {
		b.Int(int64(peerAS))
	} else {
		b.Str(" unknown")
	}
	return b.Byte(')').String()
}
