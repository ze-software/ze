// Design: docs/architecture/core-design.md -- VPP binapi RequestMessage to stub handler parity check
// Overview: repository.go -- post-verify repository validation checks

package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppVendorBinapiDir   = "vendor/go.fd.io/govpp/binapi"
	vppStubFilesGlob     = "internal/test/cli/cmd_vpp_stub*.go"
	vppDefaultModulePath = "github.com/ze-software/ze"
	vppLocalMemclntDir   = "internal/component/l2tp/pppoe/dataplane/vpp/binapi/memclnt"
	vppCanonicalMemclnt  = "go.fd.io/govpp/binapi/memclnt"
)

// vppLocalBinapiDirs lists the first-party generated GoVPP binapi directories
// outside vendor/, excluding local memclnt because go.fd.io/govpp/binapi/memclnt
// is canonical.
var vppLocalBinapiDirs = [...]string{
	"internal/plugins/iface/vpp/binapi/ip6_dad",
	"internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe",
	"internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature",
}

type vppBinapiTypeKey struct {
	importPath string
	typeName   string
}

type vppBinapiRequest struct {
	importPath string
	typeName   string
	wireName   string
}

type vppBinapiPkgInfo struct {
	importPath string
	dir        string
}

type vppUsedRequest struct {
	importPath string
	wireName   string
	file       string
	line       int
}

// checkVPPStubParity indexes every api.RequestMessage defined in vendored and
// local GoVPP binapi .ba.go packages, scans non-test production Go files under
// internal/ for uses of those request types, and verifies that every used
// request has both an explicit handler and a binapi package import in
// internal/test/cli/cmd_vpp_stub*.go.
func checkVPPStubParity(tree string) ([]Finding, error) {
	modulePath, err := readVPPParityModulePath(tree)
	if err != nil {
		return nil, err
	}
	indexed, pkgNames, err := indexVPPBinapiRequests(tree, modulePath)
	if err != nil {
		return nil, err
	}
	if len(indexed) == 0 {
		return nil, nil
	}

	used, err := collectUsedVPPRequests(tree, modulePath, indexed, pkgNames)
	if err != nil {
		return nil, err
	}
	if len(used) == 0 {
		return nil, nil
	}

	stubHandled, stubImports, err := collectVPPStubHandlersAndImports(tree)
	if err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(used))
	for k := range used {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var findings []Finding
	for _, k := range keys {
		req := used[k]
		if !stubHandled[req.wireName] {
			var tb textbuf.Buffer
			problem := tb.Str("VPP binapi request '").Str(req.wireName).Str("' (").
				Str(req.importPath).Str(") has no explicit handler in internal/test/cli/cmd_vpp_stub*.go").String()
			msg := opererr.New(
				problem,
				"unhandled GoVPP requests fall through or fail --strict VPP stub runs",
				"add an explicit case in internal/test/cli/cmd_vpp_stub*.go and re-run ./le repo check",
			).Error()
			findings = append(findings, Finding{
				Severity: severityIssue,
				File:     req.file,
				Line:     req.line,
				Message:  msg,
			})
		}
		if !stubImports[req.importPath] {
			var tb textbuf.Buffer
			problem := tb.Str("VPP binapi package '").Str(req.importPath).Str("' (used by '").
				Str(req.wireName).Str("') is not imported by internal/test/cli/cmd_vpp_stub*.go").String()
			msg := opererr.New(
				problem,
				"unimported binapi packages cannot register message CRCs in the native VPP stub",
				"import this binapi package in internal/test/cli/cmd_vpp_stub*.go and re-run ./le repo check",
			).Error()
			findings = append(findings, Finding{
				Severity: severityIssue,
				File:     req.file,
				Line:     req.line,
				Message:  msg,
			})
		}
	}
	return findings, nil
}

func readVPPParityModulePath(tree string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(tree, "go.mod")) //nolint:gosec // go.mod of the tree the caller named
	if os.IsNotExist(err) {
		return vppDefaultModulePath, nil
	}
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, "module "); ok {
			mod := strings.TrimSpace(rest)
			if mod != "" {
				return mod, nil
			}
		}
	}
	return vppDefaultModulePath, nil
}

