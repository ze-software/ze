package sysrib

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestShowRIBExactAndLongerTailJudged asks whether the prefix words typed after
// `show rib`, and the values of its `| limit exact` and `| limit longer`
// keys, are judged by the dispatcher from the system RIB's declarations
// alone: one prefix runs as `| limit exact`, a longer prefix with host bits is
// answered as the network it names, an exact prefix with host bits is refused
// naming that network, a value that is not a prefix is refused with the
// kind's words, two words after the command get the ordinary refusal of words
// it does not take with the first choice's pipe form as the fix, and one word
// no choice accepts is refused with each refusing kind's words.
//
// VALIDATES: AC-3 (the CIDR choice of the default selector), AC-4 (exact
// refused with host bits, naming the network), the network-prefix kind on
// `| limit longer`, the former `prefix <prefix>` words keeping no refusal of
// their own; a word its kind refuses never copied into a fix.
// PREVENTS: a positional read in the handler, or `foo` copied into a fix.
func TestShowRIBExactAndLongerTailJudged(t *testing.T) {
	registerSysRIBDeclarations(t)
	for input, want := range map[string]string{
		"show rib 10.0.0.0/24":               "show rib | limit exact 10.0.0.0/24",
		"show rib | limit longer 10.0.0.1/8": "show rib | limit longer 10.0.0.0/8",
		"show rib | limit longer 10.0.0.0/8": "show rib | limit longer 10.0.0.0/8",
	} {
		got, err := command.CanonicalLine(input)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", input, got, want)
		}
	}
	for input, wants := range map[string][]string{
		"show rib | limit exact 10.0.0.1/24": {"the network that holds it is 10.0.0.0/24", "\nfix: show rib | limit exact"},
		"show rib | limit exact 10.0.0.1":    {"| limit longest-match <address>", "\nfix: show rib | limit exact"},
		"show rib | limit exact foo":         {"An exact prefix is an IPv4 or IPv6 prefix", "\nfix: show rib | limit exact"},
		"show rib | limit longer 10.0.0.1":   {"invalid IP prefix in | limit longer", "A prefix is an IPv4 or IPv6 address", "\nfix: show rib | limit longer 10.0.0.0/24"},
		"show rib | limit longer foo":        {"A prefix is an IPv4 or IPv6 address", "\nfix: show rib | limit longer 10.0.0.0/24"},
	} {
		got, err := command.CanonicalLine(input)
		if err == nil {
			t.Errorf("CanonicalLine(%q) accepted it as %q", input, got)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("CanonicalLine(%q) refusal %q lacks %q", input, err, want)
			}
		}
		if _, fix, _ := strings.Cut(err.Error(), "\nfix: "); strings.Contains(fix, "foo") {
			t.Errorf("CanonicalLine(%q) copied a word no kind accepted into the fix %q", input, fix)
		}
	}

	// Two words after show rib (the former `prefix <prefix>` spelling): the
	// default selector takes one word, never two, so both are refused as words
	// the command does not take, and the fix is the pipe form of the
	// selector's first choice, copying neither word.
	input := "show rib prefix 10.0.0.0/24"
	_, err := command.CanonicalLine(input)
	refusal, isRefusal := errors.AsType[*opererr.Error](err)
	if !isRefusal {
		t.Fatalf("CanonicalLine(%q): want an operator refusal, got %v", input, err)
	}
	if !strings.Contains(refusal.Why(), "show rib declares no argument or view that takes them") {
		t.Errorf("CanonicalLine(%q) why %q does not say show rib takes no such words", input, refusal.Why())
	}
	if refusal.Fix() != "show rib | limit longest-match 192.0.2.1" {
		t.Errorf("CanonicalLine(%q) fix %q, want %q", input, refusal.Fix(), "show rib | limit longest-match 192.0.2.1")
	}
	for _, word := range []string{"prefix", "10.0.0.0/24"} {
		if strings.Contains(refusal.Fix(), word) {
			t.Errorf("CanonicalLine(%q) copied the refused word %q into the fix %q", input, word, refusal.Fix())
		}
	}

	// One word no choice of the default selector accepts: the refusal gives
	// the words of each of the four refusing choices' kinds, and the fix is the
	// first choice's pipe form, copying no refused word.
	lone := "show rib fe80"
	_, err = command.CanonicalLine(lone)
	refusal, isRefusal = errors.AsType[*opererr.Error](err)
	if !isRefusal {
		t.Fatalf("CanonicalLine(%q): want an operator refusal, got %v", lone, err)
	}
	for _, want := range []string{
		"An IP address is an IPv4 address such as 192.0.2.1 or an IPv6 address such as 2001:db8::1, with no zone",
		"An exact prefix is an IPv4 or IPv6 prefix",
		"One word after the command is an IP address, an IP prefix, or the start of one as Ze prints it",
		"RIB protocols",
	} {
		if !strings.Contains(refusal.Why(), want) {
			t.Errorf("CanonicalLine(%q) why %q lacks the kind's words %q", lone, refusal.Why(), want)
		}
	}
	if refusal.Fix() != "show rib | limit longest-match 192.0.2.1" {
		t.Errorf("CanonicalLine(%q) fix %q, want %q", lone, refusal.Fix(), "show rib | limit longest-match 192.0.2.1")
	}
	if strings.Contains(refusal.Fix(), "fe80") {
		t.Errorf("CanonicalLine(%q) copied the refused word into the fix %q", lone, refusal.Fix())
	}
}

// TestNetworkPrefixAcceptsWhatTheHandlerAccepted pins the network-prefix kind
// to the parse the removed candidates command made before the judgment moved:
// what netip.ParsePrefix accepts, answered masked.
//
// VALIDATES: AC-13, no widening and no narrowing.
// PREVENTS: the kind drifting from the handler it replaced.
func TestNetworkPrefixAcceptsWhatTheHandlerAccepted(t *testing.T) {
	for value, want := range map[string]string{
		"10.0.0.0/24":   "10.0.0.0/24",
		"10.0.0.1/24":   "10.0.0.0/24",
		"2001:db8::/32": "2001:db8::/32",
	} {
		got, verdict, _ := checkNetworkPrefix(value)
		if verdict != command.ValueAccepted || got != want {
			t.Errorf("checkNetworkPrefix(%q) = %q, %v; want %q accepted", value, got, verdict, want)
		}
	}
	for _, value := range []string{"10.0.0.1", "10.0.0.0/33", "foo", ""} {
		if _, verdict, _ := checkNetworkPrefix(value); verdict == command.ValueAccepted {
			t.Errorf("checkNetworkPrefix(%q) accepted a value the handler refused", value)
		}
	}
}
