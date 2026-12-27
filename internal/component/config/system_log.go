// Design: docs/architecture/config/environment.md -- system log extraction and subsystem catalog validator
// Related: loader.go -- PublishEnvironment applies ExtractSystemLogConfig
// Related: validators_register.go -- registers log-subsystem validator and completion

package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const removedBGPReactorPrefix = "bgp.reactor"

// LogSubsystemValidator validates and completes logging subsystem names under
// `system/log/subsystem/name` and `system/log/syslog/subsystem/name` against
// slogutil's subsystem catalog, refusing typos and removed `bgp.reactor*`
// names with a closest-match suggestion.
func LogSubsystemValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: validateLogSubsystem,
		CompleteFn: completeLogSubsystems,
		DescribeFn: describeLogSubsystem,
	}
}

func validateLogSubsystem(path string, value any) error {
	name, ok := value.(string)
	if !ok {
		return fmt.Errorf("%s: subsystem name must be a string", path)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return opererr.New(
			path+": subsystem name cannot be empty",
			"every system log subsystem entry must name a registered logging subsystem",
			"ze show log levels",
		)
	}

	if replacement, removed := removedReactorSubsystemReplacement(name); removed {
		var tb textbuf.Buffer
		what := tb.Str(path).Str(": unknown log subsystem ").Str(strconv.Quote(name)).
			Str(" (did you mean ").Str(strconv.Quote(replacement)).Str("?)").String()
		return opererr.New(
			what,
			"the internal bgp.reactor prefix was removed from operator-facing logging subsystems",
			"ze config set system log subsystem "+replacement+" info",
		)
	}

	known := knownLogSubsystems()
	if slices.Contains(known, name) {
		return nil
	}

	suggestion := suggest.Command(name, known)
	if suggestion != "" {
		var tb textbuf.Buffer
		what := tb.Str(path).Str(": unknown log subsystem ").Str(strconv.Quote(name)).
			Str(" (did you mean ").Str(strconv.Quote(suggestion)).Str("?)").String()
		return opererr.New(
			what,
			"only registered logging subsystems and their parent prefixes are accepted",
			"ze config set system log subsystem "+suggestion+" info",
		)
	}
	var tb textbuf.Buffer
	what := tb.Str(path).Str(": unknown log subsystem ").Str(strconv.Quote(name)).String()
	return opererr.New(
		what,
		"only registered logging subsystems and their parent prefixes are accepted",
		"ze show log levels",
	)
}

func removedReactorSubsystemReplacement(name string) (string, bool) {
	if name == removedBGPReactorPrefix {
		return sectionBGP, true
	}
	if rest, ok := strings.CutPrefix(name, removedBGPReactorPrefix+"."); ok && rest != "" {
		return "bgp." + rest, true
	}
	return "", false
}

func completeLogSubsystems() []string {
	return knownLogSubsystems()
}

func describeLogSubsystem(name string) string {
	for _, info := range slogutil.RegisteredSubsystems() {
		if info.Name == name {
			return info.Description
		}
	}
	for _, info := range slogutil.Subsystems() {
		if info.Name == name {
			return info.Description
		}
	}
	// refuse-by-default: guards yang.CustomValidator.DescribeFn -- unknown or parent-prefix entries fall back to generic help.
	return ""
}

