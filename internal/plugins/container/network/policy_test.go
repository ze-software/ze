package network

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// webInstance publishes container port 80 of the instance web, which the
// apply gives 10.88.0.2 on lan, the first address after the gateway.
const webInstance = `"web":{"network":[{"name":"lan"}],"port":{"http":{"public-port":"8080","container-port":"80"}}}`

// webPortNamed is how a finding names webInstance's port.
const webPortNamed = "container web port http"

// webContainer is a container body with lanNetwork and webInstance.
var webContainer = portInstances(webInstance)

// The accepting terms the cases write, as the term list of a chain.
const (
	termToBridge  = `,"term":[{"name":"to-lan","when":{"output-interface":"zcn-lan"},"then":{"accept":{}}}]`
	termToAddress = `,"term":[{"name":"to-web","when":{"destination-address":"10.88.0.2/32"},"then":{"accept":{}}}]`
)

// forwardPolicy is a firewall body with one inet table, wan, holding one
// base chain named forward at the forward hook, with the policy and the term
// list given.
func forwardPolicy(policy, terms string) string {
	return `{"table":{"wan":{"family":"inet","chain":{"forward":{"type":"filter","hook":"forward","priority":"0","policy":"` +
		policy + `"` + terms + `}}}}}`
}

// policySections is a delivery with the container body and the firewall
// body given, and an empty interface config.
func policySections(container, firewall string) []sdk.ConfigSection {
	return []sdk.ConfigSection{
		{Root: containerRoot, Data: `{"container":` + container + `}`},
		{Root: interfaceRoot, Data: `{"interface":{}}`},
		{Root: firewallRoot, Data: `{"firewall":` + firewall + `}`},
	}
}

// portFindings parses the delivery, applies it through a fresh manager on a
// fake engine, as a commit does, and answers the port-blocked check.
func portFindings(t *testing.T, container, firewall string) []rpc.DoctorCheckDiagnostic {
	t.Helper()
	cfg, err := parseSections(policySections(container, firewall))
	if err != nil {
		t.Fatalf("parse refused a valid config: %v", err)
	}
	m := newManager()
	m.receive(newFakeEngine())
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	findings, err := m.answerPortBlocked()
	if err != nil {
		t.Fatalf("the check answered an error: %v", err)
	}
	return findings
}

