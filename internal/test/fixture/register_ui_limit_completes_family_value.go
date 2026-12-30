// Design: docs/architecture/cli/command-completion.md -- value completion of a typed `| limit` key in the SSH CLI
// Related: register_ui_limit_completes_after_pipe.go -- the sibling that completes the keys
// Related: ui_fixture_display_fill_completion.go -- shares displayFill PTY and daemon helpers

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The words the AC-12 scenario types and reads. A family name is the
// registered `<afi>/<safi>` spelling (familyIPv4Unicast and familyIPv6Unicast
// are the registry's own, constants.go); a short form (`ipv4`) is never a
// value of a key the address-family kind types.
// enumeration: exempt (the words this scenario types and expects on the screen; the two flow families are chosen examples, not an inventory)
const (
	completionsTitle     = "Completions"
	familyIPv4Flow       = "ipv4/flow"
	familyIPv6Flow       = "ipv6/flow"
	familyShortIPv4      = "ipv4"
	familyShortIPv6      = "ipv6"
	familyShortL2VPN     = "l2vpn"
	familyPrefixIPv4     = "ipv4/"
	ribProtocolBGP       = "bgp"
	ribProtocolsWhyLead  = "Registered RIB protocols are "
	neighborFamilyAny    = "any"
	neighborFamilyAll    = "all"
	rpkiSubject          = "show bgp rpki"
	dropdownRowSelected  = ">"
	dropdownRowMoreLead  = "..."
	dropdownBoxSideGlyph = "│"
)

// familyShaped matches a token written as a registered family is: two words
// joined by one slash. It is how a family value is told from the other words
// on the screen.
var familyShaped = regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9-]+$`)

// positionalFamilyTells are registered families no help text of `show rib rpf`
// quotes, so only an offered value puts one on the screen after `show rib `.
// enumeration: exempt (chosen by what the help text leaves out, which no registry declares; not an inventory of families)
var positionalFamilyTells = []string{familyIPv4Flow, familyIPv6Flow, "ipv4/multicast", familyL2VPNEVPN, "ipv4/mpls-vpn"}

func init() {
	Register("ui/limit-completes-family-value", uiDriver(limitCompletesFamilyValue))
}

// limitCompletesFamilyValue answers AC-12 of
// spec-cli-command-rationalization-families over a real SSH CLI session: Tab
// in the value position of a `| limit` key completes the values its declared
// value kind enumerates, filtered by the typed prefix, and nothing for a kind
// judged by form. Each step waits for a state the Tab frame draws (the
// menu's title and the values it must hold, or the explanation Tab shows when
// nothing is offered), then reads that frame for what must be absent.
func limitCompletesFamilyValue(ctx context.Context) error {
	var hash bytes.Buffer
	passwd := exec.CommandContext(ctx, "ze", "passwd")
	passwd.Stdin = strings.NewReader("secret\n")
	passwd.Stdout = &hash
	passwd.Stderr = os.Stderr
	if err := passwd.Run(); err != nil {
		return fmt.Errorf("ze passwd: %w", err)
	}
	passwordHash := strings.TrimSpace(hash.String())

	rtrPort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}

	// bgp-rpki registers `show bgp rpki`, whose `| limit prefix` key is typed
	// ip-prefix. No RTR cache listens on its port: the key's declaration, not
	// the cache, is what this scenario reads.
	config := `bus {
    endpoint bgp-rib {
        internal bgp-rib
    }
    endpoint rpki {
        internal bgp-rpki
    }
}

bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    rpki {
        cache-server 127.0.0.1 {
            trusted-network true
            port ` + strconv.Itoa(rtrPort) + `
            source-address auto
        }
    }
    peer edge1 {
        connection {
            remote {
                ip 192.0.2.1
            }
            local {
                ip 127.0.0.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
    }
}

system {
    authentication {
        user ci {
            password "` + passwordHash + `"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
	work, err := os.MkdirTemp("", "ze-ui-limit-completes-family-value-")
	if err != nil {
		return fmt.Errorf("create fixture directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup

	configPath := filepath.Join(work, "family-value.conf")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		return fmt.Errorf("write family-value.conf: %w", err)
	}

	sshAddr := filepath.Join(work, "ssh.addr")
	readyFile := filepath.Join(work, "ready")

	bgpPort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}
	daemonEnv := displayFillEnvironment(os.Environ(), map[string]string{
		envSSHEphemeral: sshAddr,
		envReadyFile:    readyFile,
		envConfigDir:    work,
		envTestBGPPort:  strconv.Itoa(bgpPort),
	})

	var daemonStdout, daemonStderr bytes.Buffer
	daemonCmd := exec.CommandContext(ctx, "ze", "-f", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	daemonCmd.Dir = work
	daemonCmd.Stdin = os.Stdin
	daemonCmd.Stdout = &daemonStdout
	daemonCmd.Stderr = &daemonStderr
	daemonCmd.Env = daemonEnv
	daemon, err := displayFillStart(daemonCmd)
	if err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}
	defer displayFillStop(daemon, syscall.SIGTERM, 5*time.Second)

	ready, err := displayFillPoll(ctx, WaitAttempts(50, 100*time.Millisecond, 200), 100*time.Millisecond, func() (bool, error) {
		if displayFillExited(daemon) {
			return false, fmt.Errorf("daemon exited early\nstdout:\n%s\nstderr:\n%s", daemonStdout.String(), daemonStderr.String())
		}
		return displayFillExists(sshAddr) && displayFillExists(readyFile), nil
	})
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("daemon did not become ready")
	}

	addrBytes, err := os.ReadFile(sshAddr) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read ssh.addr: %w", err)
	}
	addr := strings.TrimSpace(string(addrBytes))
	host, port, found := strings.CutLast(addr, ":")
	if !found {
		return fmt.Errorf("invalid SSH address %q", addr)
	}

	cliEnv := displayFillEnvironment(os.Environ(), map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: "ci",
		envSSHPassword: valueSecret,
		envConfigDir:   work,
		envTerm:        termXterm,
		envNoColor:     "1",
	})

	if err := familyValuesOffered(ctx, cliEnv); err != nil {
		return err
	}
	if err := ribValuesOffered(ctx, cliEnv); err != nil {
		return err
	}
	if err := formKindOffersNothing(ctx, cliEnv); err != nil {
		return err
	}
	if err := neighborFamilyOffered(ctx, cliEnv); err != nil {
		return err
	}

	fmt.Println("OK: | limit family, | limit protocol and the neighbor family complete their kinds' values; ip-prefix completes none")
	return nil
}

// familyValuesOffered: Tab after `show bgp peer | limit family ` offers the
// registered families and never the short form `ipv4`; after `ipv4` typed,
// every family offered starts with `ipv4/`.
func familyValuesOffered(ctx context.Context, env []string) error {
	const line = "show bgp peer | limit family "
	screen, err := displayFillTabAfter(ctx, env, line, completionsTitle, familyIPv4Unicast, familyIPv6Unicast)
	if err != nil {
		return err
	}
	if err := refuseShortFamilyForms(line, screen); err != nil {
		return err
	}

	const typed = "show bgp peer | limit family ipv4"
	narrowed, err := displayFillTabAfter(ctx, env, typed, completionsTitle, familyIPv4Unicast, familyIPv4Flow)
	if err != nil {
		return err
	}
	for _, token := range screenTokens(narrowed) {
		if !familyShaped.MatchString(token) {
			continue
		}
		if !strings.HasPrefix(token, familyPrefixIPv4) {
			return fmt.Errorf("tab after `%s` offered %q, which does not start with %q:\n%s", typed, token, familyPrefixIPv4, narrowed)
		}
	}
	return nil
}

// ribValuesOffered: `show rib bgp`'s `| limit family` key completes the
// registered families through the same path; no family is offered as a
// positional word after `show rib `; and `| limit protocol ` offers every
// protocol the redistribution registry holds, `bgp` among them, and nothing
// else.
func ribValuesOffered(ctx context.Context, env []string) error {
	const familyLine = "show rib bgp | limit family "
	screen, err := displayFillTabAfter(ctx, env, familyLine, completionsTitle, familyIPv4Unicast)
	if err != nil {
		return err
	}
	if err := refuseShortFamilyForms(familyLine, screen); err != nil {
		return err
	}

	// `rpf` is a child command of `show rib`: its offer is the state the
	// Tab frame draws. A positional family hint would sit beside it in the
	// menu.
	const bareLine = "show rib "
	bare, err := displayFillTabAfter(ctx, env, bareLine, "rpf")
	if err != nil {
		return err
	}
	for _, token := range screenTokens(bare) {
		if slices.Contains(positionalFamilyTells, token) {
			return fmt.Errorf("tab after `%s` offered the family %q as a positional word:\n%s", bareLine, token, bare)
		}
	}

	protocols, err := registeredRIBProtocols(ctx, env)
	if err != nil {
		return err
	}
	if !slices.Contains(protocols, ribProtocolBGP) {
		return fmt.Errorf("the daemon's RIB protocols %q do not hold %q", protocols, ribProtocolBGP)
	}
	const protocolLine = "show rib | limit protocol "
	wanted := append([]string{completionsTitle}, protocols...)
	offered, err := displayFillTabAfter(ctx, env, protocolLine, wanted...)
	if err != nil {
		return err
	}
	rows := dropdownRows(offered)
	if len(rows) == 0 {
		return fmt.Errorf("tab after `%s` drew no menu row:\n%s", protocolLine, offered)
	}
	for _, row := range rows {
		if !slices.Contains(protocols, row) {
			return fmt.Errorf("tab after `%s` offered %q, which is not a registered RIB protocol %q:\n%s", protocolLine, row, protocols, offered)
		}
	}
	return nil
}

