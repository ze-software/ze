// Design: docs/architecture/cli/plugin-modes.md — plugin CLI framework
//
// Package cli provides the shared plugin CLI framework.
//
// This package is imported by both plugin packages (to build their CLI handlers
// in register.go) and by cmd/ze/bgp/ (for dispatch). It depends only on the
// registry package (a leaf), not on specific plugin implementations, preventing
// import cycles.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var errZePluginHubTokenMustBe = errors.New("ze.plugin.hub.token must be set")

// BaseConfig creates a PluginConfig pre-filled with common fields from a Registration.
// This eliminates duplication between Registration and PluginConfig in register.go files.
// Plugin-specific handlers (GetYANG, ConfigLogger, RunCLIDecode, etc.) must be set by the caller.
func BaseConfig(reg *registry.Registration) PluginConfig {
	return PluginConfig{
		Name:         reg.Name,
		Features:     reg.Features,
		SupportsNLRI: reg.SupportsNLRI,
		SupportsCapa: reg.SupportsCapa,
		RunEngine:    reg.RunEngine,

		ConfigureMetrics: reg.ConfigureMetrics,
	}
}

// PluginConfig defines the capabilities and handlers for a plugin CLI.
type PluginConfig struct {
	Name     string // Plugin name (e.g., "evpn", "hostname").
	Features string // Space-separated features (e.g., "nlri", "capa yang").

	// Feature support.
	SupportsNLRI bool
	SupportsCapa bool

	// Handlers.
	GetYANG       func() string                                                          // Returns YANG schema.
	ConfigLogger  func(level string)                                                     // Configures plugin logger.
	RunCLIDecode  func(hex string, text bool, out, errW io.Writer) int                   // CLI decode handler.
	RunDecode     func(in io.Reader, out io.Writer) int                                  // Engine decode handler (optional).
	RunEngine     func(conn net.Conn) int                                                // Engine mode handler (single-conn RPC).
	ExtraFlags    func(fs *flag.FlagSet)                                                 // Register extra flags (optional).
	RunCLIWithCtx func(hex string, text bool, out, errW io.Writer, fs *flag.FlagSet) int // CLI decode with flag context (optional).

	// ConfigureMetrics is the registration's hook. In engine mode the plugin
	// runs in its own process, so the hook receives an SDK registry that
	// publishes each metric to the engine under the same name and shape.
	ConfigureMetrics func(reg metrics.Registry)
}

// RunPlugin runs a plugin with the standard CLI interface.
// Returns exit code.
func RunPlugin(cfg PluginConfig, args []string) int {
	return runPlugin(cfg, args, os.Stdout, os.Stderr)
}

// runPlugin is RunPlugin with the output streams named, so a test reads what
// the operator would see on each.
func runPlugin(cfg PluginConfig, args []string, out, errW io.Writer) int {
	fs := flag.NewFlagSet("plugin "+cfg.Name, flag.ExitOnError)
	logLevel := fs.String("log-level", "disabled", "Log level (disabled, debug, info, warn, err)")
	showYang := fs.Bool("yang", false, "Output YANG schema and exit")
	showFeatures := fs.Bool("features", false, "List supported decode features")

	var decodeMode *bool
	if cfg.RunDecode != nil {
		decodeMode = fs.Bool("decode", false, "Engine decode protocol mode (reads commands from stdin)")
	}

	var nlriHex, capaHex *string
	if cfg.SupportsNLRI {
		nlriHex = fs.String("nlri", "", "Decode NLRI hex and output JSON (use - for stdin)")
	} else {
		nlriHex = fs.String("nlri", "", "Decode NLRI hex (not supported by this plugin)")
	}
	if cfg.SupportsCapa {
		capaHex = fs.String("capa", "", "Decode capability hex and output JSON (use - for stdin)")
	} else {
		capaHex = fs.String("capa", "", "Decode capability hex (not supported by this plugin)")
	}
	textOutput := fs.Bool("text", false, "Output human-readable text instead of JSON")

	// Register plugin-specific extra flags.
	if cfg.ExtraFlags != nil {
		cfg.ExtraFlags(fs)
	}

	if err := fs.Parse(args); err != nil {
		return 1
	}

	// Output features if requested.
	if *showFeatures {
		printFeatures(out, cfg.Features)
		return 0
	}

	// Output YANG schema if requested. A plugin with no module of its own
	// refuses here: falling through would start engine mode, which fails on
	// the missing hub connection and tells the operator nothing about --yang.
	if *showYang {
		if cfg.GetYANG == nil {
			noYANGError(errW, cfg.Name, cfg.Features)
			return 1
		}
		printYANG(out, cfg.GetYANG())
		return 0
	}

	// Configure plugin logger.
	if cfg.ConfigLogger != nil {
		cfg.ConfigLogger(*logLevel)
	}

	// Check for unsupported features.
	if *nlriHex != "" && !cfg.SupportsNLRI {
		available := availableFeatures(cfg)
		unsupportedFeatureError(errW, cfg.Name, "nlri", available)
		return 1
	}
	if *capaHex != "" && !cfg.SupportsCapa {
		available := availableFeatures(cfg)
		unsupportedFeatureError(errW, cfg.Name, "capa", available)
		return 1
	}

	// CLI Mode: --nlri or --capa with optional --text.
	hexValue := ""
	if cfg.SupportsNLRI && *nlriHex != "" {
		hexValue = *nlriHex
	} else if cfg.SupportsCapa && *capaHex != "" {
		hexValue = *capaHex
	}

	if hexValue != "" {
		hex, err := resolveHexInput(os.Stdin, hexValue)
		if err != nil {
			writeError(errW, "error: %v", err)
			return 1
		}
		if cfg.RunCLIWithCtx != nil {
			return cfg.RunCLIWithCtx(hex, *textOutput, out, errW, fs)
		}
		return cfg.RunCLIDecode(hex, *textOutput, out, errW)
	}

	// Engine Decode Mode.
	if decodeMode != nil && *decodeMode {
		return cfg.RunDecode(os.Stdin, out)
	}

	// Engine Mode: connect to engine via TLS (preferred) or inherited FDs (legacy).
	conn, err := connFromEnv()
	if err != nil {
		writeError(errW, "error: %v", err)
		return 1
	}
	return cfg.RunEngine(withForkedMetrics(cfg, conn))
}