func indexVPPBinapiRequests(tree, modulePath string) (map[vppBinapiTypeKey]vppBinapiRequest, map[string]string, error) {
	var pkgs []vppBinapiPkgInfo

	vendorRoot := filepath.Join(tree, filepath.FromSlash(vppVendorBinapiDir))
	entries, err := os.ReadDir(vendorRoot)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			pkgs = append(pkgs, vppBinapiPkgInfo{
				importPath: "go.fd.io/govpp/binapi/" + entry.Name(),
				dir:        filepath.Join(vendorRoot, entry.Name()),
			})
		}
	} else if !os.IsNotExist(err) {
		return nil, nil, err
	}

	for _, rel := range vppLocalBinapiDirs {
		dir := filepath.Join(tree, filepath.FromSlash(rel))
		info, statErr := os.Stat(dir)
		if os.IsNotExist(statErr) {
			continue
		}
		if statErr != nil {
			return nil, nil, statErr
		}
		if !info.IsDir() {
			continue
		}
		pkgs = append(pkgs, vppBinapiPkgInfo{
			importPath: modulePath + "/" + rel,
			dir:        dir,
		})
	}

	indexed := make(map[vppBinapiTypeKey]vppBinapiRequest)
	pkgNames := make(map[string]string)
	fset := token.NewFileSet()

	for _, pkg := range pkgs {
		dirEntries, readErr := os.ReadDir(pkg.dir)
		if readErr != nil {
			return nil, nil, readErr
		}
		for _, entry := range dirEntries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".ba.go") {
				continue
			}
			if strings.HasSuffix(name, "_rpc.ba.go") {
				continue
			}
			fullPath := filepath.Join(pkg.dir, name)
			file, parseErr := parser.ParseFile(fset, fullPath, nil, 0)
			if parseErr != nil {
				return nil, nil, fmt.Errorf("parse %s: %w", fullPath, parseErr)
			}
			if file.Name != nil && file.Name.Name != "" {
				pkgNames[pkg.importPath] = file.Name.Name
			}
			extractBinapiRequestsFromFile(file, pkg.importPath, indexed)
		}
	}
	return indexed, pkgNames, nil
}

func extractBinapiRequestsFromFile(
	file *ast.File,
	importPath string,
	indexed map[vppBinapiTypeKey]vppBinapiRequest,
) {
	wireNames := make(map[string]string)
	isRequest := make(map[string]bool)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv == nil {
			continue
		}
		if len(fn.Recv.List) != 1 {
			continue
		}
		if fn.Body == nil {
			continue
		}
		recvType, ok := receiverStructName(fn.Recv.List[0].Type)
		if !ok {
			continue
		}
		switch fn.Name.Name {
		case "GetMessageName":
			if lit, ok := singleReturnString(fn.Body); ok {
				wireNames[recvType] = lit
			}
		case "GetMessageType":
			if selPkg, selName, ok := singleReturnSelector(fn.Body); ok {
				if selPkg == "api" && selName == "RequestMessage" {
					isRequest[recvType] = true
				}
			}
		}
	}

	for typeName := range isRequest {
		wireName := wireNames[typeName]
		if wireName == "" {
			continue
		}
		// Some generated bindings mark *_reply / *_details types with
		// api.RequestMessage; exclude non-request message suffixes.
		if isNonRequestWireSuffix(wireName) {
			continue
		}
		indexed[vppBinapiTypeKey{importPath: importPath, typeName: typeName}] = vppBinapiRequest{
			importPath: importPath,
			typeName:   typeName,
			wireName:   wireName,
		}
	}
}

func isNonRequestWireSuffix(wireName string) bool {
	if strings.HasSuffix(wireName, "_reply") {
		return true
	}
	if strings.HasSuffix(wireName, "_details") {
		return true
	}
	return strings.HasSuffix(wireName, "_event")
}

func receiverStructName(expr ast.Expr) (string, bool) {
	star, ok := expr.(*ast.StarExpr)
	if ok {
		expr = star.X
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return "", false
	}
	return ident.Name, true
}

