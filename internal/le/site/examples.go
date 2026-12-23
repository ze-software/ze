// Design: docs/contributing/gh-pages.md -- configuration examples before publication
// Related: actions.go -- checkSiteArtifact checks the same rendered bytes before recording a receipt.

package site

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const siteContainerRootKind = "ze-container-root"

// Diagnostics follow the ordinary batch first, then the container examples.
type exampleValidator func(ctx context.Context, repository string, samples, rootSamples []string) ([]string, error)

// Read what a visitor can copy. Only a marked code fence supplies input;
// prose, CLI output, foreign router configurations and shell commands do not.
func checkSiteExamples(ctx context.Context, paths Paths, required map[string]int, validate exampleValidator) (int, []artifactRefusal, error) {
	root, err := os.OpenRoot(paths.Output)
	if err != nil {
		return 0, nil, err
	}
	defer root.Close() //nolint:errcheck // read-only artifact
	var inputs, locations []string
	var rootInputs, rootLocations []string
	var bad []artifactRefusal
	counts := make(map[string]int)
	labels := make(map[string]map[string]int)
	clientCount := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if publicationIgnored(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		deck := strings.HasPrefix(name, "talks/") && path.Base(name) == "slides.md"
		if entry.IsDir() {
			if isReleaseDirectory(name) {
				return fs.SkipDir
			}
			return nil
		}
		if !deck && !strings.HasSuffix(name, htmlExtension) {
			return nil
		}
		data, err := readArtifactPage(root, name)
		if err != nil {
			return err
		}
		if deck {
			// The browser loads slides.md. Its standalone download carries the same
			// Markdown as base64. A producer-only rebuild can leave that copy stale.
			bundle := path.Join(path.Dir(name), "index-inlined.html")
			bundled, err := readArtifactPage(root, bundle)
			if err != nil {
				return fmt.Errorf("read presentation %s: %w", bundle, err)
			}
			if !bytes.Contains(bundled, []byte(`id="embedded-slides" type="text/plain">`+base64.StdEncoding.EncodeToString(data)+"</script>")) {
				return fmt.Errorf("%s does not contain the current %s: rebuild the talk bundle", bundle, name)
			}
			rendered, _, err := renderMarkdown(data)
			if err != nil {
				return err
			}
			data = []byte(rendered)
		}
		if !bytes.Contains(data, []byte("language-ze")) {
			return nil
		}
		return walkExampleBlocks(data, func(kind, body string) {
			counts[name]++
			if labels[name] == nil {
				labels[name] = make(map[string]int)
			}
			labels[name][kind]++
			var loc textbuf.Buffer
			where := loc.Str(name).Str(", Ze example ").Int(int64(counts[name])).Str(" (").Str(kind).Str(")").String()
			if strings.TrimSpace(body) == "" {
				bad = append(bad, exampleRefusal(where, "The configuration is empty."))
				return
			}
			var input string
			var prepareErr error
			switch kind {
			case "ze-ai-client":
				// This is a laptop ai.conf, outside the daemon's schema.
				clientCount++
				if err := client.ValidateAIConfig(body); err != nil {
					bad = append(bad, exampleRefusal(where, err.Error()))
				}
				return
			case "ze-ospf-ipsec", "ze-home", "ze-wireguard", "ze-second-round", stapleExampleKind:
				input, prepareErr = siteCredentialInput(kind, body)
			default:
				input, prepareErr = siteExampleInput(kind, body)
			}
			if prepareErr != nil {
				bad = append(bad, exampleRefusal(where, prepareErr.Error()))
				return
			}
			if err := checkSiteBusPrograms(kind, input); err != nil {
				bad = append(bad, exampleRefusal(where, err.Error()))
				return
			}
			if kind == siteContainerRootKind {
				rootInputs = append(rootInputs, input)
				rootLocations = append(rootLocations, where)
				return
			}
			inputs = append(inputs, input)
			locations = append(locations, where)
		})
	})
	if err != nil {
		return 0, nil, err
	}
	missing, err := guideExampleDifferences(paths, labels)
	if err != nil {
		return 0, nil, err
	}
	for logical, minimum := range required {
		name := versionPath(logical)
		if counts[name] < minimum {
			var msg textbuf.Buffer
			missing = append(missing, msg.Str(name).Str(" has ").Int(int64(counts[name])).Str(" marked examples, expected at least ").Int(int64(minimum)).String())
		}
	}
	slices.Sort(missing)
	for _, message := range missing {
		bad = append(bad, artifactRefusal{Problem: message, Why: "The site cannot verify every configuration example.", Fix: "Check the source fences and rebuild with ./le site build."})
	}
	locations = append(locations, rootLocations...)
	if len(bad) > 0 {
		return clientCount, bad, nil
	}
	if len(locations) == 0 {
		return clientCount, bad, nil
	}
	diagnostics, err := validate(ctx, paths.Repository, inputs, rootInputs)
	if err != nil {
		return 0, nil, fmt.Errorf("cannot validate website configuration examples: %w", err)
	}
	if len(diagnostics) != len(locations) {
		return 0, nil, fmt.Errorf("the Ze validator answered for %d of %d website examples", len(diagnostics), len(locations))
	}
	for i, problem := range diagnostics {
		if problem != "" {
			bad = append(bad, exampleRefusal(locations[i], problem))
		}
	}
	return clientCount + len(locations), bad, nil
}

