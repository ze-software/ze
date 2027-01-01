// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: allowlist.go -- reasoned shipped and vendored exceptions
// Related: report.go -- structured Findings payload and human-readable Text
//
// Package archnameresolution enforces the name-resolution invariant from
// docs/architecture/resolve.md: no shipped Ze code may call Go's
// resolver, construct an unguarded dialer/transport/listener, dial syslog
// directly, or read /etc/resolv.conf outside the reasoned allowlist, and no
// vendored package linked by a shipped binary may construct a net.Resolver or
// call Go's default resolver/lookup functions without an explicit exception.

package archnameresolution

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// name is the command spelling and message prefix for this gate.
const name = "arch name-resolution"

// vendorDirName is the repository directory holding vendored modules.
const vendorDirName = "vendor"

// Shared AST identifier constants used by the shipped and vendor scanners.
const (
	identResolver     = "Resolver"
	identDial         = "Dial"
	identDialer       = "Dialer"
	identListenConfig = "ListenConfig"
	identTransport    = "Transport"
)

// modulePrefix identifies packages belonging to this repository when walking
// the import graph of shipped cmd/* binaries.
const modulePrefix = "github.com/ze-software/ze/"

// roots are the source trees where shipped Ze code lives.
var roots = []string{"cmd", "internal", "pkg"}

// excludedPrefixes name non-shipped subtrees excluded from shipped scanning.
var excludedPrefixes = []string{"internal/le/", "internal/test/", "internal/chaos/"}

// scanFloor is the minimum number of shipped Go files that must be scanned for
// a checkout judgement to be valid.
const scanFloor = 500

// errScannedTooLittle indicates the walk read fewer files than the caller's floor.
type errScannedTooLittle string

func (e errScannedTooLittle) Error() string { return string(e) }

// ErrDeadAllowlistEntry names one or more allowlist entries that suppressed
// zero sites during a checkout scan.
var ErrDeadAllowlistEntry = errors.New("a name-resolution allowlist entry suppresses nothing")

// shippedNetSelectors maps banned net package identifiers to their remedy.
var shippedNetSelectors = map[string]string{
	"DefaultResolver": "use internal/core/network.Lookup instead of net.DefaultResolver",
	"LookupHost":      "use internal/core/network.Lookup instead of net.LookupHost",
	"LookupIP":        "use internal/core/network.Lookup instead of net.LookupIP",
	"LookupAddr":      "use Ze's registered DNS client instead of net.LookupAddr",
	"LookupCNAME":     "use Ze's registered DNS client instead of net.LookupCNAME",
	"LookupMX":        "use Ze's registered DNS client instead of net.LookupMX",
	"LookupNS":        "use Ze's registered DNS client instead of net.LookupNS",
	"LookupSRV":       "use Ze's registered DNS client instead of net.LookupSRV",
	"LookupTXT":       "use Ze's registered DNS client instead of net.LookupTXT",
	identDial:         "use internal/core/network.RealDialer instead of net.Dial",
	"DialTimeout":     "use internal/core/network.RealDialer instead of net.DialTimeout",
	"DialIP":          "use internal/core/network.RealDialer instead of net.DialIP",
	"DialTCP":         "use internal/core/network.RealDialer instead of net.DialTCP",
	"DialUDP":         "use internal/core/network.DialUDP instead of net.DialUDP",
	"ResolveTCPAddr":  "use internal/core/network.Lookup instead of net.ResolveTCPAddr",
	"ResolveUDPAddr":  "use internal/core/network.Lookup instead of net.ResolveUDPAddr",
	"ResolveIPAddr":   "use internal/core/network.Lookup instead of net.ResolveIPAddr",
	"Listen":          "use internal/core/network.Listen instead of net.Listen",
	"ListenTCP":       "use internal/core/network.Listen instead of net.ListenTCP",
	"ListenUDP":       "use internal/core/network.Listen instead of net.ListenUDP",
	"ListenIP":        "use internal/core/network.Listen instead of net.ListenIP",
	"ListenPacket":    "use internal/core/network.Listen instead of net.ListenPacket",
}

