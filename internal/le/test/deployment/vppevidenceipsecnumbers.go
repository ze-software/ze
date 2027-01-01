// Design: docs/architecture/testing/interop.md -- what a real VPP answers about IPsec SPD and SA numbers
// Overview: vppevidencerun.go -- runIPsec, which asks before it runs the IPsec backend of ze
// Related: vppevidenceipsecnumbers_probe_integration_linux_test.go -- the program that asks VPP
//
// Ze recognizes its own IPsec rules, in a VPP that outlived it, by their numbers. Five rows
// of docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md ("Facts", 2027-01-01) say how VPP
// treats such a number, and what it does with an interface that is made again. They were
// read and not run. These checks ask a real VPP through its binary API. They use numbers
// that ze does not use (internal/component/ike/dataplane/vpp_numbers.go).
package testdeployment

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// vppNumbersPrefix starts each answer of the probe: name=value.
	vppNumbersPrefix = "ze-vpp-numbers:"
	vppNumbersFlag   = "-vpp-ipsec-numbers"
	vppNumbersTest   = "TestVPPIPsecNumbersProbe"
	vppNumbersCheck  = "ipsec-numbers"

	// What VPP answers, as the Facts state it.
	vppAnswerDone    int64 = 0
	vppAnswerInUse   int64 = -116 // ENTRY_ALREADY_EXISTS
	vppAnswerUnknown int64 = -6   // NO_SUCH_ENTRY
	vppAnswerBound   int64 = -12  // SYSCALL_ERROR_2: the interface has an SPD
	vppAnswerNoIface int64 = -2   // no interface has the number

	vppNo  int64 = 0
	vppYes int64 = 1

	// The names under which the probe reports the four IPsec features of an interface.
	vppFeaturesUnbound = "features-before-the-bind"
	vppFeaturesBound   = "features-bound"
	vppFeaturesDead    = "features-after-the-interface-is-made-again"
	vppFeaturesAgain   = "features-bound-again"
)

// vppIPsecFeature is one feature that VPP turns on for an interface with an SPD.
type vppIPsecFeature struct{ arc, name string }

var vppIPsecFeatures = []vppIPsecFeature{
	{"ip4-output", "ipsec4-output-feature"},
	{"ip6-output", "ipsec6-output-feature"},
	{"ip4-unicast", "ipsec4-input-feature"},
	{"ip6-unicast", "ipsec6-input-feature"},
}

// vppNumberAnswer is one question to VPP and the answer that the Facts expect.
type vppNumberAnswer struct {
	name string
	// asked completes the sentence "VPP answers <n> to ...".
	asked string
	want  int64
}

// vppNumberGroup is the questions about one fact. Each group is a check of its own.
type vppNumberGroup struct {
	check, detail string
	answers       []vppNumberAnswer
}

