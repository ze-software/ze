// Design: docs/architecture/config/yang-config-design.md -- every printed server fix line states source-address
// Related: interface_use_coverage_test.go -- repo-wide coverage walk over registered config paths

package infra_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
)

type serverFixLineEntry struct {
	fileContains string
	lineContains string
	// commitLines are concrete `set ...` lines proving the fix commits cleanly.
	// Leave empty only when skipReason explains why the line does not write a new server.
	commitLines []string
	skipReason  string
}

// VALIDATES: AC-38 -- every Go source string expression that prints a `set`
// command under a registered server place is either listed as editing an
// existing server or states source-address so the printed line commits cleanly.
// PREVENTS: printed fix lines that omit source-address and fail commit.
func TestServerFixLinesStateSource(t *testing.T) {
	useLinuxSchema(t)
	prefixes := []string{
		"system authentication radius server ",
		"l2tp auth radius server ",
		"system authentication tacacs server ",
		"bgp rpki cache-server ",
		"bgp bmp sender collector ",
		"flow-export collector ",
		"bus hub client ",
		"system name-server ",
		"service dns-resolver forward server ",
		"environment ntp server ",
		"system log syslog host ",
		"system archive ",
		"system update-check ",
		"environment mcp oauth ",
	}
	entries := []serverFixLineEntry{
		{
			fileContains: "internal/component/tacacs/register.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system authentication tacacs server 192.0.2.20 key k", "set system authentication tacacs server 192.0.2.20 source-address auto"},
		},
		{
			fileContains: "internal/component/tacacs/client.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system authentication tacacs server 192.0.2.20 key k", "set system authentication tacacs server 192.0.2.20 source-address auto"},
		},
		{
			fileContains: "internal/component/tacacs/client.go",
			lineContains: "port <the port the server listens on>",
			skipReason:   "corrects port on an existing TACACS+ server entry",
		},
		{
			fileContains: "internal/component/tacacs/client.go",
			lineContains: "key <the server's shared secret>",
			skipReason:   "corrects key on an existing TACACS+ server entry",
		},
		{
			fileContains: "internal/component/tacacs/client.go",
			lineContains: "key <shared secret>",
			commitLines:  []string{"set system authentication tacacs server 192.0.2.20 key k", "set system authentication tacacs server 192.0.2.20 source-address auto"},
		},
		{
			fileContains: "internal/component/tacacs/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system authentication tacacs server 192.0.2.20 key k", "set system authentication tacacs server 192.0.2.20 source-address auto"},
		},
		{
			fileContains: "internal/component/tacacs/doctor.go",
			lineContains: "key <shared-secret-at-least-16-chars>",
			skipReason:   "replaces a weak secret on an existing TACACS+ server entry",
		},
		{
			fileContains: "internal/component/bgp/plugins/rpki/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set bgp rpki cache-server 192.0.2.30 trusted-network true", "set bgp rpki cache-server 192.0.2.30 source-address auto"},
		},
		{
			fileContains: "internal/component/bgp/plugins/bmp/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set bgp bmp sender collector noc address 192.0.2.40", "set bgp bmp sender collector noc source-address auto"},
		},
		{
			fileContains: "internal/plugins/flowexport/exporter.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set flow-export collector c1 address 192.0.2.50", "set flow-export collector c1 protocol sflow", "set flow-export collector c1 source-address auto"},
		},
		{
			fileContains: "internal/component/managed/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set bus hub client north address 192.0.2.60", "set bus hub client north secret abcdefghijklmnopqrstuvwxyz012345", "set bus hub client north source-address auto"},
		},
		{
			fileContains: "internal/test/fixture/plugin_fixture_api_path_words.go",
			lineContains: "set system authentication tacacs server <address> <setting> <value>",
			skipReason:   "test fixture constant mirroring listTakesNoValueError output",
		},
		{
			fileContains: "internal/test/fixture/plugin_fixture_api_path_words.go",
			lineContains: "set system name-server <address> <setting> <value>",
			skipReason:   "test fixture constant mirroring listTakesNoValueError output",
		},
		{
			fileContains: "internal/component/managed/alarm_relay.go",
			lineContains: "set bus hub client <arg> <arg> <arg>",
			skipReason:   "sets relay-profile on the entry of a device the hub already declares",
		},
		{
			fileContains: "internal/component/config/system/dns_source.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/component/config/system/resolv.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/component/config/system/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/component/config/system/register_doctor_codes.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/component/mtu/cmd/mtu.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/plugins/container/network/verify.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "cmd/ze/hub/log_syslog_pending.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/plugins/dnsresolver/config.go",
			lineContains: "port 53",
			skipReason:   "corrects port on an existing dns-resolver forward server entry",
		},
		{
			fileContains: "internal/plugins/dnsresolver/config.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set service dns-resolver forward server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/plugins/dnsresolver/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set service dns-resolver forward server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/component/config/archive/archive.go",
			lineContains: "location <arg>",
			skipReason:   "corrects location on an existing archive entry after a refused redirect",
		},
		{
			fileContains: "internal/component/config/archive/cmd/archive.go",
			lineContains: "location <url>",
			commitLines:  []string{"set system archive offsite location https://backup.example.net/ze", "set system archive offsite source-address auto"},
		},
		{
			fileContains: "internal/component/config/archive/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system archive offsite location https://backup.example.net/ze", "set system archive offsite source-address auto"},
		},
		{
			fileContains: "internal/component/config/archive/doctor.go",
			lineContains: "location <arg>",
			skipReason:   "corrects location on an existing archive entry",
		},
		{
			fileContains: "internal/component/config/archive/scheduler.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system archive offsite location https://backup.example.net/ze", "set system archive offsite source-address auto"},
		},
		{
			fileContains: "cmd/ze/hub/service_mcp.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set environment mcp auth-mode oauth", "set environment mcp oauth authorization-server https://as.example.net", "set environment mcp oauth audience https://mcp.example.net", "set environment mcp oauth source-address auto"},
		},
		{
			fileContains: "internal/component/config/mcp_target.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set environment mcp auth-mode oauth", "set environment mcp oauth authorization-server https://as.example.net", "set environment mcp oauth audience https://mcp.example.net", "set environment mcp oauth source-address auto"},
		},
		{
			fileContains: "internal/component/config/system/update.go",
			lineContains: "url <arg>",
			skipReason:   "corrects url on an existing update-check block after a refused redirect",
		},
		{
			fileContains: "internal/component/config/system/update_verify.go",
			lineContains: "trusted-key",
			skipReason:   "sets trusted-key on an existing update-check block",
		},
		{
			fileContains: "internal/component/config/validators_update.go",
			lineContains: "trusted-key",
			skipReason:   "corrects trusted-key format on an existing update-check block",
		},
		{
			fileContains: "internal/plugins/ntp/doctor.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set environment ntp enabled true", "set environment ntp server t1 address 192.0.2.123", "set environment ntp server t1 source-address auto"},
		},
		{
			fileContains: "internal/plugins/ntp/ntp.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set environment ntp enabled true", "set environment ntp server t1 address 192.0.2.123", "set environment ntp server t1 source-address auto"},
		},
		{
			fileContains: "internal/plugins/ntp/register.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set environment ntp enabled true", "set environment ntp server t1 address 192.0.2.123", "set environment ntp server t1 source-address auto"},
		},
		{
			fileContains: "internal/plugins/ntp/register_doctor_codes.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set environment ntp enabled true", "set environment ntp server t1 address 192.0.2.123", "set environment ntp server t1 source-address auto"},
		},
		{
			fileContains: "internal/core/diagnostic/doctor_probe.go",
			lineContains: "source-address auto",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
		{
			fileContains: "internal/core/network/source/refusal.go",
			lineContains: "set system name-server ",
			commitLines:  []string{"set system name-server 192.0.2.53 source-address auto"},
		},
	}

	root := filepath.Join("..", "..", "..", "..")
	found := findServerSetLines(t, root, prefixes)
	require.NotEmpty(t, found, "expected to find at least one `set` fix line for registered server places")

	for _, hit := range found {
		matched := false
		for _, e := range entries {
			if strings.Contains(hit.relPath, e.fileContains) && strings.Contains(hit.text, e.lineContains) {
				matched = true
				break
			}
		}
		assert.Truef(t, matched, "unclassified server fix line in %s:%d: %q", hit.relPath, hit.line, hit.text)
	}

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, e := range entries {
		if e.skipReason != "" {
			continue
		}
		require.NotEmpty(t, e.commitLines, "entry %s/%s must supply commitLines or skipReason", e.fileContains, e.lineContains)
		text := strings.Join(e.commitLines, "\n")
		tree, parseErr := config.NewSetParser(schema).Parse(text)
		require.NoErrorf(t, parseErr, "parse %s", text)
		assert.Emptyf(t, config.ValidateSemantics(tree), "validate %s", text)
		secErrs, customErr := config.ValidateCustomSections(tree)
		require.NoErrorf(t, customErr, "custom validate %s", text)
		assert.Emptyf(t, secErrs, "custom section errors for %s", text)
	}
}