// knownLogSubsystems returns sorted canonical logging subsystem names (plus
// their dot-separated parent prefixes) from slogutil's catalog, excluding
// removed `bgp.reactor*` names.
func knownLogSubsystems() []string {
	seen := make(map[string]bool)
	addName := func(name string) {
		if name == "" {
			return
		}
		if _, removed := removedReactorSubsystemReplacement(name); removed {
			return
		}
		parts := strings.Split(name, ".")
		for i := 1; i <= len(parts); i++ {
			prefix := strings.Join(parts[:i], ".")
			seen[prefix] = true
		}
	}
	for _, info := range slogutil.RegisteredSubsystems() {
		addName(info.Name)
	}
	for _, info := range slogutil.Subsystems() {
		addName(info.Name)
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// ExtractSystemLogConfig extracts `system { log { ... } }` from a parsed Tree
// into slogutil's plain value struct so slogutil never imports config packages.
func ExtractSystemLogConfig(tree *Tree) slogutil.SystemLogConfig {
	cfg := slogutil.DefaultSystemLogConfig()
	if tree == nil {
		return cfg
	}
	sys := tree.GetContainer("system")
	if sys == nil {
		return cfg
	}
	logNode := sys.GetContainer("log")
	if logNode == nil {
		return cfg
	}
	cfg.Configured = true

	if lvl, ok := logNode.Get("level"); ok && lvl != "" {
		cfg.Level = lvl
	}
	if relay, ok := logNode.Get("relay"); ok && relay != "" {
		cfg.Relay = relay
	}

	if subs := logNode.GetList("subsystem"); len(subs) > 0 {
		cfg.Subsystems = make(map[string]string, len(subs))
		for name, entry := range subs {
			if name == "" {
				continue
			}
			if entry == nil {
				continue
			}
			if lvl, ok := entry.Get("level"); ok && lvl != "" {
				cfg.Subsystems[name] = lvl
			}
		}
	}

	if buf := logNode.GetContainer("buffer"); buf != nil {
		if raw, ok := buf.Get("max-entries"); ok && raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= slogutil.MinBufferMaxEntries && n <= slogutil.MaxBufferMaxEntries {
				cfg.Buffer.MaxEntries = n
			}
		}
		if raw, ok := buf.Get("max-memory"); ok && raw != "" {
			if n, err := strconv.ParseUint(raw, 10, 64); err == nil && n >= slogutil.MinBufferMaxMemory && n <= slogutil.MaxBufferMaxMemory {
				cfg.Buffer.MaxMemory = n
			}
		}
	}

	extractStreamOutput(logNode.GetContainer("stderr"), &cfg.Stderr)
	extractStreamOutput(logNode.GetContainer("stdout"), &cfg.Stdout)

	if kmsg := logNode.GetContainer("kmsg"); kmsg != nil {
		if raw, ok := kmsg.Get("enabled"); ok {
			cfg.Kmsg.Enabled = parseConfigBool(raw, cfg.Kmsg.Enabled)
		}
	}

	if syslogNode := logNode.GetContainer("syslog"); syslogNode != nil {
		extractSyslogOutput(syslogNode, &cfg.Syslog)
	}

	return cfg
}

func extractStreamOutput(node *Tree, dst *slogutil.StreamOutputConfig) {
	if node == nil {
		return
	}
	if raw, ok := node.Get("enabled"); ok {
		dst.Enabled = parseConfigBool(raw, dst.Enabled)
	}
	if raw, ok := node.Get("color"); ok && raw != "" {
		switch strings.ToLower(raw) {
		case string(slogutil.ColorModeTrue):
			dst.Color = slogutil.ColorModeTrue
		case string(slogutil.ColorModeFalse):
			dst.Color = slogutil.ColorModeFalse
		default:
			dst.Color = slogutil.ColorModeAuto
		}
	}
}

func extractSyslogOutput(syslogNode *Tree, dst *slogutil.SyslogOutputConfig) {
	if raw, ok := syslogNode.Get("enabled"); ok {
		dst.Enabled = parseConfigBool(raw, dst.Enabled)
	}
	if fac, ok := syslogNode.Get("facility"); ok && fac != "" {
		dst.Facility = fac
	}
	if subs := syslogNode.GetList("subsystem"); len(subs) > 0 {
		dst.Subsystems = make(map[string]string, len(subs))
		for name, entry := range subs {
			if name == "" {
				continue
			}
			if entry == nil {
				continue
			}
			if fac, ok := entry.Get("facility"); ok && fac != "" {
				dst.Subsystems[name] = fac
			}
		}
	}
	if syslogNode.GetContainer("local") != nil {
		dst.Local = true
	} else if _, ok := syslogNode.Get("local"); ok {
		dst.Local = true
	}

	if sockets := syslogNode.GetListOrdered("socket"); len(sockets) > 0 {
		dst.Sockets = make([]string, 0, len(sockets))
		for _, entry := range sockets {
			sockPath := syslogNode.ListEntryKey("socket", entry.Key)
			if sockPath != "" {
				dst.Sockets = append(dst.Sockets, sockPath)
			}
		}
	}

	if hosts := syslogNode.GetListOrdered("host"); len(hosts) > 0 {
		dst.Hosts = make([]slogutil.SyslogHostConfig, 0, len(hosts))
		for _, entry := range hosts {
			addr := syslogNode.ListEntryKey("host", entry.Key)
			if addr == "" {
				continue
			}
			h := slogutil.SyslogHostConfig{
				Address: addr,
				Port:    slogutil.DefaultSyslogPort,
			}
			if entry.Value != nil {
				if rawPort, ok := entry.Value.Get("port"); ok && rawPort != "" {
					if p, err := strconv.Atoi(rawPort); err == nil && p >= 1 && p <= 65535 {
						h.Port = uint16(p) //nolint:gosec // Bounded by 1..65535 check above.
					}
				}
				if src, ok := entry.Value.Get("source-address"); ok {
					h.SourceAddress = src
				}
				if fac, ok := entry.Value.Get("facility"); ok {
					h.Facility = fac
				}
				if ni, ok := entry.Value.Get("network-instance"); ok {
					h.NetworkInstance = slogutil.NormalizeSyslogNetworkInstance(ni)
				}
			}
			dst.Hosts = append(dst.Hosts, h)
		}
	}
}

func parseConfigBool(raw string, fallback bool) bool {
	b, err := ParseBoolStrict(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return b
}
