// Design: checkers.go -- typed fixtures prove positive and negative handshake discrimination.
// Related: test/interop-ipsec/parity_test.go -- exact native fixture population.
package ipsec

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/test/labconfig"
)

type fakeCheckerLab struct {
	responses map[string][]interoplab.CommandResult
	indexes   map[string]int
	peerLogs  map[string]interoplab.LogResult
}

func (f *fakeCheckerLab) Exec(_ context.Context, peer string, argv []string, _ []interoplab.EnvironmentVariable) (interoplab.CommandResult, error) {
	key := fakeCommandKey(peer, argv)
	responses := f.responses[key]
	if len(responses) == 0 {
		return interoplab.CommandResult{}, errors.New("unexpected command: " + key)
	}
	index := f.indexes[key]
	if index >= len(responses) {
		index = len(responses) - 1
	}
	f.indexes[key]++
	result := responses[index]
	if result.ExitCode != 0 {
		return result, errors.New("scripted command failure")
	}
	return result, nil
}

func (f *fakeCheckerLab) ExecDetached(context.Context, string, []string, []interoplab.EnvironmentVariable) error {
	return nil
}

func (f *fakeCheckerLab) Query(ctx context.Context, peer string, argv []string, environ []interoplab.EnvironmentVariable) (string, error) {
	result, err := f.Exec(ctx, peer, argv, environ)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(result.Stdout) == "" {
		return "", errors.New("query returned no output")
	}
	return result.Stdout, nil
}

func (f *fakeCheckerLab) Logs(_ context.Context, peer string, _ int) (interoplab.LogResult, error) {
	result, ok := f.peerLogs[peer]
	if !ok {
		return interoplab.LogResult{}, errors.New("unexpected log read: " + peer)
	}
	return result, nil
}

func (*fakeCheckerLab) Signal(context.Context, string, string) error { return nil }
func (*fakeCheckerLab) Start(context.Context, string) error          { return nil }
func (*fakeCheckerLab) Stop(context.Context, string, int) error      { return nil }
func (*fakeCheckerLab) Pause(context.Context, string) error          { return nil }
func (*fakeCheckerLab) Unpause(context.Context, string) error        { return nil }
func (*fakeCheckerLab) PeerPID(context.Context, string) (int, error) {
	return 0, errors.New("unexpected peer PID query")
}
func (*fakeCheckerLab) PeerImage(context.Context, string) (string, error) {
	return "", errors.New("fake lab observes no peer image")
}

func fakeCommandKey(peer string, argv []string) string {
	return peer + "\x00" + strings.Join(argv, "\x00")
}

func scriptedLab() *fakeCheckerLab {
	return &fakeCheckerLab{
		responses: make(map[string][]interoplab.CommandResult),
		indexes:   make(map[string]int),
		peerLogs:  make(map[string]interoplab.LogResult),
	}
}

func (f *fakeCheckerLab) answer(peer string, argv []string, stdout ...string) {
	results := make([]interoplab.CommandResult, 0, len(stdout))
	for _, output := range stdout {
		results = append(results, interoplab.CommandResult{Stdout: output})
	}
	f.responses[fakeCommandKey(peer, argv)] = results
}

func checkerFixture(fake *fakeCheckerLab) *scenarioLab {
	check := &interoplab.CheckContext{
		Source: interoplab.ScenarioSource{Name: "fixture", Directory: "test/interop-ipsec/scenarios/fixture"},
		Lab:    fake,
	}
	return newScenarioLab(check, 5*time.Millisecond, &scenarioState{})
}

// VALIDATES: A successful PSK handshake is accepted only after strongSwan's IKE
// and Child SAs, both kernels' XFRM state, and both peers' ESP counters are read.
// PREVENTS: a control-plane-only fixture passing when the peer cannot decrypt ESP.
func TestPSKCheckerRequiresSuccessfulHandshakeAndPeerESP(t *testing.T) {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED\n")
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))

	if err := checkPSKSiteToSite(context.Background(), checkerFixture(fake)); err != nil {
		t.Fatalf("successful handshake rejected: %v", err)
	}
}

// VALIDATES: The successful-handshake fixture is discriminating at the peer.
// PREVENTS: a checker that treats Ze's outbound counter as proof of interop.
func TestPSKCheckerRejectsPeerThatAcceptedNoESP(t *testing.T) {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED\n")
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(10, 600))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))

	err := checkPSKSiteToSite(context.Background(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), "strongSwan accepted no ESP") {
		t.Fatalf("non-discriminating verdict: %v", err)
	}
}

// VALIDATES: The AES CCM scenario passes only after charon logs the IKE proposal it
// selected, ze reports the same transform, and both peers move ESP in both directions.
// PREVENTS: an IKE SA established under another transform passing as an RFC 5282 proof.
func TestCCMCheckerRequiresBothViewsOfTheTransform(t *testing.T) {
	fake := ccmScriptedLab(swanCCM16Proposal+"PRF_HMAC_SHA2_256/MODP_2048\n", zeCCM16Transform)

	if err := checkIKEAESCCM16(context.Background(), checkerFixture(fake)); err != nil {
		t.Fatalf("an AES CCM handshake both peers agree on was rejected: %v", err)
	}
}

// VALIDATES: The same fixture fails when charon selected AES GCM, which is the
// transform a build with no AES CCM support falls back to.
// PREVENTS: the scenario reading "an IKE SA came up" as "AES CCM came up".
func TestCCMCheckerRejectsAnotherTransformAtThePeer(t *testing.T) {
	fake := ccmScriptedLab("selected proposal: IKE:AES_GCM_16_256/PRF_HMAC_SHA2_256/MODP_2048\n", zeCCM16Transform)

	err := checkIKEAESCCM16(context.Background(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), swanCCM16Proposal) {
		t.Fatalf("the checker accepted a peer that selected another transform: %v", err)
	}
}

// VALIDATES: charon's line alone does not carry the verdict, so ze naming another
// transform than the one the peer selected fails.
// PREVENTS: a one-sided proof passing while the two implementations disagree.
func TestCCMCheckerRejectsZeReportingAnotherTransform(t *testing.T) {
	fake := ccmScriptedLab(swanCCM16Proposal+"PRF_HMAC_SHA2_256/MODP_2048\n", "aes-gcm")

	err := checkIKEAESCCM16(context.Background(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), "aes-gcm") {
		t.Fatalf("the checker accepted ze reporting another transform: %v", err)
	}
}

// ccmScriptedLab scripts one successful AES CCM run, with charon's log line and ze's
// reported transform as the two variables a test moves.
func ccmScriptedLab(swanLog, zeEncryption string) *fakeCheckerLab {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED\n")
	fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: swanLog}
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))
	fake.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec | json"),
		`[{"peer-name":"swan","encryption":"`+zeEncryption+`"}]`)
	return fake
}

// VALIDATES: ikeEncryptionOf answers only when exactly one readable transform is there
// for the peer, and returns an error for every answer that is not one.
// PREVENTS: an unreadable answer producing "" , which compares unequal to every
// transform name and so reads as a verdict about the daemon.
func TestIKEEncryptionOfRefusesEveryUnreadableAnswer(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		records []map[string]any
		want    string
		failure string
	}{
		{
			name:    "the peer's own record",
			records: []map[string]any{{"peer-name": "other", "encryption": "aes-gcm"}, {"peer-name": "swan", "encryption": "aes-ccm-16"}},
			want:    "aes-ccm-16",
		},
		{
			name:    "no record for the peer",
			records: []map[string]any{{"peer-name": "other", "encryption": "aes-ccm-16"}},
			failure: "no IKE SA for swan",
		},
		{
			name:    "no encryption key",
			records: []map[string]any{{"peer-name": "swan", "state": "established"}},
			failure: "carries no encryption transform",
		},
		{
			name:    "an encryption value that is not a string",
			records: []map[string]any{{"peer-name": "swan", "encryption": 16}},
			failure: "carries no encryption transform",
		},
		{
			name:    "an empty encryption value",
			records: []map[string]any{{"peer-name": "swan", "encryption": ""}},
			failure: "empty encryption transform",
		},
		{
			name:    "two records that disagree",
			records: []map[string]any{{"peer-name": "swan", "encryption": "aes-ccm-16"}, {"peer-name": "swan", "encryption": "aes-gcm"}},
			failure: "disagree on the encryption transform",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			encryption, err := ikeEncryptionOf(testCase.records, swanConfigPeer)
			if testCase.failure == "" {
				if err != nil || encryption != testCase.want {
					t.Fatalf("ikeEncryptionOf = %q, %v; want %q", encryption, err, testCase.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), testCase.failure) {
				t.Fatalf("ikeEncryptionOf = %q, %v; want an error naming %q", encryption, err, testCase.failure)
			}
			if encryption != "" {
				t.Errorf("the refused answer still yielded %q", encryption)
			}
		})
	}
}

// VALIDATES: The negative TLS 1.2 handshake passes only after strongSwan proves
// EAP ran and Ze reports every attributed refusal fact with no XFRM SA installed.
// PREVENTS: an absence-only authentication test passing because no exchange ran.
func TestEAPTLSNegativeHandshakeIsProvenAndFailClosed(t *testing.T) {
	fake := scriptedLab()
	fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: "negotiated TLS 1.2\nEAP method EAP_TLS succeeded, MSK established\n"}
	fake.peerLogs[zePeer] = interoplab.LogResult{Available: true, Text: strings.Join(eapTLSRefusalFacts[:], "\n")}
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "")
	if err := checkEAPTLS(context.Background(), checkerFixture(fake)); err != nil {
		t.Fatalf("proven negative handshake rejected: %v", err)
	}

	fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: "negotiated TLS 1.2\n"}
	if err := checkEAPTLS(context.Background(), checkerFixture(fake)); err == nil {
		t.Fatal("negative handshake passed without proof that EAP succeeded")
	}
}

