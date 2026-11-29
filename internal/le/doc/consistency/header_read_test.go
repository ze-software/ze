// VALIDATES: ReadDesignHeader answers what DesignHeader answers for the whole
// text, and reads no further than the line that ends the header.
// PREVENTS: the derivation of a declared directory reading every tracked file
// under it whole to parse a header of a few lines: 3509 files for
// internal/component/bgp, each read to its end.
package docconsistency

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// errBeyondHeader is what headerThenFail answers to a read past what it holds.
var errBeyondHeader = errors.New("read past the header")

// headerThenFail serves text in one read, then fails every later read, so a
// reader that asks for more than text, the header and the line that ends it,
// gets an error.
type headerThenFail struct {
	text   string
	served bool
}

// Read serves the whole of text once, then refuses.
func (r *headerThenFail) Read(buffer []byte) (int, error) {
	if r.served {
		return 0, errBeyondHeader
	}
	r.served = true
	return copy(buffer, r.text), nil
}

// TestReadDesignHeaderStopsAtTheHeader is the bounded read. Method: a reader
// holding only a header and the package clause, which fails any read beyond
// them, answers the header's page with no error; reading on to the end of the
// file, as a whole-file read does, meets the failure.
func TestReadDesignHeaderStopsAtTheHeader(t *testing.T) {
	reader := &headerThenFail{text: "// Design: docs/a.md -- a\n\npackage x\n"}
	links, err := ReadDesignHeader(reader)
	if err != nil {
		t.Fatalf("ReadDesignHeader read past the package clause: %v", err)
	}
	want := []DesignLink{{Page: "docs/a.md", Topic: "a", Number: 1, Line: "// Design: docs/a.md -- a"}}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("ReadDesignHeader = %#v, want %#v", links, want)
	}
}

// TestReadDesignHeaderAnswersAsTheWholeText pins that the bounded read changes
// no answer. Method: each text, read through ReadDesignHeader, answers exactly
// what DesignHeader answers for the whole of it: a header with a body after
// it, a `// Design:` line below the package clause, a file of comments alone,
// one with no final newline, carriage returns, and an empty file.
func TestReadDesignHeaderAnswersAsTheWholeText(t *testing.T) {
	texts := map[string]string{
		"header then body":        "//go:build linux\n\n// Design: docs/a.md -- a\n// Design: docs/b.md, docs/c.md -- two\n\npackage x\n\nfunc f() {}\n",
		"a design line below":     "// Design: docs/a.md -- a\npackage x\n// Design: docs/late.md -- not the header\n",
		"comments alone":          "// Design: docs/a.md -- a\n//\n// Design: docs/b.md -- b\n",
		"no final newline":        "// Design: docs/a.md -- a",
		"carriage returns":        "// Design: docs/a.md -- a\r\n\r\npackage x\r\n",
		"an empty file":           "",
		"a yang module":           "// Design: docs/w.md -- w\n\nmodule w {\n}\n",
		"a statement at the head": "{\n  \"key\": \"// Design: docs/a.md -- a\"\n}\n",
	}
	for name, text := range texts {
		t.Run(name, func(t *testing.T) {
			links, err := ReadDesignHeader(strings.NewReader(text))
			if err != nil {
				t.Fatalf("ReadDesignHeader: %v", err)
			}
			if want := DesignHeader(text); !reflect.DeepEqual(links, want) {
				t.Errorf("ReadDesignHeader = %#v, want DesignHeader's %#v", links, want)
			}
		})
	}
}