// vendorNetSelectors maps banned net package identifiers inside linked vendored
// packages to their remedy. net.LookupPort is deliberately absent.
var vendorNetSelectors = map[string]string{
	"DefaultResolver": "vendored package references net.DefaultResolver; add a reasoned exception or patch it out",
	"LookupHost":      "vendored package calls net.LookupHost; add a reasoned exception or patch it out",
	"LookupIP":        "vendored package calls net.LookupIP; add a reasoned exception or patch it out",
	"LookupAddr":      "vendored package calls net.LookupAddr; add a reasoned exception or patch it out",
	"LookupCNAME":     "vendored package calls net.LookupCNAME; add a reasoned exception or patch it out",
	"LookupMX":        "vendored package calls net.LookupMX; add a reasoned exception or patch it out",
	"LookupNS":        "vendored package calls net.LookupNS; add a reasoned exception or patch it out",
	"LookupSRV":       "vendored package calls net.LookupSRV; add a reasoned exception or patch it out",
	"LookupTXT":       "vendored package calls net.LookupTXT; add a reasoned exception or patch it out",
	"ResolveTCPAddr":  "vendored package calls net.ResolveTCPAddr; add a reasoned exception or patch it out",
	"ResolveUDPAddr":  "vendored package calls net.ResolveUDPAddr; add a reasoned exception or patch it out",
	"ResolveIPAddr":   "vendored package calls net.ResolveIPAddr; add a reasoned exception or patch it out",
}

// Check scans shipped Go code under tree (plus linked vendored packages when
// vendor/ and cmd/ exist under tree) and returns every finding outside the
// built-in allowlists. It does not fail on unused allowlist entries so synthetic
// fixture trees can be tested cleanly.
func Check(tree string, floor int) (Findings, error) {
	findings, _, _, err := checkAll(tree, floor, shippedAllowlist, vendorAllowlist)
	return findings, err
}

// CheckCheckout is Check plus dead-entry verification for both the shipped and
// vendored allowlists, used when judging the real repository checkout.
func CheckCheckout(tree string, floor int) (Findings, error) {
	findings, shippedMatched, vendorMatched, err := checkAll(tree, floor, shippedAllowlist, vendorAllowlist)
	if err != nil {
		return nil, err
	}
	if err := VerifyAllowlistLive("shipped", shippedAllowlist, shippedMatched); err != nil {
		return nil, err
	}
	if err := VerifyAllowlistLive(vendorDirName, vendorAllowlist, vendorMatched); err != nil {
		return nil, err
	}
	return findings, nil
}

func checkAll(tree string, floor int, shippedAllow, vendorAllow []AllowEntry) (Findings, map[AllowKey]bool, map[AllowKey]bool, error) {
	shippedFindings, shippedMatched, err := ScanShipped(tree, floor, shippedAllow)
	if err != nil {
		return nil, nil, nil, err
	}

	var vendorFindings Findings
	vendorMatched := make(map[AllowKey]bool, len(vendorAllow))
	vendorDir := filepath.Join(tree, vendorDirName)
	cmdDir := filepath.Join(tree, "cmd")
	hasVendor, err := dirExists(vendorDir)
	if err != nil {
		return nil, nil, nil, err
	}
	hasCmd, err := dirExists(cmdDir)
	if err != nil {
		return nil, nil, nil, err
	}
	if hasVendor && hasCmd {
		linked, linkErr := LinkedVendorPackages(tree)
		if linkErr != nil {
			return nil, nil, nil, linkErr
		}
		vendorFindings, vendorMatched, err = ScanVendor(tree, linked, vendorAllow)
		if err != nil {
			return nil, nil, nil, err
		}
	}

	findings := slices.Concat(shippedFindings, vendorFindings)
	sortFindings(findings)
	return findings, shippedMatched, vendorMatched, nil
}

