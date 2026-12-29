// Design: docs/guide/graceful-restart.md -- a statement written as a word
// RFC: standards/rfc/short/rfc4724.md
// Related: gr_capability.go -- grCapabilityFor, the one reader of these statements

package gr

import (
	"fmt"
	"maps"
)

// graceful-restart and short-lived are YANG presence containers, so the parser
// also takes `graceful-restart;` and `graceful-restart enable;`, and delivers
// the word in the place of the block. The four capability modes are
// capability-mode in ze-bgp-conf.yang. short-lived is a phase and no
// capability, so it takes no require and no refuse.
const (
	grWordFlag    = "true"
	grWordOff     = "false"
	grWordEnable  = "enable"
	grWordDisable = "disable"
	grWordRequire = "require"
	grWordRefuse  = "refuse"
)

// readGRStatements answers capMap with its graceful-restart and short-lived
// words replaced by what they mean: an empty block for a word that turns the
// statement on, and no statement for one that turns it off. A word with no
// meaning stays, so refusePeerGRFamilies can refuse it. capMap and the maps in it
// are not changed.
func readGRStatements(capMap map[string]any) map[string]any {
	statement, isWord := capMap[grConfigName].(string)
	if isWord {
		switch statement {
		case grWordFlag, grWordEnable, grWordRequire:
			return withStatement(capMap, grConfigName, map[string]any{})
		case grWordOff, grWordDisable, grWordRefuse:
			return withStatement(capMap, grConfigName, nil)
		}
		return capMap
	}
	block, isBlock := capMap[grConfigName].(map[string]any)
	if !isBlock {
		return capMap
	}
	switch block[grShortLivedNode] {
	case grWordFlag, grWordEnable:
		return withStatement(capMap, grConfigName, withStatement(block, grShortLivedNode, map[string]any{}))
	case grWordOff, grWordDisable:
		return withStatement(capMap, grConfigName, withStatement(block, grShortLivedNode, nil))
	}
	return capMap
}

// withStatement answers a copy of parent that holds block under name, or
// nothing there when block is nil.
func withStatement(parent map[string]any, name string, block map[string]any) map[string]any {
	changed := maps.Clone(parent)
	delete(changed, name)
	if block != nil {
		changed[name] = block
	}
	return changed
}

// refuseGRWord answers the error for a statement of a peer that is neither a
// block nor a word readGRStatements knows. words lists the words it takes.
func refuseGRWord(peerAddr, statement string, given any, words string) error {
	return fmt.Errorf("peer %s: %s \"%v\" is not a value Ze knows: write %s, or a block", peerAddr, statement, given, words)
}