// VALIDATES: The Nak scenario passes only when strongSwan's own log records both
// the method it offered and the Nak it parsed back, with no XFRM SA at either end.
// PREVENTS: an exchange that never reached EAP passing on an empty kernel, and a
// checker crediting ze with a Nak strongSwan never decoded.
func TestEAPNakCheckerRequiresStrongSwanToParseTheNak(t *testing.T) {
	entry, ok := scenarioCheckers["eap-nak-method-negotiation"]
	checker := entry.run
	if !ok {
		t.Fatal("native integration registry does not execute eap-nak-method-negotiation")
	}
	newLab := func(logs, zeXFRM string) *scenarioLab {
		fake := scriptedLab()
		fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: logs}
		fake.answer(zePeer, []string{"ip", "xfrm", "state"}, zeXFRM)
		fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "")
		return checkerFixture(fake)
	}

	good := "initiating EAP_MD5 method (id 0x00)\nparsed IKE_AUTH request 2 [ EAP/RES/NAK ]\n"
	if err := checker(context.Background(), newLab(good, "")); err != nil {
		t.Fatalf("proven Nak refusal rejected: %v", err)
	}
	if err := checker(context.Background(), newLab("initiating EAP_MD5 method (id 0x00)\n", "")); err == nil {
		t.Fatal("refusal passed without strongSwan parsing the Nak")
	}
	if err := checker(context.Background(), newLab("parsed IKE_AUTH request 2 [ EAP/RES/NAK ]\n", "")); err == nil {
		t.Fatal("refusal passed without strongSwan offering a method")
	}
	if err := checker(context.Background(), newLab(good, "proto esp spi 0x1\n")); err == nil {
		t.Fatal("refusal passed with an XFRM SA installed at ze")
	}
}

// VALIDATES: The native responder checker reads strongSwan's TLS 1.3 verdict,
// protected-success acceptance, missing-indication refusal, and both XFRM states.
// PREVENTS: an established IKE SA or a bare EAP-Success standing in for RFC 9190 Section 2.5.
func TestResponderEAPTLS13CheckerDiscriminatesProtectedSuccess(t *testing.T) {
	entry, ok := scenarioCheckers["responder-eap-tls13"]
	checker := entry.run
	if !ok {
		t.Fatal("native integration registry does not execute responder-eap-tls13")
	}
	newLab := func(logs string) *scenarioLab {
		fake := scriptedLab()
		fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED\n")
		fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\n")
		fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x2\n")
		fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: logs}
		return checkerFixture(fake)
	}

	good := "negotiated TLS 1.3\nreceived protected success indication via TLS\n"
	if err := checker(context.Background(), newLab(good)); err != nil {
		t.Fatalf("accepted protected success rejected: %v", err)
	}
	if err := checker(context.Background(), newLab("negotiated TLS 1.3\n")); err == nil {
		t.Fatal("missing protected success indication passed")
	}
	if err := checker(context.Background(), newLab(good+"missing protected success indication\n")); err == nil {
		t.Fatal("strongSwan refusal passed")
	}
}

// VALIDATES: Every log-backed checker refuses an empty readable log.
// PREVENTS: an unmeasured empty Docker log satisfying a negative assertion.
func TestEmptyLogsFailClosed(t *testing.T) {
	fake := scriptedLab()
	fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: ""}
	_, err := checkerFixture(fake).logs(context.Background(), swanPeer)
	if err == nil || !strings.Contains(err.Error(), "read no peer output") {
		t.Fatalf("empty logs verdict = %v", err)
	}
}

// VALIDATES: Two SAs that share one SPI in opposite directions stay distinct,
// and only lifetime-current bytes are counted.
// PREVENTS: rekeyed or configured lifetime bytes being mistaken for traffic, and
// the sender's outbound SA folding into the receiver's inbound SA, which carries
// the same SPI because the receiver chose it (RFC 4301 Section 4.1).
func TestParseXFRMCountersKeepsDirection(t *testing.T) {
	output := "src a dst b\n\tproto esp spi 0x1\n\tlifetime current:\n\t\t12(bytes), 1(packets)\n\tlifetime config:\n\t\t99(bytes)\n" +
		"src b dst a\n\tproto esp spi 0x1\n\tlifetime current:\n\t\t7(bytes), 1(packets)\n"
	want := map[saKey]uint64{
		{source: "a", target: "b", spi: "0x1"}: 12,
		{source: "b", target: "a", spi: "0x1"}: 7,
	}
	got, err := parseXFRMCounters(output)
	if err != nil {
		t.Fatalf("direction-correct dump refused: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counters = %v, want %v", got, want)
	}
}

// VALIDATES: An SA record printed under no src/dst header is refused.
// PREVENTS: a zero-valued direction that compares equal to a real one.
func TestParseXFRMCountersRefusesADumpWithNoDirection(t *testing.T) {
	if _, err := parseXFRMCounters("\tproto esp spi 0x1\n\tlifetime current:\n\t\t12(bytes), 1(packets)\n"); err == nil {
		t.Fatal("headerless SA record accepted with no direction")
	}
}

// VALIDATES: PEM rendering preserves the one base64 DER body exactly.
// PREVENTS: encrypted, bundled, or malformed fixture material entering Ze config.
func TestPEMBase64DERFailsClosed(t *testing.T) {
	body, err := labconfig.PEMBase64DER("-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n", "fixture.pem")
	if err != nil || body != "YWJj" {
		t.Fatalf("body=%q err=%v", body, err)
	}
	if _, err := labconfig.PEMBase64DER("-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n-----BEGIN CERTIFICATE-----\nZA==\n-----END CERTIFICATE-----\n", "bundle.pem"); err == nil {
		t.Fatal("PEM bundle accepted")
	}
}

// VALIDATES: ESP acceptance compares counters only for SPIs that survive the
// observation window, and reads only the SAs the claimed direction names.
// PREVENTS: A normal rekey deletion failing traffic proof, disjoint snapshots
// passing it, and the reverse direction's SA satisfying the claim.
func TestAssertESPAdvancedUsesSurvivingSPIs(t *testing.T) {
	out := saKey{source: zeIP, target: swanIP, spi: "0xaaaa"}
	retired := saKey{source: zeIP, target: swanIP, spi: "0xbbbb"}
	in := saKey{source: swanIP, target: zeIP, spi: "0xaaaa"}
	if err := assertESPAdvanced(
		map[saKey]uint64{out: 100, retired: 900},
		map[saKey]uint64{out: 101},
		zeEncrypts,
	); err != nil {
		t.Fatalf("surviving SPI advance rejected: %v", err)
	}
	for _, test := range []struct {
		name   string
		before map[saKey]uint64
		after  map[saKey]uint64
	}{
		{"no counter advanced", map[saKey]uint64{out: 10}, map[saKey]uint64{out: 10}},
		{"disjoint SPIs", map[saKey]uint64{out: 10}, map[saKey]uint64{retired: 11}},
		{"only the reverse direction advanced", map[saKey]uint64{out: 10, in: 10}, map[saKey]uint64{out: 10, in: 99}},
		{"no SA in this direction at all", map[saKey]uint64{in: 10}, map[saKey]uint64{in: 99}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := assertESPAdvanced(test.before, test.after, zeEncrypts); err == nil {
				t.Fatal("non-advancing ESP snapshot accepted")
			}
		})
	}
}

// VALIDATES: PEM conversion skips an EC PARAMETERS prelude and rejects every
// encrypted, empty, bundled, or corrupt representation.
// PREVENTS: Rendering a path, ciphertext, or partial certificate chain as a pki leaf.
func TestPEMBase64DERInputPopulation(t *testing.T) {
	withParameters := "-----BEGIN EC PARAMETERS-----\nYWJj\n-----END EC PARAMETERS-----\n" +
		"-----BEGIN EC PRIVATE KEY-----\nZA==\n-----END EC PRIVATE KEY-----\n"
	if got, err := labconfig.PEMBase64DER(withParameters, "client-key.pem"); err != nil || got != "ZA==" {
		t.Fatalf("EC key body = %q, error = %v", got, err)
	}

	tests := []struct {
		name string
		pem  string
	}{
		{"no PEM block", "/etc/ze/pki/ca.pem"},
		{"empty block", "-----BEGIN CERTIFICATE-----\n-----END CERTIFICATE-----\n"},
		{"RFC 1421 encryption header", "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nYWJj\n-----END RSA PRIVATE KEY-----\n"},
		{"encrypted PKCS8 label", "-----BEGIN ENCRYPTED PRIVATE KEY-----\nYWJj\n-----END ENCRYPTED PRIVATE KEY-----\n"},
		{"certificate and key bundle", "-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nZA==\n-----END PRIVATE KEY-----\n"},
		{"invalid base64", "-----BEGIN CERTIFICATE-----\nnot/base64!\n-----END CERTIFICATE-----\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := labconfig.PEMBase64DER(test.pem, "fixture.pem"); err == nil {
				t.Fatal("invalid PEM accepted")
			}
		})
	}
}

