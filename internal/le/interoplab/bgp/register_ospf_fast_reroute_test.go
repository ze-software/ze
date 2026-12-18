package bgp

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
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

// VALIDATES: in ospf-ti-lfa-frr, FRR runs TI-LFA and gives the devices of both
// declared links one OSPF cost, and Ze costs its primary device below its backup.
// Method: the statements of the committed frr.conf and the parsed ze.conf, on the
// devices the core derives from linkDeclarations.
// PREVENTS: FRR 10.7.1's ospfd aborting while the checker waits. It protects the
// cheaper of two parallel links, get_reverse_distance gives both links the cost of
// the first, and ospf_ti_lfa_find_q_node walks past the end of its path. The test
// guards the config and does not prove that ospfd survives.
func TestTILFAScenarioCostsFRRLinksAlike(t *testing.T) {
	directory := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", ospfTILFAScenario)
	text, err := os.ReadFile(filepath.Join(directory, frrConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	statements := frrStatements(string(text))
	if !slices.Contains(statements["router ospf"], "fast-reroute ti-lfa") {
		t.Fatalf("%s: FRR runs no TI-LFA, so Ze runs beside no other TI-LFA", frrConfigFile)
	}
	tree, err := readZeConfig(filepath.Join(directory, zeConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	interfaces := tree.GetContainerPath("ospf" + config.PathSep + "interfaces")
	if interfaces == nil {
		t.Fatalf("%s has no ospf interfaces", zeConfigFile)
	}
	zeInterfaces := interfaces.GetList("interface")

	frrCosts := make(map[string]int)
	for _, membership := range interoplab.LinkMemberships(linkDeclarations[ospfTILFAScenario], peerFRR, frrHostNumber) {
		for _, statement := range statements["interface "+membership.Device] {
			if cost, found := strings.CutPrefix(statement, "ip ospf cost "); found {
				frrCosts[membership.Link] = ospfCost(t, cost)
			}
		}
	}
	zeCosts := make(map[string]int)
	for _, membership := range interoplab.LinkMemberships(linkDeclarations[ospfTILFAScenario], "ze", zeHostNumber) {
		entry := zeInterfaces[membership.Device]
		if entry == nil {
			t.Fatalf("%s runs no OSPF on %s", zeConfigFile, membership.Device)
		}
		if cost, found := entry.Get("cost"); found {
			zeCosts[membership.Link] = ospfCost(t, cost)
		}
	}
	for _, link := range []string{ospfFastReroutePrimaryLink, ospfFastRerouteBackupLink} {
		if frrCosts[link] == 0 {
			t.Fatalf("%s sets no OSPF cost on the %s link", frrConfigFile, link)
		}
		if zeCosts[link] == 0 {
			t.Fatalf("%s sets no OSPF cost on the %s link", zeConfigFile, link)
		}
	}
	if frrCosts[ospfFastReroutePrimaryLink] != frrCosts[ospfFastRerouteBackupLink] {
		t.Errorf("%s costs the links %v, want one cost: FRR 10.7.1's ospfd aborts when it protects the cheaper of two parallel links",
			frrConfigFile, frrCosts)
	}
	if zeCosts[ospfFastReroutePrimaryLink] >= zeCosts[ospfFastRerouteBackupLink] {
		t.Errorf("%s costs the links %v, want the primary below the backup", zeConfigFile, zeCosts)
	}
}

// frrStatements answers the statements of an FRR config under the unindented line
// that opens their block, without comments.
func frrStatements(text string) map[string][]string {
	statements := make(map[string][]string)
	block := ""
	for line := range strings.Lines(text) {
		statement := strings.TrimSpace(line)
		if statement == "" {
			continue
		}
		if strings.HasPrefix(statement, "!") {
			continue
		}
		if !strings.HasPrefix(line, " ") {
			block = statement
			continue
		}
		statements[block] = append(statements[block], statement)
	}
	return statements
}

// ospfCost reads an OSPF interface cost, 1 to 65535, so 0 stays free to mean that
// a config sets none.
func ospfCost(t *testing.T, text string) int {
	t.Helper()
	cost, err := strconv.ParseUint(text, 10, 16)
	if err != nil {
		t.Fatalf("OSPF cost %q: %v", text, err)
	}
	if cost == 0 {
		t.Fatalf("OSPF cost %q is outside 1 to 65535", text)
	}
	return int(cost)
}
