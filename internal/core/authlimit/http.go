// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter

package authlimit

import (
	"math"
	"net/http"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// SetRefusalHeaders writes the headers an HTTP 429 answer to a client over the
// limit carries. retryAfter is Refusal.RetryAfter. It is written in whole
// seconds, rounded up, so a client that waits that long is past the wait.
func SetRefusalHeaders(header http.Header, retryAfter time.Duration) {
	seconds := max(int64(math.Ceil(retryAfter.Seconds())), 1)
	// RFC 9110 Section 10.2.3: "The Retry-After field value can be either an HTTP-date or a number of seconds to delay after receiving the response."
	var wait textbuf.Buffer
	header.Set("Retry-After", wait.Int(seconds).String())
	// RFC 6585 Section 4: "Responses with the 429 status code MUST NOT be stored by a cache."
	header.Set("Cache-Control", "no-store")
}
