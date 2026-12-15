// Design: docs/architecture/testing/interop.md -- unit tests for address-group-url-nginx preparation and checker verdicts.
// Related: check_address_group_url_nginx.go -- live checker under test.
// Related: check_address_group_url_nginx_predicate.go -- pure parsers and verdicts under test.
// Related: prepare_address_group_url_nginx.go -- nginx peer and ephemeral IP-SAN TLS preparation.
package bgp

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	testNginxETagV1 = `"6955b900-59"`
	testNginxETagV2 = `"69570a80-a1"`
	testNginxLModV1 = "Thu, 01 Jan 2026 00:00:00 GMT"
	testNginxLModV2 = "Fri, 02 Jan 2026 00:00:00 GMT"
)

// VALIDATES: nginx access-log verdicts require strong ETag and Last-Modified on
// the initial 200, both exact validators plus 304 on unchanged refresh, and
// 200 with updated validators after replacement.
// PREVENTS: vacuous interop passes when nginx omits a validator, answers 200
// instead of 304, or receives an unconditional refresh.
func TestNginxAccessLogVerdicts(t *testing.T) {
	initial := nginxAccessEntry{
		Method:           nginxMethodGET,
		URI:              nginxDropURI,
		Status:           nginxStatusOK,
		SentETag:         testNginxETagV1,
		SentLastModified: testNginxLModV1,
	}
	if err := nginxInitialGetVerdict(initial); err != nil {
		t.Fatalf("valid initial entry rejected: %v", err)
	}
	for _, tc := range []struct {
		name  string
		entry nginxAccessEntry
	}{
		{"missing ETag", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, SentLastModified: testNginxLModV1}},
		{"weak ETag", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, SentETag: "W/" + testNginxETagV1, SentLastModified: testNginxLModV1}},
		{"missing Last-Modified", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, SentETag: testNginxETagV1}},
		{"status 304 on initial", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusNoMod, SentETag: testNginxETagV1, SentLastModified: testNginxLModV1}},
		{"unexpected If-None-Match", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, IfNoneMatch: testNginxETagV1, SentETag: testNginxETagV1, SentLastModified: testNginxLModV1}},
	} {
		if err := nginxInitialGetVerdict(tc.entry); err == nil {
			t.Errorf("nginxInitialGetVerdict(%s) accepted invalid entry", tc.name)
		}
	}

	notMod := nginxAccessEntry{
		Method:           nginxMethodGET,
		URI:              nginxDropURI,
		Status:           nginxStatusNoMod,
		IfNoneMatch:      testNginxETagV1,
		IfModifiedSince:  testNginxLModV1,
		SentETag:         testNginxETagV1,
		SentLastModified: testNginxLModV1,
	}
	if err := nginxNotModifiedVerdict(initial, notMod); err != nil {
		t.Fatalf("valid 304 entry rejected: %v", err)
	}
	for _, tc := range []struct {
		name  string
		entry nginxAccessEntry
	}{
		{"200 instead of 304", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, IfNoneMatch: testNginxETagV1, IfModifiedSince: testNginxLModV1}},
		{"missing If-None-Match", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusNoMod, IfModifiedSince: testNginxLModV1}},
		{"missing If-Modified-Since", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusNoMod, IfNoneMatch: testNginxETagV1}},
		{"mismatched ETag", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusNoMod, IfNoneMatch: testNginxETagV2, IfModifiedSince: testNginxLModV1}},
	} {
		if err := nginxNotModifiedVerdict(initial, tc.entry); err == nil {
			t.Errorf("nginxNotModifiedVerdict(%s) accepted invalid entry", tc.name)
		}
	}

	replaced := nginxAccessEntry{
		Method:           nginxMethodGET,
		URI:              nginxDropURI,
		Status:           nginxStatusOK,
		IfNoneMatch:      testNginxETagV1,
		IfModifiedSince:  testNginxLModV1,
		SentETag:         testNginxETagV2,
		SentLastModified: testNginxLModV2,
	}
	if err := nginxReplacementGetVerdict(initial, replaced); err != nil {
		t.Fatalf("valid replacement 200 entry rejected: %v", err)
	}
	for _, tc := range []struct {
		name  string
		entry nginxAccessEntry
	}{
		{"304 instead of 200", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusNoMod, IfNoneMatch: testNginxETagV1, IfModifiedSince: testNginxLModV1, SentETag: testNginxETagV2, SentLastModified: testNginxLModV2}},
		{"unchanged ETag", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, IfNoneMatch: testNginxETagV1, IfModifiedSince: testNginxLModV1, SentETag: testNginxETagV1, SentLastModified: testNginxLModV2}},
		{"unchanged Last-Modified", nginxAccessEntry{Method: nginxMethodGET, URI: nginxDropURI, Status: nginxStatusOK, IfNoneMatch: testNginxETagV1, IfModifiedSince: testNginxLModV1, SentETag: testNginxETagV2, SentLastModified: testNginxLModV1}},
	} {
		if err := nginxReplacementGetVerdict(initial, tc.entry); err == nil {
			t.Errorf("nginxReplacementGetVerdict(%s) accepted invalid entry", tc.name)
		}
	}
}