// withForkedMetrics runs the plugin's ConfigureMetrics with a registry that
// publishes to the engine, makes the same publisher send the subjects that the
// plugin declares, and returns conn carrying it to the SDK plugin RunEngine
// builds. This program links every plugin, so only the subjects whose owner is
// this one are sent. In-process, InjectPluginMetrics hands the hook the
// engine's own registry instead (internal/component/plugin/inprocess.go).
func withForkedMetrics(cfg PluginConfig, conn net.Conn) net.Conn {
	publisher := sdk.NewMetricsPublisher()
	hasSubjects := publisher.PublishSubjects(cfg.Name)
	if cfg.ConfigureMetrics != nil {
		cfg.ConfigureMetrics(publisher)
	} else if !hasSubjects {
		return conn
	}
	return sdk.ConnWithMetrics(conn, publisher)
}

// errNoHexInput reports an empty stdin, as distinct from a failed read.
var errNoHexInput = errors.New("no input on stdin")

// readHexFrom reads a single line of hex from r.
//
// Scan returns false on EOF, on a read error, and on a line longer than
// bufio.MaxScanTokenSize alike, so the error is read back. A hex NLRI above
// 64 KiB is a failed read, not an empty stdin, and reporting it as empty sends
// the operator to look at the wrong end of the pipe.
//
// Err is read back even when Scan SUCCEEDED. A read that fails part way through
// the line still returns the buffered prefix as a final token, so a truncated
// hex blob otherwise decodes as a whole one.
func readHexFrom(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	ok := scanner.Scan()
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("reading hex from stdin: %w", err)
	}
	if !ok {
		return "", errNoHexInput
	}
	return strings.TrimSpace(scanner.Text()), nil
}

// resolveHexInput returns the hex string, reading from r if hexValue is "-".
func resolveHexInput(r io.Reader, hexValue string) (string, error) {
	if hexValue == "-" {
		return readHexFrom(r)
	}
	return hexValue, nil
}

// writeError writes an error message to the given writer.
func writeError(w io.Writer, format string, args ...any) {
	msg := fmt.Sprintf(format+"\n", args...)
	_, err := io.WriteString(w, msg)
	_ = err // CLI output - pipe failure is unrecoverable.
}

// unsupportedFeatureError prints a standard error for unsupported decode features.
func unsupportedFeatureError(w io.Writer, plugin, feature, available string) {
	writeError(w, "error: plugin '%s' does not support --%s (available: %s)",
		plugin, feature, available)
}

