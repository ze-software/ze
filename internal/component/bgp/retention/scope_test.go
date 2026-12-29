// Design: docs/guide/graceful-restart.md -- the settings that permit a retention
// Related: scope.go -- Setting, ScopesIn, Withdrawn
package retention

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var testSetting = Setting{Config: []string{"session", "keep", "family"}, StaleLevel: 2}

// TestScopesFollowTheConfiguredFamilies reads what a peer's configuration permits,
// and what a later one no longer does.
//
// VALIDATES: a scope holds the known families of the list. A setting with none is
// absent, so the two configurations compare equal. Withdrawn names only the families
// that left, and a new value on a family that stays withdraws nothing.
// PREVENTS: a retention ended by an edit that kept its family, and one that goes on
// after its family left the list.
// MUTATION: Withdrawn answers current whatever next holds.
func TestScopesFollowTheConfiguredFamilies(t *testing.T) {
	var settings settingSet
	require.NoError(t, settings.add(testSetting))
	peer := func(families map[string]any) map[string]any {
		return map[string]any{"session": map[string]any{"keep": map[string]any{"family": families}}}
	}
	entry := func(seconds string) map[string]any { return map[string]any{"stale-time": seconds} }

	both := settings.scopesIn(peer(map[string]any{"ipv6/unicast": entry("60"), "ipv4/unicast": entry("60"), "no/family": entry("60")}))
	require.Equal(t, []Scope{{Setting: "session keep", StaleLevel: 2,
		Families: []family.Family{family.IPv4Unicast, family.IPv6Unicast}}}, both)
	require.Nil(t, settings.scopesIn(peer(nil)))
	require.Nil(t, settings.scopesIn(map[string]any{"session": "text"}))

	one := settings.scopesIn(peer(map[string]any{"ipv4/unicast": entry("90")}))
	require.Equal(t, []Scope{{Setting: "session keep", StaleLevel: 2, Families: []family.Family{family.IPv6Unicast}}}, Withdrawn(both, one))
	require.Equal(t, both, Withdrawn(both, nil))
	require.Nil(t, Withdrawn(one, both))
	require.Nil(t, Withdrawn(both, both))
}

// TestSettingRegistrationRefusesABadSetting registers settings the engine could not
// use.
//
// VALIDATES: each is refused with its own error.
// PREVENTS: a level of 0, which would purge fresh routes, and two plugins that end
// each other's retention under one name.
func TestSettingRegistrationRefusesABadSetting(t *testing.T) {
	var settings settingSet
	require.ErrorIs(t, settings.add(Setting{Config: []string{"family"}, StaleLevel: 2}), errSettingPath)
	require.ErrorIs(t, settings.add(Setting{Config: testSetting.Config}), errSettingLevel)
	require.NoError(t, settings.add(testSetting))
	require.ErrorIs(t, settings.add(testSetting), errSettingDuplicate)
}

// TestRetentionWithdrawnCodec carries the end of one setting's retention.
//
// VALIDATES: the setting and its families survive the envelope, and an event for the
// whole retention names neither.
// PREVENTS: an event with a setting and no family, or families and no setting, read
// as the end of the whole retention.
func TestRetentionWithdrawnCodec(t *testing.T) {
	scope := Scope{Setting: "session keep", StaleLevel: 2, Families: []family.Family{family.IPv4Unicast}}
	payload, err := EncodeWithdrawn(1701, "192.0.2.50", scope)
	require.NoError(t, err)
	require.JSONEq(t, `{"peer-owner":"1701","peer-address":"192.0.2.50","setting":"session keep","families":["ipv4/unicast"]}`, payload)
	ended, err := DecodeEnded(rpc.EventEnvelope{Payload: json.RawMessage(payload)})
	require.NoError(t, err)
	require.Equal(t, "session keep", ended.Setting())
	require.Equal(t, scope.Families, ended.Families())

	whole, err := EncodeEnded(1701, "192.0.2.50")
	require.NoError(t, err)
	ended, err = DecodeEnded(rpc.EventEnvelope{Payload: json.RawMessage(whole)})
	require.NoError(t, err)
	require.Empty(t, ended.Setting())
	require.Nil(t, ended.Families())

	_, err = EncodeWithdrawn(1701, "192.0.2.50", Scope{Families: scope.Families})
	require.ErrorIs(t, err, errEndedScope)
	_, err = EncodeWithdrawn(1701, "192.0.2.50", Scope{Setting: "session keep"})
	require.ErrorIs(t, err, errEndedScope)
	for _, bad := range []string{
		`{"peer-owner":"1701","peer-address":"192.0.2.50","setting":"session keep"}`,
		`{"peer-owner":"1701","peer-address":"192.0.2.50","families":["ipv4/unicast"]}`,
		`{"peer-owner":"1701","peer-address":"192.0.2.50","setting":"session keep","families":["no/family"]}`,
	} {
		_, err := DecodeEnded(rpc.EventEnvelope{Payload: json.RawMessage(bad)})
		require.Error(t, err, bad)
	}
}
