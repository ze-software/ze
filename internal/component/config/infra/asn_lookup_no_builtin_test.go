// Design: docs/architecture/resolve.md -- system asn-lookup zone schema length and parse refusal checks
// Related: internal/component/config/system/yang/ze-system-conf.yang -- system/asn-lookup/zone

package infra_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/system"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	"github.com/ze-software/ze/internal/component/resolve/cymru"
)

func domainOfLength(length int) string {
	var labels []string
	remaining := length
	for remaining > 0 {
		labelLen := min(remaining, 60)
		if remaining-labelLen == 1 {
			labelLen--
		}
		labels = append(labels, strings.Repeat("a", labelLen))
		remaining -= labelLen
		if remaining > 0 {
			remaining--
		}
	}
	return strings.Join(labels, ".")
}

// VALIDATES: spec-no-built-in-servers AC-22 and boundary table --
// system asn-lookup zone accepts 181 characters and refuses 0 and 182
// characters at parse time in both LoadConfig and LoadConfigForStart (not a
// closed leaf, so ze start leads to rescue or exit 1).
// PREVENTS: overlong or malformed AS lookup zones passing parse or being
// silently dropped as closed blocks.
func TestASNLookupZoneLength(t *testing.T) {
	useLinuxSchema(t)

	z181 := domainOfLength(cymru.MaxZoneLength)
	require.Len(t, z181, 181)
	z182 := domainOfLength(cymru.MaxZoneLength + 1)
	require.Len(t, z182, 182)

	t.Run("181 chars accepted by LoadConfig and LoadConfigForStart", func(t *testing.T) {
		raw := "system { asn-lookup { zone " + z181 + "; } }\n"
		res, err := config.LoadConfig(raw, "test.conf", nil)
		require.NoError(t, err)
		sc := system.ExtractSystemConfig(res.Tree)
		assert.Equal(t, z181, sc.ASNLookupZone)

		startRes, startErr := config.LoadConfigForStart(raw, "test.conf", nil)
		require.NoError(t, startErr)
		assert.Empty(t, startRes.ExcludedBlocks)
		assert.Equal(t, z181, system.ExtractSystemConfig(startRes.Tree).ASNLookupZone)
	})

	t.Run("182 chars refused at parse time in both LoadConfig and LoadConfigForStart", func(t *testing.T) {
		raw := "system { asn-lookup { zone " + z182 + "; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "zone")

		_, startErr := config.LoadConfigForStart(raw, "test.conf", nil)
		require.Error(t, startErr, "182-char zone must be refused at parse time, never treated as a closed block")
	})

	t.Run("0 chars refused at parse time in both LoadConfig and LoadConfigForStart", func(t *testing.T) {
		raw := "system { asn-lookup { zone \"\"; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.Error(t, err)

		_, startErr := config.LoadConfigForStart(raw, "test.conf", nil)
		require.Error(t, startErr, "empty zone must be refused at parse time")
	})

	t.Run("non-domain value refused at parse time", func(t *testing.T) {
		for _, bad := range []string{`"*.example.test"`, `"bad zone"`, `"bad/zone"`} {
			raw := "system { asn-lookup { zone " + bad + "; } }\n"
			_, err := config.LoadConfig(raw, "test.conf", nil)
			assert.Error(t, err, "LoadConfig should refuse %s", bad)

			_, startErr := config.LoadConfigForStart(raw, "test.conf", nil)
			assert.Error(t, startErr, "LoadConfigForStart should refuse %s", bad)
		}
	})
}