// vppIPsecNumberGroups holds every question of the probe, in the order in which it asks.
var vppIPsecNumberGroups = []vppNumberGroup{
	{
		"ipsec-spd-number",
		"VPP takes the SPD numbers 2000000001, 0 and 4294967295, refuses one in use with -116 and the delete of an unknown one with -6, " +
			"and the number of a deleted SPD is free at once",
		[]vppNumberAnswer{
			{"spd-add", "the SPD 2000000001", vppAnswerDone},
			{"spd-listed", "whether it lists that SPD", vppYes},
			{"spd-add-in-use", "the same SPD once more", vppAnswerInUse},
			{"spd-delete-unknown", "the delete of an SPD that it does not have", vppAnswerUnknown},
			{"spd-add-zero", "the SPD 0", vppAnswerDone},
			{"spd-add-last", "the SPD 4294967295", vppAnswerDone},
			{"spd-delete", "the delete of the SPD 2000000001", vppAnswerDone},
			{"spd-listed-after-delete", "whether it still lists that SPD", vppNo},
			{"spd-add-after-delete", "the SPD 2000000001 after its delete", vppAnswerDone},
		},
	},
	{
		"ipsec-sa-number",
		"VPP takes the SA numbers 2000000001 (beside the SPD of that number), 0 and 4294967295, refuses one in use with -116 and the delete of an unknown one with -6, " +
			"and the number of a deleted SA that nothing names is free at once",
		[]vppNumberAnswer{
			{"sa-add", "the SA 2000000001", vppAnswerDone},
			{"sa-listed", "whether it lists that SA", vppYes},
			{"sa-add-in-use", "the same SA once more", vppAnswerInUse},
			{"sa-delete-unknown", "the delete of an SA that it does not have", vppAnswerUnknown},
			{"sa-add-zero", "the SA 0", vppAnswerDone},
			{"sa-add-last", "the SA 4294967295", vppAnswerDone},
			{"sa-delete", "the delete of the SA 2000000001", vppAnswerDone},
			{"sa-listed-after-delete", vppStillListsSA, vppNo},
			{"sa-add-after-delete", "the SA 2000000001 after its delete", vppAnswerDone},
		},
	},
	{
		"ipsec-sa-named-by-entry",
		"an SA that an SPD entry names stays after its delete, and its number is free only when that entry is gone",
		[]vppNumberAnswer{
			{"named-entry-add", "a tunnel entry that names the SA 2000000001", vppAnswerDone},
			{"named-sa-delete", "the delete of that SA", vppAnswerDone},
			{"named-sa-listed", vppStillListsSA, vppYes},
			{"named-sa-add", "the SA 2000000001 while the entry names it", vppAnswerInUse},
			{"named-entry-delete", "the delete of the entry", vppAnswerDone},
			{"named-sa-listed-after-entry", "whether it lists that SA without the entry", vppNo},
			{"named-sa-add-after-entry", "the SA 2000000001 without the entry", vppAnswerDone},
		},
	},
	{
		"ipsec-spd-delete-keeps-sa",
		"the delete of an SPD keeps the SA that one of its entries named, and a second delete of that SA takes the reference of the entry",
		[]vppNumberAnswer{
			{"kept-entry-add", "a tunnel entry that names the SA 2000000001", vppAnswerDone},
			{"kept-spd-delete", "the delete of the SPD with that entry", vppAnswerDone},
			{"kept-sa-delete", "the delete of the SA", vppAnswerDone},
			{"kept-sa-listed", vppStillListsSA, vppYes},
			{"kept-sa-delete-again", "a second delete of the SA", vppAnswerDone},
			{"kept-sa-listed-at-last", "whether it lists that SA after both", vppNo},
		},
	},
	{
		"ipsec-dead-binding",
		"VPP takes one SPD for each interface. It keeps the binding of a deleted interface, and lists the next interface with that number as bound " +
			"while its four IPsec features are off. Before the first bind only the inbound ones answer that they are off. It then refuses a bind with -12 until the old binding is taken away, and the bind after that turns the features on",
		deadBindingAnswers(),
	},
	{
		"ipsec-numbers-removed",
		"VPP holds no SPD and no SA after these checks",
		[]vppNumberAnswer{
			{"left-spds", "how many SPDs it still holds", 0},
			{"left-sas", "how many SAs it still holds", 0},
		},
	},
}

// vppStillListsSA is asked after each step that can end an SA.
const vppStillListsSA = "whether it still lists that SA"

func deadBindingAnswers() []vppNumberAnswer {
	answers := []vppNumberAnswer{
		{"interface-add", "a new interface", vppAnswerDone},
		{"interface-spd-add", "the SPD 2000000001", vppAnswerDone},
		{"interface-second-spd-add", "the SPD 2000000002", vppAnswerDone},
	}
	answers = append(answers, unboundFeatureAnswers()...)
	answers = append(answers, vppNumberAnswer{"bind", "the bind of the SPD 2000000001", vppAnswerDone})
	answers = append(answers, featureAnswers(vppFeaturesBound, vppYes)...)
	answers = append(answers,
		vppNumberAnswer{"bind-same-spd", "the bind of the same SPD once more", vppAnswerBound},
		vppNumberAnswer{"bind-second-spd", "the bind of a second SPD on that interface", vppAnswerBound},
		vppNumberAnswer{"interface-delete", "the delete of the interface", vppAnswerDone},
		vppNumberAnswer{"unbind-without-interface", "the unbind while no interface has the number", vppAnswerNoIface},
		vppNumberAnswer{"interface-add-again", "a new interface after that delete", vppAnswerDone},
		vppNumberAnswer{"interface-same-number", "whether the new interface has the number of the deleted one", vppYes},
		vppNumberAnswer{"dead-binding-listed", "whether it lists the new interface as bound", vppYes},
	)
	answers = append(answers, featureAnswers(vppFeaturesDead, vppNo)...)
	answers = append(answers,
		vppNumberAnswer{"dead-bind", "a bind on the new interface", vppAnswerBound},
		vppNumberAnswer{"dead-unbind", "the unbind of the old binding", vppAnswerDone},
		vppNumberAnswer{"bind-again", "the bind after that", vppAnswerDone},
	)
	return append(answers, featureAnswers(vppFeaturesAgain, vppYes)...)
}

