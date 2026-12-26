// Related: nameresolution.go -- the AST guard these tests drive from its entry point
// Related: allowlist.go -- the shipped and vendored allowlist entries verified live

package archnameresolution

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("create %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return dir
}

// VALIDATES: AC-20 -- every disallowed name-resolution, dialer, transport,
// listener, syslog, and /etc/resolv.conf form is refused, net.LookupPort and
// http.Transport with DialContext/Dial are accepted, non-shipped trees and
// tests are ignored, dead allowlist entries fail, and scanning fewer files
// than scanFloor fails loudly.
// PREVENTS: a refused form slipping through the AST check, a false positive on
// net.LookupPort or comments/error prose, an unused exemption rotting silently,
// or an unread tree passing with zero findings.
func TestNameResolutionRefusesEachForm(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"internal/sample/resolver.go": `package sample
import "net"
func f() {
	_ = net.DefaultResolver
	_ = net.Resolver{}
	var r net.Resolver
	_ = r
	_, _ = net.LookupHost("example.test")
	_, _ = net.LookupIP("example.test")
	_, _ = net.LookupAddr("192.0.2.1")
	_, _ = net.LookupCNAME("example.test")
	_, _ = net.LookupMX("example.test")
	_, _ = net.LookupNS("example.test")
	_, _, _ = net.LookupSRV("http", "tcp", "example.test")
	_, _ = net.LookupTXT("example.test")
}
`,
		"internal/sample/dial.go": `package sample
import (
	"crypto/tls"
	stdnet "net"
)
func g() {
	_, _ = stdnet.Dial("tcp", "example.test:80")
	_, _ = stdnet.DialTimeout("tcp", "example.test:80", 0)
	_, _ = stdnet.DialIP("ip4:icmp", nil, nil)
	_, _ = stdnet.DialTCP("tcp", nil, nil)
	_, _ = stdnet.DialUDP("udp", nil, nil)
	_, _ = stdnet.ResolveTCPAddr("tcp", "example.test:80")
	_, _ = stdnet.ResolveUDPAddr("udp", "example.test:53")
	_, _ = stdnet.ResolveIPAddr("ip", "example.test")
	_ = stdnet.Dialer{}
	var d stdnet.Dialer
	_ = d
	_, _ = tls.Dial("tcp", "example.test:443", nil)
	_ = &tls.Dialer{}
}
`,
		"internal/sample/http_syslog.go": `package sample
import (
	"log/syslog"
	"net/http"
)
func h() {
	_ = &http.Transport{}
	_ = http.ListenAndServe(":8080", nil)
	_ = http.ListenAndServeTLS(":8443", "c", "k", nil)
	var srv http.Server
	_ = srv.ListenAndServe()
	_, _ = syslog.Dial("udp", "logs.example.test:514", syslog.LOG_INFO, "ze")
}
`,
		"internal/sample/listen.go": `package sample
import "net"
func l() {
	_, _ = net.Listen("tcp", ":80")
	_, _ = net.ListenTCP("tcp", nil)
	_, _ = net.ListenUDP("udp", nil)
	_, _ = net.ListenIP("ip4:icmp", nil)
	_, _ = net.ListenPacket("udp", ":53")
	_ = net.ListenConfig{}
	var lc net.ListenConfig
	_ = lc
}
`,
		"internal/sample/resolv.go": `package sample
import "os"
func r() {
	_, _ = os.ReadFile("/etc/resolv.conf")
}
`,
		// Accepted forms: MUST produce zero findings.
		"internal/sample/allowed.go": `package sample
import (
	"context"
	"net"
	"net/http"
)
// net.DefaultResolver and /etc/resolv.conf in comments are not code.
func ok(dial func(context.Context, string, string) (net.Conn, error), dialOld func(string, string) (net.Conn, error)) {
	_, _ = net.LookupPort("tcp", "bgp")
	_ = &http.Transport{DialContext: dial}
	_ = &http.Transport{Dial: dialOld}
	_ = "why: Ze does not use the DNS servers of this computer (/etc/resolv.conf)"
}
`,
		// Excluded files/trees: MUST produce zero findings.
		"internal/sample/sample_test.go": "package sample\nimport \"net\"\nfunc TestX() { _, _ = net.LookupHost(\"a\") }\n",
		"internal/le/tool/tool.go":       "package tool\nimport \"net\"\nfunc f() { _, _ = net.LookupHost(\"a\") }\n",
		"internal/test/helper/helper.go": "package helper\nimport \"net\"\nfunc f() { _, _ = net.LookupHost(\"a\") }\n",
		"internal/chaos/sim/sim.go":      "package sim\nimport \"net\"\nfunc f() { _, _ = net.LookupHost(\"a\") }\n",
		"internal/sample/only_zetest.go": "//go:build zetest\n\npackage sample\nimport \"net\"\nfunc f() { _, _ = net.LookupHost(\"a\") }\n",
	})

	findings, _, err := ScanShipped(dir, 0, nil)
	if err != nil {
		t.Fatalf("ScanShipped: %v", err)
	}

	gotSymbols := make(map[string]bool, len(findings))
	for _, f := range findings {
		if f.File == "internal/sample/allowed.go" {
			t.Errorf("accepted form produced unexpected finding: %+v", f)
		}
		if strings.HasSuffix(f.File, "_test.go") || strings.HasPrefix(f.File, "internal/le/") || strings.HasPrefix(f.File, "internal/test/") || strings.HasPrefix(f.File, "internal/chaos/") {
			t.Errorf("excluded file produced unexpected finding: %+v", f)
		}
		gotSymbols[f.Symbol] = true
	}

	wantSymbols := []string{
		"net.DefaultResolver",
		"net.Resolver",
		"net.LookupHost",
		"net.LookupIP",
		"net.LookupAddr",
		"net.LookupCNAME",
		"net.LookupMX",
		"net.LookupNS",
		"net.LookupSRV",
		"net.LookupTXT",
		"net.Dial",
		"net.DialTimeout",
		"net.DialIP",
		"net.DialTCP",
		"net.DialUDP",
		"net.ResolveTCPAddr",
		"net.ResolveUDPAddr",
		"net.ResolveIPAddr",
		"net.Dialer",
		"tls.Dial",
		"tls.Dialer",
		"http.Transport",
		"http.ListenAndServe",
		"http.ListenAndServeTLS",
		"http.Server.ListenAndServe",
		"syslog.Dial",
		"net.Listen",
		"net.ListenTCP",
		"net.ListenUDP",
		"net.ListenIP",
		"net.ListenPacket",
		"net.ListenConfig",
		"/etc/resolv.conf",
	}
	for _, sym := range wantSymbols {
		if !gotSymbols[sym] {
			t.Errorf("missing expected finding for symbol %q", sym)
		}
	}
	if gotSymbols["net.LookupPort"] {
		t.Errorf("net.LookupPort must be allowed, but was flagged")
	}

	// Verify dead allowlist entry fails loudly.
	deadAllow := []AllowEntry{
		{Path: "internal/sample/allowed.go", Symbol: symNetDialer, Reason: "stale entry"},
	}
	_, matched, err := ScanShipped(dir, 0, deadAllow)
	if err != nil {
		t.Fatalf("ScanShipped with allowlist: %v", err)
	}
	if err := VerifyAllowlistLive("shipped", deadAllow, matched); !errors.Is(err, ErrDeadAllowlistEntry) {
		t.Errorf("VerifyAllowlistLive = %v, want ErrDeadAllowlistEntry", err)
	}

	// Verify scanning fewer files than floor fails loudly.
	_, _, floorErr := ScanShipped(dir, 100, nil)
	if floorErr == nil {
		t.Fatal("ScanShipped passed with fewer files than floor=100")
	}
	if !strings.Contains(floorErr.Error(), "floor 100") {
		t.Errorf("floor error = %q, want it to report floor 100", floorErr.Error())
	}
}

