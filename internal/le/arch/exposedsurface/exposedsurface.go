// Design: docs/architecture/module-tiers.md -- every reader of network input is declared
// Related: entries.go -- the declared entry points and the exemptions
// Related: report.go -- the answer and its text
//
// Package archexposedsurface keeps the list of the places where Ze reads
// network input before it knows who sent it. It finds each place in the source,
// compares the places with the list, and refuses a place the list does not hold.
// A listener that somebody adds later therefore needs an entry, and an entry
// needs an attack.
//
// The scan reads syntax, not types. These calls are sites:
//
//	net.ListenUDP(...), x.Listen(ctx, ...)           a listener, of any package or value
//	http.ListenAndServe(...), srv.ListenAndServe()   an HTTP server listener
//	net.FileListener(f), net.FilePacketConn(f)       a wrapped socket descriptor
//	unix.Socket / syscall.Socket (raw or AF_PACKET)  a raw or packet socket, netlink excepted
//	unix.Recvfrom(...), c.ReadFromUDP(...)           a read of one datagram
//	n, from, err := c.ReadFrom(b)                    the same, on a packet connection
//	return c.ReadFrom(b)                             in a 3-or-more-return function
//
// A TCP service reads from a connection that its listener accepted, so the
// listener is its site. A reply that arrives on a connection Ze dialed has no
// site, because a plain Read looks like a read of anything else. The page named
// above lists those.

package archexposedsurface

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	archnameresolution "github.com/ze-software/ze/internal/le/arch/nameresolution"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	testfuzz "github.com/ze-software/ze/internal/le/test/fuzz"
)

// name is the command spelling and message prefix for this gate.
const name = "arch exposed-surface"

// scanFloor is the minimum number of shipped Go files a checkout holds.
const scanFloor = 500

// entriesFile is where a person adds an entry, as the findings name it.
const entriesFile = "internal/le/arch/exposedsurface/entries.go"

// What a finding says. A finding about an empty field or a missing fuzz target
// adds the name of the field or target.
const (
	problemUndeclared = "reads network input and has no entry"
	problemStale      = "is declared, but no longer reads network input there"
	problemTwice      = "is declared more than once"
	problemEmptyField = "has an entry with no value for: "
	problemNoAttack   = "has an entry with neither a fuzz target nor a reason for having none"
	problemMissing    = "has an entry that names a fuzz target that does not exist: "
	problemNoReason   = "is exempt with no reason"
)

// Site is one function that opens a socket for input or reads from one.
type Site struct {
	File string `json:"file"`
	// Func is the function's name, with its receiver type as in server.readLoop.
	Func string `json:"function"`
}

// Entry is one place where a stranger's bytes enter Ze.
type Entry struct {
	Name string `json:"name"`
	// Sites are the functions that open the socket and read from it.
	Sites []Site `json:"sites"`
	// Transport is the transport, and the port or protocol number.
	Transport string `json:"transport"`
	// Default says whether it listens in the default setup.
	Default string `json:"default"`
	// Trust is the check after which the sender is authenticated, or none.
	Trust string `json:"trust"`
	// State is what one unauthenticated message can make Ze keep, and its limit.
	State string `json:"state"`
	// Work is the goroutine that does the work, and what waits for it.
	Work string `json:"work"`
	// Limit is the timeouts and the size, rate and connection limits.
	Limit string `json:"limit"`
	// Fuzz names the fuzz targets that attack it, as ./internal/pkg.FuzzName.
	Fuzz []string `json:"fuzz,omitempty"`
	// NoFuzz says why no fuzz target attacks it, when Fuzz is empty.
	NoFuzz string `json:"no-fuzz,omitempty"`
}

// Exemption is a site that a stranger's bytes do not reach.
type Exemption struct {
	Site   Site
	Reason string
}

const (
	netPath     = "net"
	syscallPath = "syscall"
	unixPath    = "golang.org/x/sys/unix"
)

// listenCalls are the functions and methods that open a socket that receives,
// in any package. No list of packages decides, because a helper that somebody
// adds around one of them would escape such a list.
// enumeration: exempt (these are Go API names, not Ze commands)
var listenCalls = map[string]bool{
	"Listen":             true,
	"ListenTCP":          true,
	"ListenUDP":          true,
	"ListenUDPInDevice":  true,
	"ListenIP":           true,
	"ListenPacket":       true,
	"ListenMulticastUDP": true,
	"ListenAndServe":     true,
	"ListenAndServeTLS":  true,
}

// datagramReads are the methods and functions that answer one datagram.
// enumeration: exempt (these are Go and Linux API names, not Ze commands)
var datagramReads = map[string]bool{
	"ReadFromUDP":           true,
	"ReadFromUDPAddrPort":   true,
	"ReadMsgUDP":            true,
	"ReadMsgUDPAddrPort":    true,
	"ReadFromIP":            true,
	"ReadMsgIP":             true,
	"ReadBatch":             true,
	"Recvfrom":              true,
	"Recvmsg":               true,
	"RecvmsgBuffers":        true,
	"Recvmmsg":              true,
	"SyscallRecvmsgBuffers": true,
}

