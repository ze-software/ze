// Design: docs/architecture/config/environment.md -- schema-driven ze.<config-path> overrides and overlap detection
// Related: config_path_override.go -- ApplyConfigPathOverrides, ScanEnvironmentFindings

package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// overrideProbeYANG holds lists marked ze:no-override, a list with a secret two
// levels down, a list with none, a secret leaf, and a presence container that
// holds a secret.
const overrideProbeYANG = `module ze-override-probe-conf {
  yang-version 1.1;
  namespace "urn:ze:override-probe";
  prefix probe;
  import ze-extensions { prefix ze; }
  container override-probe {
    container hub {
      list template {
        key "name";
        ze:no-override;
        leaf name { type string; }
        leaf source { type string; ze:config-template; }
      }
      list group {
        key "name";
        ze:no-override;
        leaf name { type string; }
        leaf template { type string; }
      }
      list server {
        key "name";
        leaf name { type string; }
        leaf port { type uint16; }
        list client {
          key "name";
          leaf name { type string; }
          leaf secret { type string; ze:sensitive; }
        }
      }
    }
    list plain {
      key "name";
      leaf name { type string; }
      leaf port { type uint16; }
    }
    leaf token { type string { length "8..64"; } ze:sensitive; }
    container vault {
      presence "The vault is open.";
      leaf key { type string; ze:sensitive; }
    }
  }
}`

// overrideLeakWord is part of every value the tests below look for in a report.
const overrideLeakWord = "hunter2"

// useOverrideProbe links overrideProbeYANG, clears the override layers and
// answers the schema and the log that overrides write to.
func useOverrideProbe(t *testing.T) (*Schema, *bytes.Buffer) {
	t.Helper()
	t.Cleanup(yangtest.UseModule(t, "ze-override-probe-conf.yang", overrideProbeYANG))
	t.Cleanup(env.ResetCache)
	t.Cleanup(env.ClearCLI)
	env.ClearCLI()

	var log bytes.Buffer
	saved := applyEnvLogger
	applyEnvLogger = func() *slog.Logger { return slog.New(slog.NewTextHandler(&log, nil)) }
	t.Cleanup(func() { applyEnvLogger = saved })

	schema, err := YANGSchema()
	require.NoError(t, err)
	return schema, &log
}

// findingsOf answers the findings that name the variable rawName.
func findingsOf(findings []env.ScanFinding, rawName string) []env.ScanFinding {
	return slices.DeleteFunc(slices.Clone(findings), func(f env.ScanFinding) bool { return f.RawName != rawName })
}

