// Design: docs/architecture/fleet-config.md -- shared unit-test helpers for managed hub tests.

package hub

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

type lockedWarnBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedWarnBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedWarnBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *lockedWarnBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

// failingWriteConn keeps Read open while failing every Write with writeErr,
// simulating a live connection whose reply cannot be delivered without closing
// the peer reader.
type failingWriteConn struct {
	net.Conn
	writeErr error
}

func (c *failingWriteConn) Write([]byte) (int, error) {
	return 0, c.writeErr
}

// reportIssuesByCode returns all report-bus error issues carrying code.
func reportIssuesByCode(code string) []report.Issue {
	all := report.Errors(0)
	var issues []report.Issue
	for i := range all {
		if all[i].Code == code {
			issues = append(issues, all[i])
		}
	}
	return issues
}

// exposition returns the sample and TYPE lines of reg whose metric name
// starts with prefix, as a scrape of the daemon's endpoint shows them.
func exposition(t *testing.T, reg *metrics.PrometheusRegistry, prefix string) []string {
	t.Helper()
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	var lines []string
	scanner := bufio.NewScanner(rec.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, prefix) || strings.HasPrefix(line, "# TYPE "+prefix) {
			lines = append(lines, line)
		}
	}
	require.NoError(t, scanner.Err())
	return lines
}
