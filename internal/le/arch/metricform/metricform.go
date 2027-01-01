// Design: docs/plugin-development/metrics.md -- the one form of every metric of Ze ("Naming Policy")
// Detail: source.go -- finds the registrations and reads their names
// Detail: places.go -- the places whose names cannot be read
// Detail: report.go -- what the command answers
//
// Package archmetricform refuses a metric outside the one form of Ze. An owner
// declares a subject, and the shared code makes the names of the subject. So a
// call that registers a whole name is the old way. The names that still wait
// for their conversion are the rows of listPath, and that list only shrinks.
package archmetricform

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

const (
	// listPath is the list of old names: one row for each, tabs between the
	// columns, and a first line with the names of the columns.
	listPath = "docs/plugin-development/metric-names.tsv"
	// listHeader is the first column of that first line.
	listHeader = "old name"
	// childColumn is the position of the column that names the child spec that
	// converts the row.
	childColumn = 6

	placesPath = "internal/le/arch/metricform/places.go"

	declareSubject = `declare a subject, as "Naming Policy" in docs/plugin-development/metrics.md says`

	whyNoDeadEntry = "an entry that matches nothing would accept a later metric that nobody looked at"
)

// row is one old name of the list.
type row struct {
	line int
	// child is the number of the child spec that converts the name. 0 means
	// that the row has none, which the check refuses.
	child int
}

// judgeChange refuses what a commit adds outside the form: a registration
// whose name has no row, a new row, and a row whose registration the commit
// takes away. It compares the two sides of each package that the commit
// touches. A file that the commit does not carry reads the same on both, so
// the unfinished work of another session is not judged.
func judgeChange(change changecheck.Change) (string, error) {
	carried := map[string]bool{}
	var dirs []string
	for _, file := range slices.Concat(change.Paths, change.Removed) {
		carried[file] = true
		if judged(file) {
			dirs = append(dirs, path.Dir(file))
		}
	}
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)
	if len(dirs) == 0 && !carried[listPath] {
		return "", nil
	}

	// The list of another session can have uncommitted edits, so a commit that
	// does not carry the list leaves the one of its parent.
	oldRows, err := rowsOf(change.Before)
	if err != nil {
		return "", err
	}
	rows := oldRows
	if carried[listPath] {
		rows, err = rowsOf(change.After)
		if err != nil {
			return "", err
		}
	}
	before := tree{root: change.Root, carried: carried, read: change.Before, parent: true}
	old, err := before.within(dirs)
	if err != nil {
		return "", err
	}
	after := tree{root: change.Root, carried: carried, read: change.After}
	now, err := after.within(dirs)
	if err != nil {
		return "", err
	}

	findings := added(refusedNames(old, oldRows, shippedPlaces), refusedNames(now, rows, shippedPlaces))
	findings = append(findings, changedRows(oldRows, rows)...)
	gone, err := goneNames(after, dirs, registeredNames(old, oldRows, shippedPlaces), registeredNames(now, rows, shippedPlaces), rows)
	if err != nil {
		return "", err
	}
	findings = append(findings, gone...)
	findings.sort()
	return findings.Text(), nil
}

// added answers the findings of now that the parent does not have already.
func added(old, now Findings) Findings {
	return slices.DeleteFunc(now, func(one Finding) bool {
		return slices.ContainsFunc(old, func(held Finding) bool { return held.Name == one.Name })
	})
}

// goneNames answers each row whose name the commit takes out of the code. A
// name can have two registrations, such as ze_ospf_packets_sent_total of OSPF
// and OSPFv3. So the rest of the tree is read before a row is refused, and only
// then, because that costs a parse of the whole tree.
func goneNames(after tree, dirs []string, old, now map[string]registration, rows map[string]row) (Findings, error) {
	var names []string
	for name := range old {
		if _, kept := now[name]; kept {
			continue
		}
		if _, listed := rows[name]; listed {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	elsewhere, err := after.everywhere(dirs)
	if err != nil {
		return nil, err
	}
	registered := registeredNames(elsewhere, rows, shippedPlaces)
	var findings Findings
	for _, name := range names {
		if _, held := registered[name]; held {
			continue
		}
		findings = append(findings, staleRow(name, rows[name]))
	}
	return findings, nil
}

// changedRows answers what a commit does to the list and may not: a row that
// its parent does not have, and the number of a child taken out of a row.
func changedRows(old, now map[string]row) Findings {
	var findings Findings
	for name, one := range now {
		held, known := old[name]
		if !known {
			findings = append(findings, refuse(listPath, one.line, name, opererr.New(
				"the row of "+name+" is new in "+listPath,
				"the list holds the metrics that were there before the form, and it only shrinks: an old name cannot come back",
				"take the row of "+name+" out again, and "+declareSubject)))
			continue
		}
		if one.child == 0 && held.child != 0 {
			findings = append(findings, childlessRow(name, one))
		}
	}
	return findings
}

// checkTree judges the whole tree at root. places is the small list.
func checkTree(root string, places []place) (Report, error) {
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(listPath))) //nolint:gosec // one fixed file of the checkout
	if err != nil {
		return Report{}, err
	}
	rows := parseRows(string(content))
	found, err := tree{root: root}.everywhere(nil)
	if err != nil {
		return Report{}, err
	}

	findings := refusedNames(found, rows, places)
	registered := registeredNames(found, rows, places)
	for name, one := range rows {
		if _, held := registered[name]; !held {
			findings = append(findings, staleRow(name, one))
		}
		if one.child == 0 {
			findings = append(findings, childlessRow(name, one))
		}
	}
	findings = append(findings, deadPlaces(found, rows, places)...)
	findings.sort()
	return newReport(found, rows, registered, places, findings), nil
}

