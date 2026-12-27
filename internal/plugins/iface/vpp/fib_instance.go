// Design: docs/features/interfaces.md -- VPP FIB readback across default and named network instances
// Overview: fib.go -- the FIB reads that ask here first

package ifacevpp

import (
	"fmt"
	"slices"

	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// resolveInstanceTables validates that every requested family's VPP table
// exists and returns the VPP table ID for instance.
// For the default instance, it maps to b.MainTableID() (fib.vpp.table-id,
// 0 by default). For a named instance, it validates that VPP holds its IPv4
// and/or IPv6 FIB tables before querying routes.
func (b *vppBackendImpl) resolveInstanceTables(instance networkinstance.Ref, families []bool, what string) (uint32, error) {
	tableID := b.MainTableID()
	if instance.IsDefault() {
		if tableID == 0 {
			return 0, nil
		}
		tables, err := b.ipTables()
		if err != nil {
			return 0, fmt.Errorf("check VPP FIB table %d for default network instance: %w", tableID, err)
		}
		for _, wantIP6 := range families {
			hasFamily := slices.ContainsFunc(tables, func(t ip.IPTable) bool {
				return t.TableID == tableID && t.IsIP6 == wantIP6
			})
			if !hasFamily {
				var problem, why textbuf.Buffer
				problem.Str("the VPP backend cannot read ").Str(what).Str(" of default network instance")
				why.Str("VPP has no ").Str(familyName(wantIP6)).Str(" FIB table ").Uint32(tableID).Str(" configured by fib vpp table-id")
				return 0, opererr.New(problem.String(), why.String(), "ze show network instance")
			}
		}
		return tableID, nil
	}
	tableID = instance.TableID()
	tables, err := b.ipTables()
	if err != nil {
		return 0, fmt.Errorf("check VPP FIB table %d for network instance %q: %w", tableID, instance.Name(), err)
	}
	for _, wantIP6 := range families {
		hasFamily := slices.ContainsFunc(tables, func(t ip.IPTable) bool {
			return t.TableID == tableID && t.IsIP6 == wantIP6
		})
		if !hasFamily {
			var problem, why, fix textbuf.Buffer
			problem.Str("the VPP backend cannot read ").Str(what).Str(" of network instance ").Quoted(instance.Name())
			why.Str("VPP has no ").Str(familyName(wantIP6)).Str(" FIB table ").Uint32(tableID).Str(" for that network instance")
			fix.Str("ze show network instance")
			return 0, opererr.New(problem.String(), why.String(), fix.String())
		}
	}
	return tableID, nil
}

func familyName(isIP6 bool) string {
	if isIP6 {
		return "IPv6"
	}
	return "IPv4"
}
