// Design: docs/functional-tests.md -- VPP stub route, FIB source, and neighbor tables.
// Related: cmd_vpp_stub.go -- dispatches route, lookup, FIB source, and neighbor RPCs.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/ip/ip.api,
// src/vnet/ip-neighbor/ip_neighbor.api, and src/vnet/fib/fib.api.

package vppstub

import (
	"fmt"
	"io"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_neighbor"
	"go.fd.io/govpp/binapi/ip_types"
)

const (
	vppStubRoutesMax     = 8192
	vppStubNeighborsMax  = 4096
	vppStubFibSourcesMax = 256
)

type vppStubRouteKey struct {
	tableID uint32
	af      ip_types.AddressFamily
	addr    [16]byte
	maskLen uint8
	src     uint8
}

type vppStubNeighborKey struct {
	swIfIndex interface_types.InterfaceIndex
	af        ip_types.AddressFamily
	addr      [16]byte
}

// vppStubRouteTable holds installed IP routes, FIB sources, and IP neighbors
// for the VPP stub. Its zero value is ready for use. Safe for concurrent use.
type vppStubRouteTable struct {
	mu         sync.Mutex
	routes     map[vppStubRouteKey]ip.IPRouteV2
	routeOrder []vppStubRouteKey
	sources    []fib.FibSource
	nextSrcID  uint8
	neighbors  map[vppStubNeighborKey]ip_neighbor.IPNeighbor
	nbrOrder   []vppStubNeighborKey
}

func makeVPPStubRouteKey(tableID uint32, pfx ip_types.Prefix, src uint8) vppStubRouteKey {
	key := vppStubRouteKey{
		tableID: tableID,
		af:      pfx.Address.Af,
		maskLen: pfx.Len,
		src:     src,
	}
	if pfx.Address.Af == ip_types.ADDRESS_IP6 {
		key.addr = pfx.Address.Un.GetIP6()
		return key
	}
	v4 := pfx.Address.Un.GetIP4()
	copy(key.addr[:4], v4[:])
	return key
}

func makeVPPStubNeighborKey(swIfIndex interface_types.InterfaceIndex, addr ip_types.Address) vppStubNeighborKey {
	key := vppStubNeighborKey{
		swIfIndex: swIfIndex,
		af:        addr.Af,
	}
	if addr.Af == ip_types.ADDRESS_IP6 {
		key.addr = addr.Un.GetIP6()
		return key
	}
	v4 := addr.Un.GetIP4()
	copy(key.addr[:4], v4[:])
	return key
}

