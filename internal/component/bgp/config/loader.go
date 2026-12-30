// Design: docs/architecture/config/syntax.md — config file loading and reactor creation
// Detail: loader_routes.go — BGP route type conversion
// Detail: loader_prefix.go — prefix expansion for route splitting
// Detail: loader_create.go — reactor creation from config tree
// Detail: plugins.go — plugin extraction from config tree

package bgpconfig

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ze-software/ze/internal/chaos"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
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

// restartLogger answers the logger of graceful restart. Tests replace it.
var restartLogger = func() *slog.Logger { return slogutil.Logger("bgp.gr") }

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

// readGRMarker gives the reactor what this start learned from the restart record
// before setting the restart flags. The first reactor of the daemon takes what
// BGP's start hook found. A later one, and one in a process whose plugin server
// ran no hook, uses up the record itself.
//
// The record says two separate things. Whether BGP ran before on this database
// decides the Restart State bit, and no window limits it. The expiry of a
// planned restart limits the Forwarding State bit and the retained routes.
//
// The Forwarding State bit reports on "the previous BGP restart", so a start with
// no unexpired grant has nothing to report. With one, the reactor decides the bit
// for each family (Reactor.forwardingStateKept).
func readGRMarker(r *reactor.Reactor, store storage.Storage) {
	if start := retainedroutes.TakeStart(); start != nil {
		applyRestartStart(r, start)
		return
	}
	if store == nil {
		return
	}
	owner, err := storage.RestartMarkerFor(store)
	if err != nil {
		retainedroutes.ReportMarkerFailure(retainedroutes.OperationOpen, err, grStartupFix)
		return
	}
	consumeGRMarker(r, owner)
}

func consumeGRMarker(r *reactor.Reactor, owner storage.RestartMarkerStorage) {
	applyRestartStart(r, retainedroutes.WithoutHook(owner))
}

// applyRestartStart sets the restart window of the default instance. That of a
// named one also needs its device, which bgp/plugin asks about when it applies
// the instance (applyStartupGRMarkers).
func applyRestartStart(r *reactor.Reactor, start *retainedroutes.Start) {
	r.SetRestartStart(start)
	deadlines := start.Deadlines()
	expiry := deadlines[networkinstance.DefaultTableID]
	if expiry.IsZero() {
		if !start.RanBefore() {
			return
		}
		// A named instance can have a window where the default one has none. Its
		// peers can be told that forwarding was preserved, and its own line says so
		// (applyStartupGRMarkers).
		if len(deadlines) > 0 {
			restartLogger().Info("BGP restarted: each peer with graceful restart is told so until its session is back. Those in the default network instance are also told that no forwarding state was preserved there, except where the configuration sets the Forwarding State bit")
		} else {
			restartLogger().Info("BGP restarted: each peer with graceful restart is told so until its session is back, and that no forwarding state was preserved, except where the configuration sets the Forwarding State bit")
		}
		return
	}
	// It says whether there is a family that every FIB writer of it keeps. False does
	// not say that the routes are lost: one writer can keep them where another loses
	// the same family. What the neighbors are told is decided for each family later
	// (Reactor.logForwardingStateClear).
	familyKept := start.ForwardingPreserved()
	r.SetRestartUntil(expiry)
	r.SetForwardingPreserved(familyKept)
	restartLogger().Info("GR restart marker found", "expires", expiry, "family-kept-by-all-its-fib-writers", familyKept)
}

const grStartupFix = retainedroutes.StartupFix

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