type fixLineHit struct {
	relPath string
	line    int
	text    string
}

func findServerSetLines(t *testing.T, repoRoot string, prefixes []string) []fixLineHit {
	t.Helper()
	var hits []fixLineHit
	for _, dir := range []string{"internal", "cmd"} {
		base := filepath.Join(repoRoot, dir)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "vendor" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if strings.HasSuffix(path, ".pb.go") || d.Name() == "compiled.go" {
				return nil
			}
			rel, relErr := filepath.Rel(repoRoot, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			hits = append(hits, scanFileForServerSetLines(t, path, rel, prefixes)...)
			return nil
		})
		require.NoError(t, err)
	}
	return hits
}

func scanFileForServerSetLines(t *testing.T, absPath, relPath string, prefixes []string) []fixLineHit {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, absPath, nil, 0)
	require.NoError(t, err)

	var hits []fixLineHit
	seen := map[int]map[string]bool{}
	record := func(pos token.Pos, text string) {
		for _, p := range prefixes {
			idx := strings.Index(text, "set "+p)
			if idx < 0 {
				continue
			}
			line := fset.Position(pos).Line
			snippet := text[idx:]
			if nl := strings.IndexByte(snippet, '\n'); nl >= 0 {
				snippet = snippet[:nl]
			}
			if seen[line] == nil {
				seen[line] = map[string]bool{}
			}
			if seen[line][snippet] {
				return
			}
			seen[line][snippet] = true
			hits = append(hits, fixLineHit{relPath: relPath, line: line, text: snippet})
			return
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if joined, ok := joinBufferStrArgs(call); ok {
				record(call.Pos(), joined)
				return false
			}
		}
		if bin, ok := n.(*ast.BinaryExpr); ok && bin.Op == token.ADD {
			if joined, ok := flattenConcat(bin); ok {
				record(bin.Pos(), joined)
				return false
			}
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				record(lit.Pos(), s)
			}
		}
		return true
	})
	return hits
}

func flattenConcat(expr ast.Expr) (string, bool) {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op != token.ADD {
		if lit, isLit := expr.(*ast.BasicLit); isLit && lit.Kind == token.STRING {
			s, err := strconv.Unquote(lit.Value)
			return s, err == nil
		}
		return "<arg>", false
	}
	left, _ := flattenConcat(bin.X)
	right, _ := flattenConcat(bin.Y)
	return left + right, true
}

func joinBufferStrArgs(call *ast.CallExpr) (string, bool) {
	var parts []string
	cur := ast.Expr(call)
	for {
		c, ok := cur.(*ast.CallExpr)
		if !ok {
			break
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Str" || len(c.Args) != 1 {
			break
		}
		if lit, ok := c.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				parts = append(parts, s)
			} else {
				parts = append(parts, "<arg>")
			}
		} else {
			parts = append(parts, "<arg>")
		}
		cur = sel.X
	}
	if len(parts) == 0 {
		return "", false
	}
	var out strings.Builder
	for _, part := range slices.Backward(parts) {
		out.WriteString(part)
	}
	return out.String(), true
}
