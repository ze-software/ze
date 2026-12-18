// Both registered selectors spell a name of the imported package and read
// something else: a field of a local, and a constant of another module.
package shadow

import (
	"example.invalid/other"
	"github.com/ze-software/ze/codes"
)

var described = codes.First

func init() {
	codes := struct{ First string }{First: "doctor-local-first"}
	diagnostic.Register(diagnostic.CodeMeta{Code: codes.First})
	diagnostic.Register(diagnostic.CodeMeta{Code: other.Second})
}
