package sysrib

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestShowRIBFinisherTreatsEmptyPrefixOrFamilyAsUnspecified checks that
// showRIBFinisher treats empty-string prefix and family values the same as
// null on both FinishDocument and FinishRows, leaving prefixes-total as null.
//
// VALIDATES: statedValue filters "" so a row carrying "prefix":"" or
// "family":"" makes prefixes-total null across FinishDocument and FinishRows
// (both named and positional rows), while valid non-empty rows still count.
// PREVENTS: removing the "" case from statedValue and counting empty JSON
// strings as distinct prefixes.
func TestShowRIBFinisherTreatsEmptyPrefixOrFamilyAsUnspecified(t *testing.T) {
	t.Parallel()

	const (
		validMapRow        = `{"prefix":"10.0.0.0/24","family":"ipv4/unicast","selected":true}`
		validPositionalRow = `["10.0.0.0/24","ipv4/unicast",true]`
	)

	fields := []string{columnPrefix, columnFamily, showRIBColumnSelected}
	finisher := showRIBFinisher{}

	for _, tc := range []struct {
		name               string
		mapRows            []string
		positionalRows     []string
		wantRoutesTotal    string
		wantPrefixesTotal  string
		wantRoutesSelected string
	}{
		{
			name:               "empty prefix",
			mapRows:            []string{validMapRow, `{"prefix":"","family":"ipv4/unicast","selected":false}`},
			positionalRows:     []string{validPositionalRow, `["","ipv4/unicast",false]`},
			wantRoutesTotal:    "2",
			wantPrefixesTotal:  "null",
			wantRoutesSelected: "1",
		},
		{
			name:               "empty family",
			mapRows:            []string{validMapRow, `{"prefix":"10.0.1.0/24","family":"","selected":true}`},
			positionalRows:     []string{validPositionalRow, `["10.0.1.0/24","",true]`},
			wantRoutesTotal:    "2",
			wantPrefixesTotal:  "null",
			wantRoutesSelected: "2",
		},
		{
			name:               "non-empty prefix and family",
			mapRows:            []string{validMapRow, `{"prefix":"10.0.1.0/24","family":"ipv4/unicast","selected":false}`},
			positionalRows:     []string{validPositionalRow, `["10.0.1.0/24","ipv4/unicast",false]`},
			wantRoutesTotal:    "2",
			wantPrefixesTotal:  "2",
			wantRoutesSelected: "1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			wantScalars := []rpc.EnvelopeScalar{
				{Key: ribrows.EnvelopeRoutesTotal, Value: json.RawMessage(tc.wantRoutesTotal)},
				{Key: ribrows.EnvelopePrefixesTotal, Value: json.RawMessage(tc.wantPrefixesTotal)},
				{Key: ribrows.EnvelopeRoutesSelected, Value: json.RawMessage(tc.wantRoutesSelected)},
			}

			doc := json.RawMessage(`{"routes":[` + strings.Join(tc.mapRows, ",") + `]}`)
			finished, changed := finisher.FinishDocument(doc)
			require.True(t, changed, "FinishDocument should append missing counters")

			var envelope map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(finished, &envelope))
			assert.Equal(t, tc.wantRoutesTotal, string(envelope[ribrows.EnvelopeRoutesTotal]))
			assert.Equal(t, tc.wantPrefixesTotal, string(envelope[ribrows.EnvelopePrefixesTotal]))
			assert.Equal(t, tc.wantRoutesSelected, string(envelope[ribrows.EnvelopeRoutesSelected]))

			mapFinisher, ok := finisher.FinishRows(ribrows.EnvelopeRoutes, nil)
			require.True(t, ok)
			for _, row := range tc.mapRows {
				mapFinisher.Row([]byte(row))
			}
			assert.Equal(t, wantScalars, mapFinisher.Scalars(nil))

			posFinisher, ok := finisher.FinishRows(ribrows.EnvelopeRoutes, fields)
			require.True(t, ok)
			for _, row := range tc.positionalRows {
				posFinisher.Row([]byte(row))
			}
			assert.Equal(t, wantScalars, posFinisher.Scalars(nil))
		})
	}
}