// VALIDATES: parseNftSetElements and nftSetPrefixesVerdict canonicalize bare
// host addresses alongside CIDRs and reject stale or missing elements.
// PREVENTS: substring checks passing when an old v1 prefix remains beside v2.
func TestNftSetPrefixesVerdict(t *testing.T) {
	v4Output := "table inet ze_wan {\n\tset pg4_drop-list {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\telements = { 192.0.2.0/24, 198.51.100.7 }\n\t}\n}\n"
	if err := nftSetPrefixesVerdict(v4Output, addressGroupSetV4, addressGroupV1IPv4); err != nil {
		t.Fatalf("valid v1 IPv4 set rejected: %v", err)
	}
	staleOutput := "table inet ze_wan {\n\tset pg4_drop-list {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\telements = { 192.0.2.0/24, 198.51.100.99, 203.0.113.0/24, 198.18.0.0/24 }\n\t}\n}\n"
	if err := nftSetPrefixesVerdict(staleOutput, addressGroupSetV4, addressGroupV2IPv4); err == nil {
		t.Fatal("nftSetPrefixesVerdict accepted set retaining stale v1 prefix")
	}
}

// VALIDATES: parseAddressGroupShowRow handles both piped document and bare
// array JSON shapes and rejects wrong group names or empty output.
// PREVENTS: silent acceptance of an empty or unrelated show policy answer.
func TestParseAddressGroupShowRow(t *testing.T) {
	piped := `{"pipe":[{"op":"limit"}],"groups":[{"name":"drop-list","source":"url","members-ipv4":2,"members-ipv6":1,"fetched-at":"2026-12-15T10:00:00Z","last-outcome":"updated"}]}`
	row, err := parseAddressGroupShowRow(piped)
	if err != nil {
		t.Fatalf("piped show output rejected: %v", err)
	}
	if err := addressGroupShowVerdict(row, addressGroupOutcomeUpd, 2, 1); err != nil {
		t.Fatalf("valid show row rejected: %v", err)
	}
	bare := `[{"name":"drop-list","source":"url","members-ipv4":2,"members-ipv6":1,"fetched-at":"2026-12-15T10:00:00Z","last-outcome":"unchanged"}]`
	row, err = parseAddressGroupShowRow(bare)
	if err != nil {
		t.Fatalf("bare array show output rejected: %v", err)
	}
	if err := addressGroupShowVerdict(row, addressGroupOutcomeUnch, 2, 1); err != nil {
		t.Fatalf("valid bare show row rejected: %v", err)
	}
	if _, err := parseAddressGroupShowRow(`{"groups":[]}`); err == nil {
		t.Fatal("empty groups list accepted")
	}
}

type fakeNginxInteropLab struct {
	phase         int // 1=initial v1, 2=after 304, 3=after v2 200
	replaced      bool
	logLines      []string
	mutateLogLine func(phase int, line string) string
	retainV1InV2  bool
}

func (l *fakeNginxInteropLab) Exec(_ context.Context, peer string, argv []string, _ []interoplab.EnvironmentVariable) (interoplab.CommandResult, error) {
	if peer == peerNginx && len(argv) >= 3 && strings.Contains(argv[2], nginxListV2Target) {
		l.replaced = true
		return interoplab.CommandResult{}, nil
	}
	return interoplab.CommandResult{}, errors.New("unexpected Exec on " + peer)
}