// VALIDATES: PKI placeholders resolve to the original base64 DER body and a
// config without placeholders is unchanged.
// PREVENTS: A missing PKI directory or unreadable fixture becoming a plausible value.
func TestResolvePKIPlaceholdersFailsClosed(t *testing.T) {
	pki := t.TempDir()
	if err := os.WriteFile(filepath.Join(pki, "ca.pem"), []byte(
		"-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}
	input := `certificate "%%PKI_B64:ca.pem%%";`
	if got, err := labconfig.RenderPKIPlaceholders(input, pki); err != nil || got != `certificate "YWJj";` {
		t.Fatalf("resolved config = %q, error = %v", got, err)
	}
	plain := `certificate "already-inlined";`
	if got, err := labconfig.RenderPKIPlaceholders(plain, ""); err != nil || got != plain {
		t.Fatalf("plain config = %q, error = %v", got, err)
	}
	if _, err := labconfig.RenderPKIPlaceholders(input, ""); err == nil {
		t.Fatal("placeholder accepted without a PKI directory")
	}
	if _, err := labconfig.RenderPKIPlaceholders(`certificate "%%PKI_B64:missing.pem%%";`, pki); err == nil {
		t.Fatal("missing PKI fixture accepted")
	}
}

// VALIDATES: Every rendered Ze config gains the native CLI account and listener
// without modifying the checked-in scenario input.
// PREVENTS: Scenarios without PKI placeholders starting without the CLI used by rekey checks.
func TestRenderZeConfigAlwaysAppendsCLIConfig(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(directory, "source.conf")
	original := "vpn {\n\tipsec {}\n}\n"
	if err := os.WriteFile(source, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(directory, "rendered.conf")
	if err := renderZeConfig(source, "", destination); err != nil {
		t.Fatal(err)
	}
	rendered, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimRight(original, "\n") + "\n" + zeCLIConfig()
	if string(rendered) != want {
		t.Fatalf("rendered config differs:\n%s", rendered)
	}
	sourceAfter, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if string(sourceAfter) != original {
		t.Fatal("rendering modified the checked-in source config")
	}
}

// VALIDATES: XFRM state reads preserve a failed peer command as an error.
// PREVENTS: A failed Docker query becoming an empty, apparently clean snapshot.
func TestXFRMStatePropagatesCommandFailure(t *testing.T) {
	fake := scriptedLab()
	key := fakeCommandKey(swanPeer, []string{"ip", "xfrm", "state"})
	fake.responses[key] = []interoplab.CommandResult{{ExitCode: 1, Stderr: "operation not permitted"}}
	if _, err := checkerFixture(fake).xfrmState(context.Background(), swanPeer); err == nil {
		t.Fatal("failed XFRM query returned no error")
	}
}

// VALIDATES: Clear and responder re-init both refuse an empty baseline SPI snapshot.
// PREVENTS: The already-installed SA satisfying the later new-SPI wait.
func TestReestablishCheckersRefuseEmptyBaseline(t *testing.T) {
	for _, test := range []struct {
		name  string
		check scenarioChecker
		want  string
	}{
		{"clear", checkClearReestablish, "empty ESP SPI snapshot before clear"},
		{"responder re-init", checkResponderAcceptsReinit, "empty ESP SPI snapshot before re-init"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := scriptedLab()
			fake.answer(swanPeer, []string{"swanctl", "--list-sas"},
				"ze: ESTABLISHED\nze-child: INSTALLED\n",
				"ze: ESTABLISHED\nze-child: INSTALLED\n")
			fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "")
			err := test.check(context.Background(), checkerFixture(fake))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("empty baseline error = %v, want %q", err, test.want)
			}
		})
	}
}

// VALIDATES: The valid fixture body remains decodable after conversion.
// PREVENTS: Validation changing the exact text that is written into configuration.
func TestPEMBase64DEROutputIsDecodable(t *testing.T) {
	body, err := labconfig.PEMBase64DER("-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n", "fixture.pem")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil || string(decoded) != "abc" {
		t.Fatalf("decoded body = %q, error = %v", decoded, err)
	}
}