// ScanShipped parses every shipped Go file (EachShippedFile), returning unexcused
// findings and the set of allowlist entries that suppressed at least one site.
func ScanShipped(tree string, floor int, allow []AllowEntry) (Findings, map[AllowKey]bool, error) {
	var findings Findings
	matched := make(map[AllowKey]bool, len(allow))

	err := EachShippedFile(tree, floor, func(path, rel string, src []byte) error {
		sites, scanErr := scanShippedFile(path, rel, src)
		if scanErr != nil {
			return scanErr
		}
		for _, site := range sites {
			if key, exempt := matchAllowlist(allow, site.File, site.Symbol); exempt {
				matched[key] = true
				continue
			}
			findings = append(findings, site)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	sortFindings(findings)
	return findings, matched, nil
}

// EachShippedFile calls visit with the path, the slash-separated path under
// tree and the source of every shipped Go file under cmd/, internal/ and pkg/.
// It leaves out internal/le/, internal/test/, internal/chaos/, testdata/, tests
// and files whose build tag keeps them out of a shipped program. It fails when
// it read fewer than floor files, because that tree is not the one to judge.
func EachShippedFile(tree string, floor int, visit func(path, rel string, src []byte) error) error {
	scanned := 0
	for _, root := range roots {
		dir := filepath.Join(tree, root)
		ok, statErr := dirExists(dir)
		if statErr != nil {
			return statErr
		}
		if !ok {
			continue
		}
		walkErr := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, relErr := filepath.Rel(tree, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				if isExcludedDir(rel) {
					return filepath.SkipDir
				}
				return nil
			}
			if !isNonTestGo(path) {
				return nil
			}
			src, readErr := os.ReadFile(path) //nolint:gosec // path comes from this scanner's own tree walk
			if readErr != nil {
				return readErr
			}
			if isNonShippedFile(src) {
				return nil
			}
			scanned++
			return visit(path, rel, src)
		})
		if walkErr != nil {
			return fmt.Errorf("scan error in %s: %w", root, walkErr)
		}
	}

	if scanned < floor {
		var tb textbuf.Buffer
		return errScannedTooLittle(tb.Str("only ").Int(int64(scanned)).
			Str(" shipped Go files scanned under cmd, internal and pkg (floor ").Int(int64(floor)).
			Str("): this is not the tree the gate was asked to judge").String())
	}
	return nil
}

// ScanVendor scans only the named linked vendored packages under tree/vendor/
// for net.Resolver, net.DefaultResolver, net.Lookup*, and net.Resolve*Addr
// sites outside allow.
func ScanVendor(tree string, linkedPkgs []string, allow []AllowEntry) (Findings, map[AllowKey]bool, error) {
	var findings Findings
	matched := make(map[AllowKey]bool, len(allow))

	for _, pkg := range linkedPkgs {
		dir := filepath.Join(tree, vendorDirName, filepath.FromSlash(pkg))
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, nil, fmt.Errorf("read vendor package %s: %w", pkg, err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if !isNonTestGo(entry.Name()) {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			src, readErr := os.ReadFile(path) //nolint:gosec // path comes from this scanner's own vendor walk
			if readErr != nil {
				return nil, nil, readErr
			}
			if isNonShippedFile(src) {
				continue
			}
			rel := "vendor/" + pkg + "/" + entry.Name()
			sites, scanErr := scanVendorFile(path, rel, src)
			if scanErr != nil {
				return nil, nil, scanErr
			}
			for _, site := range sites {
				if key, exempt := matchAllowlist(allow, site.File, site.Symbol); exempt {
					matched[key] = true
					continue
				}
				findings = append(findings, site)
			}
		}
	}

	sortFindings(findings)
	return findings, matched, nil
}

// LinkedVendorPackages walks the Go import graph starting from every binary
// directory under tree/cmd/ (excluding non-shipped build-tagged files and
// internal/le, internal/test, internal/chaos) and returns the sorted list of
// vendored import paths reachable by shipped programs.
func LinkedVendorPackages(tree string) ([]string, error) {
	cmdDir := filepath.Join(tree, "cmd")
	entries, err := os.ReadDir(cmdDir)
	if err != nil {
		return nil, fmt.Errorf("read cmd/: %w", err)
	}

	var queue []string
	visited := make(map[string]bool)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		rel := "cmd/" + entry.Name()
		visited[rel] = true
		queue = append(queue, rel)
	}

	vendorSet := make(map[string]bool)
	fset := token.NewFileSet()

	for len(queue) > 0 {
		relDir := queue[0]
		queue = queue[1:]

		absDir := filepath.Join(tree, filepath.FromSlash(relDir))
		files, readErr := os.ReadDir(absDir)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read package dir %s: %w", relDir, readErr)
		}
		for _, entry := range files {
			if entry.IsDir() {
				continue
			}
			if !isNonTestGo(entry.Name()) {
				continue
			}
			filePath := filepath.Join(absDir, entry.Name())
			src, fileErr := os.ReadFile(filePath) //nolint:gosec // path comes from walking tree
			if fileErr != nil {
				return nil, fileErr
			}
			if isNonShippedFile(src) {
				continue
			}
			parsed, parseErr := parser.ParseFile(fset, filePath, src, parser.ImportsOnly)
			if parseErr != nil {
				return nil, fmt.Errorf("parse imports of %s/%s: %w", relDir, entry.Name(), parseErr)
			}
			for _, spec := range parsed.Imports {
				imp, unqErr := strconv.Unquote(spec.Path.Value)
				if unqErr != nil {
					continue
				}
				if sub, internal := strings.CutPrefix(imp, modulePrefix); internal {
					if isExcludedDir(sub) {
						continue
					}
					if !visited[sub] {
						visited[sub] = true
						queue = append(queue, sub)
					}
					continue
				}
				vendorRel := "vendor/" + imp
				ok, statErr := dirExists(filepath.Join(tree, filepath.FromSlash(vendorRel)))
				if statErr != nil {
					return nil, statErr
				}
				if ok {
					vendorSet[imp] = true
					if !visited[vendorRel] {
						visited[vendorRel] = true
						queue = append(queue, vendorRel)
					}
				}
			}
		}
	}

	linked := make([]string, 0, len(vendorSet))
	for pkg := range vendorSet {
		linked = append(linked, pkg)
	}
	slices.Sort(linked)
	return linked, nil
}

