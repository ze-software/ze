package bgp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: every link ospf-lfa-frr and ospf-ti-lfa-frr declare reaches Ze and
// FRR on a device both daemons' configs run OSPF on, and neither config runs
// OSPF on eth0, the parent of both links.
// Method: the memberships the core derives from linkDeclarations, read against
// the committed ze.conf and frr.conf.
// PREVENTS: a config naming a device no link builds, which left Ze with one path
// and no backup to compute (evidence-nightly, 2026-12-18), and a primary whose
// cut takes the backup down with it.
func TestOSPFFastRerouteLinksCarryBothPaths(t *testing.T) {
	for _, scenario := range []string{ospfLFAScenario, ospfTILFAScenario} {
		t.Run(scenario, func(t *testing.T) {
			links := linkDeclarations[scenario]
			if len(links) != 2 {
				t.Fatalf("%s declares %d links, want a primary and a backup", scenario, len(links))
			}
			directory := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", scenario)
			for _, member := range []struct {
				peer      string
				host      uint8
				file      string
				statement string
			}{
				{"ze", zeHostNumber, zeConfigFile, "\t\tinterface DEVICE {\n"},
				{peerFRR, frrHostNumber, frrConfigFile, "interface DEVICE\n"},
			} {
				text, err := os.ReadFile(filepath.Join(directory, member.file))
				if err != nil {
					t.Fatal(err)
				}
				memberships := interoplab.LinkMemberships(links, member.peer, member.host)
				if len(memberships) != 2 {
					t.Fatalf("%s joins %d links, want 2", member.peer, len(memberships))
				}
				for _, membership := range memberships {
					if !strings.Contains(string(text), strings.ReplaceAll(member.statement, "DEVICE", membership.Device)) {
						t.Errorf("%s runs no OSPF on %s, the device of link %s", member.file, membership.Device, membership.Link)
					}
				}
				if strings.Contains(string(text), strings.ReplaceAll(member.statement, "DEVICE", containerInterface)) {
					t.Errorf("%s runs OSPF on %s, the parent of both links", member.file, containerInterface)
				}
			}
		})
	}
}
