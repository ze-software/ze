// Design: docs/architecture/appliance/builder.md -- ZeFS assembly with config layering

package appliance

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/authorizedkeys"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

func init() {
	cmdAssemble = runAssemble
}

func runAssemble(args []string) int {
	fs := flag.NewFlagSet("appliance assemble", flag.ContinueOnError)
	keepFlag := fs.Bool("keep", false, "Retain database.zefs after assembly (contains plaintext secrets)")
	systemNameServerFlag := fs.String(initFlagSystemNameServer, "", "First-start DNS server IP for managed mode (e.g. \"192.0.2.53 source-address auto\")")

	fs.Usage = func() {
		textbuf.New().Str("Usage: ").Str(kernelbuilder.HostDriver).Str(" appliance assemble [options] <name>\n\n").StdErr() //nolint:errcheck // usage text
		fmt.Fprintf(os.Stderr, "Options:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "error: requires <name>\n")
		fs.Usage()
		return exitError
	}

	name := fs.Arg(0)
	dir := getBaseDir()

	cfg, err := LoadConfig(ConfigPath(dir, name))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	var passphrase []byte
	if isEncrypted(dir, name) {
		var resolveErr error
		passphrase, _, resolveErr = ResolvePassphrase(nil)
		if resolveErr != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", resolveErr)
			return exitError
		}
		defer ZeroBytes(passphrase)
	}

	dbPath := databasePath(dir, name)
	if code := assembleZeFS(dir, name, cfg, passphrase, dbPath, *systemNameServerFlag); code != exitOK {
		return code
	}

	if *keepFlag {
		fmt.Fprintf(os.Stderr, "WARNING: database.zefs retained (contains plaintext secrets, delete when done)\n")
	} else {
		os.Remove(dbPath) //nolint:errcheck // best-effort
		fmt.Fprintf(os.Stderr, "database.zefs assembled (contains plaintext secrets, auto-deleted)\n")
	}

	return exitOK
}