// packetReadResults is how many values ReadFrom of a packet connection answers
// at least. A decoder's ReadFrom answers one, and io.ReaderFrom answers two.
const packetReadResults = 3

// listenArguments is how many arguments a call of listenCalls takes at least. A
// method named Listen with fewer, such as an endpoint's, opens nothing.
const listenArguments = 2

// CheckCheckout judges the checkout at tree against the declared list.
func CheckCheckout(tree string) (Findings, error) {
	targets, err := testfuzz.Discover(tree)
	if err != nil {
		return nil, fmt.Errorf("discover the fuzz targets: %w", err)
	}
	return Check(tree, scanFloor, entries, exemptions, targets)
}

// Check finds each site under tree and compares them with declared and exempt.
// An entry's fuzz targets are looked up in targets.
func Check(tree string, floor int, declared []Entry, exempt []Exemption, targets []testfuzz.Target) (Findings, error) {
	lines := make(map[Site]int)
	err := archnameresolution.EachShippedFile(tree, floor, func(path, rel string, src []byte) error {
		return scanFile(path, rel, src, lines)
	})
	if err != nil {
		return nil, err
	}

	var findings Findings
	report := func(site Site, problem string) {
		findings = append(findings, Finding{File: site.File, Line: lines[site], Func: site.Func, Problem: problem})
	}

	known := make(map[Site]bool, len(lines))
	claim := func(site Site) {
		if known[site] {
			report(site, problemTwice)
			return
		}
		known[site] = true
		if _, found := lines[site]; !found {
			report(site, problemStale)
		}
	}
	for index := range declared {
		entry := &declared[index]
		for _, site := range entry.Sites {
			claim(site)
		}
		for _, problem := range entry.problems(targets) {
			findings = append(findings, Finding{File: entriesFile, Func: entry.Name, Problem: problem})
		}
	}
	for _, exemption := range exempt {
		claim(exemption.Site)
		if strings.TrimSpace(exemption.Reason) == "" {
			report(exemption.Site, problemNoReason)
		}
	}
	for site := range lines {
		if !known[site] {
			report(site, problemUndeclared)
		}
	}
	findings.sort()
	return findings, nil
}

// problems answers what the entry leaves out.
func (entry *Entry) problems(targets []testfuzz.Target) []string {
	var found []string
	fields := []struct{ name, value string }{
		{"name", entry.Name},
		{"transport", entry.Transport},
		{"default", entry.Default},
		{"trust", entry.Trust},
		{"state", entry.State},
		{"work", entry.Work},
		{"limit", entry.Limit},
	}
	for _, field := range fields {
		if strings.TrimSpace(field.value) == "" {
			found = append(found, problemEmptyField+field.name)
		}
	}
	if len(entry.Sites) == 0 {
		found = append(found, problemEmptyField+"sites")
	}
	if len(entry.Fuzz) == 0 && strings.TrimSpace(entry.NoFuzz) == "" {
		found = append(found, problemNoAttack)
	}
	for _, wanted := range entry.Fuzz {
		exists := slices.ContainsFunc(targets, func(target testfuzz.Target) bool {
			return target.Package+"."+target.Name == wanted
		})
		if !exists {
			found = append(found, problemMissing+wanted)
		}
	}
	return found
}

// scanFile adds each site of one file to lines, with the line of its first call.
func scanFile(path, rel string, src []byte, lines map[Site]int) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	imports := importNames(file)
	for _, decl := range file.Decls {
		site := Site{File: rel, Func: "package variable"}
		if function, isFunc := decl.(*ast.FuncDecl); isFunc {
			site.Func = functionName(function)
		}
		scanDecl(decl, imports, func(node ast.Node) {
			if _, seen := lines[site]; !seen {
				lines[site] = fset.Position(node.Pos()).Line
			}
		})
	}
	return nil
}

func scanDecl(decl ast.Decl, imports map[string]string, onMatch func(ast.Node)) {
	if fn, ok := decl.(*ast.FuncDecl); ok {
		if fn.Body != nil {
			scanStatements(fn.Body, imports, resultCount(fn.Type.Results), onMatch)
		}
		return
	}
	scanStatements(decl, imports, 0, onMatch)
}

func scanStatements(root ast.Node, imports map[string]string, retCount int, onMatch func(ast.Node)) {
	ast.Inspect(root, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if lit, ok := node.(*ast.FuncLit); ok {
			if lit.Body != nil {
				scanStatements(lit.Body, imports, resultCount(lit.Type.Results), onMatch)
			}
			return false
		}
		if opensOrReads(node, imports, retCount) {
			onMatch(node)
		}
		return true
	})
}

