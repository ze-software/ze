package fixture

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// VALIDATES: a body as long as the limit is answered whole, and one octet more is
// an error that names the limit and the URL.
// PREVENTS: a body cut in silence, so that a text past the cut reads as one that
// the server never served.
func TestHTTPGetBodyRefusesABodyPastItsLimit(t *testing.T) {
	const tail = "the last line"
	cases := []struct {
		name   string
		octets int
		passes bool
	}{
		{"as long as the limit", httpGetBodyOctetsMax, true},
		{"one octet longer", httpGetBodyOctetsMax + 1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			served := strings.Repeat("x", c.octets-len(tail)) + tail
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				io.WriteString(w, served) //nolint:errcheck // the client's read is the assertion
			}))
			defer server.Close()
			target := server.URL + "/metrics"
			body, err := httpGetBody(t.Context(), server.Client(), target)
			if !c.passes {
				wantSourceError(t, err, target)
				wantSourceError(t, err, strconv.Itoa(httpGetBodyOctetsMax)+" octets")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if body != served {
				t.Errorf("the body holds %d octets, want the %d served", len(body), len(served))
			}
		})
	}
}