// VALIDATES: AC-3, AC-4 -- scalar, leaf-list, and presence overrides via
// ze.<config-path> apply under CLI > env > config > default; dotted env
// spelling beats underscore spelling and reports doctor-env-key-overlap;
// normal cross-layer overrides record INFO cross-layer entries with zero
// warnings or doctor findings; parent/child log keys (ze.log + ze.log.bgp)
// never report an overlap.
// PREVENTS: underscore spelling shadowing dotted spelling, normal overrides
// emitting spurious WARN findings, or parent/child log settings colliding.
func TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	schema, err := YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}

	t.Run("dot beats underscore and warns overlap", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ZE_SYSTEM_DNS_TIMEOUT", "9")
		t.Setenv("ze.system.dns.timeout", "5")
		env.ResetCache()

		tree, err := NewParser(schema).Parse("system { dns { timeout 10; } }")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}

		findings := ApplyConfigPathOverrides(tree, schema)

		dnsTree := tree.GetContainer("system").GetContainer("dns")
		got, ok := dnsTree.Get("timeout")
		if !ok || got != "5" {
			t.Fatalf("system/dns/timeout = %q (ok=%v), want 5 (dotted beats underscore)", got, ok)
		}

		var foundOverlap bool
		for _, f := range findings {
			if f.Kind == env.ScanFindingKeyOverlap && f.Key == "ze.system.dns.timeout" {
				foundOverlap = true
				if !strings.Contains(f.Detail, "ze.system.dns.timeout") || !strings.Contains(f.Detail, "ZE_SYSTEM_DNS_TIMEOUT") {
					t.Errorf("overlap detail = %q, want both variable names", f.Detail)
				}
				if !strings.Contains(f.Fix, "unset ZE_SYSTEM_DNS_TIMEOUT") {
					t.Errorf("overlap fix = %q, want unset ZE_SYSTEM_DNS_TIMEOUT", f.Fix)
				}
				if code := ScanFindingCode(f.Kind); code != diagnostic.CodeDoctorEnvKeyOverlap {
					t.Errorf("ScanFindingCode = %q, want %q", code, diagnostic.CodeDoctorEnvKeyOverlap)
				}
			}
		}
		if !foundOverlap {
			t.Fatalf("expected ScanFindingKeyOverlap for ze.system.dns.timeout, got %+v", findings)
		}
	})

	t.Run("normal cross-layer override records INFO and zero findings", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ze.system.dns.timeout", "5")
		env.ResetCache()

		tree, err := NewParser(schema).Parse("system { dns { timeout 10; } }")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}

		findings := ApplyConfigPathOverrides(tree, schema)
		for _, f := range findings {
			if f.Key == "ze.system.dns.timeout" {
				t.Fatalf("unexpected finding for normal cross-layer override: %+v", f)
			}
		}

		got, _ := tree.GetContainer("system").GetContainer("dns").Get("timeout")
		if got != "5" {
			t.Fatalf("system/dns/timeout = %q, want 5", got)
		}

		overrides := env.CrossLayerOverrides()
		var matched bool
		for _, ov := range overrides {
			if ov.Key == "ze.system.dns.timeout" && ov.WinningLayer == "env" && ov.OverriddenLayer == "config" && ov.Value == "5" {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("expected CrossLayerOverride env>config for ze.system.dns.timeout, got %+v", overrides)
		}
	})

	t.Run("CLI beats env and config for config-path leaf", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ZE_SYSTEM_DNS_TIMEOUT", "8")
		env.ResetCache()
		env.SetCLI("ze.system.dns.timeout", "3")

		tree, err := NewParser(schema).Parse("system { dns { timeout 5; } }")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}

		findings := ApplyConfigPathOverrides(tree, schema)
		for _, f := range findings {
			if f.Key == "ze.system.dns.timeout" {
				t.Fatalf("unexpected finding for CLI override: %+v", f)
			}
		}

		got, _ := tree.GetContainer("system").GetContainer("dns").Get("timeout")
		if got != "3" {
			t.Fatalf("system/dns/timeout = %q, want 3 (CLI > env > config)", got)
		}
	})

	t.Run("leaf-list and presence overrides", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ze.system.conntrack.module", "ftp, tftp")
		t.Setenv("ze.system.conntrack.accounting", "true")
		t.Setenv("ze.system.log.syslog.local", "true")
		env.ResetCache()

		tree := NewTree()
		findings := ApplyConfigPathOverrides(tree, schema)
		for _, f := range findings {
			if strings.HasPrefix(f.Key, "ze.system.conntrack") || f.Key == "ze.system.log.syslog.local" {
				t.Fatalf("unexpected finding: %+v", f)
			}
		}

		modules := tree.GetContainer("system").GetContainer("conntrack").GetSlice("module")
		if !slices.Equal(modules, []string{"ftp", "tftp"}) {
			t.Fatalf("conntrack/module = %v, want [ftp tftp]", modules)
		}
		if acct, ok := tree.GetContainer("system").GetContainer("conntrack").Get("accounting"); !ok || acct != "true" {
			t.Fatalf("conntrack/accounting = %q (ok=%v), want true", acct, ok)
		}
		if local, ok := tree.GetContainer("system").GetContainer("log").GetContainer("syslog").Get("local"); !ok || local != "true" {
			t.Fatalf("system/log/syslog/local = %q (ok=%v), want true", local, ok)
		}

		// Disabling presence removes the presence leaf.
		env.SetCLI("ze.system.log.syslog.local", "false")
		ApplyConfigPathOverrides(tree, schema)
		if local, ok := tree.GetContainer("system").GetContainer("log").GetContainer("syslog").Get("local"); ok {
			t.Fatalf("expected system/log/syslog/local removed after false override, got %q", local)
		}
	})

	t.Run("log shorthand vs system.log.subsystem overlap warns, parent/child does not", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		slogutil.RegisterSubsystem("bgp.peer", "BGP peer lifecycle")
		t.Setenv("ze.log", "warn")
		t.Setenv("ze.log.bgp", "info")
		t.Setenv("ze.log.bgp.peer", "debug")
		t.Setenv("ze.system.log.subsystem.bgp.peer", "err")
		env.ResetCache()

		findings := ScanEnvironmentFindings(schema)
		var sawPairOverlap bool
		for _, f := range findings {
			if f.Kind == env.ScanFindingKeyOverlap && f.Key == "ze.log.bgp.peer" {
				sawPairOverlap = true
			}
			if f.Kind == env.ScanFindingKeyOverlap && (f.Key == "ze.log" || f.Key == "ze.log.bgp") {
				t.Errorf("parent/child log keys must not warn as overlap: %+v", f)
			}
		}
		if !sawPairOverlap {
			t.Fatalf("expected overlap finding between ze.log.bgp.peer and ze.system.log.subsystem.bgp.peer, got %+v", findings)
		}
	})
}