func assembleZeFS(baseDir, name string, cfg *applianceConfig, passphrase []byte, dbPath, dnsFlag string) int {
	managedHub, managedDNS, code := resolveManagedAssemblyKeys(name, cfg, dnsFlag)
	if code != exitOK {
		return code
	}

	passwordHash, err := readSecret(secretFilePath(baseDir, name, "password.hash"), passphrase)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read password hash: %v\n", err)
		return exitError
	}
	defer ZeroBytes(passwordHash)

	certPEM, err := os.ReadFile(filepath.Join(tLSDir(baseDir, name), "cert.pem")) //nolint:gosec // appliance secret
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read cert: %v\n", err)
		return exitError
	}

	keyPEM, err := readSecret(filepath.Join(tLSDir(baseDir, name), "key.pem"), passphrase)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read key: %v\n", err)
		return exitError
	}
	defer ZeroBytes(keyPEM)

	seedConfig, err := resolveSeedConfig(baseDir, name, cfg)
	if err != nil {
		var fix, message textbuf.Buffer
		failure := opererr.Wrap(err, "appliance seed configuration cannot be read", "Make this named appliance's config-base file readable before assembling its configuration", fix.Str(kernelbuilder.HostDriver+" appliance assemble ").Str(name).String())
		message.Str("error: ").Err(failure).Byte('\n').StdErr() //nolint:errcheck // The command is returning failure.
		return exitError
	}
	authKeysPath := secretFilePath(baseDir, name, "authorized_keys")
	authData, err := os.ReadFile(authKeysPath) //nolint:gosec // Named appliance public credentials.
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			var fix, message textbuf.Buffer
			failure := opererr.Wrap(err, "appliance SSH public keys cannot be read", "Repair the authorized_keys file in this named appliance's secrets directory before building its login credentials", fix.Str(kernelbuilder.HostDriver+" appliance assemble ").Str(name).String())
			message.Str("error: ").Err(failure).Byte('\n').StdErr() //nolint:errcheck // The command is returning failure.
			return exitError
		}
	}
	if _, err := authorizedkeys.Parse(authData); err != nil {
		var message textbuf.Buffer
		message.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // The command is returning failure.
		return exitError
	}

	// The seed is an offline artifact. Publish only a complete replacement,
	// without retaining extra copies of its plaintext secrets after a rebuild.
	staging, err := os.MkdirTemp(filepath.Dir(dbPath), ".ze-seed-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: stage database: %v\n", err)
		return exitError
	}
	defer os.RemoveAll(staging) //nolint:errcheck // Remove private staging on every error path.
	stagedPath := filepath.Join(staging, "database.zefs")
	store, err := storage.CreateBlob(stagedPath, zefs.Spare(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: create database: %v\n", err)
		return exitError
	}

	managedValue := "false"
	if cfg.Managed {
		managedValue = "true"
	}

	entries := []struct{ key, value string }{
		{zefs.KeySSHUsername.Key(cfg.SSH.Host, cfg.SSH.Port), cfg.Credentials.Username},
		{zefs.KeySSHPassword.Key(cfg.SSH.Host, cfg.SSH.Port), string(passwordHash)},
		{zefs.KeyLocalAdminUsername.Pattern, cfg.Credentials.Username},
		{zefs.KeyLocalAdminPassword.Pattern, string(passwordHash)},
		{zefs.KeySSHDefault.Pattern, func() string { var tb textbuf.Buffer; return tb.Str(cfg.SSH.Host).Byte('/').Str(cfg.SSH.Port).String() }()},
		{zefs.KeyInstanceName.Pattern, cfg.Identity.Name},
		{zefs.KeyInstanceManaged.Pattern, managedValue},
		{zefs.KeyWebCert.Pattern, string(certPEM)},
		{zefs.KeyWebKey.Pattern, string(keyPEM)},
	}

	if seedConfig != "" {
		entries = append(entries,
			struct{ key, value string }{zefs.KeyFileTemplate.Key("ze.conf"), seedConfig},
			struct{ key, value string }{zefs.KeyConfigLastKnownGood.Pattern, configHash(seedConfig)},
		)
	}

	if !cfg.Credentials.AdminEnabled {
		entries = append(entries, struct{ key, value string }{
			zefs.KeyInstanceAdminDisabled.Pattern, "true",
		})
	}

	if len(authData) > 0 {
		entries = append(entries, struct{ key, value string }{
			zefs.KeyLocalAdminAuthorizedKeys.Pattern, string(authData),
		})
	}

	if managedHub != "" {
		entries = append(entries, struct{ key, value string }{
			zefs.KeyManagedHubAddress.Pattern, managedHub,
		})
	}

	if managedDNS != "" {
		entries = append(entries, struct{ key, value string }{
			zefs.KeyManagedFirstStartDNS.Pattern, managedDNS,
		})
	}

	for _, e := range entries {
		if writeErr := store.WriteKey(e.key, []byte(e.value)); writeErr != nil {
			fmt.Fprintf(os.Stderr, "error: write %s: %v\n", e.key, writeErr)
			store.Close() //nolint:errcheck // cleanup
			return exitError
		}
	}

	if err := store.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "error: close database: %v\n", err)
		return exitError
	}

	if err := os.Rename(stagedPath, dbPath); err != nil {
		fmt.Fprintf(os.Stderr, "error: publish database: %v\n", err)
		return exitError
	}
	parent, err := os.Open(filepath.Dir(dbPath))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: open database folder: %v\n", err)
		return exitError
	}
	if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
		fmt.Fprintf(os.Stderr, "error: sync database folder: %v\n", err)
		return exitError
	}

	return exitOK
}

