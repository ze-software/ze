package l2tpauthradius

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/component/traffic"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

func buildVSAAttr(t *testing.T, vendorID uint32, vendorType uint8, value []byte) radius.Attr {
	t.Helper()
	encoded, err := radius.EncodeVSA(vendorID, vendorType, value)
	if err != nil {
		t.Fatal(err)
	}
	return radius.Attr{Type: radius.AttrVendorSpecific, Value: encoded}
}

// VALIDATES: AC-1 -- Cisco-AVPair "subscriber:sub-qos-policy-in=gold".
func TestExtractCiscoAVPairCoS(t *testing.T) {
	tests := []struct {
		name string
		avp  string
		want string
	}{
		{"policy-in", "subscriber:sub-qos-policy-in=gold", "gold"},
		{"policy-out", "subscriber:sub-qos-policy-out=silver", "silver"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkt := &radius.Packet{Attrs: []radius.Attr{
				buildVSAAttr(t, radius.VendorCisco, radius.CiscoAVPair, []byte(tt.avp)),
			}}
			got := extractVSACoSProfile(pkt)
			if got != tt.want {
				t.Errorf("extractVSACoSProfile = %q, want %q", got, tt.want)
			}
		})
	}
}

// VALIDATES: AC-11, AC-14 -- malformed/equals-in-value Cisco-AVPair.
func TestExtractCiscoAVPairMalformed(t *testing.T) {
	tests := []struct {
		name string
		avp  string
		want string
	}{
		{"no-equals", "subscriber:sub-qos-policy-in", ""},
		{"empty-value", "subscriber:sub-qos-policy-in=", ""},
		{"equals-in-value", "subscriber:sub-qos-policy-in=name=with=equals", "name=with=equals"},
		{"unrecognized-key", "ip:vrf-id=red", ""},
		{"random-string", "random-no-equals-at-all", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkt := &radius.Packet{Attrs: []radius.Attr{
				buildVSAAttr(t, radius.VendorCisco, radius.CiscoAVPair, []byte(tt.avp)),
			}}
			got := extractVSACoSProfile(pkt)
			if got != tt.want {
				t.Errorf("extractVSACoSProfile = %q, want %q", got, tt.want)
			}
		})
	}
}

// VALIDATES: AC-3, AC-4 -- Juniper ERX ingress/egress policy.
func TestExtractJuniperCoS(t *testing.T) {
	tests := []struct {
		name       string
		vendorType uint8
		value      string
		want       string
	}{
		{"ingress", radius.ERXIngressPolicyName, "residential", "residential"},
		{"egress", radius.ERXEgressPolicyName, "business", "business"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkt := &radius.Packet{Attrs: []radius.Attr{
				buildVSAAttr(t, radius.VendorJuniper, tt.vendorType, []byte(tt.value)),
			}}
			got := extractVSACoSProfile(pkt)
			if got != tt.want {
				t.Errorf("extractVSACoSProfile = %q, want %q", got, tt.want)
			}
		})
	}
}

// VALIDATES: AC-5 -- Nokia Alc-Subscriber-QoS-Override.
func TestExtractNokiaCoS(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		buildVSAAttr(t, radius.VendorNokia, radius.AlcSubscriberQoSOverride, []byte("premium")),
	}}
	got := extractVSACoSProfile(pkt)
	if got != "premium" {
		t.Errorf("extractVSACoSProfile = %q, want %q", got, "premium")
	}
}

// VALIDATES: AC-6 -- Huawei HW-Subscriber-QoS-Profile.
func TestExtractHuaweiCoS(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		buildVSAAttr(t, radius.VendorHuawei, radius.HWSubscriberQoSProfile, []byte("enterprise")),
	}}
	got := extractVSACoSProfile(pkt)
	if got != "enterprise" {
		t.Errorf("extractVSACoSProfile = %q, want %q", got, "enterprise")
	}
}

