// Design: docs/labs/pppoe-interop.md -- unit checks for managed-VPP product observers and config sockets.
// Related: product_bundle.go -- start-record, show warnings and show policer parsers.
package testvpppppoe

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestParseProductVPPPID(t *testing.T) {
	pid, err := parseProductVPPPID("4217\n")
	if err != nil || pid != 4217 {
		t.Fatalf("parseProductVPPPID valid = (%d, %v), want (4217, nil)", pid, err)
	}
	for _, raw := range []string{"", "0\n", "-1\n", "not-a-pid\n", "4217\n4218\n"} {
		if got, err := parseProductVPPPID(raw); err == nil {
			t.Fatalf("parseProductVPPPID(%q) = %d, want error", raw, got)
		}
	}
}

func TestParseProductPolicerCIR(t *testing.T) {
	sample := "Name \"ze-pppoe/s7-17/rx\", type 1r2c, mode iso, color-aware false\r\n" +
		"  cir 5000 kbps, eir 0 kbps, cb 62500 bytes, eb 0 bytes\r\n" +
		"Name \"ze-pppoe/s7-17/tx\", type 1r2c, mode iso, color-aware false\r\n" +
		"  cir 10000 kbps, eir 0 kbps, cb 125000 bytes, eb 0 bytes\r\n"
	if got, ok := parseProductPolicerCIR(sample, "ze-pppoe/s7-17/rx"); !ok || got != 5000 {
		t.Fatalf("rx policer = (%d, %v), want (5000, true)", got, ok)
	}
	if got, ok := parseProductPolicerCIR(sample, "ze-pppoe/s7-17/tx"); !ok || got != 10000 {
		t.Fatalf("tx policer = (%d, %v), want (10000, true)", got, ok)
	}
	if got, ok := parseProductPolicerCIR(sample, "ze-pppoe/s9-1/rx"); ok {
		t.Fatalf("unexpected hit %d for absent policer", got)
	}

	vppSample := "Name \"ze-pppoe/s3-1/rx\" type 1r2c cir 5000 eir 0 cb 62500 eb 0\r\n" +
		"rate type kbps, round type down\r\n" +
		"-----------\r\n" +
		"Name \"ze-pppoe/s3-1/tx\" type 1r2c cir 10000 eir 0 cb 125000 eb 0\r\n"
	if got, ok := parseProductPolicerCIR(vppSample, "ze-pppoe/s3-1/rx"); !ok || got != 5000 {
		t.Fatalf("vpp rx policer = (%d, %v), want (5000, true)", got, ok)
	}
	if got, ok := parseProductPolicerCIR(vppSample, "ze-pppoe/s3-1/tx"); !ok || got != 10000 {
		t.Fatalf("vpp tx policer = (%d, %v), want (10000, true)", got, ok)
	}
	if got, ok := parseProductPolicerCIR(vppSample, "ze-pppoe/s3-2/rx"); ok {
		t.Fatalf("unexpected hit %d for absent vpp policer", got)
	}
}

func TestParseProductWarningsAndAcctSessionID(t *testing.T) {
	rows, err := parseProductWarnings(json.RawMessage(`{"warnings":[{"code":"doctor-pppoe-backend-lost","source":"pppoe-lifecycle"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !productHasWarningCode(rows, "doctor-pppoe-backend-lost") {
		t.Fatalf("expected warning code in %+v", rows)
	}
	if productHasWarningCode(rows, "doctor-pppoe-vpp-reconcile") {
		t.Fatalf("unexpected warning code matched in %+v", rows)
	}

	detail := "\tAcct-Status-Type = Start\n\tAcct-Session-Id = \"7-17-1\"\n\n\tAcct-Status-Type = Interim-Update\n\tAcct-Session-Id = \"other\"\n"
	if got := parseStartAcctSessionID(detail); got != "7-17-1" {
		t.Fatalf("parseStartAcctSessionID = %q, want %q", got, "7-17-1")
	}
}

func TestProductVPPDiagnosticsUseManagedSocket(t *testing.T) {
	for _, cmd := range productVPPDiagnostics {
		if !slices.Contains(cmd, productCLIPath) {
			t.Fatalf("diagnostic %v does not use managed socket %s", cmd, productCLIPath)
		}
	}
}
