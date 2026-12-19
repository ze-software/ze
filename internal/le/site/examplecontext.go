// Design: docs/contributing/gh-pages.md -- supply the context omitted from published Ze examples.
package site

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/test/tmpfs"
)

// siteExampleInput prepares one input for ze config validate. The fence label
// selects the missing context. Never fix a setting in the example here, even
// if it is invalid. The validator must see exactly what a reader will copy.
func siteExampleInput(kind, body string) (string, error) {
	switch kind {
	case "ze":
		return siteStandaloneExample(body)
	case "ze-peer":
		peer, err := siteExampleInsert(body, siteTransitSettings, "peer transit-a {")
		if err != nil {
			return "", err
		}
		return sitePeerEndpoints + siteBGPStart + peer + "\n}\n", nil
	case "ze-rib":
		bus, err := siteExampleInsert(body, "internal bgp-gr;", "bus {", "endpoint script-a {")
		if err != nil {
			return "", err
		}
		return siteBGPStart + siteTransitPeer + "}\n" + bus, nil
	case "ze-filter":
		if _, err := siteExampleInsert(body, "", "filter {"); err != nil {
			return "", err
		}
		return siteBGPStart + "peer transit-a {\n" + siteTransitSettings + body + "\n}\n}\n", nil
	case "ze-bfd":
		return siteExampleInsert(body, siteGatewayProfile, "bfd {")
	case "ze-relay":
		return siteExampleInsert(body, "remote lns-retail { address 203.0.113.10; }", "l2tp {")
	case "ze-exabgp":
		bus, err := siteExampleInsert(body, "", "bus {", "endpoint inject-routes {")
		if err != nil {
			return "", err
		}
		return siteBGPStart + siteTransitPeer + siteSecondPeer + "}\n" + bus, nil
	case "ze-ci":
		return siteCIExample(body)
	case "ze-shell":
		return siteShellExample(body)
	default:
		return "", fmt.Errorf("unknown Ze example label %q", kind)
	}
}

const (
	siteBGPStart        = "bgp {\nrouter-id 192.0.2.1;\n"
	siteTransitSettings = `connection { local { ip 192.0.2.1; } remote { ip 192.0.2.2; } }
session { asn { local 64500; remote 64501; } }
`
	siteTransitPeer = "peer transit-a {\n" + siteTransitSettings + "}\n"
	siteSecondPeer  = `peer transit-b {
    connection { local { ip 192.0.2.1; } remote { ip 192.0.2.3; } }
    session { asn { local 64500; remote 64502; } }
}
`
	sitePeerEndpoints = `bus {
    endpoint bgp-rib { internal bgp-rib; }
    endpoint rpki { internal bgp-rpki; }
}
`
	siteGatewayProfile = `profile gateway {
    desired-min-tx-us 200000;
    required-min-rx-us 200000;
    detect-multiplier 3;
}`
)

func siteStandaloneExample(body string) (string, error) {
	if siteExampleStart(body) == "" {
		return "", errors.New("the example contains no configuration")
	}
	return body, nil
}

// siteExampleStart returns a suffix so callers can retain comments and spacing.
func siteExampleStart(body string) string {
	for line := range strings.Lines(body) {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if !strings.HasPrefix(trimmed, "#") {
				return strings.TrimLeft(body, " \t\r\n")
			}
		}
		body = body[len(line):]
	}
	return ""
}

// Only insert after an exact opening header. A renamed peer, an omitted
// endpoint or a header appearing only in a comment must fail the check.
func siteExampleInsert(body, extra string, headers ...string) (string, error) {
	rest := body
	for _, header := range headers {
		var found bool
		rest, found = strings.CutPrefix(siteExampleStart(rest), header)
		if !found {
			return "", fmt.Errorf("expected the example to open with %q", header)
		}
	}
	content := siteExampleStart(rest)
	if content == "" {
		return "", errors.New("missing the contents of the example block")
	}
	if strings.HasPrefix(content, "}") {
		return "", errors.New("the example block is empty")
	}
	if extra == "" {
		return body, nil
	}
	return body[:len(body)-len(rest)] + "\n" + extra + "\n" + rest, nil
}

// Use the fixture reader to honor the actual terminator rules, including
// fixtures containing other stdin blocks for simulated peers.
func siteCIExample(body string) (string, error) {
	fixture, err := tmpfs.Parse(strings.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("read the example fixture: %w", err)
	}
	for line := range strings.Lines(body) {
		header, found := strings.CutSuffix(strings.TrimSpace(line), ":terminator=EOF_CONF")
		if !found {
			continue
		}
		key, name, _ := strings.Cut(header, "=")
		switch key {
		case "stdin":
			if data, ok := fixture.StdinBlocks[name]; ok {
				return siteStandaloneExample(string(data))
			}
		case "tmpfs":
			if file := fixture.Lookup(name); file != nil {
				return siteStandaloneExample(string(file.Content))
			}
		}
	}
	return "", errors.New("expected a stdin or tmpfs configuration ending at EOF_CONF")
}

// Read the literal here-document without running the example shell commands.
// Pass every line between the two markers, including unrecognized commands.
func siteShellExample(body string) (string, error) {
	const marker = "<<'EOF'"
	var start, end, offset int
	for line := range strings.Lines(body) {
		text := strings.TrimRight(line, "\r\n")
		if strings.HasSuffix(text, marker) {
			if !strings.HasPrefix(strings.TrimSpace(text), "cat ") {
				return "", errors.New("expected cat to introduce the configuration here-document")
			}
			if start != 0 {
				return "", errors.New("expected only one configuration here-document")
			}
			start = offset + len(line)
		}
		if text == "EOF" {
			if start == 0 {
				return "", errors.New("unexpected EOF before the configuration")
			}
			if end != 0 {
				return "", errors.New("unexpected second EOF after the configuration")
			}
			end = offset
		}
		offset += len(line)
	}
	if end == 0 {
		return "", errors.New("expected a quoted configuration here-document ending at EOF")
	}
	input := body[start:end]
	if !strings.HasPrefix(siteExampleStart(input), "set ") {
		return "", errors.New("the configuration here-document must start with a set command")
	}
	return input, nil
}