func (l *fakeNginxInteropLab) Query(_ context.Context, peer string, argv []string, _ []interoplab.EnvironmentVariable) (string, error) {
	if peer == peerNginx && slices.Equal(argv, []string{cmdCat, nginxAccessLogPath}) {
		return strings.Join(l.logLines, "\n") + "\n", nil
	}
	if peer == "ze" && slices.Equal(argv, zeCommand(addressGroupShowCommand)) {
		switch l.phase {
		case 1:
			return `{"pipe":[{"op":"limit"}],"groups":[{"name":"drop-list","source":"url","members-ipv4":2,"members-ipv6":1,"fetched-at":"2026-12-15T10:00:00Z","last-outcome":"updated"}]}`, nil
		case 2:
			return `{"pipe":[{"op":"limit"}],"groups":[{"name":"drop-list","source":"url","members-ipv4":2,"members-ipv6":1,"fetched-at":"2026-12-15T10:00:00Z","last-outcome":"unchanged"}]}`, nil
		default:
			return `{"pipe":[{"op":"limit"}],"groups":[{"name":"drop-list","source":"url","members-ipv4":3,"members-ipv6":2,"fetched-at":"2026-12-15T10:00:05Z","last-outcome":"updated"}]}`, nil
		}
	}
	if peer == "ze" && slices.Equal(argv, zeCommand(addressGroupUpdateCmd)) {
		if !l.replaced {
			l.phase = 2
			line := `{"method":"GET","uri":"/drop.txt","status":304,"if_none_match":"\"6955b900-59\"","if_modified_since":"Thu, 01 Jan 2026 00:00:00 GMT","sent_etag":"\"6955b900-59\"","sent_last_modified":"Thu, 01 Jan 2026 00:00:00 GMT"}`
			if l.mutateLogLine != nil {
				line = l.mutateLogLine(2, line)
			}
			l.logLines = append(l.logLines, line)
			return `{"group":"drop-list","source":"url","changed":0,"members-ipv4":2,"members-ipv6":1,"last-outcome":"unchanged"}`, nil
		}
		l.phase = 3
		line := `{"method":"GET","uri":"/drop.txt","status":200,"if_none_match":"\"6955b900-59\"","if_modified_since":"Thu, 01 Jan 2026 00:00:00 GMT","sent_etag":"\"69570a80-a1\"","sent_last_modified":"Fri, 02 Jan 2026 00:00:00 GMT"}`
		if l.mutateLogLine != nil {
			line = l.mutateLogLine(3, line)
		}
		l.logLines = append(l.logLines, line)
		return `{"group":"drop-list","source":"url","changed":1,"members-ipv4":3,"members-ipv6":2,"last-outcome":"updated"}`, nil
	}
	if peer == "ze" && len(argv) == 7 && argv[0] == cmdNft {
		setName := argv[6]
		if l.phase < 3 {
			if setName == addressGroupSetV4 {
				return "table inet ze_wan {\n\tset pg4_drop-list {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\telements = { 192.0.2.0/24, 198.51.100.7 }\n\t}\n}\n", nil
			}
			return "table inet ze_wan {\n\tset pg6_drop-list {\n\t\ttype ipv6_addr\n\t\tflags interval\n\t\telements = { 2001:db8:bad::/48 }\n\t}\n}\n", nil
		}
		if setName == addressGroupSetV4 {
			if l.retainV1InV2 {
				return "table inet ze_wan {\n\tset pg4_drop-list {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\telements = { 192.0.2.0/24, 198.51.100.99, 203.0.113.0/24, 198.18.0.0/24 }\n\t}\n}\n", nil
			}
			return "table inet ze_wan {\n\tset pg4_drop-list {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\telements = { 198.51.100.99, 203.0.113.0/24, 198.18.0.0/24 }\n\t}\n}\n", nil
		}
		return "table inet ze_wan {\n\tset pg6_drop-list {\n\t\ttype ipv6_addr\n\t\tflags interval\n\t\telements = { 2001:db8:cafe::/48, 2001:db8:dead::/48 }\n\t}\n}\n", nil
	}
	return "", errors.New("unexpected Query on " + peer)
}

func (l *fakeNginxInteropLab) ExecDetached(context.Context, string, []string, []interoplab.EnvironmentVariable) error {
	return nil
}

func (l *fakeNginxInteropLab) Logs(context.Context, string, int) (interoplab.LogResult, error) {
	return interoplab.LogResult{}, nil
}