func featureAnswers(when string, want int64) []vppNumberAnswer {
	answers := make([]vppNumberAnswer, 0, len(vppIPsecFeatures))
	for _, feature := range vppIPsecFeatures {
		answers = append(answers, vppNumberAnswer{
			featureAnswerName(when, feature), tbDetail("whether ", feature.name, " is on (", when, ")"), want,
		})
	}
	return answers
}

// unboundFeatureAnswers is what VPP answers for an interface that never had an SPD. The two
// outbound features are off, and VPP says that they are on: its answer makes a yes of the
// error for an interface number that the list of the arc does not reach. So a yes for them
// proves nothing, and the inbound ones tell whether VPP judges packets there.
func unboundFeatureAnswers() []vppNumberAnswer {
	answers := featureAnswers(vppFeaturesUnbound, vppNo)
	for i, feature := range vppIPsecFeatures {
		if strings.HasSuffix(feature.arc, "-output") {
			answers[i].want = vppYes
		}
	}
	return answers
}

func featureAnswerName(when string, feature vppIPsecFeature) string {
	return tbDetail(when, "-", feature.name)
}

// realVPPIPsecNumbers runs the probe beside the VPP of container, and answers one check
// for each group. It MUST run before anything else puts an SPD or an SA in that VPP, and
// it leaves none when every check passes.
func (v *VPP) realVPPIPsecNumbers(container string) []VPPCheck {
	probe := "/src/" + filepath.ToSlash(vppIPsecNumbersProbeRel(v.Goarch))
	output, ok := v.containerText(container, probe, "-test.run", "^"+vppNumbersTest+"$", "-test.v", vppNumbersFlag)
	// refuse-by-default: guards runIPsec -- a probe that could not ask is a failed check, and the scenario stops there
	if !ok {
		return []VPPCheck{failVPPCheck(vppNumbersCheck, "the probe could not ask VPP about the numbers of SPDs and SAs", output, nil)}
	}
	return judgeVPPNumbers(output)
}

// judgeVPPNumbers answers one check for each group of vppIPsecNumberGroups, so that each
// fact can be wrong alone. An output that it cannot read is one failed check.
func judgeVPPNumbers(output string) []VPPCheck {
	got, err := parseVPPNumberAnswers(output)
	if err != nil {
		return []VPPCheck{failVPPCheck(vppNumbersCheck, err.Error(), output, nil)}
	}
	checks := make([]VPPCheck, 0, len(vppIPsecNumberGroups))
	for _, group := range vppIPsecNumberGroups {
		if fault := vppNumberFault(got, group.answers); fault != "" {
			checks = append(checks, failVPPCheck(group.check, fault, output, nil))
			continue
		}
		checks = append(checks, passVPPCheck(group.check, group.detail))
	}
	return checks
}

// vppNumberFault names the first answer that is not the one of the Facts.
func vppNumberFault(got map[string]int64, answers []vppNumberAnswer) string {
	for _, answer := range answers {
		value, asked := got[answer.name]
		if !asked {
			return tbDetail("the probe did not ask for ", answer.asked, " (", answer.name, ")")
		}
		if value != answer.want {
			var tb textbuf.Buffer
			return tb.Str("VPP answers ").Int(value).Str(" to ").Str(answer.asked).Str(", and the Facts say ").
				Int(answer.want).Str(" (").Str(answer.name).Byte(')').String()
		}
	}
	return ""
}

func parseVPPNumberAnswers(output string) (map[string]int64, error) {
	if strings.Contains(output, "--- SKIP") {
		return nil, errors.New("the probe of the numbers was skipped, so it asked VPP nothing")
	}
	got := make(map[string]int64)
	for line := range strings.Lines(output) {
		rest, isAnswer := strings.CutPrefix(strings.TrimSpace(line), vppNumbersPrefix)
		if !isAnswer {
			continue
		}
		name, text, split := strings.Cut(strings.TrimSpace(rest), "=")
		if !split {
			return nil, errors.New(tbDetail("the probe of the numbers wrote a line without a value: ", line))
		}
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, errors.New(tbDetail("the probe of the numbers wrote a line without a number: ", line))
		}
		if _, twice := got[name]; twice {
			return nil, errors.New(tbDetail("the probe of the numbers answered twice for ", name))
		}
		got[name] = value
	}
	if len(got) == 0 {
		return nil, errors.New("the probe of the numbers wrote no answer")
	}
	return got, nil
}

// vppIPsecNumbersProbeRel answers where the probe is written, below the checkout.
func vppIPsecNumbersProbeRel(goarch string) string {
	return filepath.Join("tmp", "evidence", "bin", "ipsec-numbers-linux-"+goarch)
}