// VALIDATES: AC-7, AC-13 -- MikroTik rate extraction.
func TestExtractMikrotikRate(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		wantRate uint64
	}{
		{"rx-and-tx", "10M/5M", 10_000_000},
		{"rx-only", "10M", 10_000_000},
		{"kilo", "100k/50k", 100_000},
		{"giga", "1G/500M", 1_000_000_000},
		{"plain-bps", "10000000/5000000", 10_000_000},
		{"with-burst", "10M/5M 20M/10M 8M/4M 10/10", 10_000_000},
		{"empty", "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkt := &radius.Packet{Attrs: []radius.Attr{
				buildVSAAttr(t, radius.VendorMikrotik, radius.MikrotikRateLimit, []byte(tt.value)),
			}}
			got, _ := extractVSARates(pkt)
			if got != tt.wantRate {
				t.Errorf("extractVSARates = %d, want %d", got, tt.wantRate)
			}
		})
	}
}

// VALIDATES: AC-8 -- Ze "cos:" prefix wins over vendor VSA.
func TestZePrefixPriority(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		{Type: radius.AttrFilterID, Value: []byte("cos:gold")},
		buildVSAAttr(t, radius.VendorCisco, radius.CiscoAVPair, []byte("subscriber:sub-qos-policy-in=silver")),
	}}
	meta := extractAuthMetadata(pkt, "")
	if meta == nil {
		t.Fatal("expected metadata")
	}
	if meta.CoSProfile != "gold" {
		t.Errorf("CoSProfile = %q, want %q (Ze prefix should win)", meta.CoSProfile, "gold")
	}
}

// VALIDATES: AC-9 -- no vendor VSA, no "cos:" Filter-Id.
func TestNoVendorVSA(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		{Type: radius.AttrFilterID, Value: []byte("10mbit")},
	}}
	meta := extractAuthMetadata(pkt, "")
	if meta == nil {
		t.Fatal("expected metadata")
	}
	if meta.CoSProfile != "" {
		t.Errorf("CoSProfile = %q, want empty", meta.CoSProfile)
	}
	if meta.FilterID != "10mbit" {
		t.Errorf("FilterID = %q, want %q", meta.FilterID, "10mbit")
	}
}

// VALIDATES: AC-10 -- unknown vendor ID silently ignored.
func TestUnknownVendorIgnored(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		buildVSAAttr(t, 99999, 1, []byte("anything")),
	}}
	got := extractVSACoSProfile(pkt)
	if got != "" {
		t.Errorf("extractVSACoSProfile = %q, want empty for unknown vendor", got)
	}
}

// VALIDATES: AC-15 -- empty VSA value.
func TestEmptyVSAValue(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		buildVSAAttr(t, radius.VendorCisco, radius.CiscoAVPair, []byte{}),
	}}
	got := extractVSACoSProfile(pkt)
	if got != "" {
		t.Errorf("extractVSACoSProfile = %q, want empty for empty value", got)
	}
}

// VALIDATES: AC-1 -- vendor VSA wired into extractAuthMetadata.
func TestExtractAuthMetadataVendorCoS(t *testing.T) {
	tests := []struct {
		name     string
		vendorID uint32
		vtype    uint8
		value    string
		wantCoS  string
	}{
		{"cisco", radius.VendorCisco, radius.CiscoAVPair, "subscriber:sub-qos-policy-in=gold", "gold"},
		{"juniper", radius.VendorJuniper, radius.ERXIngressPolicyName, "residential", "residential"},
		{"nokia", radius.VendorNokia, radius.AlcSubscriberQoSOverride, "premium", "premium"},
		{"huawei", radius.VendorHuawei, radius.HWSubscriberQoSProfile, "enterprise", "enterprise"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkt := &radius.Packet{Attrs: []radius.Attr{
				buildVSAAttr(t, tt.vendorID, tt.vtype, []byte(tt.value)),
			}}
			meta := extractAuthMetadata(pkt, "")
			if meta == nil {
				t.Fatal("expected metadata")
			}
			if meta.CoSProfile != tt.wantCoS {
				t.Errorf("CoSProfile = %q, want %q", meta.CoSProfile, tt.wantCoS)
			}
		})
	}
}