func (table *vppStubRouteTable) addFibSource(body []byte) (map[string]any, []byte, error) {
	var request fib.FibSourceAdd
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short fib_source_add body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	srcName := strings.TrimRight(request.Src.Name, "\x00")
	fields := map[string]any{
		"priority":       request.Src.Priority,
		vppStubFieldName: srcName,
	}

	table.mu.Lock()
	defer table.mu.Unlock()

	var assigned uint8
	found := false
	for _, existing := range table.sources {
		if strings.TrimRight(existing.Name, "\x00") == srcName {
			assigned = existing.ID
			found = true
			break
		}
	}
	reply := fib.FibSourceAddReply{}
	if !found {
		if len(table.sources) >= vppStubFibSourcesMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
			fields[vppStubFieldID] = uint8(0)
			encoded, err := reply.Marshal(nil)
			return fields, encoded, err
		}
		if table.nextSrcID < vppStubFibSourceID {
			table.nextSrcID = vppStubFibSourceID
		}
		assigned = table.nextSrcID
		if table.nextSrcID < 255 {
			table.nextSrcID++
		}
		stored := fib.FibSource{
			Priority: request.Src.Priority,
			ID:       assigned,
			Name:     srcName,
		}
		table.sources = append(table.sources, stored)
	}
	reply.ID = assigned
	fields[vppStubFieldID] = assigned
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubRouteTable) mutateRouteV1(body []byte) (map[string]any, []byte, error) {
	if len(body) < ipRoutePathsV1 {
		return nil, nil, fmt.Errorf("short ip_route_add_del body: %d", len(body))
	}
	nPaths := int(body[28])
	if len(body)-ipRoutePathsV1 < nPaths*fibPathSize {
		return nil, nil, fmt.Errorf("short ip_route_add_del paths: need %d bytes, have %d", nPaths*fibPathSize, len(body)-ipRoutePathsV1)
	}
	var request ip.IPRouteAddDel
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	fields := decodeIPRoute(body, ipRoutePathsV1)
	routeV2 := ip.IPRouteV2{
		TableID:    request.Route.TableID,
		StatsIndex: request.Route.StatsIndex,
		Prefix:     request.Route.Prefix,
		NPaths:     request.Route.NPaths,
		Paths:      slices.Clone(request.Route.Paths),
	}
	retval := table.applyRoute(request.IsAdd, request.IsMultipath, routeV2)
	reply := ip.IPRouteAddDelReply{Retval: int32(retval)}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubRouteTable) mutateRouteV2(body []byte) (map[string]any, []byte, error) {
	if len(body) < ipRoutePathsV2 {
		return nil, nil, fmt.Errorf("short ip_route_add_del_v2 body: %d", len(body))
	}
	nPaths := int(body[28])
	if len(body)-ipRoutePathsV2 < nPaths*fibPathSize {
		return nil, nil, fmt.Errorf("short ip_route_add_del_v2 paths: need %d bytes, have %d", nPaths*fibPathSize, len(body)-ipRoutePathsV2)
	}
	var request ip.IPRouteAddDelV2
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	fields := decodeIPRoute(body, ipRoutePathsV2)
	fields["src"] = request.Route.Src
	request.Route.Paths = slices.Clone(request.Route.Paths)
	retval := table.applyRoute(request.IsAdd, request.IsMultipath, request.Route)
	reply := ip.IPRouteAddDelV2Reply{Retval: int32(retval)}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubRouteTable) applyRoute(isAdd, isMultipath bool, route ip.IPRouteV2) api.VPPApiError {
	key := makeVPPStubRouteKey(route.TableID, route.Prefix, route.Src)

	table.mu.Lock()
	defer table.mu.Unlock()
	if table.routes == nil {
		table.routes = make(map[vppStubRouteKey]ip.IPRouteV2)
	}
	if !isAdd {
		existing, exists := table.routes[key]
		// refuse-by-default: guards mutateRouteV1 -- deleting an absent route is idempotent in the stub.
		if !exists {
			return 0
		}
		if !isMultipath {
			delete(table.routes, key)
			table.routeOrder = slices.DeleteFunc(table.routeOrder, func(k vppStubRouteKey) bool { return k == key })
			return 0
		}
		remaining := removeMatchingPaths(existing.Paths, route.Paths)
		if len(remaining) == 0 {
			delete(table.routes, key)
			table.routeOrder = slices.DeleteFunc(table.routeOrder, func(k vppStubRouteKey) bool { return k == key })
			return 0
		}
		existing.Paths = remaining
		existing.NPaths = uint8(len(remaining)) //nolint:gosec // bounded by wire u8
		table.routes[key] = existing
		return 0
	}

	existing, exists := table.routes[key]
	if !exists {
		if len(table.routes) >= vppStubRoutesMax {
			return api.LIMIT_EXCEEDED
		}
		table.routeOrder = append(table.routeOrder, key)
		route.NPaths = uint8(len(route.Paths)) //nolint:gosec // bounded by wire u8
		table.routes[key] = route
		return 0
	}
	if !isMultipath {
		route.NPaths = uint8(len(route.Paths)) //nolint:gosec // bounded by wire u8
		table.routes[key] = route
		return 0
	}
	merged := mergeUniquePaths(existing.Paths, route.Paths)
	existing.Paths = merged
	existing.NPaths = uint8(len(merged)) //nolint:gosec // bounded by wire u8
	table.routes[key] = existing
	return 0
}

func removeMatchingPaths(existing, remove []fib_types.FibPath) []fib_types.FibPath {
	out := make([]fib_types.FibPath, 0, len(existing))
	for i := range existing {
		candidate := &existing[i]
		matched := false
		for j := range remove {
			target := &remove[j]
			if candidate.SwIfIndex == target.SwIfIndex &&
				candidate.Proto == target.Proto &&
				candidate.Nh.Address == target.Nh.Address &&
				candidate.TableID == target.TableID {
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, *candidate)
		}
	}
	return out
}

