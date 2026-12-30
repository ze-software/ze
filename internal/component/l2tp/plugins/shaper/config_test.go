package l2tpshaper

import (
	"testing"

	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func testSectionPolicy(jsonBody string) sdk.ConfigSection {
	return sdk.ConfigSection{Root: configRootPolicyShaper, Data: jsonBody}
}

func testSectionL2TP(jsonBody string) sdk.ConfigSection {
	return sdk.ConfigSection{Root: configRootL2TP, Data: jsonBody}
}

func testSectionPPPoE(jsonBody string) sdk.ConfigSection {
	return sdk.ConfigSection{Root: configRootPPPoE, Data: jsonBody}
}

// VALIDATES: AC-8 -- TBF policy mode parsed from config.
func TestShaperConfigParsing_TBF(t *testing.T) {
	cfg, found, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"broadband":{"mode":"tbf","download-rate":"10mbit"}}}}`),
		testSectionL2TP(`{"l2tp":{"shaper":"broadband"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected shaper config to be found")
	}
	pol := cfg.Policies["broadband"]
	if pol.Mode != coreshaper.ModeTBF {
		t.Errorf("mode: got %v, want TBF", pol.Mode)
	}
	if pol.DownloadRate != 10_000_000 {
		t.Errorf("rate: got %d, want 10000000", pol.DownloadRate)
	}
}

// VALIDATES: AC-9 -- HTB policy mode parsed from config.
func TestShaperConfigParsing_HTB(t *testing.T) {
	cfg, found, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"premium":{"mode":"htb","download-rate":"100mbit","upload-rate":"50mbit"}}}}`),
		testSectionL2TP(`{"l2tp":{"shaper":"premium"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected shaper config to be found")
	}
	pol := cfg.Policies["premium"]
	if pol.Mode != coreshaper.ModeHTB {
		t.Errorf("mode: got %v, want HTB", pol.Mode)
	}
	if pol.DownloadRate != 100_000_000 {
		t.Errorf("download rate: got %d, want 100000000", pol.DownloadRate)
	}
	if pol.UploadRate != 50_000_000 {
		t.Errorf("upload rate: got %d, want 50000000", pol.UploadRate)
	}
}

func TestShaperConfigParsing_PolicerAndPPPoERefs(t *testing.T) {
	cfg, found, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"p1":{"mode":"policer","download-rate":"50mbit","upload-rate":"10mbit"},"p2":{"mode":"tbf","download-rate":"20mbit"}}}}`),
		testSectionL2TP(`{"l2tp":{"shaper":"p2"}}`),
		testSectionPPPoE(`{"pppoe":{"shaper":"p1","interface":{"eth0":{"shaper":"p2"},"eth1":{"shaper":"none"}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected found")
	}
	if cfg.Policies["p1"].Mode != coreshaper.ModePolicer {
		t.Errorf("p1 mode = %v, want policer", cfg.Policies["p1"].Mode)
	}
	if cfg.PPPoERef != "p1" {
		t.Errorf("PPPoERef = %q, want p1", cfg.PPPoERef)
	}
	if cfg.PPPoEIfaceRefs["eth0"] != "p2" || cfg.PPPoEIfaceRefs["eth1"] != coreshaper.NoneRef {
		t.Errorf("PPPoEIfaceRefs = %v", cfg.PPPoEIfaceRefs)
	}
}

// VALIDATES: AC-10 -- no shaper block means not found.
func TestShaperConfigParsing_NoBlock(t *testing.T) {
	_, found, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionL2TP(`{"pool":{"ipv4":{"start":"10.0.0.1"}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("expected shaper config to NOT be found")
	}
}

func TestShaperConfigParsing_EmptyData(t *testing.T) {
	_, found, err := parseShaperSections(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("expected not found for empty data")
	}
}

func TestShaperConfigValidation_ZeroRate(t *testing.T) {
	_, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"bad":{"mode":"tbf","download-rate":"0bit"}}}}`),
	})
	if err == nil {
		t.Fatal("expected error for zero download-rate")
	}
}

func TestShaperConfigValidation_BadQdisc(t *testing.T) {
	_, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"bad":{"mode":"fq_codel","download-rate":"10mbit"}}}}`),
	})
	if err == nil {
		t.Fatal("expected error for unsupported mode")
	}
}

func TestShaperConfigValidation_MissingRate(t *testing.T) {
	_, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"bad":{"mode":"tbf"}}}}`),
	})
	if err == nil {
		t.Fatal("expected error for missing download-rate")
	}
}

// VALIDATES: default mode is tbf when omitted.
func TestShaperConfigParsing_DefaultQdisc(t *testing.T) {
	cfg, found, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"broadband":{"download-rate":"5mbit"}}}}`),
		testSectionL2TP(`{"l2tp":{"shaper":"broadband"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected found")
	}
	if cfg.Policies["broadband"].Mode != coreshaper.ModeTBF {
		t.Errorf("default mode: got %v, want TBF", cfg.Policies["broadband"].Mode)
	}
}

func TestShaperConfigRefusesZeroUpload(t *testing.T) {
	_, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"bad":{"download-rate":"10mbit","upload-rate":"0bit"}}}}`),
	})
	if err == nil {
		t.Fatal("explicit zero upload rate was treated as an absent upload rate")
	}
}

func TestShaperConfigValidation_ReferencesAndNone(t *testing.T) {
	if _, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPolicy(`{"policy":{"shaper":{"none":{"download-rate":"10mbit"}}}}`),
	}); err == nil {
		t.Fatal("accepted reserved policy name none")
	}
	if _, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionL2TP(`{"l2tp":{"shaper":"missing"}}`),
	}); err == nil {
		t.Fatal("accepted unknown l2tp shaper reference")
	}
	if _, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionL2TP(`{"l2tp":{"shaper":"none"}}`),
	}); err == nil {
		t.Fatal("accepted l2tp shaper none")
	}
	if _, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPPPoE(`{"pppoe":{"shaper":"none"}}`),
	}); err == nil {
		t.Fatal("accepted pppoe shaper none")
	}
	if _, _, err := parseShaperSections(nil, []sdk.ConfigSection{
		testSectionPPPoE(`{"pppoe":{"interface":{"eth0":{"shaper":"missing"}}}}`),
	}); err == nil {
		t.Fatal("accepted unknown pppoe interface shaper reference")
	}
}