// VALIDATES: All 20 scenarios retain the isolated /24, fixed peer addresses,
// image roles, config mounts, and Ze command consumed by the native suite.
// PREVENTS: A complete checker registry running against a weakened or missing peer topology.
func TestScenarioPlansPreserveTopologyAndInputs(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	environment := interoplab.Environment{
		Image:          interoplab.FRRImage,
		SessionTimeout: 90 * time.Second,
		Suffix:         "plan-test",
	}
	sources, err := interoplab.Discover(
		filepath.Join(root, "test", "interop-ipsec", "scenarios"),
		"",
		checkerAdapters(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != len(scenarioCheckers) {
		t.Fatalf("plans = %d, checkers = %d", len(sources), len(scenarioCheckers))
	}
	network := interoplab.Network{Name: "ze-ipsec-plan-test", IPv4: networkPrefix}
	for _, source := range sources {
		state := &scenarioState{}
		plan := scenarioPlan(root, environment, source, state)
		if len(plan.Network.Candidates) != 1 ||
			plan.Network.Candidates[0].IPv4 != networkPrefix {
			t.Errorf("%s network = %#v", source.Name, plan.Network)
		}
		// Three scenarios need IPv6 on Ze's eth0, which Docker leaves on only on a network
		// that carries IPv6: the tunnel-source leak, and the two planned restarts, whose
		// OSPFv3 runs over IPv6. Every other lab network stays IPv4-only.
		plannedRestart := source.Name == "planned-restart-no-cleartext-leak" ||
			source.Name == "planned-restart-unmatched-discard-no-cleartext-leak"
		wantIPv6 := netip.Prefix{}
		if source.Name == "vti-ipv6-tunnel-source-no-cleartext-leak" {
			wantIPv6 = leakWANLink
		}
		if plannedRestart {
			wantIPv6 = leakWANLink
		}
		if len(plan.Network.Candidates) == 1 && plan.Network.Candidates[0].IPv6 != wantIPv6 {
			t.Errorf("%s network IPv6 = %s, want %s", source.Name, plan.Network.Candidates[0].IPv6, wantIPv6)
		}
		wantContainers := []string{
			"ze-ipsec-ze-plan-test",
			"ze-ipsec-swan-plan-test",
			"ze-ipsec-frr-plan-test",
			"ze-ipsec-nat-plan-test",
			"ze-ipsec-dns-plan-test",
		}
		if !reflect.DeepEqual(plan.Containers, wantContainers) {
			t.Errorf("%s cleanup containers = %v", source.Name, plan.Containers)
		}
		prepared, err := plan.Prepare(t.Context(), interoplab.PrepareContext{
			Source:  source,
			Network: network,
		})
		if err != nil {
			t.Fatalf("prepare %s: %v", source.Name, err)
		}
		if prepared.Cleanup != nil {
			if err := prepared.Cleanup(); err != nil {
				t.Errorf("cleanup %s: %v", source.Name, err)
			}
		}
		ze := ipsecPeerByName(t, prepared.Peers, zePeer)
		// The planned restart needs a container that outlives Ze, so a shell starts Ze there.
		wantCommand := []string{"start", "/etc/ze/ze.conf"}
		if plannedRestart {
			wantCommand = []string{"--", "sh", "-c", restartingZe}
		}
		if ze.Host != 2 || ze.Image != zeImage ||
			!reflect.DeepEqual(ze.Command, wantCommand) {
			t.Errorf("%s Ze peer = %#v", source.Name, ze)
		}
		swan := ipsecPeerByName(t, prepared.Peers, swanPeer)
		if swan.Host != 3 || swan.Image != swanImage {
			t.Errorf("%s strongSwan peer = %#v", source.Name, swan)
		}
		hasFRR := fileExists(filepath.Join(source.Directory, "frr.conf"))
		if hasFRR {
			frr := ipsecPeerByName(t, prepared.Peers, frrPeer)
			if frr.Host != 4 || frr.Image != frrPeer {
				t.Errorf("%s FRR peer = %#v", source.Name, frr)
			}
		} else if ipsecHasPeer(prepared.Peers, frrPeer) {
			t.Errorf("%s unexpectedly starts FRR", source.Name)
		}
		// The NAT box is keyed on nat.conf exactly as FRR is keyed on frr.conf, and it
		// is FIRST in the peer list so its secondary addresses answer ARP before either
		// daemon sends its first IKE datagram.
		hasNAT := fileExists(filepath.Join(source.Directory, natConfigName))
		if hasNAT {
			nat := ipsecPeerByName(t, prepared.Peers, natPeer)
			if nat.Host != natHost || nat.Image != natImage {
				t.Errorf("%s NAT peer = %#v", source.Name, nat)
			}
			if prepared.Peers[0].Name != natPeer {
				t.Errorf("%s starts %s before the NAT box, so the translation is not in place for the first datagram",
					source.Name, prepared.Peers[0].Name)
			}
			wants := []string{
				"ip addr add " + zePublicIP + "/24 dev eth0",
				"ip addr add " + swanPublicIP + "/24 dev eth0",
				"iptables -t nat -A PREROUTING -d " + zePublicIP + " -j DNAT --to-destination " + zeIP,
				"iptables -t nat -A POSTROUTING -s " + zeIP + " -j SNAT --to-source " + zePublicIP,
				"iptables -t nat -A PREROUTING -d " + swanPublicIP + " -j DNAT --to-destination " + swanIP,
				"iptables -t nat -A POSTROUTING -s " + swanIP + " -j SNAT --to-source " + swanPublicIP,
			}
			// A port-translated scenario translates strongSwan alone, port first, with
			// no DNAT, and leaves Ze on its own address (natport.go).
			// The one exception translates Ze instead: Ze initiates from behind the
			// port translation and strongSwan reauthenticates through it, so Ze's row
			// is port first with no DNAT and strongSwan keeps its two-NAT row, which
			// gives Ze an address to dial on the box (reauth.go).
			zePortTranslation := natTranslation{
				real: netip.MustParseAddr(zeIP), public: netip.MustParseAddr(zePublicIP), natPort: natFirstPort,
			}
			if source.Name == "real-nat-port-translated-responder-reauths-ze-initiator" {
				wants = []string{
					"ip addr add " + zePublicIP + "/24 dev eth0",
					"ip addr add " + swanPublicIP + "/24 dev eth0",
					natPortRule("-A", zePortTranslation, natFirstPort),
					"iptables -t nat -A POSTROUTING -s " + zeIP + " -j SNAT --to-source " + zePublicIP,
					"iptables -t nat -A PREROUTING -d " + swanPublicIP + " -j DNAT --to-destination " + swanIP,
					"iptables -t nat -A POSTROUTING -s " + swanIP + " -j SNAT --to-source " + swanPublicIP,
				}
				if strings.Contains(nat.Command[len(nat.Command)-1], "PREROUTING -d "+zePublicIP) {
					t.Errorf("%s DNATs Ze's public address, so strongSwan's reauth could reach Ze without the NAT mapping", source.Name)
				}
				if strings.Contains(nat.Command[len(nat.Command)-1], "--sport 4500 -j SNAT --to-source "+swanPublicIP+":") {
					t.Errorf("%s port-translates strongSwan, so the mapping under test is not Ze's", source.Name)
				}
			} else if strings.HasPrefix(source.Name, "real-nat-port-translated-") ||
				source.Name == "real-nat-rebind-repeated-request-ze-responder" {
				wants = []string{
					"ip addr add " + swanPublicIP + "/24 dev eth0",
					natPortRule("-A", natPortTranslation, natFirstPort),
					"iptables -t nat -A POSTROUTING -s " + swanIP + " -j SNAT --to-source " + swanPublicIP,
				}
				if strings.Contains(nat.Command[len(nat.Command)-1], zePublicIP) {
					t.Errorf("%s translates Ze, so Ze is behind a NAT and adopts no moved endpoint", source.Name)
				}
			}
			for _, want := range wants {
				if !strings.Contains(nat.Command[len(nat.Command)-1], want) {
					t.Errorf("%s NAT setup omits %q", source.Name, want)
				}
			}
		} else if ipsecHasPeer(prepared.Peers, natPeer) {
			t.Errorf("%s unexpectedly starts the NAT box", source.Name)
		}
		// The name server is keyed on dns.conf, starts with no server running, and
		// Ze's container mounts the decoy resolv.conf so any /etc/resolv.conf lookup fails.
		hasDNS := fileExists(filepath.Join(source.Directory, dnsConfigName))
		if hasDNS {
			dns := ipsecPeerByName(t, prepared.Peers, dnsPeer)
			if dns.Host != dnsHost || dns.Image != dnsImage {
				t.Errorf("%s DNS peer = %#v", source.Name, dns)
			}
			if strings.Contains(strings.Join(dns.Command, " "), "dnsmasq") {
				t.Errorf("%s starts dnsmasq with the container, so it cannot boot Ze while DNS is down", source.Name)
			}
			if !ipsecHasMount(ze.Mounts, zeResolvConfTarget) {
				t.Errorf("%s Ze mounts no decoy %s, so it would see Docker's resolver instead of the decoy", source.Name, zeResolvConfTarget)
			}
		} else {
			if ipsecHasPeer(prepared.Peers, dnsPeer) {
				t.Errorf("%s unexpectedly starts the name server", source.Name)
			}
			if ipsecHasMount(ze.Mounts, zeResolvConfTarget) {
				t.Errorf("%s mounts a resolv.conf with no name server to answer it", source.Name)
			}
		}
	}
}

func ipsecHasMount(mounts []interoplab.Mount, target string) bool {
	for _, mount := range mounts {
		if mount.Target == target {
			return true
		}
	}
	return false
}

// VALIDATES: nat.conf refuses every shape that would leave a scenario running with no
// translation on the path, or with one the lab cannot install.
// PREVENTS: the vacuity this whole spec exists to remove. A nat.conf that parsed to an
// empty list, or to an identity mapping, would bring the box up with no rule in it, and
// the scenario would measure the same NAT-free path natt-transport-inner-checksum already
// measures while its name claimed otherwise.
func TestNATConfigRefusesAnEmptyOrIdentityTranslation(t *testing.T) {
	for name, content := range map[string]string{
		"no translation at all":   "# only a comment\n",
		"identity translation":    "172.28.0.2 172.28.0.2\n",
		"address outside the lab": "172.28.0.2 10.0.0.9\n",
		"malformed line":          "172.28.0.2\n",
		"unparsable address":      "172.28.0.2 not-an-address\n",
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.WriteFile(filepath.Join(directory, natConfigName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := readNATConfig(directory); err == nil {
				t.Errorf("%s was accepted; the scenario would run with no translation on the path", name)
			}
		})
	}

	// The discriminator: the population every real-NAT scenario ships IS accepted, so the
	// refusals above are decisions about those files rather than a blanket refusal.
	directory := t.TempDir()
	valid := "# comment\n172.28.0.2 172.28.0.6\n172.28.0.3 172.28.0.7\n"
	if err := os.WriteFile(filepath.Join(directory, natConfigName), []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	translations, err := readNATConfig(directory)
	if err != nil {
		t.Fatalf("the shipped nat.conf shape was refused: %v", err)
	}
	if len(translations) != 2 {
		t.Fatalf("read %d translations, want 2", len(translations))
	}
	if translations[0].real.String() != zeIP || translations[0].public.String() != zePublicIP {
		t.Errorf("first translation = %v -> %v, want %s -> %s",
			translations[0].real, translations[0].public, zeIP, zePublicIP)
	}
}

// VALIDATES: nat.conf's optional port column. A row with a port maps the peer's UDP 4500
// to that public port ahead of its address SNAT and gets no DNAT; a row without one keeps
// both address rules. Ports 0, 500, 4500 and a fourth column are refused.
// PREVENTS: a port-translated scenario whose box keeps port 4500, which cannot tell an
// encapsulation port taken from the IKE SA from the constant.
func TestNATConfigPortColumn(t *testing.T) {
	for name, content := range map[string]string{
		"port 0":        "172.28.0.3 172.28.0.7 0\n",
		"port 500":      "172.28.0.3 172.28.0.7 500\n",
		"port 4500":     "172.28.0.3 172.28.0.7 4500\n",
		"not a port":    "172.28.0.3 172.28.0.7 port\n",
		"fourth column": "172.28.0.3 172.28.0.7 14500 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.WriteFile(filepath.Join(directory, natConfigName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := readNATConfig(directory); err == nil {
				t.Errorf("%s was accepted", name)
			}
		})
	}
	directory := t.TempDir()
	valid := "172.28.0.2 172.28.0.6\n172.28.0.3 172.28.0.7 14500\n"
	if err := os.WriteFile(filepath.Join(directory, natConfigName), []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	translations, err := readNATConfig(directory)
	if err != nil {
		t.Fatalf("a port row was refused: %v", err)
	}
	if translations[0].natPort != 0 || translations[1].natPort != 14500 {
		t.Fatalf("ports = %d, %d, want 0, 14500", translations[0].natPort, translations[1].natPort)
	}
	script := natSetupScript(translations)
	portRule := "iptables -t nat -A POSTROUTING -s 172.28.0.3 -p udp --sport 4500 -j SNAT --to-source 172.28.0.7:14500\n"
	addressRule := "iptables -t nat -A POSTROUTING -s 172.28.0.3 -j SNAT --to-source 172.28.0.7\n"
	portAt, addressAt := strings.Index(script, portRule), strings.Index(script, addressRule)
	if portAt < 0 || addressAt < 0 {
		t.Fatalf("script lacks the port rule or the address rule:\n%s", script)
	}
	if portAt > addressAt {
		t.Fatalf("the port SNAT follows the address SNAT, so it never matches:\n%s", script)
	}
	if strings.Contains(script, "-d 172.28.0.7 -j DNAT") {
		t.Fatalf("a port row carries a DNAT:\n%s", script)
	}
	if !strings.Contains(script, "-d 172.28.0.6 -j DNAT --to-destination 172.28.0.2\n") {
		t.Fatalf("the address-only row lost its DNAT:\n%s", script)
	}
}

func ipsecPeerByName(t *testing.T, peers []interoplab.PeerConfig, name string) interoplab.PeerConfig {
	t.Helper()
	for index := range peers {
		if peers[index].Name == name {
			return peers[index]
		}
	}
	t.Fatalf("peer %s missing from %#v", name, peers)
	return interoplab.PeerConfig{}
}

func ipsecHasPeer(peers []interoplab.PeerConfig, name string) bool {
	for index := range peers {
		if peers[index].Name == name {
			return true
		}
	}
	return false
}

// xfrmSA renders one simplex SA record in the shape `ip -s xfrm state` prints,
// with the `src <addr> dst <addr>` header that names the direction it carries.
//
// RFC 4301 Section 4.1: "An SA is a simplex "connection" that affords security
// services to the traffic carried by it." A peer dump therefore holds one record
// per direction, and both peers name one direction by the SAME SPI, because the
// receiver chooses it.
func xfrmSA(source, target, spi string, bytes int) string {
	return "src " + source + " dst " + target + "\n" +
		"\tproto esp spi " + spi + " reqid 1 mode tunnel\n" +
		"\tlifetime current:\n" +
		"\t\t" + strconv.Itoa(bytes) + "(bytes), 1(packets)\n" +
		"\tlifetime config:\n" +
		"\t\t99(bytes)\n"
}

// espDump renders what one peer prints for a bidirectional Child SA: the SA
// carrying Ze to strongSwan under spiToSwan, and the SA carrying strongSwan to
// Ze under spiToZe. Both peers see both records and both SPIs.
func espDump(toSwanBytes, toZeBytes int) string {
	return xfrmSA(zeIP, swanIP, "0x1", toSwanBytes) + xfrmSA(swanIP, zeIP, "0x2", toZeBytes)
}

func losslessPing(count int) string {
	return strconv.Itoa(count) + " packets transmitted, " + strconv.Itoa(count) +
		" packets received, 0% packet loss\n"
}

func lostPing(count int) string {
	return strconv.Itoa(count) + " packets transmitted, 0 packets received, 100% packet loss\n"
}

// VALIDATES: The one direction strongSwan never encrypted is refused, which is
// the state measured in psk-site-to-site on 2026-08-30 with charon bypass-lan
// loaded: Ze encrypts the echo request, strongSwan decrypts it, and the reply
// leaves in the clear.
// PREVENTS: one stimulus satisfying two clauses, because Ze encrypting advances
// its own outbound SA and strongSwan inbound SA under one SPI.
func TestVerifyTunnelTrafficRejectsOneWayTraffic(t *testing.T) {
	fake := scriptedLab()
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 500))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 500))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, lostPing(4))

	err := checkerFixture(fake).verifyTunnelTraffic(context.Background(), "traffic did not flow through the XFRM tunnel")
	if err == nil {
		t.Fatal("one-way ESP accepted as a bidirectional tunnel proof")
	}
}

