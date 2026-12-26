// Design: docs/contributing/go-style/tool-rules.md -- tests for the wire allocation check
//
// VALIDATES: CheckAdded refuses a newly added make([]byte) that a
// []byte-returning function fills with wire data in a BGP message or route
// package, and names the WriteTo form as the fix.
// PREVENTS: a per-route or per-UPDATE encoder that allocates its own buffer,
// and false refusals of clones, cold code, untouched lines and marked fallbacks.
package gostyle

import (
	"strings"
	"testing"
)

const wireAllocRel = "internal/component/bgp/reactor/a.go"

func TestCheckAddedWireAllocation(t *testing.T) {
	t.Parallel()

	const (
		head   = "package reactor\n\n"
		framed = "func f(v []byte) []byte {\n\tout := make([]byte, 2+len(v))\n\tout[0] = 1\n\tcopy(out[2:], v)\n\treturn out\n}\n"
	)
	cases := []struct {
		name    string
		rel     string
		before  string
		after   string
		refused int
	}{
		{name: "octet written by index", after: framed, refused: 1},
		{
			name:    "integer put at an offset",
			after:   "func f(n uint32) []byte {\n\tout := make([]byte, 6)\n\tbinary.BigEndian.PutUint32(out[2:], n)\n\treturn out\n}\n",
			refused: 1,
		},
		{
			name:    "WriteTo into the new buffer",
			after:   "func (e T) Bytes() []byte {\n\tbuf := make([]byte, e.Len())\n\te.WriteTo(buf, 0)\n\treturn buf\n}\n",
			refused: 1,
		},
		{
			name:    "integer appended",
			after:   "func f(n uint16) ([]byte, error) {\n\tvar buf = make([]byte, 0, 8)\n\tbuf = binary.BigEndian.AppendUint16(buf, n)\n\treturn buf, nil\n}\n",
			refused: 1,
		},
		{
			name:    "octet appended",
			after:   "func f(n int) []byte {\n\tbuf := make([]byte, 0, 8)\n\tbuf = append(buf, byte(n))\n\treturn buf\n}\n",
			refused: 1,
		},
		{
			name:    "each branch that allocates is named",
			after:   "func f(long bool) []byte {\n\tvar a []byte\n\tif long {\n\t\ta = make([]byte, 4)\n\t\ta[0] = 1\n\t} else {\n\t\ta = make([]byte, 3)\n\t\ta[0] = 2\n\t}\n\treturn a\n}\n",
			refused: 2,
		},
		{name: "a plain clone passes", after: "func f(v []byte) []byte {\n\tout := make([]byte, len(v))\n\tcopy(out, v)\n\treturn out\n}\n"},
		{name: "a function that returns no bytes passes", after: "func f(s *S) {\n\tbuf := make([]byte, 4)\n\tbuf[0] = 1\n\ts.send(buf)\n}\n"},
		{name: "a write before the allocation passes", after: "func f(out []byte) []byte {\n\tout[0] = 1\n\tout = make([]byte, 4)\n\treturn out\n}\n"},
		{name: "a caller-owned buffer passes", after: "func f(buf []byte) []byte {\n\tbuf[0] = 1\n\treturn buf\n}\n"},
		{name: "an integer slice passes", after: "func f() []byte {\n\tids := make([]uint32, 4)\n\tids[0] = 1\n\treturn nil\n}\n"},
		{name: "another package passes", rel: "internal/component/web/a.go", after: framed},
		{name: "a package sharing the prefix passes", rel: "internal/component/bgp/reactorlab/a.go", after: framed},
		{name: "a subpackage is judged", rel: "internal/component/bgp/plugins/nlri/evpn/a.go", after: framed, refused: 1},
		{name: "a test file passes", rel: "internal/component/bgp/reactor/a_test.go", after: framed},
		{name: "an untouched line passes", before: head + framed, after: framed + "\nvar x int\n"},
		{
			name:  "a reason on the line passes",
			after: strings.Replace(framed, "len(v))\n\tout", "len(v)) // pool-fallback: above the largest pool class\n\tout", 1),
		},
		{
			name:  "a reason in the comment above passes",
			after: strings.Replace(framed, "\tout :=", "\t// pool-fallback: above the largest\n\t// pool class.\n\tout :=", 1),
		},
		{
			name:    "a marker with no reason is refused",
			after:   strings.Replace(framed, "len(v))\n\tout", "len(v)) // pool-fallback\n\tout", 1),
			refused: 1,
		},
		{
			name:    "a marker elsewhere in the function is refused",
			after:   strings.Replace(framed, "\treturn", "\t// pool-fallback: not beside the make\n\treturn", 1),
			refused: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rel := tc.rel
			if rel == "" {
				rel = wireAllocRel
			}
			hits := CheckAdded(rel, tc.before, head+tc.after, Options{})
			if len(hits) != tc.refused {
				t.Fatalf("got %d findings, want %d: %+v", len(hits), tc.refused, hits)
			}
			for _, hit := range hits {
				if hit.Severity != SeverityBlock {
					t.Errorf("severity = %v, want block", hit.Severity)
				}
				for _, want := range []string{"make([]byte)", "WriteTo(buf []byte, off int) int", "pool-fallback: "} {
					if !strings.Contains(hit.Err.Error(), want) {
						t.Errorf("finding %q does not name %q", hit.Err.Error(), want)
					}
				}
			}
		})
	}
}
