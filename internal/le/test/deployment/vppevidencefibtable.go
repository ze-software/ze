// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- one prefix in two route tables on a real VPP
// Overview: vppevidence.go -- the shared container and ordered scenario dispatch
// Related: vppevidencefib.go -- the FIB entry parser and the other fib-vpp scenarios
// Related: vppevidencescenarios.go -- vppExternalConfig and the scenario names
//
// fib-vrf-table runs Ze with `fib vpp table-id 7` and a plugin that installs one
// prefix in the main route table (254) and in route table 1001, through
// different next hops. The plugin is the route source because a static route of a
// named table goes to VPP through the static plugin's own backend, so it would
// prove nothing about fib-vpp.
//
// VALIDATES: spec-vrf-2-route-tables AC-9 on a real VPP. The main route is in VPP
// table 7 and the other in VPP table 1001, the prefix is not in VPP table 0, each
// next hop is looked up in the table the route names for it, and the withdrawal
// from table 1001 leaves table 7 as it was.
// PREVENTS: a writer that ignores the route's table (table 1001 never holds the
// prefix), one that ignores `fib vpp table-id` (the main route is in table 0 and
// table 7 stays empty), one that looks every next hop up in one table, and a
// withdrawal that removes the prefix from both tables.
package testdeployment

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// VPPTablesMain is the VPP table `fib vpp table-id` gives the main route
	// table. VPPTablesInstance is a route table of the network instance range,
	// which Ze keeps in the VPP table of the same number.
	VPPTablesMain     = 7
	VPPTablesInstance = 1001

	VPPTablesPrefix = "10.31.0.0/24"
	// VPPTablesCrossedPrefix is a route of table 1001 whose next hop is looked
	// up in the main table.
	VPPTablesCrossedPrefix       = "10.31.1.0/24"
	VPPTablesMainLoopAddress     = "10.31.98.254/24"
	VPPTablesMainNextHop         = "10.31.98.1"
	VPPTablesInstanceLoopAddress = "10.31.99.254/24"
	VPPTablesInstanceNextHop     = "10.31.99.1"

	vppFIBTableConfigFile = "fib-vrf-table.conf"
	// vppFIBTableStepDir holds the files that tell the plugin to go on. It is
	// private to the container, and it is the plugin's working directory,
	// because `le test fixture` refuses to run in the checkout root.
	vppFIBTableStepDir      = "/run/ze/fib-vrf-table-steps"
	vppFIBTableWithdrawFile = vppFIBTableStepDir + "/withdraw"
	vppFIBTableClearFile    = vppFIBTableStepDir + "/clear"
	vppFIBTableFixture      = "vpp/real-vpp-route-tables"
)

// vppFIBTableConfig answers a Ze configuration whose main table is VPP table
// VPPTablesMain and whose routes come from the fixture plugin. le is the path of
// the linux le inside the container, which runs that plugin.
func vppFIBTableConfig(le string) string {
	return vppFIBTableConfigWithPorts(le, "")
}

func vppFIBTableConfigWithPorts(le, portsCLI string) string {
	var tb textbuf.Buffer
	tb.Str("bus {\n    endpoint rib { internal rib; }\n    endpoint route-table {\n        external { run \"cd ").
		Str(vppFIBTableStepDir).Str(" && exec ").Str(le).Str(" test fixture ").Str(vppFIBTableFixture).
		Byte(' ').Int(VPPTablesInstance)
	for _, argument := range []string{
		VPPTablesPrefix, VPPTablesMainNextHop, VPPTablesInstanceNextHop, VPPTablesCrossedPrefix,
		vppFIBTableWithdrawFile, vppFIBTableClearFile,
	} {
		tb.Byte(' ').Str(argument)
	}
	return tb.Str("\"; }\n        encoding json;\n    }\n}\n").Str(vppManagedEvidenceConfig(portsCLI)).
		Str("interface {\n    backend vpp;\n}\nfib {\n    vpp { table-id ").Int(VPPTablesMain).Str("; }\n}\n").String()
}

// vppFIBTableQuery is the VPP command that shows what one table holds for prefix.
func vppFIBTableQuery(table int, prefix string) string {
	return vppCommand(vppShowIPFIBCommand, "table", strconv.Itoa(table), prefix)
}

// vppFIBTableIndex answers the FIB index VPP gave table, read from the header
// that `show ip fib table <n>` prints above the entries. It answers false unless
// the output is about that table and no other. An answer about another table, or
// an empty one, therefore never counts as "the prefix is absent".
func vppFIBTableIndex(output string, table int) (string, bool) {
	want := tbDetail("ipv4-VRF:", strconv.Itoa(table))
	index := ""
	for line := range strings.Lines(output) {
		name, rest, isHeader := strings.Cut(strings.TrimSpace(line), ", fib_index:")
		if !isHeader {
			continue
		}
		if name != want {
			return "", false
		}
		value, _, ended := strings.Cut(rest, ",")
		if !ended {
			return "", false
		}
		index = value
	}
	return index, index != ""
}

