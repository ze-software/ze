// Design: docs/guide/bmp.md -- BMP sender, periodic Statistics Report
//
// Related: statistics.go -- setStatisticsTimeout, the producer the description states
// Related: sender_config.go -- behaviorOf, which makes a change of the leaf bounce the peers
//
// yang_test.go holds the help text of ze-bmp-conf.yang to the code that acts on
// the leaf it describes.

package bmp

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-69 of spec-doctor-coverage-7-bgp-plugins. The statistics-timeout
// description states what the sender does with the leaf: a non-zero value sends
// a periodic Statistics Report to the collectors, the default 0 sends none, and
// a change bounces the monitored peers.
// PREVENTS: the description that told the operator the leaf sends nothing and
// its timer is not implemented, while setStatisticsTimeout sent a report every
// interval (plan/journal/help-text-describes-superseded-behaviour.md, 2026-11-10).
//
// Each claim is matched on the words that carry its meaning, not on one
// sentence, so a rewording that keeps the claims passes. The values the claims
// rest on are read from the code: the default from the model and the Go
// constant, the stat type from statTypeDuplicateUpdates, and the bounce from
// behaviorOf.
func TestBMPStatisticsTimeoutDescription(t *testing.T) {
	leaf := yangLeafEntry(t, "ze-bgp-conf", "bgp", "bmp", "sender", "statistics-timeout")
	description := strings.ToLower(strings.Join(strings.Fields(leaf.Description), " "))
	words := strings.FieldsFunc(description, func(r rune) bool {
		return strings.ContainsRune(" ,.;:()", r)
	})

	off, ok := leaf.SingleDefaultValue()
	require.True(t, ok, "statistics-timeout must declare a default")
	require.Equal(t, statisticsTimeoutOff, off, "the YANG default and statisticsTimeoutOff disagree")

	// The leaf turns a periodic report on: the text names the report, who
	// receives it, and the statistic it carries.
	require.Contains(t, description, "statistics report",
		"the description must name the Statistics Report the leaf turns on")
	require.Contains(t, description, "collector",
		"the description must say the report goes to the collectors")
	require.Contains(t, description, "stat type "+strconv.Itoa(int(statTypeDuplicateUpdates)),
		"the description must name the stat type sendStatisticsReports carries")
	require.NotContains(t, description, "not implemented",
		"setStatisticsTimeout runs the periodic report, so the description must not call it unimplemented")

	// The default sends no report: the text names the default value and says
	// what it means.
	require.True(t, slices.Contains(words, off), "the description must name the default %s: %q", off, description)
	require.True(t, containsAny(description, "no report", "sends none", "disable", "stops"),
		"the description must say that %s sends no report: %q", off, description)

	// A change bounces the monitored peers, because behaviorOf compares the leaf.
	previous := defaultSenderConfig()
	current := defaultSenderConfig()
	current.StatisticsTimeout = "30"
	require.NotEqual(t, behaviorOf(previous), behaviorOf(current),
		"behaviorOf no longer compares statistics-timeout, so the bounce claim of the description is false")
	require.Contains(t, description, "peer down", "the description must name the bounce a change causes")
	require.Contains(t, description, "peer up", "the description must name the bounce a change causes")
}

// containsAny reports whether text holds at least one of the phrases.
func containsAny(text string, phrases ...string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}