// VALIDATES: AC-7 -- MikroTik rate wired into extractAuthMetadata.
//
// The expected value carries BOTH halves. It read "10000000bit" until
// 2026-09-06, which pinned the loss of the subscriber's upload rate: the
// MikroTik attribute says 10M down and 5M up, and the rewrite kept the first
// number only. Nothing enforced upload then, so the loss was invisible; the
// shaper now installs an ingress policer from this value.
func TestExtractAuthMetadataMikrotikRate(t *testing.T) {
	pkt := &radius.Packet{Attrs: []radius.Attr{
		buildVSAAttr(t, radius.VendorMikrotik, radius.MikrotikRateLimit, []byte("10M/5M")),
	}}
	meta := extractAuthMetadata(pkt, "")
	if meta == nil {
		t.Fatal("expected metadata")
	}
	if meta.FilterID != "10000000bit/5000000bit" {
		t.Errorf("FilterID = %q, want %q", meta.FilterID, "10000000bit/5000000bit")
	}
}

func TestParseMikrotikRate(t *testing.T) {
	tests := []struct {
		name         string
		value        string
		wantDownload uint64
		wantUpload   uint64
	}{
		{"rx-tx", "10M/5M", 10_000_000, 5_000_000},
		{"rx-only", "10M", 10_000_000, 10_000_000},
		{"kilo", "100k/50k", 100_000, 50_000},
		{"giga", "1G/500M", 1_000_000_000, 500_000_000},
		{"plain-bps", "10000000/5000000", 10_000_000, 5_000_000},
		{"with-burst-fields", "10M/5M 20M/10M", 10_000_000, 5_000_000},
		{"empty", "", 0, 0},
		{"zero", "0/0", 0, 0},
		{"bad-format", "notanumber", 0, 0},
		{"overflow-G", "18446744074G", 0, 0},
		{"overflow-M", "18446744073710M", 0, 0},
		{"max-valid", "1000G/500G", 1_000_000_000_000, 500_000_000_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dl, ul := parseMikrotikRate([]byte(tt.value))
			if dl != tt.wantDownload {
				t.Errorf("download = %d, want %d", dl, tt.wantDownload)
			}
			if ul != tt.wantUpload {
				t.Errorf("upload = %d, want %d", ul, tt.wantUpload)
			}
		})
	}
}