// vppFIBTableHolds reports whether output is about table and shows prefix under
// VPPFIBSourceName with hop as its one next hop, looked up in the FIB whose
// index is lookup.
func vppFIBTableHolds(output string, table int, prefix, hop, lookup string) bool {
	if _, ok := vppFIBTableIndex(output, table); !ok {
		return false
	}
	if !vppFIBHasSourceNextHops(output, prefix, []string{hop}) {
		return false
	}
	return strings.Contains(output, tbDetail("via ", hop, " in fib:", lookup, " "))
}

// vppFIBTableLacks reports whether output is about table and shows no entry for
// prefix, whatever source would have added it.
func vppFIBTableLacks(output string, table int, prefix string) bool {
	if _, ok := vppFIBTableIndex(output, table); !ok {
		return false
	}
	for line := range strings.Lines(output) {
		entry, _, isEntry := strings.Cut(line, " fib:")
		if !isEntry {
			continue
		}
		if entry == prefix {
			return false
		}
	}
	return true
}

// startTableStep creates the file the fixture plugin waits for.
func (v *VPP) startTableStep(container, file string) error {
	if output, ok := v.containerText(container, "touch", file); !ok {
		return errors.New(tbDetail("tell the route plugin to go on with ", file, ": ", output))
	}
	return nil
}