// VALIDATES: AC-5 (Choice C-3) -- ze.<list-path> overrides for lists with
// sub-leaves (ze.system.name-server and ze.system.log.syslog.host) parse IPv4,
// IPv6, multiple comma-separated entries, and sub-leaves via Ze's existing
// config entry parser without ad-hoc dot/colon splitting, and reject invalid
// entries with doctor-env-invalid-value while leaving the tree intact.
// PREVENTS: mangled IPv6/dotted keys or silently accepted invalid list entries.
func TestConfigPathOverrideListWithSubLeaves(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	schema, err := YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}

	t.Run("valid name-server and syslog host lists with IPv4 and IPv6", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ze.system.name-server", "192.0.2.53 source-address 192.0.2.1, 2001:db8::53 source-address auto")
		t.Setenv("ZE_SYSTEM_LOG_SYSLOG_HOST", "192.0.2.100 port 514 source-address 192.0.2.1, 2001:db8::100 port 1514 source-address auto")
		env.ResetCache()

		tree := NewTree()
		findings := ApplyConfigPathOverrides(tree, schema)
		for _, f := range findings {
			if f.Key == "ze.system.name-server" || f.Key == "ze.system.log.syslog.host" {
				t.Fatalf("unexpected finding for valid list override: %+v", f)
			}
		}

		sysTree := tree.GetContainer("system")
		if sysTree == nil {
			t.Fatal("system container not created")
		}

		ns := sysTree.GetList("name-server")
		if len(ns) != 2 {
			t.Fatalf("name-server entry count = %d, want 2", len(ns))
		}
		if src, ok := ns["192.0.2.53"].Get("source-address"); !ok || src != "192.0.2.1" {
			t.Errorf("name-server[192.0.2.53].source-address = %q (ok=%v), want 192.0.2.1", src, ok)
		}
		if src, ok := ns["2001:db8::53"].Get("source-address"); !ok || src != "auto" {
			t.Errorf("name-server[2001:db8::53].source-address = %q (ok=%v), want auto", src, ok)
		}

		hosts := sysTree.GetContainer("log").GetContainer("syslog").GetList("host")
		if len(hosts) != 2 {
			t.Fatalf("syslog host entry count = %d, want 2", len(hosts))
		}
		if port, ok := hosts["192.0.2.100"].Get("port"); !ok || port != "514" {
			t.Errorf("host[192.0.2.100].port = %q (ok=%v), want 514", port, ok)
		}
		if src, ok := hosts["192.0.2.100"].Get("source-address"); !ok || src != "192.0.2.1" {
			t.Errorf("host[192.0.2.100].source-address = %q (ok=%v), want 192.0.2.1", src, ok)
		}
		if port, ok := hosts["2001:db8::100"].Get("port"); !ok || port != "1514" {
			t.Errorf("host[2001:db8::100].port = %q (ok=%v), want 1514", port, ok)
		}
		if src, ok := hosts["2001:db8::100"].Get("source-address"); !ok || src != "auto" {
			t.Errorf("host[2001:db8::100].source-address = %q (ok=%v), want auto", src, ok)
		}
	})

	t.Run("invalid list entries emit doctor-env-invalid-value and keep config intact", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ze.system.name-server", "not-an-ip source-address auto")
		t.Setenv("ze.system.log.syslog.host", "192.0.2.100 port 70000 source-address 192.0.2.1")
		env.ResetCache()

		tree, err := NewParser(schema).Parse("system { name-server 192.0.2.10 { source-address auto; } }")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}

		findings := ApplyConfigPathOverrides(tree, schema)

		var sawBadNS, sawBadHost bool
		for _, f := range findings {
			if f.Kind == env.ScanFindingInvalidValue && f.Key == "ze.system.name-server" {
				sawBadNS = true
			}
			if f.Kind == env.ScanFindingInvalidValue && f.Key == "ze.system.log.syslog.host" {
				sawBadHost = true
			}
		}
		if !sawBadNS {
			t.Errorf("expected ScanFindingInvalidValue for invalid ze.system.name-server, got %+v", findings)
		}
		if !sawBadHost {
			t.Errorf("expected ScanFindingInvalidValue for out-of-range syslog host port, got %+v", findings)
		}

		// Original config entry must remain untouched when env override is invalid.
		ns := tree.GetContainer("system").GetList("name-server")
		if len(ns) != 1 || ns["192.0.2.10"] == nil {
			t.Fatalf("invalid env override corrupted existing config name-server list: %+v", ns)
		}
	})
}

