// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Overview: duplicates.go -- the findings these entries excuse

package yangduplicates

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/population"
)

// allowlistFile is where an exception is written, as a message names it.
const allowlistFile = "internal/le/yang/duplicates/allowlist.go"

// exception excuses one finding. Declarations names every declaration the
// finding lists, as the report prints them and in any order, so a further copy
// is a finding again. Reason says why the copies must stay.
type exception struct {
	Declarations []string
	Reason       string
}

// allowlist holds the copies that must stay. An entry that excuses nothing is
// refused, so it cannot outlive the copies it was written for.
var allowlist = []exception{
	{
		Declarations: []string{
			"ze-isis-conf: typedef hello-period",
			"ze-ospf-conf: typedef link-interval",
		},
		Reason: "The OSPF type bounds the hello and dead intervals and the other link timers of OSPF, " +
			"and the IS-IS type bounds its hello intervals. Two protocols define them, so a change to one bound must not move the other.",
	},
}

// exceptionKey identifies a set of declarations whatever order it is written in.
func exceptionKey(declarations []string) string {
	sorted := slices.Clone(declarations)
	slices.Sort(sorted)
	return strings.Join(sorted, "\n")
}

// excuse removes the findings the exceptions name, and adds a finding for each
// exception that gives no reason, repeats another or names no finding.
func excuse(findings []Finding, exceptions []exception) ([]Finding, error) {
	rules := make(map[string]string, len(exceptions))
	var refused []Finding
	for _, one := range exceptions {
		key := exceptionKey(one.Declarations)
		if strings.TrimSpace(one.Reason) == "" {
			refused = append(refused, refusedException(one, opererr.New("an exception gives no reason",
				"An exception with no reason cannot be judged later, so it excuses nothing.",
				"Write why the copies must stay in its Reason, or remove the entry.")))
			continue
		}
		if _, repeated := rules[key]; repeated {
			refused = append(refused, refusedException(one, opererr.New("an exception is written twice",
				"Two entries for the same declarations can give two reasons.",
				"Keep one of the two entries.")))
			continue
		}
		rules[key] = one.Reason
	}

	kept := []Finding{}
	matched := make(map[string]bool, len(rules))
	for _, finding := range findings {
		names := make([]string, 0, len(finding.Declarations))
		for _, place := range finding.Declarations {
			names = append(names, place.Declaration)
		}
		key := exceptionKey(names)
		if _, excused := rules[key]; excused {
			matched[key] = true
			continue
		}
		kept = append(kept, finding)
	}

	coverage, err := population.Exemptions("yang duplicates allowlist", rules, matched)
	if err != nil {
		return nil, err
	}
	for _, one := range exceptions {
		if !slices.Contains(coverage.Unexcused, exceptionKey(one.Declarations)) {
			continue
		}
		refused = append(refused, refusedException(one, opererr.New("an exception matches nothing",
			"The declarations it names are no longer exactly the copies the check finds, so it would excuse a later copy nobody judged.",
			"Remove the entry, or name the declarations the check reports now.")))
	}
	return append(kept, refused...), nil
}

func refusedException(one exception, refusal *opererr.Error) Finding {
	finding := Finding{Kind: KindException, Err: refusal}
	for _, name := range one.Declarations {
		finding.Declarations = append(finding.Declarations, Place{Declaration: name, At: allowlistFile})
	}
	return finding
}