func (v *VPP) runFIBVRFTable(container, work string) (VPPScenarioReport, error) {
	v.cleanManagedVPPSockets(container)
	checks := make([]VPPCheck, 0, 6)
	const portsFile = "fib-vrf-ports.cli"
	portsCLI := vppMount + "/" + portsFile
	if err := os.WriteFile(filepath.Join(work, portsFile), []byte(
		"ip table add "+strconv.Itoa(VPPTablesMain)+"\n"+
			"ip6 table add "+strconv.Itoa(VPPTablesMain)+"\n"+
			"create loopback interface\n"+
			"set interface ip table loop0 "+strconv.Itoa(VPPTablesMain)+"\n"+
			"set interface state loop0 up\n"+
			"set interface ip address loop0 "+VPPTablesMainLoopAddress+"\n"+
			"ip table add "+strconv.Itoa(VPPTablesInstance)+"\n"+
			"ip6 table add "+strconv.Itoa(VPPTablesInstance)+"\n"+
			"create loopback interface\n"+
			"set interface ip table loop1 "+strconv.Itoa(VPPTablesInstance)+"\n"+
			"set interface state loop1 up\n"+
			"set interface ip address loop1 "+VPPTablesInstanceLoopAddress+"\n",
	), 0o600); err != nil {
		return VPPScenarioReport{}, err
	}
	if output, ok := v.containerText(container, "mkdir", "-p", vppFIBTableStepDir); !ok {
		return VPPScenarioReport{}, errors.New(tbDetail("create ", vppFIBTableStepDir, ": ", output))
	}
	le := tbDetail("/src/", filepath.ToSlash(vppLeRel(v.Goarch)))
	if err := v.writeConfig(work, vppFIBTableConfigFile, vppFIBTableConfigWithPorts(le, portsCLI)); err != nil {
		return VPPScenarioReport{}, err
	}
	daemon, seen, err := v.startEvidenceDaemon(container, vppFIBTableConfigFile, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(daemon, seen)

	mainQuery := vppFIBTableQuery(VPPTablesMain, VPPTablesPrefix)
	mainText, err := v.query(container, mainQuery)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	mainIndex, ok := vppFIBTableIndex(mainText, VPPTablesMain)
	if !ok {
		return VPPScenarioReport{}, errors.New(tbDetail("VPP does not show table ", strconv.Itoa(VPPTablesMain), ": ", mainText))
	}
	instanceQuery := vppFIBTableQuery(VPPTablesInstance, VPPTablesPrefix)
	instText, err := v.query(container, instanceQuery)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	instanceIndex, ok := vppFIBTableIndex(instText, VPPTablesInstance)
	if !ok {
		return VPPScenarioReport{}, errors.New(tbDetail("VPP does not show table ", strconv.Itoa(VPPTablesInstance), ": ", instText))
	}
	mainHolds := func(out string) bool {
		return vppFIBTableHolds(out, VPPTablesMain, VPPTablesPrefix, VPPTablesMainNextHop, mainIndex)
	}
	crossedQuery := vppFIBTableQuery(VPPTablesInstance, VPPTablesCrossedPrefix)
	crossedHolds := func(out string) bool {
		return vppFIBTableHolds(out, VPPTablesInstance, VPPTablesCrossedPrefix, VPPTablesMainNextHop, mainIndex)
	}

	for _, installed := range []struct {
		check, query, detail string
		holds                func(string) bool
	}{
		{
			"main-table-installed", mainQuery,
			tbDetail(VPPTablesPrefix, " via ", VPPTablesMainNextHop, " in VPP table 7, the one `fib vpp table-id` names"),
			mainHolds,
		},
		{
			"instance-table-installed", instanceQuery,
			tbDetail(VPPTablesPrefix, " via ", VPPTablesInstanceNextHop, " in VPP table 1001, looked up in that table"),
			func(out string) bool {
				return vppFIBTableHolds(out, VPPTablesInstance, VPPTablesPrefix, VPPTablesInstanceNextHop, instanceIndex)
			},
		},
		{
			"next-hop-table", crossedQuery,
			tbDetail(VPPTablesCrossedPrefix, " in VPP table 1001 via ", VPPTablesMainNextHop, " looked up in VPP table 7"),
			crossedHolds,
		},
	} {
		ok, text, err := v.awaitQuery(container, installed.query, true, v.vppApplyWait(), installed.holds)
		if err != nil {
			return VPPScenarioReport{}, err
		}
		// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
		if !ok {
			checks = append(checks, failVPPCheck(installed.check, tbDetail("real VPP does not hold ", installed.detail), text, seen))
			return finishVPPScenario(VPPScenarioFIBVRFTable, checks), nil
		}
		checks = append(checks, passVPPCheck(installed.check, tbDetail("real VPP holds ", installed.detail), tailLines(text)...))
	}

	text, err := v.query(container, vppFIBTableQuery(0, VPPTablesPrefix))
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !vppFIBTableLacks(text, 0, VPPTablesPrefix) {
		checks = append(checks, failVPPCheck("not-in-table-0",
			tbDetail("real VPP does not show that table 0 is without ", VPPTablesPrefix), text, seen))
		return finishVPPScenario(VPPScenarioFIBVRFTable, checks), nil
	}
	checks = append(checks, passVPPCheck("not-in-table-0", tbDetail("real VPP holds no ", VPPTablesPrefix, " in table 0")))

	if err := v.startTableStep(container, vppFIBTableWithdrawFile); err != nil {
		return VPPScenarioReport{}, err
	}
	ok, text, err = v.awaitQuery(container, instanceQuery, true, vppWithdrawWait, func(out string) bool {
		return vppFIBTableLacks(out, VPPTablesInstance, VPPTablesPrefix)
	})
	if err != nil {
		return VPPScenarioReport{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		checks = append(checks, failVPPCheck("instance-table-withdrawn",
			tbDetail("real VPP still holds ", VPPTablesPrefix, " in table 1001 after its withdrawal"), text, seen))
		return finishVPPScenario(VPPScenarioFIBVRFTable, checks), nil
	}
	// The other route of table 1001 is read too: the withdrawal names one prefix.
	for _, kept := range []struct {
		query string
		holds func(string) bool
	}{{mainQuery, mainHolds}, {crossedQuery, crossedHolds}} {
		text, err := v.query(container, kept.query)
		if err != nil {
			return VPPScenarioReport{}, err
		}
		if !kept.holds(text) {
			checks = append(checks, failVPPCheck("instance-table-withdrawn",
				tbDetail("the withdrawal of ", VPPTablesPrefix, " from table 1001 changed what `", kept.query, "` shows"), text, seen))
			return finishVPPScenario(VPPScenarioFIBVRFTable, checks), nil
		}
	}
	checks = append(checks, passVPPCheck("instance-table-withdrawn",
		tbDetail("real VPP withdrew ", VPPTablesPrefix, " from table 1001 and kept it in table 7 via ", VPPTablesMainNextHop)))

	// The last withdrawal also leaves no route of Ze for the scenarios that follow.
	if err := v.startTableStep(container, vppFIBTableClearFile); err != nil {
		return VPPScenarioReport{}, err
	}
	for _, cleared := range []struct {
		query, prefix string
		table         int
	}{{mainQuery, VPPTablesPrefix, VPPTablesMain}, {crossedQuery, VPPTablesCrossedPrefix, VPPTablesInstance}} {
		ok, text, err := v.awaitQuery(container, cleared.query, true, vppWithdrawWait, func(out string) bool {
			return vppFIBTableLacks(out, cleared.table, cleared.prefix)
		})
		if err != nil {
			return VPPScenarioReport{}, err
		}
		// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
		if !ok {
			checks = append(checks, failVPPCheck("withdrawn",
				tbDetail("real VPP still holds ", cleared.prefix, " after its withdrawal, as `", cleared.query, "` shows"), text, seen))
			return finishVPPScenario(VPPScenarioFIBVRFTable, checks), nil
		}
	}
	checks = append(checks, passVPPCheck("withdrawn",
		tbDetail("real VPP withdrew ", VPPTablesPrefix, " from table 7 and ", VPPTablesCrossedPrefix, " from table 1001")))
	return finishVPPScenario(VPPScenarioFIBVRFTable, checks), nil
}
