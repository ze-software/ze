// Design: docs/architecture/firewall/README.md -- External address-group lowering and validation
// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Single-table external sets

package firewall

import (
	"math"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const externalSourceNode = "external"

// parseExternalPacketSet validates and parses an `external` presence container
// on a policy address-group into a policygroup.PacketSetSpec. Registered with
// policygroup.RegisterPacketSetSource from register.go init().
func parseExternalPacketSet(name string, group map[string]any) (policygroup.PacketSetSpec, error) {
	var tb textbuf.Buffer

	raw, ok := group[externalSourceNode]
	if !ok {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(policyGroupPath).Str(name).Str(" external container is missing").String(),
			"An external policy group requires family (ipv4 or ipv6).",
			tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" external { family ipv4; }").String(),
		)
	}
	extMap, ok := raw.(map[string]any)
	if !ok {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(policyGroupPath).Str(name).Str(" external block is incomplete").String(),
			"An external policy group requires family (ipv4 or ipv6) and optional interval, size, and timeout.",
			tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" external { family ipv4; }").String(),
		)
	}

	family, _ := extMap["family"].(string)
	if family != familyLabelIPv4 {
		if family != familyLabelIPv6 {
			return policygroup.PacketSetSpec{}, opererr.New(
				tb.Reset().Str(policyGroupPath).Str(name).Str(" external family ").Quoted(family).Str(" is invalid").String(),
				"An external policy group must declare family ipv4 or ipv6.",
				tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" external family ipv4").String(),
			)
		}
	}

	// YANG default for external interval is true when omitted.
	interval := true
	if rawInterval, present := extMap["interval"]; present && rawInterval != nil {
		parsed, ok := parseConfigBool(rawInterval)
		if !ok {
			return policygroup.PacketSetSpec{}, opererr.New(
				tb.Reset().Str(policyGroupPath).Str(name).Str(" external interval is not a valid boolean").String(),
				"external interval accepts true or false (default true).",
				tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" external interval true").String(),
			)
		}
		interval = parsed
	}

	sizeVal, err := parseExternalOptionalUint32(name, "size", extMap["size"], "65536")
	if err != nil {
		return policygroup.PacketSetSpec{}, err
	}
	timeoutVal, err := parseExternalOptionalUint32(name, "timeout", extMap["timeout"], "300")
	if err != nil {
		return policygroup.PacketSetSpec{}, err
	}

	return policygroup.PacketSetSpec{
		Name:     name,
		Source:   externalSourceNode,
		Family:   family,
		Size:     sizeVal,
		Timeout:  timeoutVal,
		Interval: interval,
		External: true,
	}, nil
}

func parseConfigBool(raw any) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return false, false
		}
		return parsed, true
	default:
		return false, false
	}
}

func parseExternalOptionalUint32(groupName, leaf string, raw any, example string) (uint32, error) {
	// refuse-by-default: guards parseExternalPacketSet -- size and timeout are optional uint32 leaves where 0 means unset.
	if raw == nil {
		return 0, nil
	}
	var parsed uint64
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		n, err := strconv.ParseUint(trimmed, 10, 32)
		if err != nil {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		parsed = n
	case int:
		if v < 0 {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		if uint64(v) > math.MaxUint32 {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		parsed = uint64(v)
	case int64:
		if v < 0 {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		if uint64(v) > math.MaxUint32 {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		parsed = uint64(v)
	case uint32:
		parsed = uint64(v)
	case uint64:
		if v > math.MaxUint32 {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		parsed = v
	case float64:
		if v < 0 {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		if math.Trunc(v) != v {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		if v > float64(math.MaxUint32) {
			return 0, externalUint32Error(groupName, leaf, example)
		}
		parsed = uint64(v)
	default:
		return 0, externalUint32Error(groupName, leaf, example)
	}
	return uint32(parsed), nil
}

func externalUint32Error(groupName, leaf, example string) error {
	var tb textbuf.Buffer
	problem := tb.Str(policyGroupPath).Str(groupName).Str(" external ").Str(leaf).Str(" is not a valid uint32").String()
	why := tb.Reset().Str("external ").Str(leaf).Str(" must be an unsigned 32-bit integer.").String()
	fix := tb.Reset().Str("set ").Str(policyGroupPath).Str(groupName).Str(" external ").Str(leaf).Byte(' ').Str(example).String()
	return opererr.New(problem, why, fix)
}

// buildExternalAddressGroupSet constructs the table-local external kernel Set
// for one external policy address-group specification.
func buildExternalAddressGroupSet(spec policygroup.PacketSetSpec) Set {
	setType := SetTypeIPv4
	if spec.Family == familyLabelIPv6 {
		setType = SetTypeIPv6
	}
	flags := SetFlagExternal
	if spec.Interval {
		flags |= SetFlagInterval
	}
	if spec.Timeout > 0 {
		flags |= SetFlagTimeout
	}
	return Set{
		Name:      GroupSetName(policygroup.KindAddress, spec.Family, spec.Name),
		Type:      setType,
		Flags:     flags,
		Size:      spec.Size,
		Timeout:   spec.Timeout,
		GroupName: spec.Name,
	}
}

// buildPacketSetAddressGroupSet constructs the table-local kernel Set for a
// packet-set address-group (dynamic or external).
func buildPacketSetAddressGroupSet(spec policygroup.PacketSetSpec) Set {
	if spec.External {
		return buildExternalAddressGroupSet(spec)
	}
	return BuildDynamicAddressGroupSet(spec)
}

// validateExternalSingleTable enforces Decision 14 across all firewall tables:
// each external policy address-group may be referenced by at most one firewall
// table.
func validateExternalSingleTable(tables []Table) error {
	type tableOwner struct {
		name   string
		family TableFamily
	}
	ownerByGroup := make(map[string]tableOwner)
	for i := range tables {
		tbl := &tables[i]
		bareTable := tbl.OperatorName()
		cur := tableOwner{name: bareTable, family: tbl.Family}
		seenInTable := make(map[string]struct{})
		for j := range tbl.Sets {
			s := &tbl.Sets[j]
			if s.Flags&SetFlagExternal == 0 {
				continue
			}
			if s.GroupName == "" {
				continue
			}
			if _, dup := seenInTable[s.GroupName]; dup {
				continue
			}
			seenInTable[s.GroupName] = struct{}{}
			first, seen := ownerByGroup[s.GroupName]
			if !seen {
				ownerByGroup[s.GroupName] = cur
				continue
			}
			if first == cur {
				continue
			}
			var tb textbuf.Buffer
			problem := tb.Str("external policy address-group ").Str(s.GroupName).
				Str(" is referenced by both firewall table ").Str(first.name).
				Str(" and firewall table ").Str(bareTable).String()
			why := "Linux nf_tables scopes every kernel set strictly to one table, so an external group can belong to at most one firewall table."
			fix := tb.Reset().Str("place the chains sharing @").Str(s.GroupName).
				Str(" in one inet firewall table, or define separate external policy address-groups for tables ").
				Str(first.name).Str(" and ").Str(bareTable).String()
			return opererr.New(problem, why, fix)
		}
	}
	return nil
}
