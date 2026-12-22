package authlimit

import (
	"net/http"
	"testing"
	"time"
)

// VALIDATES: the wait is written in whole seconds, rounded up and never zero.
// PREVENTS: a client told to retry while it is still refused.
func TestSetRefusalHeaders(t *testing.T) {
	for _, tc := range []struct {
		wait time.Duration
		want string
	}{
		{wait: time.Minute, want: "60"},
		{wait: 1500 * time.Millisecond, want: "2"},
		{wait: time.Millisecond, want: "1"},
		{wait: 0, want: "1"},
	} {
		header := http.Header{}
		SetRefusalHeaders(header, tc.wait)
		if got := header.Get("Retry-After"); got != tc.want {
			t.Errorf("Retry-After for %s = %q, want %q", tc.wait, got, tc.want)
		}
		if got := header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", got)
		}
	}
}