// formKindOffersNothing: `show bgp rpki | limit prefix` is typed ip-prefix, a
// kind judged by form with no enumeration, so Tab finds no candidate and shows
// the explanation of `show bgp rpki` (or says it declares none) instead of a
// menu. Both name the subject, which is the state waited for.
func formKindOffersNothing(ctx context.Context, env []string) error {
	const line = "show bgp rpki | limit prefix "
	screen, err := displayFillTabAfter(ctx, env, line, rpkiSubject)
	if err != nil {
		return err
	}
	if strings.Contains(screen, completionsTitle) {
		return fmt.Errorf("tab after `%s` drew a completion menu for a kind that enumerates nothing:\n%s", line, screen)
	}
	return nil
}

// neighborFamilyOffered: `show neighbor | limit family` is typed
// neighbor-family, whose values are not BGP address families.
func neighborFamilyOffered(ctx context.Context, env []string) error {
	const line = "show neighbor | limit family "
	values := []string{familyShortIPv4, familyShortIPv6, neighborFamilyAny, neighborFamilyAll}
	screen, err := displayFillTabAfter(ctx, env, line, append([]string{completionsTitle}, values...)...)
	if err != nil {
		return err
	}
	tokens := screenTokens(screen)
	for _, value := range values {
		if !slices.Contains(tokens, value) {
			return fmt.Errorf("tab after `%s` did not offer %q as a value:\n%s", line, value, screen)
		}
	}
	for _, token := range tokens {
		if familyShaped.MatchString(token) {
			return fmt.Errorf("tab after `%s` offered the BGP family %q:\n%s", line, token, screen)
		}
	}
	return nil
}

// refuseShortFamilyForms fails when a short family form stands alone on the
// screen: the address-family kind refuses it, so it is never offered.
func refuseShortFamilyForms(line, screen string) error {
	for _, token := range screenTokens(screen) {
		if slices.Contains([]string{familyShortIPv4, familyShortIPv6, familyShortL2VPN}, token) {
			return fmt.Errorf("tab after `%s` offered the short form %q, which the address-family kind refuses:\n%s", line, token, screen)
		}
	}
	return nil
}

// screenTokens answers the whitespace-separated words of an ANSI-stripped
// screen with the box glyphs and the menu's selection mark taken out, so a
// menu row reads as its candidate alone.
func screenTokens(screen string) []string {
	cleaned := strings.ReplaceAll(screen, dropdownBoxSideGlyph, " ")
	words := strings.Fields(cleaned)
	tokens := make([]string, 0, len(words))
	for _, word := range words {
		tokens = append(tokens, strings.TrimPrefix(word, dropdownRowSelected))
	}
	return tokens
}

// dropdownRows answers the candidate each menu row of the screen names: the
// text between the box's two side glyphs, without the selection mark. The
// title row and the "... N more" row name no candidate.
func dropdownRows(screen string) []string {
	var rows []string
	for line := range strings.Lines(screen) {
		first := strings.Index(line, dropdownBoxSideGlyph)
		if first < 0 {
			continue
		}
		last := strings.LastIndex(line, dropdownBoxSideGlyph)
		if last <= first {
			continue
		}
		inner := strings.TrimSpace(line[first+len(dropdownBoxSideGlyph) : last])
		inner = strings.TrimSpace(strings.TrimPrefix(inner, dropdownRowSelected))
		if inner == "" {
			continue
		}
		if strings.HasPrefix(inner, dropdownRowMoreLead) {
			continue
		}
		rows = append(rows, inner)
	}
	return rows
}

// registeredRIBProtocols answers the protocols the daemon's redistribution
// registry holds, read from the why of the dispatcher's refusal of an
// unregistered `| limit protocol` value (KindWhy over the route-protocol
// kind's enumeration). The fixture's own process links no plugin, so its
// registry is not the daemon's.
func registeredRIBProtocols(ctx context.Context, env []string) ([]string, error) {
	const line = "show rib | limit protocol nosuchprotocol"
	var out bytes.Buffer
	refuse := exec.CommandContext(ctx, "ze", "cli", "-c", line)
	refuse.Env = env
	refuse.Stdout = &out
	refuse.Stderr = &out
	if err := refuse.Run(); err == nil {
		return nil, fmt.Errorf("`ze cli -c %q` was accepted; the route-protocol kind must refuse it:\n%s", line, out.String())
	}
	_, after, found := strings.Cut(out.String(), ribProtocolsWhyLead)
	if !found {
		return nil, fmt.Errorf("the refusal of `%s` does not list the registered protocols (%q):\n%s", line, ribProtocolsWhyLead, out.String())
	}
	listed, _, _ := strings.Cut(after, "\n")
	var protocols []string
	for name := range strings.SplitSeq(listed, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		protocols = append(protocols, name)
	}
	if len(protocols) < 2 {
		return nil, fmt.Errorf("the refusal of `%s` lists %q: a menu needs two protocols or more, so this scenario cannot read one:\n%s", line, protocols, out.String())
	}
	return protocols, nil
}
