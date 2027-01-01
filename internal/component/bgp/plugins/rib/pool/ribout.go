// Design: docs/architecture/pool-architecture.md -- the table of sent attribute blocks
// Related: sentblock.go -- how a block is stored and read

package pool

import "github.com/ze-software/ze/internal/component/bgp/attrtable"

// RibOut holds the attribute block of each sent UPDATE once, and the export
// input it came from. The same UPDATE sent to N peers is one value with N
// references.
var RibOut = attrtable.NewValues[sentBlock](tables, "rib-out")