// VALIDATES: AC-1, AC-4, AC-9 -- CLI --system-log-level beats OS env ZE_LOG,
// dotted ze.system.log.level beats underscore ZE_LOG (matching the overlap
// warning), and ze.system.log.* overrides applied after ReadConfigForStart take
// effect when PublishEnvironment runs.
// PREVENTS: ApplySystemLogConfig letting OS env ZE_LOG beat CLI --system-log-level
// or a shadowed underscore spelling, or startup dropping ze.system.log.* overrides.
func TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	t.Cleanup(slogutil.ResetSystemLogConfig)

	schema, err := YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}

	t.Run("CLI ze.system.log.level beats OS env ZE_LOG", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		t.Cleanup(slogutil.ResetSystemLogConfig)
		env.ClearCLI()

		t.Setenv("ZE_LOG", "warn")
		env.ResetCache()
		env.SetCLI("ze.system.log.level", "debug")

		res, err := ReadConfigForStart("system { log { level info; } }", "ze.conf", nil)
		if err != nil {
			t.Fatalf("ReadConfigForStart: %v", err)
		}
		ApplyConfigPathOverrides(res.Tree, schema)
		PublishEnvironment(res.Tree)

		if got := env.Get("ze.log"); got != "debug" {
			t.Errorf("env.Get(ze.log) = %q, want debug (CLI --system-log-level must beat OS ZE_LOG)", got)
		}
	})

	t.Run("dotted ze.system.log.level beats underscore ZE_LOG and kmsg override applies", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		t.Cleanup(slogutil.ResetSystemLogConfig)
		env.ClearCLI()

		t.Setenv("ze.log", "")
		_ = os.Unsetenv("ze.log")
		t.Setenv("ZE_LOG", "warn")
		t.Setenv("ze.system.log.level", "debug")
		t.Setenv("ze.system.log.kmsg.enabled", "true")
		t.Setenv("ze.system.log.buffer.max-entries", "2048")
		env.ResetCache()

		res, err := ReadConfigForStart("system { log { level info; } }", "ze.conf", nil)
		if err != nil {
			t.Fatalf("ReadConfigForStart: %v", err)
		}
		findings := ApplyConfigPathOverrides(res.Tree, schema)
		PublishEnvironment(res.Tree)

		var sawOverlap bool
		for _, f := range findings {
			if f.Kind == env.ScanFindingKeyOverlap && f.Key == "ze.log" {
				sawOverlap = true
			}
		}
		if !sawOverlap {
			t.Errorf("expected overlap finding for ze.log vs ze.system.log.level, got %+v", findings)
		}
		if got := env.Get("ze.log"); got != "debug" {
			t.Errorf("env.Get(ze.log) = %q, want debug (dotted ze.system.log.level must beat underscore ZE_LOG)", got)
		}
		active := slogutil.ActiveSystemLogConfig()
		if !active.Kmsg.Enabled {
			t.Error("ActiveSystemLogConfig().Kmsg.Enabled = false, want true from ze.system.log.kmsg.enabled")
		}
		if active.Buffer.MaxEntries != 2048 {
			t.Errorf("ActiveSystemLogConfig().Buffer.MaxEntries = %d, want 2048", active.Buffer.MaxEntries)
		}
	})

	t.Run("non-overlapping ZE_SYSTEM_LOG_LEVEL sets effective ze.log to debug", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		t.Cleanup(slogutil.ResetSystemLogConfig)
		env.ClearCLI()

		t.Setenv("ze.log", "")
		_ = os.Unsetenv("ze.log")
		t.Setenv("ZE_LOG", "")
		_ = os.Unsetenv("ZE_LOG")
		t.Setenv("ZE_SYSTEM_LOG_LEVEL", "debug")
		env.ResetCache()

		res, err := ReadConfigForStart("system { log { level info; } }", "ze.conf", nil)
		if err != nil {
			t.Fatalf("ReadConfigForStart: %v", err)
		}
		findings := ApplyConfigPathOverrides(res.Tree, schema)
		PublishEnvironment(res.Tree)

		for _, f := range findings {
			if f.Key == "ze.log" || f.Key == "ze.system.log.level" {
				t.Errorf("unexpected finding for non-overlapping ZE_SYSTEM_LOG_LEVEL: %+v", f)
			}
		}
		if got := env.Get("ze.log"); got != "debug" {
			t.Errorf("env.Get(ze.log) = %q, want debug (ZE_SYSTEM_LOG_LEVEL must override config info)", got)
		}
		if got := slogutil.ActiveSystemLogConfig().Level; got != "debug" {
			t.Errorf("ActiveSystemLogConfig().Level = %q, want debug", got)
		}
	})

	t.Run("dotted ze.environment.bgp.openwait beats underscore ZE_BGP_OPENWAIT with overlap finding", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		t.Cleanup(slogutil.ResetSystemLogConfig)
		env.ClearCLI()

		t.Setenv("ze.bgp.openwait", "")
		_ = os.Unsetenv("ze.bgp.openwait")
		t.Setenv("ZE_BGP_OPENWAIT", "60")
		t.Setenv("ze.environment.bgp.openwait", "30")
		env.ResetCache()

		res, err := ReadConfigForStart("environment { bgp { openwait 90; } }", "ze.conf", nil)
		if err != nil {
			t.Fatalf("ReadConfigForStart: %v", err)
		}
		findings := ApplyConfigPathOverrides(res.Tree, schema)
		PublishEnvironment(res.Tree)

		var sawOverlap bool
		for _, f := range findings {
			if f.Kind == env.ScanFindingKeyOverlap && f.Key == "ze.bgp.openwait" {
				sawOverlap = true
				if !strings.Contains(f.Detail, "ze.environment.bgp.openwait") || !strings.Contains(f.Detail, "ZE_BGP_OPENWAIT") {
					t.Errorf("overlap detail = %q, want both ze.environment.bgp.openwait and ZE_BGP_OPENWAIT", f.Detail)
				}
			}
		}
		if !sawOverlap {
			t.Errorf("expected ScanFindingKeyOverlap for ze.bgp.openwait, got %+v", findings)
		}

		openwait, ok := res.Tree.GetContainer("environment").GetContainer("bgp").Get("openwait")
		if !ok || openwait != "30" {
			t.Errorf("environment/bgp/openwait = %q (ok=%v), want 30", openwait, ok)
		}
		if got := env.Get("ze.bgp.openwait"); got != "30" {
			t.Errorf("env.Get(ze.bgp.openwait) = %q, want 30 (dotted ze.environment.bgp.openwait must beat ZE_BGP_OPENWAIT)", got)
		}
	})
}