// VerifyAllowlistLive fails with ErrDeadAllowlistEntry if any allowlist entry
// suppressed zero sites in matched, or carries an empty reason.
func VerifyAllowlistLive(scope string, allow []AllowEntry, matched map[AllowKey]bool) error {
	var dead []string
	var unreasoned []string
	for _, entry := range allow {
		if strings.TrimSpace(entry.Reason) == "" {
			unreasoned = append(unreasoned, entry.Key().String())
		}
		if !matched[entry.Key()] {
			dead = append(dead, entry.Key().String())
		}
	}
	if len(unreasoned) > 0 {
		slices.Sort(unreasoned)
		var tb textbuf.Buffer
		return fmt.Errorf("%s allowlist entry lacks a reason: %s", scope, tb.Join(unreasoned, ", ").String())
	}
	if len(dead) == 0 {
		return nil
	}
	slices.Sort(dead)
	var tb textbuf.Buffer
	return fmt.Errorf("%w (%s): %s -- delete the entry or update its path/symbol",
		ErrDeadAllowlistEntry, scope, tb.Join(dead, ", ").String())
}

// importAliases maps canonical standard-library import paths to the local
// identifier names bound to them in one file.
type importAliases struct {
	net    string
	http   string
	syslog string
	tls    string
}

func collectAliases(file *ast.File) importAliases {
	var aliases importAliases
	for _, spec := range file.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local := ""
		if spec.Name != nil {
			if spec.Name.Name == "_" {
				continue
			}
			local = spec.Name.Name
		}
		switch imp {
		case "net":
			if local == "" {
				local = "net"
			}
			aliases.net = local
		case "net/http":
			if local == "" {
				local = "http"
			}
			aliases.http = local
		case "log/syslog":
			if local == "" {
				local = "syslog"
			}
			aliases.syslog = local
		case "crypto/tls":
			if local == "" {
				local = "tls"
			}
			aliases.tls = local
		}
	}
	return aliases
}

