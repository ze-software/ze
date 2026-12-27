// Design: docs/architecture/core-design.md -- VPP net.core.rmem_max sysctl floor verification

package vpp

import (
	"math"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const sysctlKeyRmemMax = "net.core.rmem_max"

func rmemMaxFloorFix() string {
	return "set sysctl setting " + sysctlKeyRmemMax + " value " + strconv.Itoa(nlRxBufferSize)
}

// verifyVPPSysctlFloors is a config.CandidateVerifier that refuses a candidate
// configuration setting net.core.rmem_max below NLRxBufferSize() while managed
// VPP LCP is active.
func verifyVPPSysctlFloors(_, candidate map[string]any) error {
	// refuse-by-default: guards VPPManager.ensureSysctlFloor -- a nil candidate holds no configuration to check
	if candidate == nil {
		return nil
	}
	// refuse-by-default: guards VPPManager.ensureSysctlFloor -- inactive, external, or LCP-disabled VPP imposes no net.core.rmem_max floor
	if !vppLCPEnabledInCandidate(candidate) {
		return nil
	}
	rawVal, present := candidateSysctlSettingValue(candidate, sysctlKeyRmemMax)
	// refuse-by-default: guards VPPManager.ensureSysctlFloor -- absent or empty net.core.rmem_max lets VPP claim its floor via sysctl defaults
	if !present {
		return nil
	}
	parsed, ok := parseSysctlInt64(rawVal)
	// refuse-by-default: guards VPPManager.ensureSysctlFloor -- sysctl key validation owns malformed values; floor verification only rejects numeric settings below nlRxBufferSize
	if !ok {
		return nil
	}
	if parsed >= int64(nlRxBufferSize) {
		return nil
	}

	floorStr := strconv.Itoa(nlRxBufferSize)
	valStr := textbuf.StrInt("", parsed)
	return opererr.New(
		"sysctl "+sysctlKeyRmemMax+" "+valStr+" is below VPP minimum floor "+floorStr,
		"VPP linux-nl sets nl-rx-buffer-size to "+floorStr+" bytes while LCP is active; a lower "+sysctlKeyRmemMax+" clamps VPP's netlink receive socket (or remove the override with delete sysctl setting "+sysctlKeyRmemMax+")",
		rmemMaxFloorFix(),
	)
}

func vppLCPEnabledInCandidate(candidate map[string]any) bool {
	vppMap, ok := candidate[componentVPP].(map[string]any)
	if !ok {
		return false
	}
	enabled, ok := configvalue.Bool(vppMap["enabled"])
	if !ok {
		return false
	}
	if !enabled {
		return false
	}
	external, ok := configvalue.Bool(vppMap["external"])
	if ok && external {
		return false
	}
	lcpMap, hasLCP := vppMap["lcp"].(map[string]any)
	// refuse-by-default: guards verifyVPPSysctlFloors -- vpp.lcp.enabled defaults to true in YANG and ParseSettings when omitted
	if !hasLCP {
		return true
	}
	lcpEnabled, hasEnabled := configvalue.Bool(lcpMap["enabled"])
	// refuse-by-default: guards verifyVPPSysctlFloors -- vpp.lcp.enabled defaults to true in YANG and ParseSettings when omitted
	if !hasEnabled {
		return true
	}
	return lcpEnabled
}

func candidateSysctlSettingValue(candidate map[string]any, key string) (any, bool) {
	sysctlMap, ok := candidate["sysctl"].(map[string]any)
	if !ok {
		return nil, false
	}
	settingMap, ok := sysctlMap["setting"].(map[string]any)
	if !ok {
		return nil, false
	}
	entry, ok := settingMap[key].(map[string]any)
	if !ok {
		return nil, false
	}
	val, ok := entry["value"]
	if !ok {
		return nil, false
	}
	if val == nil {
		return nil, false
	}
	if s, isStr := val.(string); isStr && strings.TrimSpace(s) == "" {
		return nil, false
	}
	return val, true
}

func parseSysctlInt64(raw any) (int64, bool) {
	switch v := raw.(type) {
	case string:
		n, err := sysctlreg.ParseInteger(v)
		if err != nil {
			return 0, false
		}
		return n, true
	case int:
		return int64(v), true
	case int64:
		return v, true
	case uint64:
		if v > math.MaxInt64 {
			return math.MaxInt64, true
		}
		return int64(v), true
	case float64:
		if math.IsNaN(v) {
			return 0, false
		}
		if math.IsInf(v, 0) {
			return 0, false
		}
		if v != math.Trunc(v) {
			return 0, false
		}
		if v < math.MinInt64 {
			return 0, false
		}
		if v >= -float64(math.MinInt64) {
			return 0, false
		}
		return int64(v), true
	default:
		return 0, false
	}
}
