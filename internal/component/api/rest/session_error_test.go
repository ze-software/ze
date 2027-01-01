// Design: docs/architecture/api/architecture.md -- REST API transport

package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestWriteSessionErrorKeepsTheRefusalFix proves a REST config session refusal
// that already ends with its own fix reaches the caller with that fix as its
// last line, and that a bare error still gains the session fix.
//
// VALIDATES: an operator error passes through writeSessionError with its HTTP status.
// PREVENTS: a second, generic fix appended after the one that corrects the value.
func TestWriteSessionErrorKeepsTheRefusalFix(t *testing.T) {
	decodeError := func(t *testing.T, w *httptest.ResponseRecorder) string {
		t.Helper()
		var resp api.ExecResult
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, api.StatusError, resp.Status)
		return resp.Error
	}

	validation := errors.New("commit validation: config validation failed:\n" +
		"  bgp peer peer1 session capability route-refresh: \"requre\" is not an accepted value (did you mean require?)\n" +
		"  route-refresh accepts only these values:\n" +
		"    enable   Advertise the capability; no enforcement\n" +
		"    disable  Do not advertise the capability; no enforcement\n" +
		"    require  Advertise the capability; refuse the session when the peer does not offer it\n" +
		"    refuse   Do not advertise the capability; refuse the session when the peer offers it\n" +
		"  fix: set bgp peer peer1 session capability route-refresh require")

	w := httptest.NewRecorder()
	writeSessionError(w, validation)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	msg := decodeError(t, w)
	assert.True(t, strings.HasSuffix(msg, "\nfix: set bgp peer peer1 session capability route-refresh require"), msg)
	assert.Contains(t, msg, "  route-refresh accepts only these values:\n    enable")
	assert.NotContains(t, msg, "ze show sessions")

	refusal := opererr.New(
		`ospf redistribute bogus: "bogus" is not an accepted value`,
		"source accepts only these values: connected static",
		"set ospf redistribute <connected|static> nssa-propagate true",
	)
	wrapped := fmt.Errorf("set: %w", refusal)
	w = httptest.NewRecorder()
	writeSessionError(w, wrapped)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, wrapped.Error(), decodeError(t, w), "a rendered operator error must pass through unchanged")

	forbidden := fmt.Errorf("%w\nthe session belongs to another user\nfix: ze show sessions", api.ErrSessionForbidden)
	w = httptest.NewRecorder()
	writeSessionError(w, forbidden)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, forbidden.Error(), decodeError(t, w))

	w = httptest.NewRecorder()
	writeSessionError(w, errors.New("session not found"))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	bare := decodeError(t, w)
	assert.True(t, strings.HasPrefix(bare, "session not found\n"), bare)
	require.True(t, strings.HasSuffix(bare, "fix: ze show sessions"), bare)
}