// readArtifactPage reads a published page or mirror without following aliases.
func readArtifactPage(root *os.Root, name string) ([]byte, error) {
	f, err := publicationOpenFile(root, name)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(f)
	return data, errors.Join(readErr, f.Close())
}

// exampleRefusal refuses one example. Ze also refuses a correct example on a
// machine whose kernel lacks a feature it uses, and that example stays refused:
// the fix names the run whose kernel can judge it, so nobody edits a correct
// page to suit the machine.
func exampleRefusal(where, why string) artifactRefusal {
	return artifactRefusal{Problem: "Ze refused the configuration in " + where, Why: why, Fix: "If Ze names a kernel feature or module this machine lacks, leave the example as it is and run the check on the lab kernel: " +
		`./le --name <name> test qemu docker-lab lab "site check" timeout 15m` +
		". Otherwise correct the example in the page source, rebuild with ./le site build and run ./le site check."}
}

func walkExampleBlocks(data []byte, visit func(string, string)) error {
	z := xhtml.NewTokenizer(bytes.NewReader(data))
	var kind string
	var body strings.Builder
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) {
				return z.Err()
			}
			if kind != "" {
				return errors.New("unterminated Ze example in the rendered HTML")
			}
			return nil
		case xhtml.StartTagToken:
			if kind != "" {
				return errors.New("unexpected markup inside a Ze configuration example")
			}
			t := z.Token()
			if t.Data != "code" {
				continue
			}
			for _, attr := range t.Attr {
				if attr.Key != "class" {
					continue
				}
				for class := range strings.FieldsSeq(attr.Val) {
					label, _ := strings.CutPrefix(class, "language-")
					if siteExampleLabel(label) {
						if kind != "" {
							return errors.New("multiple Ze labels on one code block")
						}
						kind = label
					}
				}
			}
		case xhtml.TextToken:
			if kind != "" {
				body.Write(z.Text())
			}
		case xhtml.EndTagToken:
			if kind != "" && z.Token().Data == "code" {
				visit(kind, strings.TrimSpace(body.String()))
				kind = ""
				body.Reset()
			}
		case xhtml.SelfClosingTagToken, xhtml.CommentToken, xhtml.DoctypeToken:
			if kind != "" {
				return errors.New("unexpected markup inside a Ze configuration example")
			}
		}
	}
}