// refusedNames answers a finding for each registration that is outside the
// form and that neither the list nor the small list accepts.
func refusedNames(found []registration, rows map[string]row, places []place) Findings {
	findings := Findings{}
	for _, one := range found {
		if one.unread != "" {
			if slices.ContainsFunc(places, func(p place) bool { return p.holds(one) }) {
				continue
			}
			findings = append(findings, refuse(one.file, one.line, one.unread, opererr.New(
				"a metric is registered with the name "+one.unread+", which the check cannot read",
				"it reads a literal, a constant of Ze and a sum of these, and a name that it cannot read can be outside the form",
				declareSubject)))
			continue
		}
		if one.name == "" {
			continue // a placeholder: no registry shows a metric without a name
		}
		if _, old := rows[one.name]; old {
			continue
		}
		findings = append(findings, refuse(one.file, one.line, one.name, opererr.New(
			one.name+" is registered in the old way, by its whole name, and "+listPath+" has no row for it",
			"every metric of Ze's own has one form, and its series are there as long as its object, so that an alert on it can fire",
			declareSubject)))
	}
	return findings
}

// registeredNames answers the names that the code registers, each with its
// first registration. A place of the small list that builds old names
// registers their rows.
func registeredNames(found []registration, rows map[string]row, places []place) map[string]registration {
	names := map[string]registration{}
	record := func(name string, one registration) {
		if _, known := names[name]; !known {
			names[name] = one
		}
	}
	for _, one := range found {
		if one.unread == "" {
			record(one.name, one)
			continue
		}
		for _, p := range places {
			if !p.holds(one) {
				continue
			}
			for name := range rows {
				if p.builds(name) {
					record(name, one)
				}
			}
		}
	}
	return names
}

// deadPlaces answers a finding for each entry of the small list that matches
// nothing, and for each start of a name that no row has.
func deadPlaces(found []registration, rows map[string]row, places []place) Findings {
	var findings Findings
	for _, p := range places {
		if !slices.ContainsFunc(found, func(one registration) bool { return one.unread != "" && p.holds(one) }) {
			findings = append(findings, refuse(placesPath, 0, p.String(), opererr.New(
				"the small list of the check has "+p.String()+", and no name there is one that the check cannot read",
				whyNoDeadEntry,
				"take the entry out of "+placesPath)))
		}
		for _, start := range p.starts {
			if hasStart(rows, start) {
				continue
			}
			findings = append(findings, refuse(placesPath, 0, start, opererr.New(
				"the small list of the check says that "+p.String()+" builds names that begin with "+start+", and no row does",
				whyNoDeadEntry,
				"take "+start+" out of "+placesPath)))
		}
	}
	return findings
}

func hasStart(rows map[string]row, start string) bool {
	for name := range rows {
		if strings.HasPrefix(name, start) {
			return true
		}
	}
	return false
}

func staleRow(name string, one row) Finding {
	return refuse(listPath, one.line, name, opererr.New(
		"the row of "+name+" stays in "+listPath+", and no code registers that name any more",
		"the list is what still has to be converted, and its row would accept the old metric again",
		"take the row of "+name+" out of "+listPath))
}

func childlessRow(name string, one row) Finding {
	return refuse(listPath, one.line, name, opererr.New(
		"the row of "+name+" in "+listPath+" has no number in its last column, child",
		"that number says which child spec converts the metric, and without it nobody does",
		"write the number of that child spec in the last column of the row of "+name))
}

// rowsOf reads the list on one side of a commit. A side without the list has
// no row.
func rowsOf(read changecheck.Side) (map[string]row, error) {
	text, _, err := read(listPath)
	if err != nil {
		return nil, err
	}
	return parseRows(text), nil
}

// parseRows reads the name and the child of each row.
func parseRows(text string) map[string]row {
	rows := map[string]row{}
	line := 0
	for content := range strings.Lines(text) {
		line++
		columns := strings.Split(strings.TrimRight(content, "\r\n"), "\t")
		name := columns[0]
		if name == "" {
			continue
		}
		if name == listHeader {
			continue
		}
		one := row{line: line}
		if len(columns) > childColumn {
			one.child = childNumber(columns[childColumn])
		}
		rows[name] = one
	}
	return rows
}

// childNumber answers the number of a child spec, and 0 for a text that is
// none. Every caller stores it in row.child, where 0 is refused.
func childNumber(text string) int {
	number, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return max(number, 0)
}
