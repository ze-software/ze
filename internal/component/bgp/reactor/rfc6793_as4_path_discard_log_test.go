// Design: docs/architecture/edge-cases/as4.md -- the RFC 6793 Section 4.2.3 receive procedure
// RFC: standards/rfc/short/rfc6793.md -- Section 6, AS4_PATH error handling
// Related: as4_ingest_collapse_test.go -- the receive fixture these cases enter through

package reactor

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// as4DiscardReceive sends an OLD speaker's UPDATE whose AS4_PATH holds as4Value
// through processMessage, and returns the AS_PATH dispatched and what was logged.
func as4DiscardReceive(t *testing.T, as4Value []byte) (asPath []byte, logged string) {
	t.Helper()
	var sink syncBuffer
	restore := swapSessionLogger(func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&sink, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	t.Cleanup(restore)

	s, _ := collapseRecvSession(t, collapseSettings(), false)
	collapseEstablish(t, s)
	attrs := collapseAttr(0x40, byte(attribute.AttrOrigin), []byte{0x00})
	attrs = append(attrs, collapseAttr(0x40, byte(attribute.AttrASPath),
		collapseASPathValue(2, collapseSourceAS, collapseASTrans))...)
	attrs = append(attrs, collapseAttr(0x40, byte(attribute.AttrNextHop), []byte{1, 1, 1, 1})...)
	attrs = append(attrs, collapseAttr(0xC0, byte(attribute.AttrAS4Path), as4Value)...)

	wu := collapseReceive(t, s, makeUpdateBody(nil, attrs, fwdTestNLRI))
	asPath, ok := collapseAttrValue(t, wu, attribute.AttrASPath)
	require.True(t, ok, "the UPDATE continues to be processed")
	return asPath, sink.String()
}

// TestRFC6793ConfedSegmentsInAS4PathAreLogged receives an AS4_PATH that leads
// with an AS_CONFED_SEQUENCE.
//
// VALIDATES: the confederation segment is left out, the rest of the AS4_PATH is
// used, and one line naming the peer and the attribute says so.
// PREVENTS: the segments going with nothing in the log.
//
// RFC requirement: RFC6793-6-7 positive -- an AS_CONFED_SEQUENCE received in an AS4_PATH from
// an OLD BGP speaker is logged when it is discarded.
func TestRFC6793ConfedSegmentsInAS4PathAreLogged(t *testing.T) {
	value := append([]byte{byte(attribute.ASConfedSequence), 1, 0, 0, 0xFD, 0xE9},
		collapseASPathValue(4, collapseSourceAS, collapseRealAS)...)
	asPath, logged := as4DiscardReceive(t, value)

	assert.Equal(t, collapseASPathValue(4, collapseSourceAS, collapseRealAS), asPath)
	assert.Contains(t, logged, "discarded the confederation segments of a received AS4 attribute")
	assert.Contains(t, logged, collapseSourceAddr)
	assert.Contains(t, logged, "AS4_PATH")
}

// TestRFC6793WellFormedAS4PathIsNotLogged is the control.
//
// VALIDATES: an AS4_PATH with no confederation segment is used in silence.
// PREVENTS: a discard line for every UPDATE that carries an AS4_PATH.
//
// RFC requirement: RFC6793-6-7 negative -- an AS4_PATH without confederation segments is not
// reported as a discard.
func TestRFC6793WellFormedAS4PathIsNotLogged(t *testing.T) {
	asPath, logged := as4DiscardReceive(t, collapseASPathValue(4, collapseSourceAS, collapseRealAS))
	assert.Equal(t, collapseASPathValue(4, collapseSourceAS, collapseRealAS), asPath)
	assert.NotContains(t, logged, "discarded the confederation segments")
	assert.NotContains(t, logged, "discarded a received AS4 attribute")
}

// TestRFC6793ZeroLengthAS4PathIsDiscardedAndLogged receives a present AS4_PATH
// of zero length.
//
// VALIDATES: RFC 6793 Section 6 calls a length "less than 6" malformed, so the
// attribute is discarded, the received AS_PATH is the AS path information, and
// one line reports it.
// PREVENTS: a zero-length AS4_PATH read as an absent one.
//
// RFC requirement: RFC6793-6-8 positive -- a zero-length AS4_PATH from an OLD BGP speaker is
// logged when it is discarded.
func TestRFC6793ZeroLengthAS4PathIsDiscardedAndLogged(t *testing.T) {
	asPath, logged := as4DiscardReceive(t, nil)
	assert.Equal(t, collapseASPathValue(4, collapseSourceAS, collapseASTrans), asPath)
	assert.Contains(t, logged, "discarded a received AS4 attribute")
	assert.Contains(t, logged, collapseSourceAddr)
	assert.Contains(t, logged, "AS4_PATH")
}