// Keep existing coverage if a fence accidentally loses its language label.
// Newly labeled blocks are checked even before their page joins this list.
var requiredSiteExamples = map[string]int{
	"architecture/system-architecture/index.html":  5,
	"architecture/testing/ci-format/index.html":    5,
	"architecture/testing/interop/index.html":      1,
	"blog/testing-ze-on-my-home-router/index.html": 1,
	"compare/bgp/index.html":                       2,
	"features/dns-resolver/index.html":             2,
	"features/interfaces/index.html":               4,
	"features/mcp-integration/index.html":          1,
	"features/srv6/index.html":                     3,
	"guides/add-path/index.html":                   3,
	"guides/anomaly/index.html":                    4,
	"guides/api/index.html":                        4,
	"guides/appliance/index.html":                  1,
	"guides/as112/index.html":                      4,
	"guides/audit/index.html":                      1,
	"guides/authentication/index.html":             5,
	"guides/authorization/index.html":              11,
	"guides/bfd/index.html":                        11,
	"guides/bgp-healthcheck/index.html":            3,
	"guides/bgp-peering/index.html":                9,
	"guides/bgp-policy/index.html":                 9,
	"guides/bgp-resilience/index.html":             1,
	"guides/bgp-role/index.html":                   2,
	"guides/bmp/index.html":                        4,
	"guides/cli/index.html":                        2,
	"guides/config-archive/index.html":             8,
	"guides/config-deactivate/index.html":          1,
	"guides/config-reload/index.html":              1,
	"guides/configuration-model/index.html":        106,
	"guides/container-shell/index.html":            1,
	"guides/containers/index.html":                 2,
	"guides/ddos-mitigation/index.html":            6,
	"guides/dns-resolver/index.html":               2,
	"guides/environment-variables/index.html":      1,
	"guides/firewall/index.html":                   21,
	"guides/fleet-config/index.html":               6,
	"guides/flow-export/index.html":                5,
	"guides/flowspec-protected-router/index.html":  1,
	"guides/flowspec-route-reflector/index.html":   1,
	"guides/gnmi/index.html":                       4,
	"guides/graceful-restart/index.html":           3,
	"guides/ipsec/index.html":                      25,
	"guides/irr-filtering/index.html":              6,
	"guides/isis/index.html":                       8,
	"guides/l2tp/index.html":                       12,
	"guides/logging/index.html":                    4,
	"guides/looking-glass/index.html":              5,
	"guides/mcp/chaos/index.html":                  1,
	"guides/mcp/overview/index.html":               5,
	"guides/mcp/remote-access/index.html":          2,
	"guides/migrating-from-vyos/index.html":        2,
	"guides/monitoring/index.html":                 3,
	"guides/mpls/index.html":                       2,
	"guides/mrt-analysis/index.html":               1,
	"guides/network-instances/index.html":          1,
	"guides/operator-access-rbac/index.html":       3,
	"guides/ospf/index.html":                       10,
	"guides/plugins/index.html":                    12,
	"guides/policy-routing/index.html":             5,
	"guides/pppoe/index.html":                      6,
	"guides/public-looking-glass/index.html":       2,
	"guides/quickstart/index.html":                 2,
	"guides/radius/index.html":                     2,
	"guides/redistribution/index.html":             7,
	"guides/route-policy/index.html":               5,
	"guides/route-reflection/index.html":           3,
	"guides/rpki/index.html":                       7,
	"guides/rsvp-te/index.html":                    2,
	"guides/self-update/index.html":                3,
	"guides/source-access-lists/index.html":        3,
	"guides/ssh-ai-assistant/index.html":           1,
	"guides/static-routes/index.html":              16,
	"guides/tacacs/index.html":                     2,
	"guides/traffic-control/index.html":            3,
	"guides/traffic-usage/index.html":              1,
	"guides/ubuntu-build-install/index.html":       2,
	"guides/vpp/index.html":                        3,
	"guides/vrrp/index.html":                       5,
	"guides/web-interface/index.html":              2,
	"project/changes/2026-11-23/index.html":        4,
	"project/changes/2026-11-30/index.html":        2,
	"talks/linx-2026-06/slides.md":                 1,
	"use-cases/appliance-lifecycle/index.html":     1,
	"use-cases/as-path-topology/index.html":        1,
	"use-cases/as112/index.html":                   1,
	"use-cases/exabgp-migration/index.html":        2,
	"use-cases/fleet-management/index.html":        2,
	"use-cases/flowspec-injection/index.html":      1,
	"use-cases/fttp-cpe/index.html":                1,
	"use-cases/igp-edge/index.html":                3,
	"use-cases/route-server/index.html":            1,
	"use-cases/site-to-site-vpn/index.html":        2,
	"use-cases/transit-edge-rpki/index.html":       1,
}