// VALIDATES: A-3 -- linked vendored packages that build a net.Resolver or call
// net.DefaultResolver / net.Lookup* / net.Resolve*Addr are refused without an
// exception; unlinked vendored packages (like the MCP SDK) are not judged;
// net.LookupPort in a vendored package is accepted; and every real checkout
// vendorAllowlist entry matches a live site.
// PREVENTS: a newly linked vendored dependency silently calling /etc/resolv.conf
// or a dead vendor exception lingering after its patch removes the call.
func TestNameResolutionReadsVendoredPackages(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"cmd/ze/main.go": `package main
import _ "example.com/linkedpkg"
func main() {}
`,
		"cmd/ze/le_only.go": `//go:build ze_le

package main
import _ "github.com/modelcontextprotocol/go-sdk/oauthex"
`,
		"vendor/example.com/linkedpkg/pkg.go": `package linkedpkg
import "net"
func f() {
	_ = &net.Resolver{}
	_ = net.DefaultResolver
	_, _ = net.LookupPort("tcp", "https")
}
`,
		"vendor/github.com/modelcontextprotocol/go-sdk/oauthex/oauth2.go": `package oauthex
import "net"
func unlinked() {
	_ = net.DefaultResolver
}
`,
	})

	linked, err := LinkedVendorPackages(dir)
	if err != nil {
		t.Fatalf("LinkedVendorPackages: %v", err)
	}
	if !slices.Contains(linked, "example.com/linkedpkg") {
		t.Fatalf("linked packages %v omit example.com/linkedpkg", linked)
	}
	if slices.Contains(linked, "github.com/modelcontextprotocol/go-sdk/oauthex") {
		t.Fatalf("linked packages %v must not include ze_le-only MCP SDK", linked)
	}

	findings, _, err := ScanVendor(dir, linked, nil)
	if err != nil {
		t.Fatalf("ScanVendor: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("ScanVendor returned %d findings, want 2: %+v", len(findings), findings)
	}
	for _, f := range findings {
		if strings.Contains(f.File, "oauthex") {
			t.Errorf("unlinked vendored package should not be judged: %+v", f)
		}
		if f.Symbol == "net.LookupPort" {
			t.Errorf("net.LookupPort in vendored package must be allowed: %+v", f)
		}
	}

	// Verify the real checkout's linked vendored packages and vendorAllowlist.
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout root: %v", err)
	}
	realLinked, err := LinkedVendorPackages(tree)
	if err != nil {
		t.Fatalf("LinkedVendorPackages(checkout): %v", err)
	}
	if slices.Contains(realLinked, "github.com/modelcontextprotocol/go-sdk/oauthex") {
		t.Errorf("shipped Ze binaries must not link github.com/modelcontextprotocol/go-sdk/oauthex")
	}
	realFindings, realMatched, err := ScanVendor(tree, realLinked, vendorAllowlist)
	if err != nil {
		t.Fatalf("ScanVendor(checkout): %v", err)
	}
	if len(realFindings) > 0 {
		t.Errorf("unexcused vendored name-resolution findings in checkout:\n%s", realFindings.Text())
	}
	if err := VerifyAllowlistLive("vendor", vendorAllowlist, realMatched); err != nil {
		t.Errorf("vendorAllowlist dead-entry check failed: %v", err)
	}
	for _, entry := range vendorAllowlist {
		if strings.Contains(entry.Path, "gokrazy/tools/internal/packer") {
			t.Errorf("gokrazy packer lookup is patched out and must have no vendorAllowlist entry: %+v", entry)
		}
	}
}