// VALIDATES: The directed proof is reached through the registered psk-site-to-site
// checker, not by calling the assertion directly.
// PREVENTS: a strengthened helper that no scenario consumes.
func TestPSKCheckerRejectsTrafficThatStrongSwanNeverEncrypted(t *testing.T) {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED\n")
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 500))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 500))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))

	err := checkPSKSiteToSite(context.Background(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), "strongSwan encrypted nothing toward Ze") {
		t.Fatalf("non-discriminating verdict: %v", err)
	}
}

// VALIDATES: A ping that lost packets fails the tunnel proof even when every
// directed SA advanced.
// PREVENTS: the discarded ping verdict this spec exists to restore.
func TestVerifyTunnelTrafficRejectsLossyPing(t *testing.T) {
	for _, test := range []struct {
		name   string
		output string
	}{
		{"total loss", lostPing(4)},
		{"one percent, the first invalid value above zero", "100 packets transmitted, 99 packets received, 1% packet loss\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := scriptedLab()
			fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
			fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
			fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, test.output)

			err := checkerFixture(fake).verifyTunnelTraffic(context.Background(), "traffic did not flow through the XFRM tunnel")
			if err == nil || !strings.Contains(err.Error(), "packet loss") {
				t.Fatalf("lossy ping verdict = %v", err)
			}
		})
	}
}

// VALIDATES: A lossless ping over a clear path never passes on its own.
// PREVENTS: the bypass-lan signature, where an unprotected ping succeeds and no
// SA carries anything.
func TestVerifyTunnelTrafficRejectsPingWithNoESP(t *testing.T) {
	fake := scriptedLab()
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(10, 500))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(10, 500))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))

	err := checkerFixture(fake).verifyTunnelTraffic(context.Background(), "traffic did not flow through the XFRM tunnel")
	if err == nil || !strings.Contains(err.Error(), "did not advance") {
		t.Fatalf("clear-path ping verdict = %v", err)
	}
}

// VALIDATES: Ping output with no packet-loss summary is a failure.
// PREVENTS: a regexp that found no match being read as success, which would make
// the check answer for a ping that never reported.
func TestVerifyTunnelTrafficRejectsUnparseablePing(t *testing.T) {
	fake := scriptedLab()
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, "ping: bad address 172.28.0.3\n")

	err := checkerFixture(fake).verifyTunnelTraffic(context.Background(), "traffic did not flow through the XFRM tunnel")
	if err == nil || !strings.Contains(err.Error(), "printed no packet-loss summary") {
		t.Fatalf("unreadable ping verdict = %v", err)
	}
}

// VALIDATES: Each of the four simplex SAs names itself when it is the one that
// stalled, and a retired SA is worded apart from a stalled counter.
// PREVENTS: a reader who cannot tell "strongSwan sent nothing" from "Ze received
// nothing", and a rekey reading as a traffic failure.
func TestVerifyTunnelTrafficNamesTheDirectionThatStalled(t *testing.T) {
	rekeyed := xfrmSA(zeIP, swanIP, "0x1", 20) + xfrmSA(swanIP, zeIP, "0x3", 700)
	for _, test := range []struct {
		name                  string
		zeBefore, zeAfter     string
		swanBefore, swanAfter string
		want                  string
	}{
		{"ze outbound stalled", espDump(10, 500), espDump(10, 600), espDump(10, 500), espDump(20, 600),
			"Ze encrypted nothing toward strongSwan"},
		{"strongSwan inbound stalled", espDump(10, 500), espDump(20, 600), espDump(10, 500), espDump(10, 600),
			"strongSwan accepted no ESP from Ze"},
		{"strongSwan outbound stalled", espDump(10, 500), espDump(20, 600), espDump(10, 500), espDump(20, 500),
			"strongSwan encrypted nothing toward Ze"},
		{"ze inbound stalled", espDump(10, 500), espDump(20, 500), espDump(10, 500), espDump(20, 600),
			"Ze decrypted no ESP from strongSwan"},
		{"ze inbound SA retired between the snapshots", espDump(10, 500), rekeyed, espDump(10, 500), espDump(20, 600),
			"no surviving SA"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := scriptedLab()
			fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, test.zeBefore, test.zeAfter)
			fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, test.swanBefore, test.swanAfter)
			fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))

			err := checkerFixture(fake).verifyTunnelTraffic(context.Background(), "traffic did not flow through the XFRM tunnel")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("verdict = %v, want it to name %q", err, test.want)
			}
		})
	}
}

// VALIDATES: A caller that claims no direction is refused.
// PREVENTS: an empty claim set reading as a proof that everything moved.
func TestVerifyESPDirectionsRefusesAnEmptyClaim(t *testing.T) {
	err := checkerFixture(scriptedLab()).verifyESPDirections(context.Background(), "nothing claimed", nil)
	if err == nil || !strings.Contains(err.Error(), "claimed no ESP direction") {
		t.Fatalf("empty claim verdict = %v", err)
	}
}

// VALIDATES: pingLoss reads the boundary values ping emits, including the fractional
// figure iputils prints for a partial loss, and refuses output it cannot read.
// PREVENTS: an unreadable summary defaulting to zero loss, and "33.3333% packet loss"
// read as 3333 because the pattern matched the digits after the decimal point.
func TestPingLossBoundaries(t *testing.T) {
	for _, test := range []struct {
		output string
		want   float64
	}{
		{"4 packets transmitted, 4 packets received, 0% packet loss", 0},
		{"100 packets transmitted, 99 packets received, 1% packet loss", 1},
		{"4 packets transmitted, 0 packets received, 100% packet loss", 100},
		{"3 packets transmitted, 2 received, +1 errors, 33.3333% packet loss, time 2030ms", 33.3333},
		{"3 packets transmitted, 1 received, 66.6667% packet loss, time 2003ms", 66.6667},
	} {
		t.Run(test.output, func(t *testing.T) {
			got, err := pingLoss(test.output)
			if err != nil || got != test.want {
				t.Fatalf("loss = %g, error = %v, want %g", got, err, test.want)
			}
		})
	}
	if _, err := pingLoss("4 packets transmitted\n"); err == nil {
		t.Fatal("output with no summary read as zero loss")
	}
	if _, err := pingLoss(""); err == nil {
		t.Fatal("empty ping output read as zero loss")
	}
}

// TestESPFormChangeClaimsEveryDirection proves both senders and receivers on
// one Child SA across bare, UDP and bare wire observations.
func TestESPFormChangeClaimsEveryDirection(t *testing.T) {
	wanted := espFormSwitchDirections()
	if len(espFormChangeDirections) != len(wanted) {
		t.Fatalf("esp-form-change claims %d directions, want %d", len(espFormChangeDirections), len(wanted))
	}
	for _, want := range wanted {
		if !slices.Contains(espFormChangeDirections, want) {
			t.Fatalf("esp-form-change omits %s", want.summary)
		}
	}
	entry, ok := scenarioCheckers["esp-form-change"]
	if !ok {
		t.Fatal("native integration registry does not execute esp-form-change")
	}
	if entry.run == nil {
		t.Fatal("native integration registry has no esp-form-change checker")
	}
	fixture := newESPFormSwitchFixture(t)
	if err := entry.run(context.Background(), fixture.lab()); err != nil {
		t.Fatalf("same-SA delivery refused with all four directions advancing: %v", err)
	}
	fixture.requireSwitches(t)
}