func (l *fakeNginxInteropLab) PeerPID(context.Context, string) (int, error)      { return 1, nil }
func (l *fakeNginxInteropLab) PeerImage(context.Context, string) (string, error) { return "", nil }
func (l *fakeNginxInteropLab) Signal(context.Context, string, string) error      { return nil }
func (l *fakeNginxInteropLab) Stop(context.Context, string, int) error           { return nil }
func (l *fakeNginxInteropLab) Start(context.Context, string) error               { return nil }
func (l *fakeNginxInteropLab) Pause(context.Context, string) error               { return nil }
func (l *fakeNginxInteropLab) Unpause(context.Context, string) error             { return nil }

var _ interoplab.CheckerLab = (*fakeNginxInteropLab)(nil)

func newHappyFakeNginxLab() *fakeNginxInteropLab {
	return &fakeNginxInteropLab{
		phase: 1,
		logLines: []string{
			`{"method":"GET","uri":"/drop.txt","status":200,"if_none_match":"","if_modified_since":"","sent_etag":"\"6955b900-59\"","sent_last_modified":"Thu, 01 Jan 2026 00:00:00 GMT"}`,
		},
	}
}

// VALIDATES: checkAddressGroupURLNginx passes on a complete 200 -> 304 -> 200
// sequence with exact kernel nft set transitions, and fails on missing
// validators, non-304 refresh, or retained v1 prefixes.
// PREVENTS: vacuous checker passes that miss validator omissions or stale nft sets.
func TestCheckAddressGroupURLNginxHappyAndNegative(t *testing.T) {
	check := &interoplab.CheckContext{
		Source:  interoplab.ScenarioSource{Name: scenarioAddressGroupURLNginx},
		Network: interoplab.Network{IPv4: netip.MustParsePrefix("172.30.44.0/24")},
	}
	happy := newHappyFakeNginxLab()
	check.Lab = happy
	if err := checkAddressGroupURLNginx(t.Context(), check); err != nil {
		t.Fatalf("happy path failed: %v", err)
	}

	// Negative 1: initial 200 missing Last-Modified.
	noLastMod := newHappyFakeNginxLab()
	noLastMod.logLines[0] = `{"method":"GET","uri":"/drop.txt","status":200,"if_none_match":"","if_modified_since":"","sent_etag":"\"6955b900-59\"","sent_last_modified":""}`
	check.Lab = noLastMod
	if err := checkAddressGroupURLNginx(t.Context(), check); err == nil {
		t.Fatal("checker passed when initial 200 lacked Last-Modified")
	}

	// Negative 2: unchanged refresh returns 200 instead of 304.
	no304 := newHappyFakeNginxLab()
	no304.mutateLogLine = func(phase int, line string) string {
		if phase == 2 {
			return strings.Replace(line, `"status":304`, `"status":200`, 1)
		}
		return line
	}
	check.Lab = no304
	if err := checkAddressGroupURLNginx(t.Context(), check); err == nil {
		t.Fatal("checker passed when unchanged refresh earned 200 instead of 304")
	}

	// Negative 3: unchanged refresh 304 omits If-Modified-Since.
	noIMS := newHappyFakeNginxLab()
	noIMS.mutateLogLine = func(phase int, line string) string {
		if phase == 2 {
			return strings.Replace(line, `"if_modified_since":"Thu, 01 Jan 2026 00:00:00 GMT"`, `"if_modified_since":""`, 1)
		}
		return line
	}
	check.Lab = noIMS
	if err := checkAddressGroupURLNginx(t.Context(), check); err == nil {
		t.Fatal("checker passed when conditional GET omitted If-Modified-Since")
	}

	// Negative 4: replacement retains a stale v1 prefix in kernel nft set.
	staleV1 := newHappyFakeNginxLab()
	staleV1.retainV1InV2 = true
	check.Lab = staleV1
	shortCtx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := checkAddressGroupURLNginx(shortCtx, check); err == nil {
		t.Fatal("checker passed when kernel nft set retained stale v1 prefix after v2 refresh")
	}
}