// scanShippedFile parses one shipped Go file and reports every disallowed site.
func scanShippedFile(path, rel string, src []byte) (Findings, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	aliases := collectAliases(file)

	var findings Findings
	seen := make(map[string]bool)
	record := func(pos token.Pos, symbol, remedy string) {
		line := fset.Position(pos).Line
		var tb textbuf.Buffer
		key := tb.Int(int64(line)).Byte(':').Str(symbol).String()
		if seen[key] {
			return
		}
		seen[key] = true
		findings = append(findings, Finding{
			File:   rel,
			Line:   line,
			Symbol: symbol,
			Remedy: remedy,
		})
	}

	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			inspectShippedSelector(n, aliases, record)
		case *ast.CompositeLit:
			inspectShippedCompositeLit(n, aliases, record)
		case *ast.ValueSpec:
			inspectShippedValueSpec(n, aliases, record)
		case *ast.CallExpr:
			inspectShippedCall(n, aliases, record)
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			val, unqErr := strconv.Unquote(n.Value)
			if unqErr != nil {
				return true
			}
			if val == symResolvConf {
				record(n.Pos(), symResolvConf,
					"Ze must never read /etc/resolv.conf; use Ze's resolver registry or allowlist an explicit writer/importer")
			}
		}
		return true
	})

	return findings, nil
}

func inspectShippedSelector(sel *ast.SelectorExpr, aliases importAliases, record func(token.Pos, string, string)) {
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	if aliases.net != "" && ident.Name == aliases.net {
		if remedy, banned := shippedNetSelectors[sel.Sel.Name]; banned {
			record(sel.Pos(), "net."+sel.Sel.Name, remedy)
		}
		return
	}
	if aliases.http != "" && ident.Name == aliases.http {
		switch sel.Sel.Name {
		case "ListenAndServe":
			record(sel.Pos(), symHTTPListenAndServe, "use internal/core/network.Listen with http.Server.Serve instead of http.ListenAndServe")
		case "ListenAndServeTLS":
			record(sel.Pos(), "http.ListenAndServeTLS", "use internal/core/network.Listen with http.Server.ServeTLS instead of http.ListenAndServeTLS")
		}
		return
	}
	if aliases.syslog != "" && ident.Name == aliases.syslog && sel.Sel.Name == identDial {
		record(sel.Pos(), symSyslogDial, "use internal/core/network.RealDialer for remote syslog instead of syslog.Dial")
		return
	}
	if aliases.tls != "" && ident.Name == aliases.tls {
		switch sel.Sel.Name {
		case identDial:
			record(sel.Pos(), "tls.Dial", "dial TCP through internal/core/network.RealDialer and wrap with tls.Client")
		case "DialWithDialer":
			record(sel.Pos(), "tls.DialWithDialer", "dial TCP through internal/core/network.RealDialer and wrap with tls.Client")
		}
	}
}