// VALIDATES: Every prepared scenario that starts a strongSwan peer mounts the
// lab-wide charon drop-in read-only under /etc/strongswan.d/.
// PREVENTS: a scenario running with charon's bypass-lan shunt still installed,
// where an unprotected ping succeeds and no SA carries anything.
func TestEveryStrongSwanPeerMountsTheSharedLabDropIn(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	sources, err := interoplab.Discover(
		filepath.Join(root, "test", "interop-ipsec", "scenarios"),
		"",
		checkerAdapters(),
	)
	if err != nil {
		t.Fatal(err)
	}
	environment := interoplab.Environment{
		Image:          interoplab.FRRImage,
		SessionTimeout: 90 * time.Second,
		Suffix:         "lab-dropin-test",
	}
	network := interoplab.Network{Name: "ze-ipsec-lab-dropin-test", IPv4: networkPrefix}
	wantSource := filepath.Join(root, "test", "interop-ipsec", "strongswan-lab.conf")
	if _, err := os.Stat(wantSource); err != nil {
		t.Fatalf("shared lab drop-in missing: %v", err)
	}
	for _, source := range sources {
		prepared, err := scenarioPlan(root, environment, source, &scenarioState{}).
			Prepare(t.Context(), interoplab.PrepareContext{Source: source, Network: network})
		if err != nil {
			t.Fatalf("prepare %s: %v", source.Name, err)
		}
		if prepared.Cleanup != nil {
			if err := prepared.Cleanup(); err != nil {
				t.Errorf("cleanup %s: %v", source.Name, err)
			}
		}
		if !ipsecHasPeer(prepared.Peers, swanPeer) {
			t.Errorf("%s starts no strongSwan peer", source.Name)
			continue
		}
		swan := ipsecPeerByName(t, prepared.Peers, swanPeer)
		found := false
		for _, mount := range swan.Mounts {
			if mount.Source != wantSource {
				continue
			}
			found = true
			if mount.Target != "/etc/strongswan.d/98-lab.conf" || !mount.ReadOnly {
				t.Errorf("%s lab drop-in mounted as %#v", source.Name, mount)
			}
		}
		if !found {
			t.Errorf("%s strongSwan peer does not mount the shared lab drop-in: %#v", source.Name, swan.Mounts)
		}
	}
}

// TestIKESAAnswerDecodesJSONAndRefusesTheTable holds the checkers to the STRUCTURED
// answer of `show vpn ipsec`. It drives decodeIKESAs with both answers the lab really
// produced on 2026-09-06: the `| json` list, and the text table the assertions read until
// that day.
//
// The table arm is the one that matters. It must produce an ERROR rather than an empty
// list, because a checker that read zero SAs out of an unparsed answer would pass every
// "no SA reports X" assertion it makes.
func TestIKESAAnswerDecodesJSONAndRefusesTheTable(t *testing.T) {
	const jsonAnswer = `[
  {
    "behind-nat": true,
    "child-sa": {
      "esp-encryption": "aes256gcm",
      "ts-local": "10.10.0.1/32",
      "ts-remote": "10.20.0.1/32"
    },
    "nat-detected": true,
    "peer-behind-nat": true,
    "peer-name": "swan",
    "state": "established"
  }
]`

	records, err := decodeIKESAs(jsonAnswer)
	if err != nil {
		t.Fatalf("the json answer did not decode: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("the json answer decoded to %d IKE SAs, want 1", len(records))
	}
	child, ok := records[0]["child-sa"].(map[string]any)
	if !ok {
		t.Fatalf("the decoded SA carries no child-sa map: %v", records[0])
	}
	if child["ts-local"] != "10.10.0.1/32" {
		t.Errorf("child-sa ts-local decoded as %v, want 10.10.0.1/32", child["ts-local"])
	}

	// The first two lines of the text rendering, as the failing run of 2026-09-06
	// printed them. behind-nat holds the first column, which is what moved every nested
	// child-sa key off the line start.
	const tableAnswer = "behind-nat  child-sa        created-at            peer-name\n" +
		"false       bytes-in        0             2026-09-06T19:35:38Z  swan\n" +
		"            ts-local        10.2.0.0/24\n"

	tableRecords, tableErr := decodeIKESAs(tableAnswer)
	if tableErr == nil {
		t.Fatalf("the text table decoded as IKE SAs: %v", tableRecords)
	}
	if tableRecords != nil {
		t.Errorf("the refused answer still yielded %d records", len(tableRecords))
	}
	if !strings.Contains(tableErr.Error(), "10.2.0.0/24") {
		t.Errorf("the refusal does not carry the answer it refused: %v", tableErr)
	}
}

// TestNATVerdictNeedsEveryFieldTrueOnOneSA pins what assertNATVerdict asks of one IKE SA
// record. RFC 7296 Section 2.23.1 is written per side, so a run where nat-detected alone
// is true carries no verdict about which end is translated, and a field the answer does
// not carry is a changed contract rather than a false verdict.
func TestNATVerdictNeedsEveryFieldTrueOnOneSA(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		record map[string]any
		want   bool
	}{
		{
			name:   "every field true",
			record: map[string]any{"nat-detected": true, "behind-nat": true, "peer-behind-nat": true},
			want:   true,
		},
		{
			name:   "one side false",
			record: map[string]any{"nat-detected": true, "behind-nat": true, "peer-behind-nat": false},
			want:   false,
		},
		{
			name:   "one field absent",
			record: map[string]any{"nat-detected": true, "behind-nat": true},
			want:   false,
		},
		{
			name:   "the field is the string a table cell holds",
			record: map[string]any{"nat-detected": "true", "behind-nat": "true", "peer-behind-nat": "true"},
			want:   false,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := saFlagsTrue(testCase.record, natVerdictFields); got != testCase.want {
				t.Errorf("saFlagsTrue = %t, want %t for %v", got, testCase.want, testCase.record)
			}
		})
	}
}

// VALIDATES: the readback checker fails CLOSED when either reader returns no SPI,
// before it compares the two sets (R-7, AC-12).
// PREVENTS: the vacuity a read-only comparison invites. Two empty sets are equal,
// so an agreement assertion over an empty kernel passes with the dump's whole body
// deleted.
func TestDataplaneReadbackRefusesAnEmptySPISet(t *testing.T) {
	full := map[uint32]struct{}{0xc1a2b3c4: {}, 0x0d0e0f10: {}}

	tests := []struct {
		name  string
		ze    map[uint32]struct{}
		peer  map[uint32]struct{}
		wants string
	}{
		{name: "both empty", ze: nil, peer: nil, wants: "no ESP SPI"},
		{name: "ze dump empty", ze: nil, peer: full, wants: "no ESP SPI"},
		{name: "kernel empty", ze: full, peer: nil, wants: "no ESP SPI"},
		{
			name:  "both non-empty and different",
			ze:    full,
			peer:  map[uint32]struct{}{0xc1a2b3c4: {}},
			wants: "disagree",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := requireSameSPISet(tt.ze, tt.peer, "ze dump", "ip xfrm state")
			if err == nil {
				t.Fatal("requireSameSPISet accepted a set it must refuse")
			}
			if !strings.Contains(err.Error(), tt.wants) {
				t.Errorf("error = %q, want it to name %q", err, tt.wants)
			}
		})
	}

	if err := requireSameSPISet(full, map[uint32]struct{}{0x0d0e0f10: {}, 0xc1a2b3c4: {}}, "ze dump", "ip xfrm state"); err != nil {
		t.Errorf("two equal non-empty sets were refused: %v", err)
	}
}

// VALIDATES: the checker refuses a rekey after which the SPI set is unchanged, so
// AC-13 asserts a TRANSITION rather than a state.
// PREVENTS: a rekey assertion that holds because nothing happened. RFC 7296
// Section 2.8 replaces the SPI while the selector stays identical, so an unchanged
// set is the evidence the rekey did not reach the kernel.
func TestDataplaneReadbackRequiresTheSPISetToChange(t *testing.T) {
	before := map[uint32]struct{}{0xc1a2b3c4: {}, 0x0d0e0f10: {}}

	if err := requireSPISetChanged(before, before); err == nil {
		t.Error("requireSPISetChanged accepted an unchanged set after a rekey")
	}
	if err := requireSPISetChanged(before, nil); err == nil {
		t.Error("requireSPISetChanged accepted an empty set after a rekey")
	}
	after := map[uint32]struct{}{0x11223344: {}, 0x55667788: {}}
	if err := requireSPISetChanged(before, after); err != nil {
		t.Errorf("a fully replaced SPI set was refused: %v", err)
	}
	// An overlap is legitimate during cleanup, but cannot complete the waiter.
	half := map[uint32]struct{}{0xc1a2b3c4: {}, 0x55667788: {}}
	if err := requireSPISetChanged(before, half); err == nil {
		t.Error("a lingering old SPI completed the rekey assertion")
	}
	if err := requireSPISetChanged(before, map[uint32]struct{}{
		0xc1a2b3c4: {}, 0x0d0e0f10: {}, 0x11223344: {}, 0x55667788: {},
	}); err == nil {
		t.Error("adding new SAs without deleting old SAs completed the rekey assertion")
	}
}

