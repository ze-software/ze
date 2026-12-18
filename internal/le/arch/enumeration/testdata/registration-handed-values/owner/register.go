// Shaped after internal/component/bgp/reactor/doctor_codes.go, which registers
// two codes internal/core/bgp/configop declares.
package owner

import (
	"github.com/ze-software/ze/codes"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeFirst  = codes.First
	codeSecond = codes.Second
)

var registeredCodes = []diagnostic.CodeMeta{{Code: codeFirst}, {Code: codeSecond}}

func init() {
	for _, meta := range registeredCodes {
		diagnostic.Register(meta)
	}
}
