// Design: docs/architecture/l2tp/subscriber-session-model.md -- shared subscriber shaper policy registry tests

package shaper

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testParseRate(s string) (uint64, error) {
	for _, unit := range []struct {
		suffix string
		mult   uint64
	}{
		{"gbit", 1_000_000_000},
		{"mbit", 1_000_000},
		{"kbit", 1_000},
		{"bit", 1},
	} {
		if num, ok := strings.CutSuffix(s, unit.suffix); ok {
			n, err := strconv.ParseUint(num, 10, 64)
			if err != nil {
				return 0, err
			}
			return n * unit.mult, nil
		}
	}
	return 0, fmt.Errorf("invalid rate %q", s)
}

func clearPolicies() { Replace(nil) }

func TestModeParsingAndString(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    Mode
		wantOK  bool
		wantStr string
	}{
		{"tbf", ModeTBF, true, "tbf"},
		{"htb", ModeHTB, true, "htb"},
		{"policer", ModePolicer, true, "policer"},
		{"hfsc", ModeUnspecified, false, "unspecified"},
		{"", ModeUnspecified, false, "unspecified"},
	} {
		got, ok := ParseMode(tc.in)
		assert.Equal(t, tc.wantOK, ok, "in=%q", tc.in)
		assert.Equal(t, tc.want, got, "in=%q", tc.in)
		assert.Equal(t, tc.wantStr, got.String(), "in=%q", tc.in)
		assert.Equal(t, tc.wantOK, got.Valid(), "in=%q", tc.in)
	}
}

func TestRegistryReplaceLookupAll(t *testing.T) {
	t.Cleanup(clearPolicies)

	Replace(map[string]Policy{
		"a": {Mode: ModeTBF, DownloadRate: 10_000_000, UploadRate: 2_000_000},
		"b": {Mode: ModePolicer, DownloadRate: 50_000_000, UploadRate: 50_000_000},
	})
	got, ok := Lookup("a")
	require.True(t, ok)
	assert.Equal(t, ModeTBF, got.Mode)
	assert.Equal(t, uint64(10_000_000), got.DownloadRate)
	assert.Equal(t, uint64(2_000_000), got.UploadRate)

	all := All()
	assert.Len(t, all, 2)

	Replace(map[string]Policy{"c": {Mode: ModeHTB, DownloadRate: 20_000_000, UploadRate: 20_000_000}})
	_, ok = Lookup("a")
	assert.False(t, ok)
	_, ok = Lookup("c")
	assert.True(t, ok)
}

func TestParseFilterID(t *testing.T) {
	for _, tc := range []struct {
		in   string
		name string
		ok   bool
	}{
		{"shaper:residential", "residential", true},
		{"shaper:broadband-100m", "broadband-100m", true},
		{"shaper:", "", false},
		{"shaper:none", "", false},
		{"cos:residential", "", false},
		{"rate:10mbit/5mbit", "", false},
		{"", "", false},
	} {
		name, ok := ParseFilterID(tc.in)
		assert.Equal(t, tc.ok, ok, "in=%q", tc.in)
		assert.Equal(t, tc.name, name, "in=%q", tc.in)
	}
}

func TestParsePoliciesMap(t *testing.T) {
	t.Run("defaults mode to tbf and upload-rate to download-rate", func(t *testing.T) {
		set, err := ParsePoliciesMap(map[string]any{
			"shaper": map[string]any{
				"res": map[string]any{"download-rate": "10mbit"},
			},
		}, testParseRate)
		require.NoError(t, err)
		require.Contains(t, set, "res")
		assert.Equal(t, Policy{
			Mode:         ModeTBF,
			DownloadRate: 10_000_000,
			UploadRate:   10_000_000,
		}, set["res"])
	})

	t.Run("parses explicit mode and asymmetric upload-rate", func(t *testing.T) {
		set, err := ParsePoliciesMap(map[string]any{
			"shaper": map[string]any{
				"vpp-pol": map[string]any{
					"mode":          "policer",
					"download-rate": "100mbit",
					"upload-rate":   "25mbit",
				},
				"htb-pol": map[string]any{
					"mode":          "htb",
					"download-rate": "50mbit",
				},
			},
		}, testParseRate)
		require.NoError(t, err)
		assert.Equal(t, ModePolicer, set["vpp-pol"].Mode)
		assert.Equal(t, uint64(100_000_000), set["vpp-pol"].DownloadRate)
		assert.Equal(t, uint64(25_000_000), set["vpp-pol"].UploadRate)
		assert.Equal(t, ModeHTB, set["htb-pol"].Mode)
		assert.Equal(t, uint64(50_000_000), set["htb-pol"].UploadRate)
	})

	t.Run("refuses reserved none name", func(t *testing.T) {
		_, err := ParsePoliciesMap(map[string]any{
			"shaper": map[string]any{
				"none": map[string]any{"download-rate": "10mbit"},
			},
		}, testParseRate)
		require.Error(t, err)
		assert.ErrorContains(t, err, "reserved")
	})

	t.Run("refuses missing download-rate", func(t *testing.T) {
		_, err := ParsePoliciesMap(map[string]any{
			"shaper": map[string]any{
				"bad": map[string]any{"mode": "tbf"},
			},
		}, testParseRate)
		require.Error(t, err)
		assert.ErrorContains(t, err, "download-rate")
	})

	t.Run("refuses explicit zero upload-rate", func(t *testing.T) {
		_, err := ParsePoliciesMap(map[string]any{
			"shaper": map[string]any{
				"bad": map[string]any{"download-rate": "10mbit", "upload-rate": "0bit"},
			},
		}, testParseRate)
		require.Error(t, err)
		assert.ErrorContains(t, err, "upload-rate")
	})

	t.Run("refuses unknown mode", func(t *testing.T) {
		_, err := ParsePoliciesMap(map[string]any{
			"shaper": map[string]any{
				"bad": map[string]any{"mode": "hfsc", "download-rate": "10mbit"},
			},
		}, testParseRate)
		require.Error(t, err)
		assert.ErrorContains(t, err, "hfsc")
	})
}

func TestResolveReference(t *testing.T) {
	set := map[string]Policy{
		"default-tbf": {Mode: ModeTBF, DownloadRate: 10_000_000, UploadRate: 2_000_000},
		"fast-pol":    {Mode: ModePolicer, DownloadRate: 100_000_000, UploadRate: 50_000_000},
	}

	name, p, ok, err := ResolveReference(set, "default-tbf", "")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "default-tbf", name)
	assert.Equal(t, ModeTBF, p.Mode)

	name, p, ok, err = ResolveReference(set, "default-tbf", "fast-pol")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "fast-pol", name)
	assert.Equal(t, ModePolicer, p.Mode)

	name, _, ok, err = ResolveReference(set, "default-tbf", "none")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Empty(t, name)

	_, _, ok, err = ResolveReference(set, "", "")
	require.NoError(t, err)
	assert.False(t, ok)

	_, _, _, err = ResolveReference(set, "none", "")
	require.Error(t, err)

	_, _, _, err = ResolveReference(set, "missing", "")
	require.Error(t, err)
	assert.ErrorContains(t, err, "missing")
}