// VALIDATES: the `spi` member of the Ze dump and the 0x form iproute2 prints
// normalize to the same uint32, and an answer that does not decode is an error
// naming it rather than an empty set.
// PREVENTS: two failures at once. A string comparison would be false for every
// SPI, because the two readers print the same number in different bases. And
// decoding the Ze answer into map[string]any would route the SPI through float64,
// which cannot hold every uint32 exactly once past 2^24 of precision loss.
func TestDataplaneSPIsDecodeAsIntegers(t *testing.T) {
	// 0xc1a2b3c4 is above 2^31, so a decoder that narrows to int32 or rounds
	// through float64 answers a different number here.
	const answer = `[{"spi":3248665540,"src":"172.28.0.2","dst":"172.28.0.3","mode":"tunnel"},
	                 {"spi":219025168,"src":"172.28.0.3","dst":"172.28.0.2","mode":"tunnel"}]`
	zeSet, err := decodeZeDataplaneSPIs(answer)
	if err != nil {
		t.Fatalf("decodeZeDataplaneSPIs: %v", err)
	}

	kernelSet, err := spiValues(map[string]struct{}{"0xc1a2b3c4": {}, "0x0d0e0f10": {}})
	if err != nil {
		t.Fatalf("spiValues: %v", err)
	}

	if err := requireSameSPISet(zeSet, kernelSet, "ze dump", "ip xfrm state"); err != nil {
		t.Errorf("the two readers disagree after normalization: %v", err)
	}
	if _, ok := zeSet[0xc1a2b3c4]; !ok {
		t.Errorf("zeSet = %v, want the 0xc1a2b3c4 SPI verbatim", zeSet)
	}

	if _, err := decodeZeDataplaneSPIs("not json at all"); err == nil {
		t.Error("an undecodable answer produced a set rather than an error")
	}
	if _, err := spiValues(map[string]struct{}{"esp": {}}); err == nil {
		t.Error("an unparsable kernel SPI produced a set rather than an error")
	}
}

func TestDataplaneReadbackMatchesEveryDirectedCounter(t *testing.T) {
	const answer = `{"inbound-spi":2,"outbound-spi":1,"if-id":9,"bytes-in":9007199254740993,"bytes-out":9007199254741007,"packets-in":5,"packets-out":8,"counters-known":true}`
	var child zeChildCounters
	if err := json.Unmarshal([]byte(answer), &child); err != nil {
		t.Fatal(err)
	}
	kernel, err := readbackLifetimes("src 172.28.0.2 dst 172.28.0.3\n" +
		"\tproto esp spi 0x1 reqid 1 mode tunnel\n\tif_id 0x9\n" +
		"\tlifetime config:\n\t\t9999999999999999(bytes), 999(packets)\n" +
		"\tlifetime current:\n\t\t9007199254741007(bytes), 8(packets)\n" +
		"src 172.28.0.3 dst 172.28.0.2\n\tproto esp spi 0x2 reqid 1 mode tunnel\n" +
		"\tif_id 0x9\n\tlifetime current:\n\t\t9007199254740993(bytes), 5(packets)\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := requireDirectedCounters(child, kernel); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"bytes-in", "bytes-out", "packets-in", "packets-out"} {
		t.Run(field, func(t *testing.T) {
			var wrong zeChildCounters
			if err := json.Unmarshal([]byte(answer), &wrong); err != nil {
				t.Fatal(err)
			}
			switch field {
			case "bytes-in":
				*wrong.BytesIn++
			case "bytes-out":
				*wrong.BytesOut++
			case "packets-in":
				*wrong.PacketsIn++
			case "packets-out":
				*wrong.PacketsOut++
			}
			if err := requireDirectedCounters(wrong, kernel); err == nil {
				t.Fatalf("accepted incorrect %s", field)
			}
		})
	}
	swapped := child
	swapped.BytesIn, swapped.BytesOut = child.BytesOut, child.BytesIn
	swapped.PacketsIn, swapped.PacketsOut = child.PacketsOut, child.PacketsIn
	if err := requireDirectedCounters(swapped, kernel); err == nil {
		t.Fatal("accepted counters from the reverse direction")
	}
	wrongID := child
	wrongID.IfID++
	if err := requireDirectedCounters(wrongID, kernel); err == nil {
		t.Fatal("accepted a different XFRM interface's counters")
	}
	unknown := child
	unknown.CountersKnown = false
	if err := requireDirectedCounters(unknown, kernel); err == nil {
		t.Fatal("accepted an unknown kernel observation")
	}
	null := child
	null.PacketsIn = nil
	if err := requireDirectedCounters(null, kernel); err == nil {
		t.Fatal("accepted a null counter")
	}
}

func TestDataplaneCounterAdvancementRequiresEachCounter(t *testing.T) {
	pointer := func(value uint64) *uint64 { return &value }
	before := zeChildCounters{
		InboundSPI: 2, OutboundSPI: 1, CountersKnown: true,
		BytesIn: pointer(100), BytesOut: pointer(200), PacketsIn: pointer(1), PacketsOut: pointer(2),
	}
	after := zeChildCounters{
		InboundSPI: 2, OutboundSPI: 1, CountersKnown: true,
		BytesIn: pointer(200), BytesOut: pointer(400), PacketsIn: pointer(2), PacketsOut: pointer(4),
	}
	if err := requireCounterAdvancement(before, after); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"bytes-in", "bytes-out", "packets-in", "packets-out"} {
		t.Run(field, func(t *testing.T) {
			stalled := after
			switch field {
			case "bytes-in":
				stalled.BytesIn = before.BytesIn
			case "bytes-out":
				stalled.BytesOut = before.BytesOut
			case "packets-in":
				stalled.PacketsIn = before.PacketsIn
			case "packets-out":
				stalled.PacketsOut = before.PacketsOut
			}
			if err := requireCounterAdvancement(before, stalled); err == nil {
				t.Fatalf("accepted stalled %s", field)
			}
		})
	}
	rekeyed := after
	rekeyed.InboundSPI++
	if err := requireCounterAdvancement(before, rekeyed); err == nil {
		t.Fatal("compared counters across distinct Child SAs")
	}
}

func TestDataplaneLifetimesRefuseMissingAndOverflowCounters(t *testing.T) {
	for _, dump := range []string{
		"\tproto esp spi 0x1\n\tlifetime current:\n\t\t12(bytes), 1(packets)\n",
		"src a dst b\n\tproto esp spi 0x1\n\tlifetime config:\n\t\t12(bytes), 1(packets)\n",
		"src a dst b\n\tproto esp spi 0x1\n\tlifetime current:\n\t\t18446744073709551616(bytes), 1(packets)\n",
		"src a dst b\n\tproto esp spi 0x1\n\tlifetime current:\n\t\t12(bytes), 18446744073709551616(packets)\n",
	} {
		if _, err := readbackLifetimes(dump); err == nil {
			t.Fatalf("accepted unmeasured lifetime: %s", dump)
		}
	}
}

func TestDataplaneGaugesRejectFalseCleanAndStaleSeries(t *testing.T) {
	cleanText := "# TYPE ze_ipsec_dataplane_sa_count gauge\nze_ipsec_dataplane_sa_count{if_id=\"9\"} 2\n" +
		"# TYPE ze_ipsec_dataplane_drift gauge\nze_ipsec_dataplane_drift{peer=\"swan\"} 0\n"
	clean, err := decodeDataplaneGauges(cleanText)
	if err != nil {
		t.Fatal(err)
	}
	if err := requireDataplaneGauges(clean, dataplaneGauges{
		count: map[string]float64{"9": 2}, drift: map[string]float64{"swan": 0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := requireDataplaneGauges(clean, dataplaneGauges{
		count: map[string]float64{"9": 1}, drift: map[string]float64{"swan": 1},
	}); err == nil {
		t.Fatal("clean gauges passed after a directed kernel SA disappeared")
	}
	if err := requireDataplaneGauges(clean, dataplaneGauges{}); err == nil {
		t.Fatal("published gauges passed an unreadable or removed-label observation")
	}
	absent, err := decodeDataplaneGauges("# TYPE ze_ipsec_dataplane_sa_count gauge\n# TYPE ze_ipsec_dataplane_drift gauge\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := requireDataplaneGauges(absent, dataplaneGauges{}); err != nil {
		t.Fatal(err)
	}
	if err := requireDataplaneGauges(absent, clean); err == nil {
		t.Fatal("an exporter that never published passed the initial measurement")
	}
	for _, stale := range []dataplaneGauges{
		{count: clean.count},
		{drift: clean.drift},
		{count: map[string]float64{"9": 2, "10": 0}, drift: clean.drift},
		{count: clean.count, drift: map[string]float64{"swan": 0, "removed": 0}},
	} {
		if err := requireDataplaneGauges(stale, dataplaneGauges{}); err == nil {
			t.Fatal("accepted a retained interface or peer series")
		}
	}
}

// negotiatedScriptedLab scripts one run of mtu-negotiated-transform, with charon's
// selected-proposal line and ze's reported Child SA transform as the two variables a
// test moves.
func negotiatedScriptedLab(swanLog, zeESPEncryption string) *fakeCheckerLab {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED\n")
	fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: swanLog}
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, espDump(10, 500), espDump(20, 600))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))
	fake.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec | json"),
		`[{"peer-name":"swan","encryption":"aes-gcm","child-sa":{"esp-encryption":"`+zeESPEncryption+`"}}]`)
	return fake
}