// VALIDATES: spec-names-never-through-resolv-conf AC-10 -- --system-name-server
// and ze.system.name-server accept IP addresses with optional :port (IPv4 and
// bracketed IPv6) and optional source-address, overlay them onto the config
// tree without scan findings, and refuse hostnames with an IP-based example.
// PREVENTS: --system-name-server "127.0.0.1:5353 source-address auto" being
// rejected by YANG's bare-IP list key check, or hostnames being accepted.
func TestSystemNameServerOverrideAllowsIPWithPortAndRefusesHostname(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	schema, err := YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}

	for _, valid := range []string{
		"127.0.0.1:5353 source-address auto",
		"[::1]:5353 source-address auto",
		"192.0.2.53 source-address auto",
		"192.0.2.53",
		"127.0.0.1:5353 source-address auto, [::1]:5353 source-address auto",
	} {
		if err := ValidateCLIConfigFlagValue("ze.system.name-server", valid); err != nil {
			t.Errorf("ValidateCLIConfigFlagValue(%q) failed: %v", valid, err)
		}
	}

	for _, invalid := range []string{
		"dns.example.net source-address auto",
		"dns.example.net",
		"dns.example.net:53",
		"127.0.0.1:0 source-address auto",
	} {
		err := ValidateCLIConfigFlagValue("ze.system.name-server", invalid)
		if err == nil {
			t.Errorf("ValidateCLIConfigFlagValue(%q) succeeded, want refusal", invalid)
			continue
		}
		if strings.Contains(err.Error(), "fix:") {
			t.Errorf("ValidateCLIConfigFlagValue(%q) error = %q must not embed nested fix lines", invalid, err.Error())
		}
	}

	if ex := CLIConfigFlagExample("ze.system.name-server"); ex != "192.0.2.53 source-address auto" {
		t.Errorf("CLIConfigFlagExample(ze.system.name-server) = %q, want %q", ex, "192.0.2.53 source-address auto")
	}

	env.ClearCLI()
	t.Setenv("ze.system.name-server", "127.0.0.1:5353 source-address auto")
	env.ResetCache()

	tree, err := NewParser(schema).Parse("system { host test; }")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	findings := ApplyConfigPathOverrides(tree, schema)
	if len(findings) != 0 {
		t.Fatalf("ApplyConfigPathOverrides findings = %+v, want none", findings)
	}
	sys := tree.GetContainer("system")
	if sys == nil {
		t.Fatal("system container missing")
	}
	entries := sys.GetListOrdered("name-server")
	if len(entries) != 1 {
		t.Fatalf("system/name-server len = %d, want 1", len(entries))
	}
	if got := sys.ListEntryKey("name-server", entries[0].Key); got != "127.0.0.1:5353" {
		t.Errorf("name-server key = %q, want 127.0.0.1:5353", got)
	}
	src, ok := entries[0].Value.Get("source-address")
	if !ok || src != "auto" {
		t.Errorf("source-address = %q (ok=%v), want auto", src, ok)
	}
}