// resolveManagedAssemblyKeys validates managed hub and first-start DNS inputs
// before staging database.zefs. A hostname hub without a DNS server is refused
// with both ways out (IP address or --system-name-server).
func resolveManagedAssemblyKeys(name string, cfg *applianceConfig, dnsFlag string) (hub, dns string, code int) {
	if !cfg.Managed {
		if strings.TrimSpace(dnsFlag) != "" {
			return "", "", refuseModel(opererr.New(
				"--system-name-server requires managed mode",
				"a first-start DNS server applies only to a managed appliance",
				kernelbuilder.HostDriver+" appliance assemble "+name,
			))
		}
		return "", "", exitOK
	}

	hub = strings.TrimSpace(cfg.ManagedHub)
	dnsSpec := resolveApplianceSystemNameServer(dnsFlag, cfg.SystemNameServer)
	if dnsSpec != "" {
		specs, err := network.ParseNameServerSpecs(dnsSpec)
		if err != nil {
			return "", "", refuseModel(opererr.Wrap(
				err,
				"invalid --system-name-server",
				"a first-start DNS server must be an IP address, not a hostname",
				kernelbuilder.HostDriver+" appliance assemble --system-name-server \"192.0.2.53 source-address auto\" "+name,
			))
		}
		dns = network.FormatNameServerSpecs(specs)
	}

	if hub == "" {
		return "", dns, exitOK
	}

	host, _, err := net.SplitHostPort(hub)
	if err != nil {
		return "", "", refuseModel(opererr.New(
			"managed-hub must be host:port",
			"got "+strconv.Quote(hub),
			kernelbuilder.HostDriver+" appliance assemble "+name,
		))
	}
	if host == "" {
		return "", "", refuseModel(opererr.New(
			"managed-hub host is empty",
			"got "+strconv.Quote(hub),
			kernelbuilder.HostDriver+" appliance assemble "+name,
		))
	}
	if network.HostRequiresDNS(host) && dns == "" {
		return "", "", refuseModel(managedHubDNSRefusal(host, hub, name))
	}
	return hub, dns, exitOK
}

func resolveSeedConfig(baseDir, name string, cfg *applianceConfig) (string, error) {
	appDir := AppliancePath(baseDir, name)
	var base, overlay string

	if cfg.ConfigBase != "" {
		var basePath string
		if filepath.IsAbs(cfg.ConfigBase) {
			basePath = cfg.ConfigBase
		} else {
			basePath = filepath.Join(appDir, cfg.ConfigBase)
		}
		data, err := os.ReadFile(basePath) //nolint:gosec // user-configured path
		if err != nil {
			return "", fmt.Errorf("read config-base %s: %w", cfg.ConfigBase, err)
		}
		base = string(data)
	}

	overlayPath := filepath.Join(appDir, "ze.conf")
	if data, err := os.ReadFile(overlayPath); err == nil { //nolint:gosec // appliance file
		overlay = string(data)
	}

	var seed string
	switch {
	case base == "" && overlay == "":
		defaultPath := filepath.Join("deploy", "appliance", "ze", "ze.conf")
		if data, err := os.ReadFile(defaultPath); err == nil { //nolint:gosec // source tree default
			seed = string(data)
		}
	case overlay != "" && base != "":
		var tb textbuf.Buffer
		seed = tb.Str(base).Byte('\n').Str(overlay).String()
	case base != "":
		seed = base
	default:
		seed = overlay
	}

	if seed == "" {
		return "", nil
	}

	return appendListenerOverrides(seed, cfg), nil
}

func appendListenerOverrides(seed string, cfg *applianceConfig) string {
	var tb textbuf.Buffer
	tb.Str(seed)
	if cfg.SSH.Host != "" {
		tb.Byte('\n').Str("set environment ssh server default ip ").Str(cfg.SSH.Host)
	}
	if cfg.SSH.Port != "" {
		tb.Byte('\n').Str("set environment ssh server default port ").Str(cfg.SSH.Port)
	}
	if cfg.Web.Enabled {
		if cfg.Web.Host != "" {
			tb.Byte('\n').Str("set environment web server default ip ").Str(cfg.Web.Host)
		}
		if cfg.Web.Port != "" {
			tb.Byte('\n').Str("set environment web server default port ").Str(cfg.Web.Port)
		}
	}
	tb.Byte('\n')
	return tb.String()
}
