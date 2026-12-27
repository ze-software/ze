package firewall

import (
	"os"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// markSetSections is a firewall config with one term that does action, which is a
// `then` member in JSON, and with a policy section when policy is true.
func markSetSections(backend, action string, policy bool) []sdk.ConfigSection {
	var b textbuf.Buffer
	b.Str(`{"firewall":{"backend":"`).Str(backend).
		Str(`","table":{"wan":{"family":"inet","chain":{"tagging":{"type":"filter","hook":"prerouting","priority":"0","policy":"accept","term":{"tag":{"then":{`).
		Str(action).Str(`}}}}}}}}}`)
	sections := []sdk.ConfigSection{{Root: ConfigRoot, Data: b.String()}}
	if policy {
		sections = append(sections, sdk.ConfigSection{
			Root: configRootPolicy,
			Data: `{"policy":{"route":{"office":{"rule":{"web":{"then":{"table":"100","accept":""}}}}}}}`,
		})
	}
	return sections
}

func markSetAction(leaf, value string) string {
	return `"` + leaf + `":{"value":"` + value + `"}`
}

// VALIDATES: spec-vrf-3-linux-instances AC-6, AC-24 -- with the kernel backend, a
// `mark-set` that can give a packet a mark of Ze's is refused at every hook, with a
// policy and without one, and the refusal says what to write. Every other mark, the
// connection mark, the VPP backend and the table of policy routing stay as they were.
// Method: the limits of both ranges and the marks beside them through the check that
// a commit runs, then each hook, then every accepted value against marks of Ze's.
// PREVENTS: a term that sends its packets by a policy the operator did not name.
func TestMarkSetRefusedInZeRanges(t *testing.T) {
	const (
		policyRouting = "0x50000 to 0x5ffff (policy routing)"
		mplsBypass    = "0x5a000000 to 0x5a00ffff (MPLS bypass)"
		freeBits      = "17, 19 to 24, 26, 29, 31"
	)
	refused := []struct {
		value string
		want  []string
	}{
		{"0x50000", []string{policyRouting, "then mark-set value 0x10"}},
		{"0x50001", []string{policyRouting, "then mark-set value 0x10"}},
		{"0x5ffff", []string{policyRouting, "then mark-set value 0x10"}},
		{"327681", []string{"mark-set 0x50001 can", policyRouting}},
		{"0x5a000000", []string{mplsBypass, "then mark-set value 0x10"}},
		{"0x5a000001", []string{mplsBypass, "then mark-set value 0x10"}},
		{"0x5a00ffff", []string{mplsBypass, "then mark-set value 0x10"}},
		// The packet keeps the high bits of the mark it has, which can be Ze's.
		{"0x10/0xff", []string{policyRouting, mplsBypass, freeBits, "value 0x10 with no mask", "then mark-set value 0x20010/0x200ff"}},
		// A clear of low bits keeps them too.
		{"0x0/0xff", []string{policyRouting, mplsBypass, freeBits, "value 0x0 with no mask", "then mark-set value 0x20000/0x200ff"}},
		// So does a clear of a free bit.
		{"0x0/0x20000", []string{policyRouting, freeBits, "then mark-set value 0x20000/0x20000"}},
		{"0x5a000000/0xff000000", []string{mplsBypass, freeBits, "then mark-set value 0x5a020000/0xff020000"}},
	}
	for _, tc := range refused {
		for _, policy := range []bool{false, true} {
			_, err := parseAndVerifyFirewallSections(markSetSections("kernel", markSetAction("mark-set", tc.value), policy), nil)
			if err == nil {
				t.Errorf("mark-set %s is accepted (policy=%v)", tc.value, policy)
				continue
			}
			for _, want := range append([]string{`table "wan"`, `chain "tagging"`, `term "tag"`}, tc.want...) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal of mark-set %s does not say %q:\n%v", tc.value, want, err)
				}
			}
		}
	}

	accepted := []string{
		"0x4ffff", "0x60000", "0x59ffffff", "0x5a010000", "0x0", "0x1", "0x10",
		"0x20010/0x200ff", "0x20000/0x200ff", "0x20000/0x20000", "0x5a020000/0xff020000",
	}
	for _, value := range accepted {
		for _, policy := range []bool{false, true} {
			cfg, err := parseAndVerifyFirewallSections(markSetSections("kernel", markSetAction("mark-set", value), policy), nil)
			if err != nil {
				t.Errorf("mark-set %s is refused (policy=%v): %v", value, policy, err)
				continue
			}
			set, ok := cfg.Tables[0].Chains[0].Terms[0].Actions[0].(SetMark)
			if !ok {
				t.Fatalf("mark-set %s: actions = %#v, want a SetMark", value, cfg.Tables[0].Chains[0].Terms[0].Actions)
			}
			for _, r := range iprule.ZeMarkRanges() {
				for _, before := range []uint32{r.First, r.First + 1, r.Last} {
					after := before&^set.Mask | set.Value&set.Mask
					for _, other := range iprule.ZeMarkRanges() {
						if after >= other.First && after <= other.Last {
							t.Errorf("mark-set %s turns mark %#x into %#x, a mark of Ze's", value, before, after)
						}
					}
				}
			}
		}
	}

	for _, value := range []string{"0x50001", "0x5a000001", "0x10/0xff"} {
		if _, err := parseAndVerifyFirewallSections(markSetSections("kernel", markSetAction("connection-mark-set", value), true), nil); err != nil {
			t.Errorf("connection-mark-set %s is refused, and it writes no packet mark: %v", value, err)
		}
		if _, err := parseAndVerifyFirewallSections(markSetSections("vpp", markSetAction("mark-set", value), true), nil); err != nil {
			t.Errorf("mark-set %s is refused for the VPP backend, where no routing rule reads it: %v", value, err)
		}
	}

	term := Term{Name: "tag", Actions: []Action{SetMark{Value: 0x50001, Mask: ^uint32(0)}}}
	for hook := HookInput; hook <= HookEgress; hook++ {
		tables := []Table{{Name: "ze_wan", Family: FamilyInet, Chains: []Chain{{Name: "tagging", IsBase: true, Hook: hook, Terms: []Term{term}}}}}
		if err := refuseZeMarkSets(tables); err == nil || !strings.Contains(err.Error(), policyRouting) {
			t.Errorf("hook %s: mark-set 0x50001 = %v, want a refusal that names %s", hook, err, policyRouting)
		}
	}
	// A chain with no hook is reached by a jump from any hook.
	if err := refuseZeMarkSets([]Table{{Name: "ze_wan", Family: FamilyInet, Chains: []Chain{{Name: "tagging", Terms: []Term{term}}}}}); err == nil {
		t.Error("a chain with no hook may give a mark of Ze's")
	}

	// Policy routing marks its packets in a table of its own, which comes in through
	// the registry and not through the firewall config.
	own := []Table{{Name: "ze_pr", Family: FamilyInet, Chains: []Chain{{
		Name: "prerouting", IsBase: true, Type: ChainFilter, Hook: HookPrerouting, Priority: -150, Policy: PolicyAccept,
		Terms: []Term{term},
	}}}}
	if err := ValidateTables(own); err != nil {
		t.Errorf("the table of policy routing is refused: %v", err)
	}
	b := &recordingBackend{}
	installBackend(t, "kernel", b)
	if err := RegisterTables("policy-routes", own); err != nil {
		t.Fatalf("register the table of policy routing: %v", err)
	}
	if err := ApplyAll(); err != nil {
		t.Errorf("apply the table of policy routing: %v", err)
	}
	if got := b.last(); len(got) != 1 || got[0] != "ze_pr" {
		t.Errorf("the backend got %v, want the table of policy routing", got)
	}
}

// VALIDATES: the guide gives the ranges and the free bits that the check refuses by.
// PREVENTS: a range that changes in iprule and keeps its old text for the operator.
func TestMarkSetTextsNameZeRanges(t *testing.T) {
	want := []string{iprule.FreeMarkBitsText()}
	for _, r := range iprule.ZeMarkRanges() {
		want = append(want, markText(r.First), markText(r.Last))
	}
	for _, path := range []string{"../../../docs/guide/firewall.md", "yang/ze-firewall-conf.yang"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		text := strings.Join(strings.Fields(string(raw)), " ")
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s does not say %q", path, w)
			}
		}
	}
}