func resultCount(list *ast.FieldList) int {
	if list == nil {
		return 0
	}
	total := 0
	for _, field := range list.List {
		total += max(len(field.Names), 1)
	}
	return total
}

// importNames answers the import path behind each local package name.
func importNames(file *ast.File) map[string]string {
	names := make(map[string]string, len(file.Imports))
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local := path[strings.LastIndexByte(path, '/')+1:]
		if spec.Name != nil {
			local = spec.Name.Name
		}
		names[local] = path
	}
	return names
}

// functionName answers the name of a function, with its receiver's type.
func functionName(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return function.Name.Name
	}
	receiver := function.Recv.List[0].Type
	if star, isStar := receiver.(*ast.StarExpr); isStar {
		receiver = star.X
	}
	if generic, isGeneric := receiver.(*ast.IndexExpr); isGeneric {
		receiver = generic.X
	}
	if generic, isGeneric := receiver.(*ast.IndexListExpr); isGeneric {
		receiver = generic.X
	}
	ident, isIdent := receiver.(*ast.Ident)
	if !isIdent {
		return function.Name.Name
	}
	var tb textbuf.Buffer
	return tb.Str(ident.Name).Byte('.').Str(function.Name.Name).String()
}

// opensOrReads reports whether node is a call that the package comment lists.
func opensOrReads(node ast.Node, imports map[string]string, retCount int) bool {
	switch node := node.(type) {
	case *ast.AssignStmt:
		if len(node.Lhs) < packetReadResults {
			return false
		}
		if len(node.Rhs) != 1 {
			return false
		}
		return isReadFromCall(node.Rhs[0])
	case *ast.ReturnStmt:
		if retCount < packetReadResults {
			return false
		}
		if len(node.Results) != 1 {
			return false
		}
		return isReadFromCall(node.Results[0])
	case *ast.CallExpr:
		selector, isSelector := node.Fun.(*ast.SelectorExpr)
		if !isSelector {
			return false
		}
		if datagramReads[selector.Sel.Name] {
			return true
		}
		return opensSocket(selector, node.Args, imports)
	default:
		return false
	}
}

func isReadFromCall(expr ast.Expr) bool {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall {
		return false
	}
	selector, isSelector := call.Fun.(*ast.SelectorExpr)
	return isSelector && selector.Sel.Name == "ReadFrom"
}

// opensSocket reports whether a call opens a socket that receives.
func opensSocket(selector *ast.SelectorExpr, args []ast.Expr, imports map[string]string) bool {
	called := selector.Sel.Name
	from := ""
	if ident, isIdent := selector.X.(*ast.Ident); isIdent {
		from = imports[ident.Name]
	}
	if called == "Socket" {
		if from == unixPath {
			return isPacketSocket(args)
		}
		if from == syscallPath {
			return isPacketSocket(args)
		}
	}
	if from == netPath {
		if called == "FileListener" {
			return len(args) == 1
		}
		if called == "FilePacketConn" {
			return len(args) == 1
		}
	}
	if called == "ListenAndServe" {
		if len(args) == 0 {
			return true
		}
	}
	return listenCalls[called] && len(args) >= listenArguments
}

// isPacketSocket reports whether the arguments of unix.Socket or syscall.Socket
// ask for a raw socket (excluding netlink, whose sender is the kernel) or a
// cooked AF_PACKET datagram socket.
func isPacketSocket(args []ast.Expr) bool {
	if len(args) != 3 {
		return false
	}
	if namesConstant(args[0], "AF_NETLINK") {
		return false
	}
	if namesConstant(args[1], "SOCK_RAW") {
		return true
	}
	return namesConstant(args[0], "AF_PACKET") && namesConstant(args[1], "SOCK_DGRAM")
}

// namesConstant reports whether expr names the constant, alone or in an or of flags.
func namesConstant(expr ast.Expr, constant string) bool {
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		if ident, isIdent := node.(*ast.Ident); isIdent && ident.Name == constant {
			found = true
		}
		return true
	})
	return found
}

// Answer is the `le arch exposed-surface` command. A bare line runs the gate.
func Answer(args []string) (any, int) {
	if len(args) == 0 {
		return table.Answer([]string{checkVerb})
	}
	return table.Answer(args)
}

func answerCheck() (any, int) {
	tree, err := lepath.Root()
	if err != nil {
		return refuse(err)
	}
	findings, err := CheckCheckout(tree)
	if err != nil {
		return refuse(err)
	}
	if len(findings) > 0 {
		return findings, 1
	}
	return findings, 0
}

func answerList() (any, int) { return Surface(entries), 0 }

func refuse(err error) (any, int) {
	var tb textbuf.Buffer
	_ = tb.Str("exposed-surface: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI stderr diagnostic
	return nil, 2
}