// VALIDATES: a measured NAT-T row reports a shared path explicitly. A marked
// exchange over bare ESP, or a row lacking the caveats field, cannot pass.
func TestIKEMeasuredRequiresAnEmptyCaveatArray(t *testing.T) {
	row := map[string]any{
		"prober": "ike", "path-mtu": float64(1400), "ike-confirmed": float64(1400),
		"exchanges": float64(2),
	}
	if err := requireIKEMeasured(row, 1400); err == nil {
		t.Fatal("accepted a row with no caveats field")
	}
	row["caveats"] = []any{"marked IKE on UDP/4500 and bare ESP on protocol 50"}
	if err := requireIKEMeasured(row, 1400); err == nil {
		t.Fatal("accepted a measurement over a different path")
	}
	row["caveats"] = []any{}
	if err := requireIKEMeasured(row, 1400); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: mtu-negotiated-transform passes only when charon logs the second ESP
// proposal as selected AND ze's Child SA names the same transform.
// PREVENTS: the scenario reading "a tunnel came up" as "the second proposal came up".
func TestNegotiatedTransformCheckerRequiresBothViews(t *testing.T) {
	fake := negotiatedScriptedLab(swanSecondESPProposal+"NO_EXT_SEQ\n", zeSecondESPProposal)

	if err := checkMTUNegotiatedTransform(context.Background(), checkerFixture(fake)); err != nil {
		t.Fatalf("a tunnel both peers report under the second proposal was rejected: %v", err)
	}
}

// VALIDATES: ze naming the FIRST configured proposal while charon selected the second
// fails, which is the defect AC-15 of spec-path-mtu-diagnostic removes.
// PREVENTS: a one-sided proof passing while `show vpn ipsec` reports the
// configured transform rather than the negotiated one.
func TestNegotiatedTransformCheckerRejectsConfiguredTransform(t *testing.T) {
	fake := negotiatedScriptedLab(swanSecondESPProposal+"NO_EXT_SEQ\n", "aes256gcm")

	err := checkMTUNegotiatedTransform(context.Background(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), "aes256gcm") {
		t.Fatalf("the checker accepted ze reporting the configured transform: %v", err)
	}
}

// VALIDATES: charon selecting the first proposal fails before ze's answer is read.
// PREVENTS: a peer that accepted the first proposal passing as proof of narrowing.
func TestNegotiatedTransformCheckerRejectsFirstProposalAtThePeer(t *testing.T) {
	fake := negotiatedScriptedLab("selected proposal: ESP:AES_GCM_16_256/NO_EXT_SEQ\n", zeSecondESPProposal)

	err := checkMTUNegotiatedTransform(context.Background(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), swanSecondESPProposal) {
		t.Fatalf("the checker accepted a peer that selected the first proposal: %v", err)
	}
}

// VALIDATES: childESPEncryptionOf answers only when exactly one readable Child SA
// transform is there for the peer, and returns an error for every other answer.
// PREVENTS: an unreadable answer producing "", which compares unequal to every
// transform name and so reads as a verdict about the daemon.
func TestChildESPEncryptionOfRefusesEveryUnreadableAnswer(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		records []map[string]any
		want    string
		failure string
	}{
		{name: "one child", records: []map[string]any{{"peer-name": "swan", "child-sa": map[string]any{"esp-encryption": "aes128gcm"}}}, want: "aes128gcm"},
		{name: "no record", records: nil, failure: "no IKE SA for swan"},
		{name: "no child", records: []map[string]any{{"peer-name": "swan"}}, failure: "no child-sa"},
		{name: "no transform", records: []map[string]any{{"peer-name": "swan", "child-sa": map[string]any{}}}, failure: "no esp-encryption"},
		{name: "empty transform", records: []map[string]any{{"peer-name": "swan", "child-sa": map[string]any{"esp-encryption": ""}}}, failure: "empty esp-encryption"},
		{name: "two children disagree", records: []map[string]any{
			{"peer-name": "swan", "child-sa": map[string]any{"esp-encryption": "aes128gcm"}},
			{"peer-name": "swan", "child-sa": map[string]any{"esp-encryption": "aes256gcm"}},
		}, failure: "disagree"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			encryption, err := childESPEncryptionOf(testCase.records, swanConfigPeer)
			if testCase.failure == "" {
				if err != nil || encryption != testCase.want {
					t.Fatalf("got (%q, %v), want (%q, nil)", encryption, err, testCase.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), testCase.failure) {
				t.Fatalf("got (%q, %v), want an error naming %q", encryption, err, testCase.failure)
			}
		})
	}
}

// VALIDATES: responder-eap-tls13-unauthorized-client passes only when strongSwan
// logs the fatal bad_certificate alert on TLS 1.3, neither end installs an SA,
// and Ze logs the extracted client SAN refusal.
// PREVENTS: an absence-only failure or unrelated TLS failure passing as proof of
// RFC 5216 Section 5.3 client identity authorization.
func TestResponderEAPTLS13UnauthorizedClientCheckerDiscriminates(t *testing.T) {
	entry, ok := scenarioCheckers["responder-eap-tls13-unauthorized-client"]
	if !ok {
		t.Fatal("native integration registry does not execute responder-eap-tls13-unauthorized-client")
	}
	newLab := func(swanLog, zeLog, sas, zeXFRM string) *scenarioLab {
		fake := scriptedLab()
		fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: swanLog}
		fake.peerLogs[zePeer] = interoplab.LogResult{Available: true, Text: zeLog}
		fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, sas)
		fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "")
		fake.answer(zePeer, []string{"ip", "xfrm", "state"}, zeXFRM)
		return checkerFixture(fake)
	}

	goodSwan := "negotiated TLS 1.3\nsending TLS client certificate\nreceived fatal TLS alert 'bad certificate'\nEAP_TLS method failed\n"
	goodZe := "ike: EAP authentication failed error=\"eap-tls: client certificate identity \\\"swan-eap-client\\\" is not authorized by allowed-identities (RFC 5216 Section 5.3)\"\n"

	if err := entry.run(context.Background(), newLab(goodSwan, goodZe, "", "")); err != nil {
		t.Fatalf("proven unauthorized-client refusal rejected: %v", err)
	}
	if err := entry.run(context.Background(), newLab(goodSwan+"received protected success indication via TLS\n", goodZe, "", "")); err == nil {
		t.Fatal("checker accepted a run where strongSwan received protected success indication")
	}
	if err := entry.run(context.Background(), newLab(goodSwan, goodZe, "ze: ESTABLISHED\n", "")); err == nil {
		t.Fatal("checker accepted an established SA")
	}
	if err := entry.run(context.Background(), newLab(goodSwan, goodZe, "", "proto esp spi 0x1\n")); err == nil {
		t.Fatal("checker accepted an installed XFRM SA")
	}
	if err := entry.run(context.Background(), newLab(goodSwan, "ike: EAP authentication failed error=\"other\"\n", "", "")); err == nil {
		t.Fatal("checker accepted a Ze refusal that omitted the unauthorized SAN identity")
	}
}

// VALIDATES: eap-tls13-unauthorized-server passes only when strongSwan logs the
// fatal bad_certificate alert on TLS 1.3, neither end installs an SA, and Ze logs
// both the presented and expected Server-Id under RFC 2818 Section 3.1.
// PREVENTS: an absence-only failure or unrelated TLS failure passing as proof of
// RFC 5216 Section 5.3 / RFC 2818 Section 3.1 server identity verification.
func TestEAPTLS13UnauthorizedServerCheckerDiscriminates(t *testing.T) {
	entry, ok := scenarioCheckers["eap-tls13-unauthorized-server"]
	if !ok {
		t.Fatal("native integration registry does not execute eap-tls13-unauthorized-server")
	}
	newLab := func(swanLog, zeLog, sas, swanXFRM string) *scenarioLab {
		fake := scriptedLab()
		fake.peerLogs[swanPeer] = interoplab.LogResult{Available: true, Text: swanLog}
		fake.peerLogs[zePeer] = interoplab.LogResult{Available: true, Text: zeLog}
		fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, sas)
		fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, swanXFRM)
		fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "")
		return checkerFixture(fake)
	}

	goodSwan := "negotiated TLS 1.3\nsending TLS cert request\nreceived fatal TLS alert 'bad certificate'\nEAP method EAP_TLS failed for peer ze-test-client\n"
	goodZe := "ike: EAP failed error=\"eap-tls: server certificate identity \\\"172.28.0.3\\\" does not match expected server-identity \\\"other-server.example.com\\\" (RFC 5216 Section 5.3 / RFC 2818 Section 3.1)\"\n"

	if err := entry.run(context.Background(), newLab(goodSwan, goodZe, "", "")); err != nil {
		t.Fatalf("proven unauthorized-server refusal rejected: %v", err)
	}
	if err := entry.run(context.Background(), newLab(goodSwan+"EAP method EAP_TLS succeeded\n", goodZe, "", "")); err == nil {
		t.Fatal("checker accepted a run where strongSwan reported EAP_TLS succeeded")
	}
	if err := entry.run(context.Background(), newLab(goodSwan, goodZe, "ze: ESTABLISHED\n", "")); err == nil {
		t.Fatal("checker accepted an established SA")
	}
	if err := entry.run(context.Background(), newLab(goodSwan, goodZe, "", "proto esp spi 0x1\n")); err == nil {
		t.Fatal("checker accepted an installed XFRM SA")
	}
	if err := entry.run(context.Background(), newLab(goodSwan, "ike: EAP failed error=\"other\"\n", "", "")); err == nil {
		t.Fatal("checker accepted a Ze refusal that omitted expected/presented Server-Id")
	}
}
