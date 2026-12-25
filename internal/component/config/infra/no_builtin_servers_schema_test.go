// Design: docs/architecture/config/yang-config-design.md -- no YANG default or Go constant supplies an outside server
// Related: source_address_schema_test.go -- sister schema walk for outbound source-address leaves

package infra_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	"github.com/ze-software/ze/internal/core/textbuf"
)

// as112DefaultAddresses are the two YANG default addresses excepted by name
// because Ze itself answers on them (spec-no-built-in-servers section 1(a)).
var as112DefaultAddresses = map[string]bool{
	"192.175.48.1":    true,
	"2620:4f:8000::1": true,
}

// knownServerSettings lists every setting from spec-no-built-in-servers
// section 3 that must offer known servers via RegisterSuggestion.
var knownServerSettings = []string{
	"system/name-server/address",
	"service/dns-resolver/forward/server/ip",
	"container/instance/name-server",
	"system/irr/server",
	"environment/ntp/server/address",
	"system/peeringdb/url",
	"system/rir/delegation-source/url",
	"ddos/flowtriq/api-base",
	"container/registry/name",
	"system/asn-lookup/zone",
}

// allowedServerCopies lists the non-declaration files permitted to carry a
// suggested server token (spec-no-built-in-servers section 1(b)).
var allowedServerCopies = map[string][]string{
	"docker.io": {
		"internal/plugins/container/registry/reference.go",
		"internal/plugins/container/imagestore/registry_list.go",
	},
	"8.8.8.8": {
		"internal/component/resolve/cli/main.go",
		"internal/component/resolve/cli/cmd_dns.go",
		"internal/component/resolve/cli/cmd_cymru.go",
	},
	"rr.ntt.net": {
		"internal/component/resolve/cli/cmd_irr.go",
	},
	"asn.cymru.com": {
		"internal/component/resolve/cli/main.go",
		"internal/component/resolve/cli/cmd_cymru.go",
	},
	"1.1.1.1": {
		"internal/component/config/cli/cmd_completion.go",
		"internal/plugins/help/help_ai.go",
	},
}

// excludedServerScanDirs are trees outside the daemon excluded by section 1(b).
var excludedServerScanDirs = []string{
	"internal/le",
	"internal/test",
	"internal/analyze",
	"internal/appliance",
}

type defaultHit struct {
	path   string
	value  string
	reason string
}

// outsideHostReason reports why a YANG default value names an outside host
// under spec-no-built-in-servers section 1(a), or "" when it does not.
func outsideHostReason(value string) string {
	if as112DefaultAddresses[value] {
		return ""
	}
	if strings.Contains(value, "://") {
		return "contains URL scheme ://"
	}
	host := value
	if splitHost, splitPort, err := net.SplitHostPort(value); err == nil {
		if isASCIIDigits(splitPort) {
			host = splitHost
		}
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.IsLoopback() {
			return ""
		}
		if addr.IsUnspecified() {
			return ""
		}
		return "non-loopback, non-unspecified IP address"
	}
	if isHostnameForm(host) {
		return "hostname form"
	}
	return ""
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isASCIILetters(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		isUpper := r >= 'A' && r <= 'Z'
		isLower := r >= 'a' && r <= 'z'
		if !isUpper && !isLower {
			return false
		}
	}
	return true
}

// isHostnameForm reports whether s has only ASCII letters, digits, hyphens and
// dots, contains at least one dot, has no empty labels, and ends with a label
// of ASCII letters only.
func isHostnameForm(s string) bool {
	if !strings.Contains(s, ".") {
		return false
	}
	for _, r := range s {
		isUpper := r >= 'A' && r <= 'Z'
		isLower := r >= 'a' && r <= 'z'
		isDigit := r >= '0' && r <= '9'
		isPunct := r == '-' || r == '.'
		if !isUpper && !isLower && !isDigit && !isPunct {
			return false
		}
	}
	labels := strings.Split(s, ".")
	if slices.Contains(labels, "") {
		return false
	}
	return isASCIILetters(labels[len(labels)-1])
}

// VALIDATES: spec-no-built-in-servers AC-2(a) -- no default of the compiled
// YANG schema names an outside host, excepting only the two AS112 addresses.
// PREVENTS: a YANG default silently directing traffic to an unconfigured host.
func TestNoDefaultNamesAnOutsideHost(t *testing.T) {
	useLinuxSchema(t)
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	seen := make(map[string]bool)
	sawAS112 := make(map[string]bool)
	var offending []defaultHit

	var walk func(parent yang.Cursor, parts []string)
	walk = func(parent yang.Cursor, parts []string) {
		for child := range parent.Children() {
			n := child.Node()
			next := slices.Concat(parts, []string{n.Name})
			for _, value := range n.DefaultValues() {
				if as112DefaultAddresses[value] {
					sawAS112[value] = true
				}
				path := strings.Join(next, "/")
				key := path + "=" + value
				if !seen[key] {
					seen[key] = true
					if reason := outsideHostReason(value); reason != "" {
						offending = append(offending, defaultHit{path: path, value: value, reason: reason})
					}
				}
			}
			walk(child, next)
		}
	}
	for _, name := range resolved.ModuleNames() {
		walk(resolved.ModuleRoot(name), nil)
	}

	// Positive control: confirm the walk sees the two excepted AS112 defaults.
	for addr := range as112DefaultAddresses {
		assert.Truef(t, sawAS112[addr], "schema walk did not see AS112 default %s", addr)
	}

	for _, hit := range offending {
		var tb textbuf.Buffer
		assert.Emptyf(t, hit.value, "%s",
			tb.Str("YANG default ").Str(hit.path).Str(" = ").Quoted(hit.value).Str(" names an outside host (").Str(hit.reason).Byte(')').String())
	}
}