func inspectShippedCompositeLit(lit *ast.CompositeLit, aliases importAliases, record func(token.Pos, string, string)) {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok {
		return
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	if aliases.http != "" && ident.Name == aliases.http && sel.Sel.Name == identTransport {
		if !transportSetsDial(lit) {
			record(lit.Pos(), symHTTPTransport, "set DialContext (or use internal/core/network's shared HTTP transport) on http.Transport")
		}
		return
	}
	recordShippedTypeExpr(sel, aliases, record)
}

func inspectShippedValueSpec(spec *ast.ValueSpec, aliases importAliases, record func(token.Pos, string, string)) {
	sel, ok := spec.Type.(*ast.SelectorExpr)
	if !ok {
		return
	}
	recordShippedTypeExpr(sel, aliases, record)
}

func inspectShippedCall(call *ast.CallExpr, aliases importAliases, record func(token.Pos, string, string)) {
	if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "new" && len(call.Args) == 1 {
		if sel, isSel := call.Args[0].(*ast.SelectorExpr); isSel {
			recordShippedTypeExpr(sel, aliases, record)
		}
		return
	}
	if aliases.http == "" {
		return
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	if pkgIdent, isIdent := sel.X.(*ast.Ident); isIdent && pkgIdent.Name == aliases.http {
		return
	}
	if sel.Sel.Name == "ListenAndServe" && len(call.Args) == 0 {
		record(call.Pos(), symHTTPServerListen, "open the listener through internal/core/network.Listen and call Serve instead of ListenAndServe")
		return
	}
	if sel.Sel.Name == "ListenAndServeTLS" && len(call.Args) == 2 {
		record(call.Pos(), "http.Server.ListenAndServeTLS", "open the listener through internal/core/network.Listen and call ServeTLS instead of ListenAndServeTLS")
	}
}

func recordShippedTypeExpr(sel *ast.SelectorExpr, aliases importAliases, record func(token.Pos, string, string)) {
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	if aliases.net != "" && ident.Name == aliases.net {
		switch sel.Sel.Name {
		case identResolver:
			record(sel.Pos(), symNetResolver, "use internal/core/network.Lookup instead of net.Resolver")
		case identDialer:
			record(sel.Pos(), symNetDialer, "use internal/core/network.RealDialer instead of net.Dialer")
		case identListenConfig:
			record(sel.Pos(), symNetListenConfig, "use internal/core/network.Listen instead of net.ListenConfig")
		}
		return
	}
	if aliases.http != "" && ident.Name == aliases.http && sel.Sel.Name == identTransport {
		record(sel.Pos(), symHTTPTransport, "set DialContext (or use internal/core/network's shared HTTP transport) on http.Transport")
		return
	}
	if aliases.tls != "" && ident.Name == aliases.tls && sel.Sel.Name == identDialer {
		record(sel.Pos(), symTLSDialer, "dial TCP through internal/core/network.RealDialer and wrap with tls.Client instead of tls.Dialer")
	}
}

// transportSetsDial reports whether an http.Transport composite literal sets
// either DialContext or Dial explicitly.
func transportSetsDial(lit *ast.CompositeLit) bool {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if key.Name == "DialContext" {
			return true
		}
		if key.Name == identDial {
			return true
		}
	}
	return false
}

// scanVendorFile parses one vendored Go file and reports any net.Resolver,
// net.DefaultResolver, net.Lookup*, or net.Resolve*Addr site.
func scanVendorFile(path, rel string, src []byte) (Findings, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	aliases := collectAliases(file)
	if aliases.net == "" {
		return nil, nil
	}

	var findings Findings
	seen := make(map[string]bool)
	record := func(pos token.Pos, symbol, remedy string) {
		line := fset.Position(pos).Line
		var tb textbuf.Buffer
		key := tb.Int(int64(line)).Byte(':').Str(symbol).String()
		if seen[key] {
			return
		}
		seen[key] = true
		findings = append(findings, Finding{
			File:   rel,
			Line:   line,
			Symbol: symbol,
			Remedy: remedy,
		})
	}

	const resolverRemedy = "vendored package constructs its own net.Resolver; add a reasoned exception or guard callers before invocation"

	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			ident, ok := n.X.(*ast.Ident)
			if !ok {
				return true
			}
			if ident.Name != aliases.net {
				return true
			}
			if remedy, banned := vendorNetSelectors[n.Sel.Name]; banned {
				record(n.Pos(), "net."+n.Sel.Name, remedy)
			}
		case *ast.CompositeLit:
			if isNetResolverSelector(n.Type, aliases.net) {
				record(n.Pos(), symNetResolver, resolverRemedy)
			}
		case *ast.ValueSpec:
			if isNetResolverSelector(n.Type, aliases.net) {
				record(n.Pos(), symNetResolver, resolverRemedy)
			}
		case *ast.CallExpr:
			ident, ok := n.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			if ident.Name == "new" && len(n.Args) == 1 && isNetResolverSelector(n.Args[0], aliases.net) {
				record(n.Pos(), symNetResolver, resolverRemedy)
			}
		}
		return true
	})

	return findings, nil
}

