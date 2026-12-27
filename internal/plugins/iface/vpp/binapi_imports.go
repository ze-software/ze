// Design: docs/research/vpp-deployment-reference.md -- anchor GoVPP pipe binapi across all OSes
// Related: pipe.go -- uses go.fd.io/govpp/binapi/pipe

package ifacevpp

import (
	// Anchor pipe binapi unconditionally so `go mod` / `vendor/` checks keep
	// the package across all OSes and build tag combinations.
	_ "go.fd.io/govpp/binapi/pipe"
)
