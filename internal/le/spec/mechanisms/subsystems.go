// Design: docs/contributing/spec-workflow.md -- the spec template and the checks that judge it
// Overview: specmechanisms.go -- Problem, which joins this judgment to the others
// Related: ../citation/anchors.go -- SubsystemsHeading and SpecSubsystemDirs, the declaration's reader

package specmechanisms

import (
	"path"
	"strings"

	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
)

// fileSectionHeadings are the two sections a spec written before the
// Subsystems changed rule names its files in. A legacy spec keeps them; a spec
// that declares its subsystems carries neither.
var fileSectionHeadings = []string{"## Files to Modify", "## Files to Create"}

// subsystemsProblem answers the refusals of a spec's `## Subsystems changed`
// declaration, or "". A spec without that section is a legacy spec and owes
// none of them. One that has it MUST NOT also carry a file section, MUST hold
// at least one bullet naming a directory, and MUST NOT name a file in place of
// a directory: the pages and doors the spec owes are derived from those
// directories (ai/META-DECISIONS.md, "How agents work"), so a file there or a
// second, file-level declaration beside them is a second answer to the same
// question.
func subsystemsProblem(name, status, text string) string {
	// refuse-by-default: guards Problem -- a spec without the section is a legacy spec, which names its files and owes none of these refusals
	if _, found := sectionLines(text, speccitation.SubsystemsHeading); !found {
		return ""
	}
	var problems []string
	for _, heading := range fileSectionHeadings {
		if _, found := sectionLines(text, heading); found {
			problems = append(problems, subsystemsBothRefusal(name, status, heading))
		}
	}
	dirs := speccitation.SpecSubsystemDirs(text)
	if len(dirs) == 0 {
		problems = append(problems, subsystemsEmptyRefusal(name, status))
	}
	for _, dir := range dirs {
		if namesFile(dir) {
			problems = append(problems, subsystemsFileRefusal(name, status, dir))
		}
	}
	return strings.Join(problems, "\n\n")
}

// namesFile reports whether the last component of a declared path has a file
// extension. A leading dot alone (`.claude`, `.github`) names a hidden
// directory, not an extension.
func namesFile(dir string) bool {
	return path.Ext(strings.TrimPrefix(path.Base(dir), ".")) != ""
}

// subsystemsBothRefusal names a spec that declares its subsystems and still
// lists files under heading.
func subsystemsBothRefusal(name, status, heading string) string {
	return "Conflicting sections: " + speccitation.SubsystemsHeading + " and " + heading + " -- " + name +
		" (Status " + status + ") carries both.\n" +
		"  Why: a spec declares the directories it changes and does not name the files; the implementation\n" +
		"  finds the files. Two declarations of the change give two answers to the pages and doors it owes.\n" +
		"  Fix: delete the `" + heading + "` section and keep one bullet per directory under\n" +
		"  `" + speccitation.SubsystemsHeading + "`."
}

// subsystemsEmptyRefusal names a Subsystems changed section with no bullet
// that names a directory.
func subsystemsEmptyRefusal(name, status string) string {
	return "Empty section: " + speccitation.SubsystemsHeading + " -- " + name + " (Status " + status +
		") declares no directory.\n" +
		"  Why: the pages and doors the spec owes are derived from the directories it declares, so an empty\n" +
		"  section owes none and nothing checks the design against them.\n" +
		"  Fix: add one bullet per directory the change touches, the narrowest that holds it, as a backticked\n" +
		"  repository path followed by what changes there: - `internal/component/bgp/reactor` -- <what changes>."
}

// subsystemsFileRefusal names a bullet whose path is a file.
func subsystemsFileRefusal(name, status, dir string) string {
	return "File in " + speccitation.SubsystemsHeading + ": `" + dir + "` -- " + name + " (Status " + status +
		") names a file where a directory belongs.\n" +
		"  Why: a spec does not name the files its implementation will change, because files move between the\n" +
		"  spec and the implementation; it names the narrowest directory that holds the change.\n" +
		"  Fix: replace `" + dir + "` with its directory `" + path.Dir(dir) + "`."
}