// isAlphaNum reports whether b is an ASCII letter or digit.
func isAlphaNum(b byte) bool {
	if b >= 'a' && b <= 'z' {
		return true
	}
	if b >= 'A' && b <= 'Z' {
		return true
	}
	return b >= '0' && b <= '9'
}

// containsServerToken reports whether token appears in text with no ASCII
// letter or digit directly before or after it (section 1(b)).
func containsServerToken(text, token string) bool {
	start := 0
	for {
		idx := strings.Index(text[start:], token)
		if idx < 0 {
			return false
		}
		abs := start + idx
		leftOK := abs == 0 || !isAlphaNum(text[abs-1])
		end := abs + len(token)
		rightOK := end == len(text) || !isAlphaNum(text[end])
		if leftOK && rightOK {
			return true
		}
		start = abs + 1
	}
}

func isGeneratedGoFile(data []byte) bool {
	header := data
	if len(header) > 256 {
		header = header[:256]
	}
	return strings.Contains(string(header), "Code generated")
}

func isExcludedScanPath(rel string) bool {
	for _, excl := range excludedServerScanDirs {
		if rel == excl {
			return true
		}
		if strings.HasPrefix(rel, excl+"/") {
			return true
		}
	}
	return false
}

func findRepoRootForInfraTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "could not locate repository root")
		dir = parent
	}
}

func suggestedValuesForNode(node *model.Node, reg *yang.ValidatorRegistry) []string {
	var out []string
	for _, name := range yang.SplitValidatorNames(yang.GetValidateExtension(node)) {
		cv := reg.Get(name)
		if cv == nil {
			continue
		}
		if cv.CompleteFn == nil {
			continue
		}
		out = append(out, cv.CompleteFn()...)
	}
	return out
}

func collectDaemonLiteralFiles(t *testing.T, root string) map[string][]string {
	t.Helper()
	out := make(map[string][]string)
	fset := token.NewFileSet()

	for _, top := range []string{"cmd", "pkg", "internal"} {
		topDir := filepath.Join(root, top)
		err := filepath.WalkDir(topDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if isExcludedScanPath(rel) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			isGo := strings.HasSuffix(rel, ".go")
			isTempl := strings.HasSuffix(rel, ".templ")
			if !isGo && !isTempl {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			if isGo {
				if isGeneratedGoFile(data) {
					return nil
				}
				file, parseErr := parser.ParseFile(fset, path, data, 0)
				if parseErr != nil {
					return parseErr
				}
				var lits []string
				ast.Inspect(file, func(n ast.Node) bool {
					lit, ok := n.(*ast.BasicLit)
					if !ok {
						return true
					}
					if lit.Kind != token.STRING {
						return true
					}
					lits = append(lits, lit.Value)
					return true
				})
				out[rel] = lits
				return nil
			}
			out[rel] = []string{string(data)}
			return nil
		})
		require.NoError(t, err)
	}
	return out
}

// VALIDATES: spec-no-built-in-servers AC-2(b) -- every setting of section 3
// offers known servers through suggestions, and each suggested value appears
// only in its single declaration and the places listed in section 1(b).
// PREVENTS: known server addresses leaking into defaults or duplicate copies.
func TestKnownServersAreOnlySuggested(t *testing.T) {
	useLinuxSchema(t)
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	reg := yang.NewValidatorRegistry()
	config.RegisterValidators(reg)
	reg.MergeGlobalCompletions()

	suggested := make(map[string]bool)
	for _, setting := range knownServerSettings {
		node := lookupConfNode(resolved, strings.Split(setting, "/"))
		if node == nil {
			assert.Failf(t, "missing setting", "schema lacks %s", setting)
			continue
		}
		values := suggestedValuesForNode(node, reg)
		if len(values) == 0 {
			assert.Failf(t, "no suggestions", "setting %s offers no server suggestions", setting)
			continue
		}
		for _, val := range values {
			suggested[val] = true
		}
	}

	if len(suggested) == 0 {
		return
	}

	root := findRepoRootForInfraTest(t)
	files := collectDaemonLiteralFiles(t, root)
	sortedValues := slices.Sorted(func(yield func(string) bool) {
		for val := range suggested {
			if !yield(val) {
				return
			}
		}
	})

	for _, val := range sortedValues {
		allowed := make(map[string]bool)
		for _, rel := range allowedServerCopies[val] {
			allowed[rel] = true
		}
		foundAllowed := make(map[string]bool)
		var otherFiles []string
		for rel, texts := range files {
			hit := false
			for _, text := range texts {
				if containsServerToken(text, val) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			if allowed[rel] {
				foundAllowed[rel] = true
				continue
			}
			otherFiles = append(otherFiles, rel)
		}
		slices.Sort(otherFiles)
		for _, rel := range allowedServerCopies[val] {
			assert.Truef(t, foundAllowed[rel],
				"allowlisted file %s no longer contains suggested server %q", rel, val)
		}
		assert.LessOrEqualf(t, len(otherFiles), 1,
			"suggested server %q appears in %d non-allowlisted files (want only 1 declaration): %v",
			val, len(otherFiles), otherFiles)
	}
}