// TestPortBlockedFindings: the port-blocked check reports a published port
// when a base chain at the forward hook has policy drop and no accepting
// term names the network's bridge as output interface or the instance's
// address as destination, and reports nothing otherwise.
//
// Method: each case is a container body and a firewall body applied as a
// commit applies them, with the "container NAME port NAME" each finding it
// expects must name, in order. A case that expects none fails on any finding,
// and the first case is the control that shows the check does report.
func TestPortBlockedFindings(t *testing.T) {
	twoInstances := portInstances(webInstance +
		`,"zdb":{"network":[{"name":"lan"}],"port":{"sql":{"public-port":"5432","container-port":"5432"}}}`)
	cases := []struct {
		name      string
		container string
		firewall  string
		want      []string
	}{
		{"policy drop and no accepting term", webContainer, forwardPolicy(policyDrop, ""), []string{webPortNamed}},
		{"accepting term by output interface the bridge", webContainer, forwardPolicy(policyDrop, termToBridge), nil},
		{"accepting term by output interface prefix", webContainer,
			forwardPolicy(policyDrop, `,"term":[{"name":"to-any","when":{"output-interface":"zcn-*"},"then":{"accept":{}}}]`), nil},
		{"accepting term by destination the instance address", webContainer, forwardPolicy(policyDrop, termToAddress), nil},
		{"accepting term by destination the network prefix", webContainer,
			forwardPolicy(policyDrop, `,"term":[{"name":"to-lan","when":{"destination-address":"10.88.0.0/24"},"then":{"accept":{}}}]`), nil},
		// destination-address is a leaf-list: several members arrive as a
		// JSON array, and the member that holds the address is not the first.
		{"accepting term by a later destination member", webContainer,
			forwardPolicy(policyDrop, `,"term":[{"name":"to-lan","when":{"destination-address":["192.0.2.0/24","10.88.0.0/24"]},"then":{"accept":{}}}]`), nil},
		{"destination members none of which holds the address", webContainer,
			forwardPolicy(policyDrop, `,"term":[{"name":"to-other","when":{"destination-address":["192.0.2.0/24","198.51.100.0/24"]},"then":{"accept":{}}}]`),
			[]string{webPortNamed}},
		{"forward chain with policy accept", webContainer, forwardPolicy(chainPolicyAccept, ""), nil},
		{"no forward base chain", webContainer,
			`{"table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop"}}}}}`, nil},
		{"no firewall table", webContainer, `{}`, nil},
		{"two ports where one is allowed", twoInstances, forwardPolicy(policyDrop, termToAddress), []string{"container zdb port sql"}},
		{"a disabled instance", portInstances(strings.Replace(webInstance, `"web":{`, `"web":{"enabled":"false",`, 1)),
			forwardPolicy(policyDrop, ""), nil},
		{"a term that names another bridge", webContainer,
			forwardPolicy(policyDrop, `,"term":[{"name":"to-wan","when":{"output-interface":"zcn-wan"},"then":{"accept":{}}}]`),
			[]string{webPortNamed}},
		{"a term that names the bridge and drops", webContainer,
			forwardPolicy(policyDrop, `,"term":[{"name":"no-lan","when":{"output-interface":"zcn-lan"},"then":{"drop":{}}}]`),
			[]string{webPortNamed}},
		{"a dropping chain of the other family", webContainer,
			`{"table":{"wan6":{"family":"ip6","chain":{"forward":{"type":"filter","hook":"forward","priority":"0","policy":"drop"}}}}}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			findings := portFindings(t, tc.container, tc.firewall)
			if len(findings) != len(tc.want) {
				t.Fatalf("%d findings %+v, want %d naming %v", len(findings), findings, len(tc.want), tc.want)
			}
			for position, finding := range findings {
				if finding.Code != codePortBlocked {
					t.Fatalf("finding %d carries code %q, want %q", position, finding.Code, codePortBlocked)
				}
				if !strings.HasPrefix(finding.Message, tc.want[position]+" is published and the firewall policy blocks it") {
					t.Fatalf("finding %d says %q, want it to name %q", position, finding.Message, tc.want[position])
				}
			}
		})
	}
}

// webFixLines are the lines the finding of webContainer under a dropping
// chain forward of table wan gives as its fix, before the commit.
const webFixLines = "set firewall table wan chain forward term container_web_http when protocol tcp\n" +
	"set firewall table wan chain forward term container_web_http when destination-port 80\n" +
	"set firewall table wan chain forward term container_web_http when output-interface zcn-lan\n" +
	"set firewall table wan chain forward term container_web_http then accept\n"

// TestPortBlockedFindingNamesTheTermToAdd: the finding is a warning that
// names the chain, the table, the bridge and the instance's address, and its
// fix is the accepting term as set lines followed by the commit.
//
// Method: one blocked port, the finding compared field by field, the fix
// compared whole.
func TestPortBlockedFindingNamesTheTermToAdd(t *testing.T) {
	findings := portFindings(t, webContainer, forwardPolicy(policyDrop, ""))
	if len(findings) != 1 {
		t.Fatalf("%d findings %+v, want one", len(findings), findings)
	}
	finding := findings[0]
	if finding.Severity != severityPortBlocked {
		t.Fatalf("severity %q, want %q", finding.Severity, severityPortBlocked)
	}
	for _, part := range []string{
		"chain forward of firewall table wan is at the forward hook with policy drop",
		"output-interface zcn-lan or destination-address 10.88.0.2,",
		"accepts tcp to port 80 leaving by zcn-lan",
		"connection-state established,related or by input-interface zcn-lan",
	} {
		if !strings.Contains(finding.Message, part) {
			t.Fatalf("the message %q does not hold %q", finding.Message, part)
		}
	}
	if finding.Fix != webFixLines+"commit now" {
		t.Fatalf("the fix is\n%s\nwant\n%scommit now", finding.Fix, webFixLines)
	}
}

// TestPortBlockedFindingNamesTheTerm validates spec-container-4-operator-surface
// Table D-1 row 6: doctor-container-port-blocked names the container, protocol,
// port, and the set line of the firewall term that accepts the forwarded traffic.
func TestPortBlockedFindingNamesTheTerm(t *testing.T) {
	findings := portFindings(t, webContainer, forwardPolicy(policyDrop, ""))
	if len(findings) != 1 {
		t.Fatalf("%d findings %+v, want one", len(findings), findings)
	}
	finding := findings[0]
	if finding.Code != codePortBlocked {
		t.Fatalf("code = %q, want %q", finding.Code, codePortBlocked)
	}
	for _, want := range []string{"container web", "tcp", "port 80"} {
		if !strings.Contains(finding.Message, want) {
			t.Errorf("message %q does not contain %q", finding.Message, want)
		}
	}
	for _, want := range []string{
		"set firewall table wan chain forward term container_web_http when protocol tcp",
		"set firewall table wan chain forward term container_web_http when destination-port 80",
		"set firewall table wan chain forward term container_web_http when output-interface zcn-lan",
		"set firewall table wan chain forward term container_web_http then accept",
	} {
		if !strings.Contains(finding.Fix, want) {
			t.Errorf("fix %q does not contain %q", finding.Fix, want)
		}
	}
}

// TestPortBlockedFixLinesParse: the set lines of the fix are statements the
// config parser accepts under the firewall schema, after the lines that
// declare the chain they extend.
//
// Method: the lines are parsed as a set-format config with the YANG schema
// of this build. The control is the same config with the output-interface
// leaf misspelled, which the parser must refuse: a parse that accepted any
// line would pass the first half alone.
func TestPortBlockedFixLinesParse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("the YANG schema does not load: %v", err)
	}
	chain := "set firewall table wan family inet\n" +
		"set firewall table wan chain forward type filter\n" +
		"set firewall table wan chain forward hook forward\n" +
		"set firewall table wan chain forward priority 0\n" +
		"set firewall table wan chain forward policy drop\n"
	if _, err := config.ParseSetFormat(schema, chain+webFixLines, config.FormatSet); err != nil {
		t.Fatalf("the fix lines do not parse: %v\n%s", err, webFixLines)
	}
	misspelled := strings.Replace(webFixLines, " when output-interface ", " when output-device ", 1)
	if misspelled == webFixLines {
		t.Fatal("the control did not change the fix lines")
	}
	if _, err := config.ParseSetFormat(schema, chain+misspelled, config.FormatSet); err == nil {
		t.Fatal("the parser accepted a leaf the firewall schema does not hold, so it proves nothing about the fix lines")
	}
}

// TestPortBlockedJudgesEachFamily: a port published in both families is
// blocked by a chain of a table that carries one of them, and the finding
// names the address of that family only. A range is written as a range.
//
// Method: a dual-stack network, a port range with no public address, and one
// dropping forward chain in a table of family ip.
func TestPortBlockedJudgesEachFamily(t *testing.T) {
	container := `{"network":{"lan":{"prefix":["10.88.0.0/24","fd00:88::/64"]}},` +
		`"instance":{"web":{"network":[{"name":"lan"}],"port":{"media":{"protocol":"udp","public-port":"5300-5310","container-port":"5300-5310"}}}}}`
	firewall := `{"table":{"wan4":{"family":"ip","chain":{"forward":{"type":"filter","hook":"forward","priority":"0","policy":"drop"}}}}}`
	findings := portFindings(t, container, firewall)
	if len(findings) != 1 {
		t.Fatalf("%d findings %+v, want one", len(findings), findings)
	}
	if !strings.Contains(findings[0].Message, "destination-address 10.88.0.2,") {
		t.Fatalf("the message %q does not name the IPv4 address alone", findings[0].Message)
	}
	if strings.Contains(findings[0].Message, "fd00:88::") {
		t.Fatalf("the message %q names the IPv6 address a table of family ip does not carry", findings[0].Message)
	}
	want := "set firewall table wan4 chain forward term container_web_media when destination-port 5300-5310\n"
	if !strings.Contains(findings[0].Fix, want) {
		t.Fatalf("the fix\n%s\ndoes not hold %q", findings[0].Fix, want)
	}
	if !strings.Contains(findings[0].Fix, " when protocol udp\n") {
		t.Fatalf("the fix\n%s\ndoes not name the port's protocol", findings[0].Fix)
	}
}

// TestFirewallPolicyChangeIsANewConfig: a commit that changes only the
// firewall policy gives the network package a config that differs, so the
// config transaction installs it and the check judges the new policy. A
// second apply of the config that accepts the port clears the finding.
//
// Method: the same container body parsed with two firewall bodies; the two
// configs must differ, and one manager applies them in turn.
func TestFirewallPolicyChangeIsANewConfig(t *testing.T) {
	blocked, err := parseSections(policySections(webContainer, forwardPolicy(policyDrop, "")))
	if err != nil {
		t.Fatalf("parse refused the blocking policy: %v", err)
	}
	allowed, err := parseSections(policySections(webContainer, forwardPolicy(policyDrop, termToBridge)))
	if err != nil {
		t.Fatalf("parse refused the accepting policy: %v", err)
	}
	if reflect.DeepEqual(blocked, allowed) {
		t.Fatal("two firewall policies give one network config, so a policy commit installs nothing")
	}
	again, err := parseSections(policySections(webContainer, forwardPolicy(policyDrop, termToBridge)))
	if err != nil {
		t.Fatalf("the second parse refused the accepting policy: %v", err)
	}
	if !reflect.DeepEqual(allowed, again) {
		t.Fatal("two parses of one config differ, so every commit would install it again")
	}
	m := newManager()
	m.receive(newFakeEngine())
	ctx := context.Background()
	if err := m.apply(ctx, blocked); err != nil {
		t.Fatalf("apply of the blocking policy: %v", err)
	}
	findings, err := m.answerPortBlocked()
	if err != nil {
		t.Fatalf("the check answered an error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("%d findings %+v under the blocking policy, want one", len(findings), findings)
	}
	if err := m.apply(ctx, allowed); err != nil {
		t.Fatalf("apply of the accepting policy: %v", err)
	}
	findings, err = m.answerPortBlocked()
	if err != nil {
		t.Fatalf("the check answered an error: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("the finding stays after the accepting term is applied: %+v", findings)
	}
}

// TestForwardChainsRefuseUnorderedTerms: a term list of two or more entries
// delivered with no order is refused, as the firewall component refuses it,
// rather than judged in an arbitrary order.
//
// Method: the map form of a two-term list with no order key.
func TestForwardChainsRefuseUnorderedTerms(t *testing.T) {
	terms := `,"term":{"a":{"then":{"accept":{}}},"b":{"then":{"accept":{}}}}`
	_, err := parseSections(policySections(webContainer, forwardPolicy(policyDrop, terms)))
	if err == nil {
		t.Fatal("a term list with no order was accepted")
	}
	if !strings.Contains(err.Error(), "the terms of chain forward of firewall table wan cannot be read in their order") {
		t.Fatalf("the refusal %q does not name the chain and the table", err.Error())
	}
}

// policySectionsWithGroups is a delivery with container, interface, firewall,
// and policy bodies.
func policySectionsWithGroups(container, firewall, policy string) []sdk.ConfigSection {
	return append(policySections(container, firewall), sdk.ConfigSection{
		Root: policyRoot,
		Data: `{"policy":` + policy + `}`,
	})
}

// portFindingsWithGroups parses the delivery with policy definitions, applies
// it through a fresh manager on a fake engine, and answers the port-blocked
// check.
func portFindingsWithGroups(t *testing.T, container, firewall, policy string) (Config, []rpc.DoctorCheckDiagnostic) {
	t.Helper()
	cfg, err := parseSections(policySectionsWithGroups(container, firewall, policy))
	if err != nil {
		t.Fatalf("parse refused a valid config: %v", err)
	}
	m := newManager()
	m.receive(newFakeEngine())
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	findings, err := m.answerPortBlocked()
	if err != nil {
		t.Fatalf("the check answered an error: %v", err)
	}
	return cfg, findings
}

// appContainer publishes port 80 of web on container network app (bridge
// zcn-app, prefix 10.88.0.0/24, assigned address 10.88.0.2).
const appContainer = `{"network":{"app":{"prefix":["10.88.0.0/24"]}},` +
	`"instance":{"web":{"network":[{"name":"app"}],"port":{"http":{"public-port":"8080","container-port":"80"}}}}}`

// TestAcceptOfGroup validates that acceptOf resolves policy address-groups and
// interface-groups over the delivered policy section, recognizes matching
// prefixes and bridges, reports port-blocked when the resolved group does not
// cover the container, and propagates errors for missing groups.
//
// VALIDATES: AC-11 and AC-21 policy group resolution in container port-blocked.
// PREVENTS: skipping @group references or ignoring missing group definitions.
func TestAcceptOfGroup(t *testing.T) {
	const termDestContainers = `,"term":[{"name":"to-containers","when":{"destination-address":"@containers"},"then":{"accept":{}}}]`
	const termDestMixed = `,"term":[{"name":"to-mixed","when":{"destination-address":["@standby","@containers"]},"then":{"accept":{}}}]`
	const termOutBridges = `,"term":[{"name":"to-bridges","when":{"output-interface":"@bridges"},"then":{"accept":{}}}]`

	t.Run("address group covering container reports no finding", func(t *testing.T) {
		policy := `{"address-group":{"containers":{"cidr":["10.88.0.0/24"]}}}`
		_, findings := portFindingsWithGroups(t, webContainer, forwardPolicy(policyDrop, termDestContainers), policy)
		if len(findings) != 0 {
			t.Fatalf("got %d findings %+v, want none", len(findings), findings)
		}
	})

	t.Run("address group holding bare host covering container reports no finding", func(t *testing.T) {
		policy := `{"address-group":{"containers":{"cidr":["10.88.0.2"]}}}`
		_, findings := portFindingsWithGroups(t, webContainer, forwardPolicy(policyDrop, termDestContainers), policy)
		if len(findings) != 0 {
			t.Fatalf("got %d findings %+v, want none", len(findings), findings)
		}
	})

	t.Run("address group missing container reports port-blocked", func(t *testing.T) {
		policy := `{"address-group":{"containers":{"cidr":["10.99.0.0/24"]}}}`
		_, findings := portFindingsWithGroups(t, webContainer, forwardPolicy(policyDrop, termDestContainers), policy)
		if len(findings) != 1 {
			t.Fatalf("got %d findings %+v, want 1", len(findings), findings)
		}
		finding := findings[0]
		if finding.Code != codePortBlocked {
			t.Fatalf("finding code %q, want %q", finding.Code, codePortBlocked)
		}
		if !strings.Contains(finding.Message, webPortNamed) {
			t.Fatalf("finding message %q does not name %q", finding.Message, webPortNamed)
		}
		if !strings.Contains(finding.Message, "chain forward of firewall table wan") {
			t.Fatalf("finding message %q does not name chain forward of table wan", finding.Message)
		}
		if finding.Fix != webFixLines+"commit now" {
			t.Fatalf("finding fix is\n%s\nwant\n%scommit now", finding.Fix, webFixLines)
		}
	})

	t.Run("mixed list with empty standby group recognizes containers", func(t *testing.T) {
		policy := `{"address-group":{"standby":{},"containers":{"cidr":["10.88.0.0/24"]}}}`
		_, findings := portFindingsWithGroups(t, webContainer, forwardPolicy(policyDrop, termDestMixed), policy)
		if len(findings) != 0 {
			t.Fatalf("got %d findings %+v, want none", len(findings), findings)
		}
	})

	t.Run("output-interface group containing bridge accepts port", func(t *testing.T) {
		policy := `{"interface-group":{"bridges":{"interface":["eth0","zcn-app"]}}}`
		_, findings := portFindingsWithGroups(t, appContainer, forwardPolicy(policyDrop, termOutBridges), policy)
		if len(findings) != 0 {
			t.Fatalf("got %d findings %+v, want none", len(findings), findings)
		}
	})

	t.Run("output-interface group without bridge reports port-blocked", func(t *testing.T) {
		policy := `{"interface-group":{"bridges":{"interface":["eth0","zcn-other"]}}}`
		_, findings := portFindingsWithGroups(t, appContainer, forwardPolicy(policyDrop, termOutBridges), policy)
		if len(findings) != 1 {
			t.Fatalf("got %d findings %+v, want 1", len(findings), findings)
		}
		if !strings.Contains(findings[0].Message, webPortNamed) {
			t.Fatalf("finding message %q does not name %q", findings[0].Message, webPortNamed)
		}
		if !strings.Contains(findings[0].Fix, "output-interface zcn-app") {
			t.Fatalf("finding fix %q does not name bridge zcn-app", findings[0].Fix)
		}
	})

	t.Run("policy-only group edit produces a new config", func(t *testing.T) {
		before, err := parseSections(policySectionsWithGroups(webContainer, forwardPolicy(policyDrop, termDestContainers),
			`{"address-group":{"containers":{"cidr":["10.99.0.0/24"]}}}`))
		if err != nil {
			t.Fatalf("parse before edit: %v", err)
		}
		after, err := parseSections(policySectionsWithGroups(webContainer, forwardPolicy(policyDrop, termDestContainers),
			`{"address-group":{"containers":{"cidr":["10.88.0.0/24"]}}}`))
		if err != nil {
			t.Fatalf("parse after edit: %v", err)
		}
		if reflect.DeepEqual(before, after) {
			t.Fatal("editing policy address-group produced an equal Config, so reload would not update port-blocked")
		}
	})

	t.Run("unknown address group propagates error", func(t *testing.T) {
		termMissing := `,"term":[{"name":"to-missing","when":{"destination-address":"@missing"},"then":{"accept":{}}}]`
		_, err := parseSections(policySectionsWithGroups(webContainer, forwardPolicy(policyDrop, termMissing), `{}`))
		if err == nil {
			t.Fatal("missing address group was accepted")
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Fatalf("error is not an opererr.Error: %v", err)
		}
		if !strings.Contains(err.Error(), "@missing") {
			t.Fatalf("error %q does not name @missing", err.Error())
		}
	})

	t.Run("missing policy delivery for group reference fails closed", func(t *testing.T) {
		termMissing := `,"term":[{"name":"to-missing","when":{"destination-address":"@missing"},"then":{"accept":{}}}]`
		_, err := parseSections(policySections(webContainer, forwardPolicy(policyDrop, termMissing)))
		if err == nil {
			t.Fatal("group reference without delivered policy section was accepted")
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Fatalf("error is not an opererr.Error: %v", err)
		}
	})

	t.Run("unknown interface group propagates error", func(t *testing.T) {
		termMissing := `,"term":[{"name":"to-missing","when":{"output-interface":"@missing"},"then":{"accept":{}}}]`
		_, err := parseSections(policySectionsWithGroups(appContainer, forwardPolicy(policyDrop, termMissing), `{}`))
		if err == nil {
			t.Fatal("missing interface group was accepted")
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Fatalf("error is not an opererr.Error: %v", err)
		}
		if !strings.Contains(err.Error(), "@missing") {
			t.Fatalf("error %q does not name @missing", err.Error())
		}
	})
}

// TestAcceptsRejectsUnmatchableDestinationBesideBridge validates that an
// accepting forward term whose destination-address resolves to zero effective
// prefixes (literal none, a nobody group, or an empty complement) is excluded
// from ForwardChain.Accepts and never counted as accepting even when
// output-interface on the same term matches the container bridge.
//
// VALIDATES: AC-11 and AC-21 strict AND-condition exclusion for unmatchable destination-address.
// PREVENTS: suppressing port-blocked warnings when a bridge match sits beside an unmatchable destination.
func TestAcceptsRejectsUnmatchableDestinationBesideBridge(t *testing.T) {
	policy := `{"interface-group":{"bridges":{"interface":["zcn-app"]}},` +
		`"address-group":{` +
		`"quarantine":{"cidr":["none"]},` +
		`"empty-comp":{"cidr":["0.0.0.0/0"],"invert":"yes"}` +
		`}}`

	bridgeModes := []struct {
		name  string
		outIf string
	}{
		{"literal bridge", `"zcn-app"`},
		{"interface-group bridge", `"@bridges"`},
	}

	unmatchableCases := []struct {
		name string
		dest string
	}{
		{"literal none", `["none"]`},
		{"nobody group quarantine", `"@quarantine"`},
		{"empty complement group", `"@empty-comp"`},
	}

	for _, mode := range bridgeModes {
		t.Run(mode.name+" positive control without destination-address", func(t *testing.T) {
			terms := `,"term":[{"name":"to-app","when":{"output-interface":` + mode.outIf + `},"then":{"accept":{}}}]`
			cfg, findings := portFindingsWithGroups(t, appContainer, forwardPolicy(policyDrop, terms), policy)
			if len(cfg.Forward) != 1 || len(cfg.Forward[0].Accepts) != 1 {
				t.Fatalf("forward accepts %+v, want 1 accept term", cfg.Forward)
			}
			if len(findings) != 0 {
				t.Fatalf("positive control reported %d findings %+v, want none", len(findings), findings)
			}
		})

		for _, tc := range unmatchableCases {
			t.Run(mode.name+" beside "+tc.name, func(t *testing.T) {
				terms := `,"term":[{"name":"to-none","when":{"output-interface":` + mode.outIf + `,"destination-address":` + tc.dest + `},"then":{"accept":{}}}]`
				cfg, findings := portFindingsWithGroups(t, appContainer, forwardPolicy(policyDrop, terms), policy)
				if len(cfg.Forward) != 1 {
					t.Fatalf("got %d forward chains, want 1", len(cfg.Forward))
				}
				if len(cfg.Forward[0].Accepts) != 0 {
					t.Fatalf("unmatchable term remained in ForwardChain.Accepts: %+v", cfg.Forward[0].Accepts)
				}
				if len(findings) != 1 {
					t.Fatalf("got %d findings %+v, want 1 port-blocked finding", len(findings), findings)
				}
				if findings[0].Code != codePortBlocked {
					t.Fatalf("finding code %q, want %q", findings[0].Code, codePortBlocked)
				}
				if !strings.Contains(findings[0].Message, webPortNamed) {
					t.Fatalf("finding message %q does not name %q", findings[0].Message, webPortNamed)
				}
				if !strings.Contains(findings[0].Fix, "output-interface zcn-app") {
					t.Fatalf("finding fix %q does not name zcn-app", findings[0].Fix)
				}
			})
		}
	}
}

var registerNetTestURLOnce sync.Once

func ensureTestURLSourceRegistered() {
	registerNetTestURLOnce.Do(func() {
		if slices.Contains(policygroup.RegisteredSourceNodes(), "url") {
			return
		}
		_ = policygroup.RegisterSourceWithIdentity("url",
			func(_ string, _ map[string]any) ([]netip.Prefix, error) {
				return nil, errors.New("test url resolver unused")
			},
			func(group map[string]any) (policygroup.SourceIdentity, error) {
				u, _ := group["url"].(string)
				return policygroup.SourceIdentity{Kind: "url", URL: u}, nil
			},
		)
	})
}

// TestContainerNetworkSourcedDestinationView validates AC-28:
//   - Static-only configs make zero engine calls (no DispatchCommand).
//   - A forward-accepting term referencing a sourced policy address-group queries
//     `show firewall applied-destinations` and evaluates concrete applied intervals.
//   - Membership updates across generations are reflected immediately.
//   - A held-back table or unavailable applied-destinations query yields
//     doctor-container-port-policy-indeterminate naming container, port, table,
//     chain, sourced group, and update policy address-group fix (never wildcard
//     accept and never false port-blocked).
func TestContainerNetworkSourcedDestinationView(t *testing.T) {
	ensureTestURLSourceRegistered()

	t.Run("static-only config makes zero engine calls", func(t *testing.T) {
		cfg, err := parseSections(policySections(webContainer, forwardPolicy(policyDrop, termToAddress)))
		if err != nil {
			t.Fatalf("parse static config: %v", err)
		}
		eng := newFakeEngine()
		m := newManager()
		m.receive(eng)
		if err := m.apply(context.Background(), cfg); err != nil {
			t.Fatalf("apply: %v", err)
		}
		findings, err := m.answerPortBlocked()
		if err != nil {
			t.Fatalf("answerPortBlocked: %v", err)
		}
		if len(findings) != 0 {
			t.Fatalf("got findings %+v, want none", findings)
		}
		if got := eng.dispatched(); len(got) != 0 {
			t.Fatalf("static-only config dispatched commands %v, want zero", got)
		}
	})

	sourcedPolicy := `{"address-group":{"web-targets":{"url":"https://lists.example.net/web.txt"}}}`
	sourcedTerms := `,"term":[{"name":"to-web-feed","when":{"destination-address":"@web-targets"},"then":{"accept":{}}}]`
	sections := append(
		policySections(webContainer, forwardPolicy(policyDrop, sourcedTerms)),
		sdk.ConfigSection{Root: policyRoot, Data: `{"policy":` + sourcedPolicy + `}`},
	)

	cfg, err := parseSections(sections)
	if err != nil {
		t.Fatalf("parse sourced destination config: %v", err)
	}
	if len(cfg.Forward) != 1 || len(cfg.Forward[0].Accepts) != 1 {
		t.Fatalf("got forward %+v, want 1 chain with 1 sourced accept", cfg.Forward)
	}
	if !slices.Equal(cfg.Forward[0].Accepts[0].SourcedGroups, []string{"web-targets"}) {
		t.Fatalf("got sourced groups %v, want [web-targets]", cfg.Forward[0].Accepts[0].SourcedGroups)
	}
	if cfg.Forward[0].Accepts[0].Term != "to-web-feed" {
		t.Fatalf("got term %q, want to-web-feed", cfg.Forward[0].Accepts[0].Term)
	}

	eng := newFakeEngine()
	var currentView appliedDestinationsView
	var currentErr error
	eng.dispatchFn = func(_ context.Context, cmd string) (string, json.RawMessage, error) {
		if cmd != cmdShowFirewallAppliedDestinations {
			return "", nil, errors.New("unexpected command " + cmd)
		}
		if currentErr != nil {
			return "", nil, currentErr
		}
		raw, marshalErr := json.Marshal(currentView)
		return "done", raw, marshalErr
	}

	m := newManager()
	m.receive(eng)
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// Generation 1: applied intervals contain container address 10.88.0.2 -> accepted!
	currentView = appliedDestinationsView{
		Generation: 1,
		Tables: []appliedDestTable{{
			Table:  "wan",
			Family: "inet",
			Terms: []appliedDestTerm{{
				Chain:         "forward",
				Term:          "to-web-feed",
				SourcedGroups: []string{"web-targets"},
				IntervalsV4:   []appliedInterval{{Lo: "10.88.0.0", Hi: "10.88.0.255"}},
			}},
		}},
	}
	findings, err := m.answerPortBlocked()
	if err != nil {
		t.Fatalf("gen 1 answerPortBlocked: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("gen 1 covering container IP reported findings %+v, want none", findings)
	}
	if got := eng.dispatched(); len(got) != 1 || got[0] != cmdShowFirewallAppliedDestinations {
		t.Fatalf("expected 1 dispatch of %q, got %v", cmdShowFirewallAppliedDestinations, got)
	}

	// Generation 2: refresh removes 10.88.0.2 -> immediately reported as port-blocked!
	currentView = appliedDestinationsView{
		Generation: 2,
		Tables: []appliedDestTable{{
			Table:  "wan",
			Family: "inet",
			Terms: []appliedDestTerm{{
				Chain:         "forward",
				Term:          "to-web-feed",
				SourcedGroups: []string{"web-targets"},
				IntervalsV4:   []appliedInterval{{Lo: "198.51.100.0", Hi: "198.51.100.255"}},
			}},
		}},
	}
	findings, err = m.answerPortBlocked()
	if err != nil {
		t.Fatalf("gen 2 answerPortBlocked: %v", err)
	}
	if len(findings) != 1 || findings[0].Code != codePortBlocked {
		t.Fatalf("gen 2 missing container IP: got %+v, want 1 %s", findings, codePortBlocked)
	}

	// Generation 3: table held back -> indeterminate (never wildcard accept, never false port-blocked).
	currentView = appliedDestinationsView{
		Generation: 3,
		Tables: []appliedDestTable{{
			Table:      "wan",
			Family:     "inet",
			HeldBack:   true,
			HeldGroups: []string{"web-targets"},
		}},
	}
	findings, err = m.answerPortBlocked()
	if err != nil {
		t.Fatalf("held-back answerPortBlocked: %v", err)
	}
	if len(findings) != 1 || findings[0].Code != codePortPolicyIndeterminate {
		t.Fatalf("held-back table: got %+v, want 1 %s", findings, codePortPolicyIndeterminate)
	}
	if !strings.Contains(findings[0].Message, webPortNamed) || !strings.Contains(findings[0].Message, "web-targets") {
		t.Fatalf("indeterminate message %q must name container port and sourced group", findings[0].Message)
	}
	if !strings.Contains(findings[0].Fix, "update policy address-group web-targets") {
		t.Fatalf("indeterminate fix %q must name update policy address-group web-targets", findings[0].Fix)
	}

	// Query failure -> indeterminate naming group and fix.
	currentErr = errors.New("firewall plugin unavailable")
	findings, err = m.answerPortBlocked()
	if err != nil {
		t.Fatalf("query-error answerPortBlocked: %v", err)
	}
	if len(findings) != 1 || findings[0].Code != codePortPolicyIndeterminate {
		t.Fatalf("query error: got %+v, want 1 %s", findings, codePortPolicyIndeterminate)
	}
	if !strings.Contains(findings[0].Message, "web-targets") || !strings.Contains(findings[0].Fix, "update policy address-group web-targets") {
		t.Fatalf("query error finding %+v must name group and fix", findings[0])
	}
}

func TestPortBlockedDynamicAddressGroupIndeterminateFix(t *testing.T) {
	dynPolicy := `{"address-group":{"dyn_targets":{"dynamic":{"family":"ipv4","timeout":"60","size":"1024"}}}}`
	dynTerms := `,"term":[{"name":"to-web","when":{"destination-address":"@dyn_targets"},"then":{"accept":{}}}]`
	sections := append(
		policySections(webContainer, forwardPolicy(policyDrop, dynTerms)),
		sdk.ConfigSection{Root: policyRoot, Data: `{"policy":` + dynPolicy + `}`},
	)
	cfg, err := parseSections(sections)
	if err != nil {
		t.Fatalf("parseSections: %v", err)
	}

	eng := newFakeEngine()
	eng.dispatchFn = func(_ context.Context, _ string) (string, json.RawMessage, error) {
		return "done", json.RawMessage(`{"generation":1,"tables":[]}`), nil
	}

	m := newManager()
	m.receive(eng)
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}

	findings, err := m.answerPortBlocked()
	if err != nil {
		t.Fatalf("answerPortBlocked: %v", err)
	}
	if len(findings) != 1 || findings[0].Code != codePortPolicyIndeterminate {
		t.Fatalf("got %+v, want 1 %s", findings, codePortPolicyIndeterminate)
	}
	if !strings.Contains(findings[0].Message, "(dynamic address-group dyn_targets)") {
		t.Errorf("message %q must label dynamic address-group dyn_targets", findings[0].Message)
	}
	if strings.Contains(findings[0].Message, "sourced address-group") {
		t.Errorf("message %q must not mislabel dynamic group as sourced", findings[0].Message)
	}
	if !strings.Contains(findings[0].Fix, "show firewall group | limit name dyn_targets") {
		t.Errorf("fix %q must suggest show firewall group | limit name dyn_targets", findings[0].Fix)
	}
	if strings.Contains(findings[0].Fix, "update policy address-group") {
		t.Errorf("fix %q must not suggest update policy address-group for a dynamic group", findings[0].Fix)
	}
}