func TestParseCiscoAVPairCoS(t *testing.T) {
	tests := []struct {
		name   string
		avp    string
		want   string
		wantOK bool
	}{
		{"policy-in", "subscriber:sub-qos-policy-in=gold", "gold", true},
		{"policy-out", "subscriber:sub-qos-policy-out=silver", "silver", true},
		{"equals-in-value", "subscriber:sub-qos-policy-in=name=with=equals", "name=with=equals", true},
		{"empty-value", "subscriber:sub-qos-policy-in=", "", false},
		{"no-equals", "subscriber:sub-qos-policy-in", "", false},
		{"other-key", "ip:vrf-id=red", "", false},
		{"no-key-value", "plaintext", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseCiscoAVPairCoS([]byte(tt.avp))
			if ok != tt.wantOK {
				t.Errorf("ok = %v, want %v", ok, tt.wantOK)
			}
			if got != tt.want {
				t.Errorf("name = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMikrotikRateToFilterID(t *testing.T) {
	tests := []struct {
		download uint64
		upload   uint64
		want     string
	}{
		{0, 0, ""},
		{10_000_000, 10_000_000, "10000000bit"},
		{1_000_000_000, 0, "1000000000bit"},
		// An asymmetric pair keeps both halves, in the form the shaper reads.
		{20_000_000, 5_000_000, "20000000bit/5000000bit"},
	}
	for _, tt := range tests {
		got := mikrotikRateToFilterID(tt.download, tt.upload)
		if got != tt.want {
			t.Errorf("mikrotikRateToFilterID(%d, %d) = %q, want %q", tt.download, tt.upload, got, tt.want)
		}
	}
}

// TestAccessAcceptKeepsMikrotikUploadHalf checks the Access-Accept path. A
// MikroTik Rate-Limit of "10M/5M" is rewritten into the Filter-Id the shaper
// reads, and that rewrite must carry both directions: writing only the download
// rate loses the subscriber's upload limit before the shaper ever sees it.
func TestAccessAcceptKeepsMikrotikUploadHalf(t *testing.T) {
	encoded, err := radius.EncodeVSA(radius.VendorMikrotik, radius.MikrotikRateLimit, []byte("10M/5M"))
	if err != nil {
		t.Fatal(err)
	}
	pkt := &radius.Packet{
		Attrs: []radius.Attr{{Type: radius.AttrVendorSpecific, Value: encoded}},
	}
	meta := extractAuthMetadata(pkt, "")
	if meta == nil {
		t.Fatal("no metadata extracted from a packet carrying a MikroTik rate")
	}
	down, up, ok := traffic.ParseFilterIDRate(meta.FilterID)
	if !ok {
		t.Fatalf("the rewritten Filter-Id %q does not parse as a rate", meta.FilterID)
	}
	if down != 10_000_000 || up != 5_000_000 {
		t.Fatalf("Filter-Id %q parses as %d/%d, want 10000000/5000000", meta.FilterID, down, up)
	}
}

func wisprAttr(vsaType uint8, bps uint32) radius.Attr {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], bps)
	encoded, err := radius.EncodeVSA(radius.VendorWISPr, vsaType, buf[:])
	if err != nil {
		panic(err)
	}
	return radius.Attr{Type: radius.AttrVendorSpecific, Value: encoded}
}

func TestExtractAuthMetadataShaperPolicyAndWISPr(t *testing.T) {
	t.Run("shaper policy coexists with cos in multi-valued Filter-Id", func(t *testing.T) {
		pkt := &radius.Packet{
			Attrs: []radius.Attr{
				{Type: radius.AttrFilterID, Value: []byte("cos:gold")},
				{Type: radius.AttrFilterID, Value: []byte("shaper:broadband-100m")},
			},
		}
		meta := extractAuthMetadata(pkt, "")
		if meta == nil {
			t.Fatal("expected metadata")
		}
		if meta.CoSProfile != "gold" {
			t.Errorf("CoSProfile = %q, want gold", meta.CoSProfile)
		}
		if meta.ShaperPolicy != "broadband-100m" {
			t.Errorf("ShaperPolicy = %q, want broadband-100m", meta.ShaperPolicy)
		}
		if meta.RateRefusal != "" {
			t.Errorf("unexpected RateRefusal: %q", meta.RateRefusal)
		}
	})

	t.Run("WISPr both and one-sided rates", func(t *testing.T) {
		pktBoth := &radius.Packet{
			Attrs: []radius.Attr{
				wisprAttr(radius.WISPrBandwidthMaxDown, 50_000_000),
				wisprAttr(radius.WISPrBandwidthMaxUp, 10_000_000),
			},
		}
		metaBoth := extractAuthMetadata(pktBoth, "")
		if metaBoth == nil || metaBoth.DownloadRate != 50_000_000 || metaBoth.UploadRate != 10_000_000 || metaBoth.RateRefusal != "" {
			t.Fatalf("both WISPr meta = %+v", metaBoth)
		}

		pktDownOnly := &radius.Packet{Attrs: []radius.Attr{wisprAttr(radius.WISPrBandwidthMaxDown, 25_000_000)}}
		metaDown := extractAuthMetadata(pktDownOnly, "")
		if metaDown == nil || metaDown.DownloadRate != 25_000_000 || metaDown.UploadRate != 0 || metaDown.RateRefusal != "" {
			t.Fatalf("down-only WISPr meta = %+v", metaDown)
		}

		pktUpOnly := &radius.Packet{Attrs: []radius.Attr{wisprAttr(radius.WISPrBandwidthMaxUp, 4_000_000)}}
		metaUp := extractAuthMetadata(pktUpOnly, "")
		if metaUp == nil || metaUp.DownloadRate != 0 || metaUp.UploadRate != 4_000_000 || metaUp.RateRefusal != "" {
			t.Fatalf("up-only WISPr meta = %+v", metaUp)
		}
	})

	t.Run("malformed, duplicate, zero WISPr and shaper conflicts set RateRefusal", func(t *testing.T) {
		cases := []struct {
			name  string
			attrs []radius.Attr
		}{
			{"zero WISPr down", []radius.Attr{wisprAttr(radius.WISPrBandwidthMaxDown, 0)}},
			{"duplicate WISPr up", []radius.Attr{wisprAttr(radius.WISPrBandwidthMaxUp, 1_000_000), wisprAttr(radius.WISPrBandwidthMaxUp, 2_000_000)}},
			{"shaper + Filter-Id rate conflict", []radius.Attr{
				{Type: radius.AttrFilterID, Value: []byte("shaper:broadband")},
				{Type: radius.AttrFilterID, Value: []byte("rate:10mbit/5mbit")},
			}},
			{"shaper + WISPr conflict", []radius.Attr{
				{Type: radius.AttrFilterID, Value: []byte("shaper:broadband")},
				wisprAttr(radius.WISPrBandwidthMaxDown, 10_000_000),
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				meta := extractAuthMetadata(&radius.Packet{Attrs: tc.attrs}, "")
				if meta == nil || meta.RateRefusal == "" {
					t.Fatalf("expected RateRefusal, got %+v", meta)
				}
			})
		}
	})

	t.Run("CoA shaper policy, WISPr, and conflict refusals", func(t *testing.T) {
		coreshaper.Replace(map[string]coreshaper.Policy{
			"tbf-pol":     {Mode: coreshaper.ModeTBF, DownloadRate: 20_000_000, UploadRate: 4_000_000},
			"policer-pol": {Mode: coreshaper.ModePolicer, DownloadRate: 40_000_000, UploadRate: 8_000_000},
		})
		t.Cleanup(func() { coreshaper.Replace(nil) })

		change, cause := readCoAChange(&radius.Packet{
			Attrs: []radius.Attr{
				{Type: radius.AttrFilterID, Value: []byte("cos:silver")},
				{Type: radius.AttrFilterID, Value: []byte("shaper:policer-pol")},
			},
		})
		if cause != 0 || change.shaperPolicy != "policer-pol" || change.download != 40_000_000 || change.upload != 8_000_000 || change.cosProfile != "silver" {
			t.Fatalf("CoA shaper+cos change = %+v cause=%d", change, cause)
		}

		if _, cause := readCoAChange(&radius.Packet{Attrs: []radius.Attr{{Type: radius.AttrFilterID, Value: []byte("shaper:unknown")}}}); cause != radius.ErrorCauseInvalidAttributeValue {
			t.Fatalf("unknown policy CoA cause = %d, want 407", cause)
		}
		wisprChange, cause := readCoAChange(&radius.Packet{Attrs: []radius.Attr{wisprAttr(radius.WISPrBandwidthMaxUp, 6_000_000)}})
		if cause != 0 || !wisprChange.hasRate || wisprChange.download != 0 || wisprChange.upload != 6_000_000 {
			t.Fatalf("one-sided WISPr CoA = %+v cause=%d", wisprChange, cause)
		}
		if _, cause := readCoAChange(&radius.Packet{Attrs: []radius.Attr{
			{Type: radius.AttrFilterID, Value: []byte("shaper:policer-pol")},
			wisprAttr(radius.WISPrBandwidthMaxDown, 10_000_000),
		}}); cause != radius.ErrorCauseInvalidAttributeValue {
			t.Fatalf("conflicting shaper+WISPr CoA cause = %d, want 407", cause)
		}
		tbfChange, _ := readCoAChange(&radius.Packet{Attrs: []radius.Attr{{Type: radius.AttrFilterID, Value: []byte("shaper:tbf-pol")}}})
		if got := validateCoAShaperMode(&subscriber.Session{RateOwner: "request pppoe rate"}, &tbfChange); got != radius.ErrorCauseInvalidAttributeValue {
			t.Fatalf("VPP CoA with TBF policy cause = %d, want 407", got)
		}
		if got := validateCoAShaperMode(&subscriber.Session{RateOwner: "request l2tp shaper rate"}, &tbfChange); got != 0 {
			t.Fatalf("kernel CoA with TBF policy cause = %d, want 0", got)
		}
	})
}
