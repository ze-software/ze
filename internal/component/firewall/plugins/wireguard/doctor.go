// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- WireGuard source-access doctor check
// Design: docs/architecture/doctor-and-health-checks.md -- readiness checks and diagnostic codes
// Related: table.go -- buildTablesFromTree produces the expected kernel table
// Related: register_doctor_codes.go -- diagnostic code metadata

package wireguard

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const doctorWireguardAccessMissingCode = "doctor-wireguard-access-missing"

var errNoFirewallBackend = errors.New("no firewall backend is loaded in this process")

// readKernelTables reads the ze-owned tables the kernel currently holds
// through the active firewall backend. It is a var so unit tests can stand in
// a kernel without root privileges.
var readKernelTables = func() ([]firewall.Table, error) {
	backend := firewall.GetBackend()
	if backend == nil {
		return nil, errNoFirewallBackend
	}
	return backend.ListTables()
}

func checkWireguardAccessTable(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards registry.DoctorCheckDef -- non-*Tree context is rejected by the doctor runner
	if !ok {
		return nil
	}
	// refuse-by-default: guards registry.DoctorCheckDef -- nil config tree has no configured WireGuard list
	if tree == nil {
		return nil
	}

	wantTables, err := expectedTablesForDoctor(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{wireguardAccessDiagnostic(
			textbuf.New().
				Str("firewall-wireguard: the WireGuard source access configuration could not be built (").
				Err(err).
				Str("), so the ").Str(tableName).Str(" table cannot be verified.").String(),
			"ze config validate",
		)}
	}
	if len(wantTables) == 0 {
		return nil
	}

	haveTables, err := readKernelTables()
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{wireguardAccessDiagnostic(
			textbuf.New().
				Str("firewall-wireguard: the kernel firewall tables could not be read (").
				Err(err).
				Str("), so whether the ").Str(tableName).Str(" table is installed is unknown.").String(),
			privilege.RestartRemedy(),
		)}
	}

	missing := missingFromKernel(&wantTables[0], haveTables)
	if len(missing) == 0 {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{wireguardAccessDiagnostic(
		textbuf.New().
			Str("firewall-wireguard: the kernel does not hold ").
			Join(missing, ", ").
			Str(" of table ").Str(tableName).
			Str(", so WireGuard source access filtering is not active as configured.").String(),
		privilege.RestartRemedy(),
	)}
}

func expectedTablesForDoctor(tree *config.Tree) ([]firewall.Table, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return buildTablesFromTree(tree)
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	return buildTablesFromTree(clone)
}

// missingFromKernel names every part of want that tables does not hold:
// the table itself, any chain, any term by name, and any set by name.
func missingFromKernel(want *firewall.Table, tables []firewall.Table) []string {
	var have *firewall.Table
	for i := range tables {
		if tables[i].Name == want.Name && tables[i].Family == want.Family {
			have = &tables[i]
			break
		}
	}
	if have == nil {
		return []string{"the whole table (" + want.Family.String() + " " + want.Name + ")"}
	}

	var missing []string
	for i := range want.Chains {
		chain := &want.Chains[i]
		haveTerms, found := chainTermNames(have, chain.Name)
		if !found {
			missing = append(missing, "chain "+chain.Name)
			continue
		}
		for j := range chain.Terms {
			term := &chain.Terms[j]
			if _, held := haveTerms[term.Name]; !held {
				missing = append(missing, "term "+term.Name+" in chain "+chain.Name)
			}
		}
	}
	for i := range want.Sets {
		set := &want.Sets[i]
		if !holdsSet(have, set.Name) {
			missing = append(missing, "set "+set.Name)
		}
	}
	return missing
}

func chainTermNames(table *firewall.Table, chainName string) (map[string]struct{}, bool) {
	for i := range table.Chains {
		if table.Chains[i].Name != chainName {
			continue
		}
		names := make(map[string]struct{}, len(table.Chains[i].Terms))
		for j := range table.Chains[i].Terms {
			names[table.Chains[i].Terms[j].Name] = struct{}{}
		}
		return names, true
	}
	return nil, false
}

func holdsSet(table *firewall.Table, setName string) bool {
	for i := range table.Sets {
		if table.Sets[i].Name == setName {
			return true
		}
	}
	return false
}

func wireguardAccessDiagnostic(message, fix string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     doctorWireguardAccessMissingCode,
		Severity: "warning",
		Message:  message,
		Fix:      fix,
	}
}