func isNetResolverSelector(expr ast.Expr, netAlias string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == netAlias && sel.Sel.Name == identResolver
}

func matchAllowlist(allow []AllowEntry, file, symbol string) (AllowKey, bool) {
	for _, entry := range allow {
		if !pathMatches(entry.Path, file) {
			continue
		}
		if entry.Symbol == symAny {
			return entry.Key(), true
		}
		if entry.Symbol == symbol {
			return entry.Key(), true
		}
	}
	return AllowKey{}, false
}

func pathMatches(pattern, file string) bool {
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(file, pattern)
	}
	return file == pattern
}

func isExcludedDir(rel string) bool {
	withSlash := rel + "/"
	for _, prefix := range excludedPrefixes {
		if strings.HasPrefix(withSlash, prefix) {
			return true
		}
	}
	return false
}

func isNonTestGo(path string) bool {
	if !strings.HasSuffix(path, ".go") {
		return false
	}
	return !strings.HasSuffix(path, "_test.go")
}

func dirExists(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.IsDir(), nil
}

// isNonShippedFile reports whether a Go source file's //go:build constraint
// requires a non-shipped build tag (ze_le, zetest, tools, or ignore).
func isNonShippedFile(src []byte) bool {
	for line := range bytes.SplitSeq(src, []byte("\n")) {
		trimmed := bytes.TrimSpace(line)
		if bytes.HasPrefix(trimmed, []byte("package ")) {
			return false
		}
		text := string(trimmed)
		if !constraint.IsGoBuild(text) {
			continue
		}
		expr, err := constraint.Parse(text)
		if err != nil {
			return false
		}
		return requiresNonShippedTag(expr)
	}
	return false
}

func requiresNonShippedTag(expr constraint.Expr) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		switch e.Tag {
		case "ze_le", "zetest", "tools", "ignore":
			return true
		default:
			return false
		}
	case *constraint.NotExpr:
		return false
	case *constraint.AndExpr:
		if requiresNonShippedTag(e.X) {
			return true
		}
		return requiresNonShippedTag(e.Y)
	case *constraint.OrExpr:
		return requiresNonShippedTag(e.X) && requiresNonShippedTag(e.Y)
	default:
		return false
	}
}

func sortFindings(findings Findings) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Symbol < findings[j].Symbol
	})
}

// Answer is the `le arch name-resolution` command. A bare line runs the gate,
// as the `check` action does; any unknown word is refused with exit code 2.
func Answer(args []string) (any, int) {
	if len(args) == 0 {
		return table.Answer([]string{checkVerb})
	}
	return table.Answer(args)
}

func answerCheck() (any, int) {
	tree, err := lepath.Root()
	if err != nil {
		var tb textbuf.Buffer
		_ = tb.Str("name-resolution: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI stderr diagnostic
		return nil, 2
	}

	findings, err := CheckCheckout(tree, scanFloor)
	if err != nil {
		var tb textbuf.Buffer
		_ = tb.Str("name-resolution: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI stderr diagnostic
		return nil, 2
	}

	if len(findings) > 0 {
		return findings, 1
	}
	return findings, 0
}