func mergeUniquePaths(existing, added []fib_types.FibPath) []fib_types.FibPath {
	out := slices.Clone(existing)
	for i := range added {
		candidate := &added[i]
		dup := false
		for j := range out {
			cur := &out[j]
			if cur.SwIfIndex == candidate.SwIfIndex &&
				cur.Proto == candidate.Proto &&
				cur.Nh.Address == candidate.Nh.Address &&
				cur.TableID == candidate.TableID {
				dup = true
				break
			}
		}
		if !dup && len(out) < 255 {
			out = append(out, *candidate)
		}
	}
	return out
}

func (table *vppStubRouteTable) lookupV2(body []byte) (map[string]any, []byte, error) {
	var request ip.IPRouteLookupV2
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short ip_route_lookup_v2 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	targetPfx, pfxValid := vppStubPrefixToNetip(request.Prefix)
	fields := map[string]any{
		vppStubFieldTableID: request.TableID,
		"exact":             request.Exact,
		vppStubFieldPrefix:  vppPrefixString(request.Prefix),
	}

	table.mu.Lock()
	var matched ip.IPRouteV2
	var found bool
	bestBits := -1
	for _, key := range table.routeOrder {
		route := table.routes[key]
		if route.TableID != request.TableID {
			continue
		}
		if route.Prefix.Address.Af != request.Prefix.Address.Af {
			continue
		}
		if request.Exact != 0 {
			if route.Prefix == request.Prefix {
				matched = route
				found = true
				break
			}
			continue
		}
		if !pfxValid {
			continue
		}
		candPfx, ok := vppStubPrefixToNetip(route.Prefix)
		if !ok {
			continue
		}
		if candPfx.Overlaps(targetPfx) && candPfx.Bits() <= targetPfx.Bits() {
			if candPfx.Bits() > bestBits {
				bestBits = candPfx.Bits()
				matched = route
				found = true
			}
		}
	}
	table.mu.Unlock()

	if found {
		matched.Paths = slices.Clone(matched.Paths)
		reply := ip.IPRouteLookupV2Reply{Retval: 0, Route: matched}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, err
	}

	fallbackFields, fallbackReply := decodeRouteLookup(body)
	maps.Copy(fields, fallbackFields)
	return fields, fallbackReply, nil
}

func vppPrefixString(pfx ip_types.Prefix) string {
	if netPfx, ok := vppStubPrefixToNetip(pfx); ok {
		return netPfx.String()
	}
	if pfx.Address.Af == ip_types.ADDRESS_IP6 {
		b := pfx.Address.Un.GetIP6()
		return vppAddress(byte(pfx.Address.Af), b[:]) + "/" + strconv.Itoa(int(pfx.Len))
	}
	b := pfx.Address.Un.GetIP4()
	return vppAddress(byte(pfx.Address.Af), b[:]) + "/" + strconv.Itoa(int(pfx.Len))
}

