// VALIDATES: AC-12/R-11 (a backup-only change re-installs via routeEqual/
// DiffRoutes) and AC-15 (Backup.Class names the RFC 5286 protection class;
// `show rib ospf | fast-reroute` writes it, TestOSPFRibFastRerouteRows).
// PREVENTS: a stale backup after a topology change that did not move the primary.
package spf

import (
	"net/netip"
	"testing"
)

func TestBackupOnlyChangeReinstalls(t *testing.T) {
	pfx := netip.MustParsePrefix("192.0.2.0/24")
	base := RouteEntry{
		AreaID: testArea(), Prefix: pfx, Metric: 10, Type: RouteIntraArea, Origin: testRID(t, "2.2.2.2"),
		NextHops: []NextHop{{Addr: netip.MustParseAddr("10.0.0.2")}},
		Backups:  []Backup{{NextHop: netip.MustParseAddr("10.0.0.3"), Kind: BackupLFA, LinkProtect: true}},
	}
	changed := base
	changed.Backups = []Backup{{NextHop: netip.MustParseAddr("10.0.0.4"), Kind: BackupLFA, LinkProtect: true}}

	if routeEqual(base, changed) {
		t.Fatal("routeEqual ignored a backup-only change")
	}
	d := DiffRoutes(IndexByPrefix([]RouteEntry{base}), IndexByPrefix([]RouteEntry{changed}))
	if len(d.Changed) != 1 {
		t.Fatalf("backup-only change not in delta: %+v", d)
	}

	// A repair-label-only change (same backup next-hop) also re-installs.
	relabel := base
	relabel.Backups = []Backup{{NextHop: netip.MustParseAddr("10.0.0.3"), RepairLabels: []uint32{16010}, Kind: BackupTILFA, LinkProtect: true}}
	if routeEqual(base, relabel) {
		t.Fatal("routeEqual ignored a repair-label change")
	}
}

func TestRouteEntryBackupSnapshot(t *testing.T) {
	r := RouteEntry{
		AreaID: testArea(), Prefix: netip.MustParsePrefix("192.0.2.0/24"), Metric: 11, Type: RouteIntraArea, Origin: testRID(t, "2.2.2.2"),
		NextHops: []NextHop{{Addr: netip.MustParseAddr("10.0.12.2")}},
		Backups:  []Backup{{NextHop: netip.MustParseAddr("10.0.13.3"), RepairLabels: []uint32{16010, 24003}, NodeProtect: true, LinkProtect: true, Kind: BackupTILFA}},
	}
	b := r.Backups[0]
	if !b.Valid() || b.NextHop != netip.MustParseAddr("10.0.13.3") || b.Class() != "node+link" {
		t.Fatalf("backup = %+v, class %q", b, b.Class())
	}
	if len(b.RepairLabels) != 2 || b.RepairLabels[0] != 16010 || b.RepairLabels[1] != 24003 {
		t.Fatalf("repair labels = %+v", b.RepairLabels)
	}
	if (Backup{}).Class() != "" {
		t.Fatalf("an absent backup names a class: %q", (Backup{}).Class())
	}
}