// VALIDATES: AC-26. An override of a list that holds a secret at any depth is
// applied, and neither its log line nor its record holds the value. A refused
// value is reported by its path, with the value and the reason hidden. A list
// with no secret keeps both.
// PREVENTS: a client secret in the log of a hub whose servers come from an
// environment variable.
//
// MUTATION: answer false for a *ListNode in isSecretSchemaNode, and the server
// cases show the value. Answer true for every node, and the plain cases hide
// theirs. Write reason beside the hidden text in invalidEnvValueFinding, and the
// refused server and token cases show the value.
func TestOverrideListValueHidden(t *testing.T) {
	const existing = "override-probe { hub { server old { port 1; } } plain old { port 1; } token first-token; }"
	cases := []struct {
		name    string
		key     string
		value   string
		applied bool
		hidden  bool
	}{
		{"applied list with a nested secret", "ze.override-probe.hub.server",
			"edge { port 7; client leaf1 { secret " + overrideLeakWord + "; } }", true, true},
		{"refused list with a nested secret", "ze.override-probe.hub.server",
			"edge { port " + overrideLeakWord + "; }", false, true},
		{"applied secret leaf", "ze.override-probe.token", overrideLeakWord + "-long", true, true},
		{"refused secret leaf", "ze.override-probe.token", overrideLeakWord, false, true},
		{"refused container with a secret", "ze.override-probe.vault", overrideLeakWord, false, true},
		{"applied list with no secret", "ze.override-probe.plain", overrideLeakWord + " port 7", true, false},
		{"refused list with no secret", "ze.override-probe.plain", "edge { port " + overrideLeakWord + "; }", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			schema, log := useOverrideProbe(t)
			t.Setenv(tc.key, tc.value)
			env.ResetCache()
			tree, err := NewParser(schema).Parse(existing)
			require.NoError(t, err)

			findings := findingsOf(ApplyConfigPathOverrides(tree, schema), tc.key)

			if !tc.applied {
				require.Len(t, findings, 1)
				finding := findings[0]
				assert.Equal(t, env.ScanFindingInvalidValue, finding.Kind)
				assert.Contains(t, finding.Detail, tc.key)
				assert.Contains(t, finding.Detail, "invalid value")
				assert.Equal(t, !tc.hidden, strings.Contains(finding.Detail+finding.Fix+finding.Suggestion, overrideLeakWord),
					"finding: %+v", finding)
				assert.NotContains(t, log.String(), overrideLeakWord)
				return
			}

			require.Empty(t, findings)
			assert.Contains(t, fmt.Sprint(tree.ToMap()), overrideLeakWord, "the override did not reach the configuration")
			assert.Contains(t, log.String(), "key="+tc.key)
			assert.Equal(t, !tc.hidden, strings.Contains(log.String(), overrideLeakWord), "log: %s", log.String())
			records := slices.DeleteFunc(env.CrossLayerOverrides(), func(o env.CrossLayerOverride) bool { return o.Key != tc.key })
			require.Len(t, records, 1)
			assert.Equal(t, tc.hidden, records[0].Secret)
			if tc.hidden {
				assert.Empty(t, records[0].Value)
			} else {
				assert.Equal(t, tc.value, records[0].Value)
			}
		})
	}
}