func vppStubPrefixToNetip(pfx ip_types.Prefix) (netip.Prefix, bool) {
	if pfx.Address.Af == ip_types.ADDRESS_IP6 {
		if pfx.Len > 128 {
			return netip.Prefix{}, false
		}
		return netip.PrefixFrom(netip.AddrFrom16(pfx.Address.Un.GetIP6()), int(pfx.Len)), true
	}
	if pfx.Len > 32 {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(netip.AddrFrom4(pfx.Address.Un.GetIP4()), int(pfx.Len)), true
}

func (table *vppStubRouteTable) mutateNeighbor(body []byte) (map[string]any, []byte, error) {
	var request ip_neighbor.IPNeighborAddDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short ip_neighbor_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	key := makeVPPStubNeighborKey(request.Neighbor.SwIfIndex, request.Neighbor.IPAddress)
	reply := ip_neighbor.IPNeighborAddDelReply{}

	table.mu.Lock()
	if table.neighbors == nil {
		table.neighbors = make(map[vppStubNeighborKey]ip_neighbor.IPNeighbor)
	}
	if request.IsAdd {
		reply.Retval = int32(table.addNeighborLocked(key, request.Neighbor))
	} else {
		reply.Retval = int32(table.delNeighborLocked(key))
	}
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldIsAdd:     request.IsAdd,
		vppStubFieldSwIfIndex: request.Neighbor.SwIfIndex,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubRouteTable) addNeighborLocked(key vppStubNeighborKey, nbr ip_neighbor.IPNeighbor) api.VPPApiError {
	if _, exists := table.neighbors[key]; exists {
		table.neighbors[key] = nbr
		return 0
	}
	if len(table.neighbors) >= vppStubNeighborsMax {
		return api.LIMIT_EXCEEDED
	}
	table.nbrOrder = append(table.nbrOrder, key)
	table.neighbors[key] = nbr
	return 0
}

func (table *vppStubRouteTable) delNeighborLocked(key vppStubNeighborKey) api.VPPApiError {
	if _, exists := table.neighbors[key]; !exists {
		return api.NO_SUCH_ENTRY
	}
	delete(table.neighbors, key)
	table.nbrOrder = slices.DeleteFunc(table.nbrOrder, func(k vppStubNeighborKey) bool { return k == key })
	return 0
}

func (state *vppStubState) serveRouteOrNeighborDump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "fib_source_dump":
		var request fib.FibSourceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short fib_source_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.routes.mu.Lock()
		sources := slices.Clone(state.routes.sources)
		state.routes.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(sources)}); err != nil {
			return err
		}
		for i := range sources {
			details := fib.FibSourceDetails{Src: sources[i]}
			if err := state.writeDumpReply(writer, "fib_source_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "ip_route_dump":
		var request ip.IPRouteDump
		if len(body) < request.Size() {
			return fmt.Errorf("short ip_route_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		rows := state.routes.snapshotV2(request.Table, 0)
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldTableID: request.Table.TableID, vppStubFieldIsIP6: request.Table.IsIP6, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := ip.IPRouteDetails{
				Route: ip.IPRoute{
					TableID:    rows[i].TableID,
					StatsIndex: rows[i].StatsIndex,
					Prefix:     rows[i].Prefix,
					NPaths:     rows[i].NPaths,
					Paths:      rows[i].Paths,
				},
			}
			if err := state.writeDumpReply(writer, "ip_route_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "ip_route_v2_dump":
		var request ip.IPRouteV2Dump
		if len(body) < request.Size() {
			return fmt.Errorf("short ip_route_v2_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		rows := state.routes.snapshotV2(request.Table, request.Src)
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldTableID: request.Table.TableID, vppStubFieldIsIP6: request.Table.IsIP6, "src": request.Src, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := ip.IPRouteV2Details{Route: rows[i]}
			if err := state.writeDumpReply(writer, "ip_route_v2_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "ip_neighbor_dump":
		var request ip_neighbor.IPNeighborDump
		if len(body) < request.Size() {
			return fmt.Errorf("short ip_neighbor_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		rows := state.routes.snapshotNeighbors(request.SwIfIndex, request.Af)
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, "af": request.Af, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := ip_neighbor.IPNeighborDetails{Neighbor: rows[i]}
			if err := state.writeDumpReply(writer, "ip_neighbor_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported stub route dump %q", name)
	}
}

func (table *vppStubRouteTable) snapshotV2(want ip.IPTable, src uint8) []ip.IPRouteV2 {
	table.mu.Lock()
	defer table.mu.Unlock()
	out := make([]ip.IPRouteV2, 0)
	for _, key := range table.routeOrder {
		route := table.routes[key]
		if route.TableID != want.TableID {
			continue
		}
		if (route.Prefix.Address.Af == ip_types.ADDRESS_IP6) != want.IsIP6 {
			continue
		}
		if src != 0 {
			if route.Src != src {
				continue
			}
		}
		cloned := route
		cloned.Paths = slices.Clone(route.Paths)
		out = append(out, cloned)
	}
	return out
}

func (table *vppStubRouteTable) snapshotNeighbors(
	swIfIndex interface_types.InterfaceIndex,
	af ip_types.AddressFamily,
) []ip_neighbor.IPNeighbor {
	table.mu.Lock()
	defer table.mu.Unlock()
	out := make([]ip_neighbor.IPNeighbor, 0)
	for _, key := range table.nbrOrder {
		nbr := table.neighbors[key]
		if swIfIndex != ^interface_types.InterfaceIndex(0) {
			if nbr.SwIfIndex != swIfIndex {
				continue
			}
		}
		if nbr.IPAddress.Af != af {
			continue
		}
		out = append(out, nbr)
	}
	return out
}