// VALIDATES: address-group-url-nginx declares firewall-nftables kernel
// capability, starts nginx before Ze, renders the selected subnet IP into
// ze.conf, generates a matching IP-SAN cert verifiable against the CA mounted
// into Ze, and configures SSL_CERT_FILE.
// PREVENTS: hardcoded subnet TLS mismatches or missing kernel nftables checks.
func TestPrepareAddressGroupURLNginx(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout root: %v", err)
	}
	suite, err := suiteFor(root, Options{Scenario: scenarioAddressGroupURLNginx, Suffix: "nginx-prep-test"})
	if err != nil {
		t.Fatalf("suiteFor(%s): %v", scenarioAddressGroupURLNginx, err)
	}
	if len(suite.Scenarios) != 1 {
		t.Fatalf("selected %d scenarios, want 1", len(suite.Scenarios))
	}
	plan := suite.Scenarios[0]
	if !slices.Equal(plan.KernelCapabilities, []string{"firewall-nftables"}) {
		t.Fatalf("KernelCapabilities = %v, want [firewall-nftables]", plan.KernelCapabilities)
	}

	network := interoplab.Network{
		Name: plan.Network.Name,
		IPv4: netip.MustParsePrefix("172.30.44.0/24"),
	}
	prepared, err := plan.Prepare(t.Context(), interoplab.PrepareContext{
		Source:  plan.Source,
		Network: network,
	})
	if prepared.Cleanup != nil {
		t.Cleanup(func() {
			if cleanErr := prepared.Cleanup(); cleanErr != nil {
				t.Errorf("cleanup failed: %v", cleanErr)
			}
		})
	}
	if err != nil {
		t.Fatalf("prepare scenario: %v", err)
	}
	if len(prepared.Peers) != 2 {
		t.Fatalf("prepared %d peers, want 2 (nginx before ze)", len(prepared.Peers))
	}
	nginxPeer := prepared.Peers[0]
	zePeer := prepared.Peers[1]
	if nginxPeer.Name != peerNginx || nginxPeer.Image != peerNginx || nginxPeer.Host != nginxHostNumber {
		t.Fatalf("first peer = %+v, want nginx on host %d", nginxPeer, nginxHostNumber)
	}
	if zePeer.Name != "ze" {
		t.Fatalf("second peer = %q, want ze", zePeer.Name)
	}
	hasSSLCertFile := slices.ContainsFunc(zePeer.Environment, func(v interoplab.EnvironmentVariable) bool {
		return v.Name == "SSL_CERT_FILE" && v.Value == nginxZeCAMountPath
	})
	if !hasSSLCertFile {
		t.Fatalf("ze environment %+v lacks SSL_CERT_FILE=%s", zePeer.Environment, nginxZeCAMountPath)
	}

	// Verify rendered ze.conf carries the dynamically rendered subnet address.
	var zeConfPath, caCertPath, serverCertPath string
	for _, m := range zePeer.Mounts {
		if m.Target == zeMountedConfig {
			zeConfPath = m.Source
		}
		if m.Target == nginxZeCAMountPath {
			caCertPath = m.Source
		}
	}
	for _, m := range nginxPeer.Mounts {
		if m.Target == "/etc/nginx/tls/server.crt" {
			serverCertPath = m.Source
		}
	}
	zeConfBytes, err := os.ReadFile(zeConfPath)
	if err != nil {
		t.Fatalf("read rendered ze.conf: %v", err)
	}
	if !strings.Contains(string(zeConfBytes), "https://172.30.44.44/drop.txt") {
		t.Errorf("rendered ze.conf does not carry rendered nginx URL:\n%s", zeConfBytes)
	}

	// Verify the generated server cert validates against the mounted CA for 172.30.44.44
	// and fails for the default subnet 172.30.0.44.
	caPEM, err := os.ReadFile(caCertPath)
	if err != nil {
		t.Fatalf("read generated CA cert: %v", err)
	}
	serverPEM, err := os.ReadFile(serverCertPath)
	if err != nil {
		t.Fatalf("read generated server cert: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to parse generated CA PEM")
	}
	block, _ := pem.Decode(serverPEM)
	if block == nil {
		t.Fatal("failed to decode server cert PEM")
	}
	serverCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse server cert: %v", err)
	}
	if _, err := serverCert.Verify(x509.VerifyOptions{DNSName: "172.30.44.44", Roots: roots}); err != nil {
		t.Fatalf("server cert failed IP SAN verification for 172.30.44.44: %v", err)
	}
	if _, err := serverCert.Verify(x509.VerifyOptions{DNSName: "172.30.0.44", Roots: roots}); err == nil {
		t.Fatal("server cert unexpectedly verified for wrong IP 172.30.0.44")
	}
}
