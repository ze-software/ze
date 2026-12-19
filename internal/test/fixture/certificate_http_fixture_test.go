package fixture

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func certificateHTTPAnswer(t *testing.T, server http.Handler, method, target string) *http.Response {
	t.Helper()
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody))
	return recorder.Result()
}

// TestCertificateHTTP drives the handler both listeners of the certificate
// fetch test run.
//
// VALIDATES: a named file is served byte for byte, and every GET is logged, one
// for a file the server does not hold included.
// PREVENTS: a request to the refused address that leaves no line in its log,
// which is the one thing the test reads to say Ze never asked it.
func TestCertificateHTTP(t *testing.T) {
	var log strings.Builder
	body := []byte{0x30, 0x82, 0x00, 0x0a}
	server := &certificateHTTP{files: map[string][]byte{"/responder.der": body}, log: &log}

	answer := certificateHTTPAnswer(t, server, http.MethodGet, "/responder.der")
	defer answer.Body.Close() //nolint:errcheck // an in-memory answer
	got, err := io.ReadAll(answer.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, answer.StatusCode)
	assert.Equal(t, "application/pkix-cert", answer.Header.Get("Content-Type"))
	assert.Equal(t, body, got)

	absent := certificateHTTPAnswer(t, server, http.MethodGet, "/denied.der")
	defer absent.Body.Close() //nolint:errcheck // an in-memory answer
	assert.Equal(t, http.StatusNotFound, absent.StatusCode)

	posted := certificateHTTPAnswer(t, server, http.MethodPost, "/responder.der")
	defer posted.Body.Close() //nolint:errcheck // an in-memory answer
	assert.Equal(t, http.StatusNotImplemented, posted.StatusCode)

	assert.Equal(t, "GET /responder.der\nGET /denied.der\n", log.String())
	require.NoError(t, server.logFailure())
}

type certificateLogFull struct{}

var errCertificateLogFull = errors.New("the log is full")

func (certificateLogFull) Write([]byte) (int, error) { return 0, errCertificateLogFull }

// TestCertificateHTTPLogFailure covers a log that cannot be written.
//
// VALIDATES: the request is refused and the failure reaches the driver's error.
// PREVENTS: a lost line reading as a server nobody asked.
func TestCertificateHTTPLogFailure(t *testing.T) {
	server := &certificateHTTP{files: map[string][]byte{"/a": {1}}, log: certificateLogFull{}}
	answer := certificateHTTPAnswer(t, server, http.MethodGet, "/a")
	defer answer.Body.Close() //nolint:errcheck // an in-memory answer
	assert.Equal(t, http.StatusInternalServerError, answer.StatusCode)
	require.ErrorIs(t, server.logFailure(), errCertificateLogFull)

	require.ErrorContains(t, certificateHTTPDriver(t.Context(), []string{"127.0.0.1:0", "log"}), "usage: ipsec/certificate-http")
}