// VALIDATES: Phase 6 closure -- zero temporary conversion or removal entries
// remain in either shippedAllowlist or vendorAllowlist.
// PREVENTS: unconverted Section 3 callers or temporary vendor patches quietly
// surviving as permanent allowlist exemptions.
func TestAllowlistsContainNoTemporaryEntries(t *testing.T) {
	check := func(scope string, entries []AllowEntry) {
		t.Helper()
		for _, entry := range entries {
			reason := strings.ToLower(strings.TrimSpace(entry.Reason))
			if reason == "" {
				t.Errorf("%s allowlist entry %s has an empty reason", scope, entry.Key())
			}
			if strings.Contains(reason, "to be converted") {
				t.Errorf("%s allowlist entry %s still carries temporary conversion placeholder: %q", scope, entry.Key(), entry.Reason)
			}
			if strings.Contains(reason, "to be removed") {
				t.Errorf("%s allowlist entry %s still carries temporary removal placeholder: %q", scope, entry.Key(), entry.Reason)
			}
		}
	}
	check("shipped", shippedAllowlist)
	check("vendor", vendorAllowlist)
}

// VALIDATES: Findings serialize directly as a JSON array of objects so pipe
// operators operate on rows.
// PREVENTS: wrapping the slice in an outer object that breaks `| json` / `| count`.
func TestFindingsAreStructuredRows(t *testing.T) {
	raw, err := json.Marshal(Findings{{File: "a.go", Line: 7, Symbol: "net.Dial", Remedy: "use network"}})
	if err != nil {
		t.Fatalf("marshal findings: %v", err)
	}
	want := `[{"file":"a.go","line":7,"symbol":"net.Dial","remedy":"use network"}]`
	if string(raw) != want {
		t.Errorf("JSON = %s, want %s", raw, want)
	}
}

// VALIDATES: Text renders OK when clean and names each site, symbol, remedy,
// and allowlist path when findings exist.
// PREVENTS: an unactionable failure message.
func TestTextNamesEverySiteAndTheRemedy(t *testing.T) {
	if got := (Findings{}).Text(); got != "name-resolution: OK\n" {
		t.Errorf("clean Text = %q", got)
	}
	text := Findings{{File: "internal/a/a.go", Line: 12, Symbol: "net.Dial", Remedy: "use RealDialer"}}.Text()
	for _, want := range []string{
		"name-resolution: 1 disallowed name-resolution site(s) outside the allowlist:",
		"internal/a/a.go:12: net.Dial -> use RealDialer",
		"internal/core/network",
		"internal/le/arch/nameresolution/allowlist.go",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Text missing %q:\n%s", want, text)
		}
	}
}

// VALIDATES: stray arguments are refused with usage exit code 2.
// PREVENTS: positional paths creeping past the action table.
func TestAnswerRefusesAnArgument(t *testing.T) {
	payload, code := Answer([]string{"internal"})
	if code != 2 || payload != nil {
		t.Errorf("Answer([internal]) = (%v, %d), want (nil, 2)", payload, code)
	}
}

// VALIDATES: this checkout passes `./le arch name-resolution` with zero
// unexcused sites and zero dead allowlist entries.
// PREVENTS: shipping a new unguarded lookup or a stale allowlist entry.
func TestThisCheckoutPassesTheGate(t *testing.T) {
	payload, code := Answer(nil)
	findings, ok := payload.(Findings)
	if !ok {
		t.Fatalf("Answer returned %T, want Findings", payload)
	}
	if code != 0 {
		t.Fatalf("gate exited %d:\n%s", code, findings.Text())
	}
	if got := findings.Text(); got != "name-resolution: OK\n" {
		t.Errorf("passing Text = %q", got)
	}
}