// VALIDATES: AC-26. A variable that names a list marked ze:no-override, one
// entry of it, or a leaf of an entry changes nothing and is reported under
// doctor-env-non-overridable, with the place to write the entry and no value.
// PREVENTS: a template replaced by the environment of a daemon, which no reader
// of the configuration sees; and a report that suggests such a variable.
//
// MUTATION: answer true for a marked list in isOverridableSchemaNode, and the
// list case replaces the entry. Remove the noOverrideList call from
// applyAndScanConfigOverrides, and the entry and leaf cases are unknown names.
func TestOverrideNoOverrideList(t *testing.T) {
	const listKey = "ze.override-probe.hub.template"
	for _, name := range []string{
		listKey,
		listKey + ".edge",
		listKey + ".edge.source",
		"ZE_OVERRIDE_PROBE_HUB_TEMPLATE_EDGE_SOURCE",
	} {
		t.Run(name, func(t *testing.T) {
			schema, log := useOverrideProbe(t)
			t.Setenv(name, overrideLeakWord)
			env.ResetCache()
			tree, err := NewParser(schema).Parse("override-probe { hub { template kept { } } }")
			require.NoError(t, err)
			before := Serialize(tree, schema)

			findings := findingsOf(ApplyConfigPathOverrides(tree, schema), name)

			assert.Equal(t, before, Serialize(tree, schema), "the variable changed the configuration")
			require.Len(t, findings, 1)
			finding := findings[0]
			assert.Equal(t, diagnostic.CodeDoctorEnvNonOverridable, ScanFindingCode(finding.Kind))
			assert.Equal(t, listKey, finding.Key)
			assert.Contains(t, finding.Detail, "override-probe hub template")
			assert.Equal(t, "unset "+name+" # write the template in the configuration, under override-probe hub", finding.Fix)
			assert.NotContains(t, finding.Detail+finding.Fix+finding.Suggestion+log.String(), overrideLeakWord)
		})
	}

	t.Run("no suggestion names a marked list", func(t *testing.T) {
		schema, _ := useOverrideProbe(t)
		keys := collectAllValidEnvKeys(schema, nil)
		assert.NotContains(t, keys, listKey)
		assert.Contains(t, keys, "ze.override-probe.hub.server")
	})
}