// noYANGError prints the refusal of --yang for a plugin that returns no YANG
// module of its own, as an operator error whose fix shows what it does offer.
// The fix is --features only when the plugin declares features: for one that
// declares none, --features prints nothing, so the fix is --help, which lists
// the flags the plugin accepts (the flag set's usage, runPlugin).
func noYANGError(w io.Writer, plugin, features string) {
	fix := "ze plugin " + plugin + " --help"
	if strings.TrimSpace(features) != "" {
		fix = "ze plugin " + plugin + " --features"
	}
	e := opererr.New(
		"plugin '"+plugin+"' declares no YANG module, so --yang has nothing to print",
		"--yang prints the YANG module a plugin returns as its own, and this plugin returns none",
		fix,
	)
	writeError(w, "error: %s", e.Error())
}

// printFeatures prints the plugin's supported features.
func printFeatures(w io.Writer, features string) {
	if features != "" {
		_, err := io.WriteString(w, features+"\n")
		_ = err // CLI output - pipe failure is unrecoverable.
	}
}

// printYANG prints the YANG schema.
func printYANG(w io.Writer, yang string) {
	_, err := io.WriteString(w, yang)
	_ = err // CLI output - pipe failure is unrecoverable.
}

// availableFeatures returns the available features string for error messages.
func availableFeatures(cfg PluginConfig) string {
	var parts []string
	if cfg.SupportsNLRI {
		parts = append(parts, "--nlri")
	}
	if cfg.SupportsCapa {
		parts = append(parts, "--capa")
	}
	if len(parts) == 0 {
		if cfg.GetYANG != nil {
			return "--yang"
		}
		return "none"
	}
	return textbuf.Join(parts, ", ")
}

// connFromEnv returns a connection for RPC communication with the engine.
// Connects to the engine via TLS using ze.plugin.hub.token/host/port env vars.
//
// The engine is authenticated against ze.plugin.ca.pem, the certificate
// authority root the engine puts in every plugin child's environment
// (process.go, startExternal). It FAILS CLOSED: with no root this returns an
// error and no connection, because the next thing written to that socket is
// the plugin's own token. Until 2026-09-04 this path set InsecureSkipVerify
// and wrote the token to whatever answered on the address.
func connFromEnv() (net.Conn, error) {
	token := env.Get("ze.plugin.hub.token")
	if token == "" {
		return nil, errZePluginHubTokenMustBe
	}
	host := env.Get("ze.plugin.hub.host")
	if host == "" {
		host = "127.0.0.1"
	}
	port := env.Get("ze.plugin.hub.port")
	if port == "" {
		port = "12700"
	}
	name := env.Get("ze.plugin.name")
	if name == "" {
		name = "go-plugin"
	}

	cleanupDNS, dnsErr := resolvecli.EnsureOfflineDNS(resolvecli.OfflineDNSOptions{
		OfflineCommand:        "plugin",
		OfflineAddressCommand: "ZE_PLUGIN_HUB_HOST=192.0.2.1 ze plugin",
	})
	if dnsErr != nil {
		return nil, dnsErr
	}
	defer cleanupDNS()

	tlsConf, anchorErr := ipc.TLSConfigWithRoot([]byte(env.Get("ze.plugin.ca.pem")))
	if anchorErr != nil {
		return nil, fmt.Errorf("engine trust anchor: %w", anchorErr)
	}
	if tlsConf.ServerName == "" {
		tlsConf = tlsConf.Clone()
		tlsConf.ServerName = host
	}

	addr := net.JoinHostPort(host, port)
	dialCtx := context.Background()
	rawConn, dialErr := (&network.RealDialer{}).DialContext(dialCtx, "tcp", addr)
	if dialErr != nil {
		return nil, fmt.Errorf("TLS dial %s: %w", addr, dialErr)
	}
	tlsConn := tls.Client(rawConn, tlsConf)
	if hsErr := tlsConn.HandshakeContext(dialCtx); hsErr != nil {
		rawConn.Close() //nolint:errcheck,gosec // cleanup
		return nil, fmt.Errorf("TLS dial %s: %w", addr, hsErr)
	}
	var conn net.Conn = tlsConn

	// Auth: send #0 auth, read response.
	if authErr := ipc.SendAuth(context.Background(), conn, token, name); authErr != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup
		return nil, fmt.Errorf("auth: %w", authErr)
	}

	// Read auth response (raw, no rpc.Conn to avoid reader goroutine).
	buf := make([]byte, 256)
	n, readErr := conn.Read(buf)
	if readErr != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup
		return nil, fmt.Errorf("auth response: %w", readErr)
	}
	if !bytes.Contains(buf[:n], []byte("ok")) {
		conn.Close() //nolint:errcheck,gosec // cleanup
		return nil, fmt.Errorf("auth rejected: %s", string(buf[:n]))
	}

	return conn, nil
}
