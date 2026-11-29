// Design: docs/contributing/spec-workflow.md -- the spec template and the checks that judge it
// Overview: specmechanisms.go -- Problem, which joins this judgment to the others
// Related: ../citation/subsystems.go -- SubsystemsHeading and SpecSubsystemBullets, the declaration's reader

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
// at least one bullet naming a directory, and each bullet MUST name one
// directory, as a path from the repository root: not a file, not the
// template's placeholder, not two directories, and not a spelling that names
// no directory of the checkout. The pages and doors the spec owes are derived
// from those directories (ai/META-DECISIONS.md, "How agents work"), so a file
// there or a second, file-level declaration beside them is a second answer to
// the same question, and a directory the derivation cannot match owes nothing.
// Whether a declared directory exists is judged where the derivation reads the
// checkout (speccitation.SpecSubsystemSources); this judgment reads text.
func subsystemsProblem(name, status, text string) string {
	// refuse-by-default: guards Problem -- a spec without the section is a legacy spec, which names its files and owes none of these refusals
	if !speccitation.DeclaresSubsystems(text) {
		return ""
	}
	var problems []string
	for _, heading := range fileSectionHeadings {
		if _, found := sectionLines(text, heading); found {
			problems = append(problems, subsystemsBothRefusal(name, status, heading))
		}
	}
	bullets := speccitation.SpecSubsystemBullets(text)
	if len(bullets) == 0 {
		problems = append(problems, subsystemsEmptyRefusal(name, status))
	}
	for _, bullet := range bullets {
		if problem := bulletProblem(name, status, bullet); problem != "" {
			problems = append(problems, problem)
		}
	}
	return strings.Join(problems, "\n\n")
}

// bulletProblem answers the first refusal of one Subsystems changed bullet, or
// "": a spelling no checkout path takes, the template's placeholder, a file,
// then a second path holding a slash in its path list.
func bulletProblem(name, status string, bullet speccitation.SubsystemBullet) string {
	if problem := speccitation.SubsystemSpellingProblem(bullet.Directory); problem != "" {
		return subsystemsSpellingRefusal(name, status, bullet.Span, problem)
	}
	if strings.HasSuffix(bullet.Span, placeholderEnd) {
		return subsystemsPlaceholderRefusal(name, status, bullet.Span)
	}
	if namesFile(bullet.Directory) {
		return subsystemsFileRefusal(name, status, bullet.Directory)
	}
	if len(bullet.Paths) > 1 {
		return subsystemsTwoPathsRefusal(name, status, bullet.Span, bullet.Paths[1])
	}
	return ""
}

// placeholderEnd ends the template's placeholder path (`internal/...`): a
// span ending in it is the template's text, not a directory.
const placeholderEnd = "..."

// namesFile reports whether the last component of a declared path has a file
// extension. A leading dot alone (`.claude`, `.github`) names a hidden
// directory, not an extension.
func namesFile(dir string) bool {
	return path.Ext(strings.TrimPrefix(path.Base(dir), ".")) != ""
}

// subsystemsSpellingRefusal names a bullet whose span names no directory of
// the checkout, for the reason problem.
func subsystemsSpellingRefusal(name, status, span, problem string) string {
	return "Not a checkout directory in " + speccitation.SubsystemsHeading + ": `" + span + "` -- " + name +
		" (Status " + status + ") declares a path that " + problem + ".\n" +
		"  Why: the pages and doors the spec owes are derived by matching the declared directory against the\n" +
		"  paths git tracks, which are relative to the repository root, so this one would match none and owe nothing.\n" +
		"  Fix: write the directory as a path from the repository root with no blank, such as\n" +
		"  `internal/component/bgp/reactor`."
}

// subsystemsPlaceholderRefusal names a bullet that still holds the template's
// placeholder path.
func subsystemsPlaceholderRefusal(name, status, span string) string {
	return "Placeholder in " + speccitation.SubsystemsHeading + ": `" + span + "` -- " + name + " (Status " + status +
		") still holds the template's placeholder.\n" +
		"  Why: the pages and doors the spec owes are derived from the directories it declares, and the\n" +
		"  placeholder names none.\n" +
		"  Fix: replace the placeholder with the narrowest directory that holds the change, such as\n" +
		"  `internal/component/bgp/reactor`."
}

// subsystemsTwoPathsRefusal names a bullet whose path list holds second, a
// second path, which the derivation leaves out.
func subsystemsTwoPathsRefusal(name, status, span, second string) string {
	return "Two paths in one bullet of " + speccitation.SubsystemsHeading + ": `" + span + "` and `" + second + "` -- " + name +
		" (Status " + status + ") declares one directory per bullet.\n" +
		"  Why: the derivation reads the first path of a bullet, so the second owes no page or door and its\n" +
		"  decisions would go unread.\n" +
		"  Fix: give each directory a bullet of its own: - `<directory>` -- <what changes there>."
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