// VALIDATES: AC-26. The option lookup answers "refused" for a marked list, one
// entry of it, a leaf of an entry, and the --no- form of each; "settable" for
// what an option can set; and "unknown" for a name close to a marked list.
// PREVENTS: an option for a template read as an unknown word, so that its value
// is taken for a path or a command.
//
// MUTATION: remove either noOverrideList call from LookupCLIConfigFlag, and its
// form is unknown. Match a name with no separator after the list, and
// --override-probe-hub-templates is refused.
func TestLookupMarkedListRefused(t *testing.T) {
	useOverrideProbe(t)
	cases := []struct {
		option string
		answer CLIOptionAnswer
		isBool bool
		secret bool
	}{
		{"--override-probe-hub-template", CLIOptionRefused, false, true},
		{"--override-probe-hub-template-edge", CLIOptionRefused, false, true},
		{"--override-probe-hub-template-edge-source", CLIOptionRefused, false, true},
		{"--no-override-probe-hub-template", CLIOptionRefused, true, true},
		{"--no-override-probe-hub-template-edge", CLIOptionRefused, true, true},
		{"--override-probe-hub-group", CLIOptionRefused, false, true},
		{"--override-probe-hub-server", CLIOptionSettable, false, true},
		{"--override-probe-plain", CLIOptionSettable, false, false},
		{"--override-probe-vault", CLIOptionSettable, true, true},
		{"--no-override-probe-vault", CLIOptionSettable, true, true},
		{"--override-probe-hub-templat", CLIOptionUnknown, false, false},
		{"--override-probe-hub-templates", CLIOptionUnknown, false, false},
		{"--override-probe-plain-edge", CLIOptionUnknown, false, false},
		{"--no-", CLIOptionUnknown, false, false},
		{"--", CLIOptionUnknown, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.option, func(t *testing.T) {
			flag, answer := LookupCLIConfigFlag(tc.option)
			assert.Equal(t, tc.answer, answer)
			assert.Equal(t, tc.isBool, flag.IsBool)
			assert.Equal(t, tc.secret, flag.Secret)
			if tc.answer != CLIOptionRefused {
				assert.Nil(t, flag.Refusal)
				return
			}
			require.NotNil(t, flag.Refusal)
			assert.True(t, strings.HasPrefix(flag.Refusal.Problem(), tc.option+" "), "problem: %s", flag.Refusal.Problem())
			assert.Contains(t, flag.Refusal.Fix(), "under override-probe hub")
		})
	}
}

// VALIDATES: a linked schema that cannot be read is logged at WARN by each entry
// point that judges overrides, and no override is applied.
// PREVENTS: the schema error taken for an absent read-only path, which reported
// a variable for such a path as an unknown name.
//
// MUTATION: drop the error of yang.DefaultLoader in overrideSchemas, and nothing
// is logged.
func TestOverrideSchemaErrorIsLogged(t *testing.T) {
	schema, log := useOverrideProbe(t)
	tree, err := NewParser(schema).Parse("override-probe { plain old { port 1; } }")
	require.NoError(t, err)
	before := Serialize(tree, schema)
	t.Setenv("ze.override-probe.plain", "edge port 7")
	env.ResetCache()
	t.Cleanup(yangtest.UseModule(t, "ze-broken-probe-conf.yang", "module ze-broken-probe-conf {"))

	for name, judge := range map[string]func(){
		"apply":     func() { ApplyConfigPathOverrides(tree, schema) },
		"read only": func() { ApplyConfigPathOverridesReadOnly(tree, schema) },
		"scan":      func() { ScanEnvironmentFindings(schema) },
	} {
		log.Reset()
		judge()
		assert.Contains(t, log.String(), "level=WARN", name)
		assert.Contains(t, log.String(), "code="+diagnostic.CodeDoctorInternalDefect, name)
		assert.Equal(t, before, Serialize(tree, schema), name)
	}
}

// VALIDATES: ze:config-template leaves and lists containing them never accept
// environment overrides, even when an enclosing list omits ze:no-override.
func TestConfigTemplateNodesRejectEnvOverrides(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	const tmplOverrideYANG = `module ze-tmpl-override-probe-conf {
  yang-version 1.1;
  namespace "urn:ze:tmpl-override-probe";
  prefix tprobe;
  import ze-extensions { prefix ze; }
  container tmpl-probe {
    leaf direct { type string; ze:config-template; }
    list entries {
      key "name";
      leaf name { type string; }
      leaf source { type string; ze:config-template; }
    }
  }
}`
	t.Cleanup(yangtest.UseModule(t, "ze-tmpl-override-probe-conf.yang", tmplOverrideYANG))
	schema, err := YANGSchema()
	require.NoError(t, err)

	tree := NewTree()
	t.Setenv("ze.tmpl-probe.direct", "system { host injected; }")
	t.Setenv("ze.tmpl-probe.entries", "edge source injected")
	env.ResetCache()

	ApplyConfigPathOverrides(tree, schema)
	assert.Nil(t, tree.GetContainer("tmpl-probe"),
		"env overrides MUST NOT write ze:config-template leaves or lists holding them")
}