func singleReturnString(body *ast.BlockStmt) (string, bool) {
	if len(body.List) != 1 {
		return "", false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok {
		return "", false
	}
	if len(ret.Results) != 1 {
		return "", false
	}
	lit, ok := ret.Results[0].(*ast.BasicLit)
	if !ok {
		return "", false
	}
	if lit.Kind != token.STRING {
		return "", false
	}
	unquoted, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return unquoted, true
}

func singleReturnSelector(body *ast.BlockStmt) (pkgName, selName string, ok bool) {
	if len(body.List) != 1 {
		return "", "", false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok {
		return "", "", false
	}
	if len(ret.Results) != 1 {
		return "", "", false
	}
	sel, ok := ret.Results[0].(*ast.SelectorExpr)
	if !ok {
		return "", "", false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", "", false
	}
	return ident.Name, sel.Sel.Name, true
}

func collectUsedVPPRequests(
	tree, modulePath string,
	indexed map[vppBinapiTypeKey]vppBinapiRequest,
	pkgNames map[string]string,
) (map[string]vppUsedRequest, error) {
	internalDir := filepath.Join(tree, "internal")
	info, err := os.Stat(internalDir)
	if os.IsNotExist(err) {
		return map[string]vppUsedRequest{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return map[string]vppUsedRequest{}, nil
	}

	localMemclntImport := modulePath + "/" + vppLocalMemclntDir
	used := make(map[string]vppUsedRequest)
	fset := token.NewFileSet()

	err = filepath.WalkDir(internalDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(tree, path)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)
		if entry.IsDir() {
			if shouldSkipParityDir(relSlash, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		if strings.HasSuffix(name, "_test.go") {
			return nil
		}
		if strings.HasSuffix(name, ".ba.go") {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", relSlash, parseErr)
		}
		aliases := resolveBinapiImportAliases(file, pkgNames, localMemclntImport)
		if len(aliases) == 0 {
			return nil
		}
		ast.Inspect(file, func(node ast.Node) bool {
			sel, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			impPath, ok := aliases[ident.Name]
			if !ok {
				return true
			}
			req, ok := indexed[vppBinapiTypeKey{importPath: impPath, typeName: sel.Sel.Name}]
			if !ok {
				return true
			}
			if _, seen := used[req.wireName]; !seen {
				pos := fset.Position(sel.Pos())
				used[req.wireName] = vppUsedRequest{
					importPath: req.importPath,
					wireName:   req.wireName,
					file:       relSlash,
					line:       pos.Line,
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return used, nil
}

func shouldSkipParityDir(relSlash, base string) bool {
	if relSlash == "internal/test" {
		return true
	}
	if relSlash == "internal/le" {
		return true
	}
	return base == "testdata"
}

func resolveBinapiImportAliases(
	file *ast.File,
	pkgNames map[string]string,
	localMemclntImport string,
) map[string]string {
	aliases := make(map[string]string)
	for _, imp := range file.Imports {
		if imp.Path == nil {
			continue
		}
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		canonical := impPath
		if canonical == localMemclntImport {
			canonical = vppCanonicalMemclnt
		}
		defaultPkg, known := pkgNames[canonical]
		if !known {
			continue
		}
		localName := defaultPkg
		if imp.Name != nil {
			if imp.Name.Name == "_" {
				continue
			}
			if imp.Name.Name == "." {
				continue
			}
			localName = imp.Name.Name
		}
		aliases[localName] = canonical
	}
	return aliases
}

func collectVPPStubHandlersAndImports(tree string) (handled, imports map[string]bool, err error) {
	pattern := filepath.Join(tree, filepath.FromSlash(vppStubFilesGlob))
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, nil, err
	}
	handled = make(map[string]bool)
	imports = make(map[string]bool)
	consts := make(map[string]string)
	var files []*ast.File

	fset := token.NewFileSet()
	for _, path := range matches {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return nil, nil, fmt.Errorf("parse %s: %w", path, parseErr)
		}
		files = append(files, file)
		for _, imp := range file.Imports {
			if imp.Path == nil {
				continue
			}
			if impPath, uErr := strconv.Unquote(imp.Path.Value); uErr == nil {
				imports[impPath] = true
			}
		}
		collectStringConsts(file, consts)
	}

	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			clause, ok := node.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, expr := range clause.List {
				if val, ok := resolveStringExpr(expr, consts); ok && val != "" {
					handled[val] = true
				}
			}
			return true
		})
	}
	return handled, imports, nil
}

func collectStringConsts(file *ast.File, out map[string]string) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		if gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				if lit.Kind != token.STRING {
					continue
				}
				if val, err := strconv.Unquote(lit.Value); err == nil {
					out[name.Name] = val
				}
			}
		}
	}
}

func resolveStringExpr(expr ast.Expr, consts map[string]string) (string, bool) {
	// Only string literals and local const identifiers resolve to case wire names.
	//exhaustive:ignore
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		val, err := strconv.Unquote(e.Value)
		if err != nil {
			return "", false
		}
		return val, true
	case *ast.Ident:
		val, ok := consts[e.Name]
		return val, ok
	default:
		return "", false
	}
}
