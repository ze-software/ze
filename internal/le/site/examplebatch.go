// Design: docs/contributing/gh-pages.md -- configuration examples before publication
// Overview: examples.go -- checkSiteExamples fills a batch from the rendered website.
// Related: examplewiki.go -- judgeWikiExamples fills one from the wiki's Markdown.

package site

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/client"
)

const siteContainerRootKind = "ze-container-root"

// Diagnostics follow the ordinary batch first, then the container examples.
type exampleValidator func(ctx context.Context, repository string, samples, rootSamples []string) ([]string, error)

// exampleBatch holds the marked examples of one run. A label means the same
// thing wherever the example is published, so the website and the wiki add
// theirs here and only the wording of a refusal differs.
//
// The caller sets refuse, calls add once for each example, then validate once.
type exampleBatch struct {
	// refuse words the refusal of the example at where, with the step that
	// corrects it on the surface the example is published on.
	refuse func(where, why string) artifactRefusal

	inputs, locations         []string
	rootInputs, rootLocations []string
	// clients counts the laptop profiles, which add judges without Ze's daemon.
	clients int
	bad     []artifactRefusal
}

// add prepares one marked example for the validator, or refuses it.
func (b *exampleBatch) add(where, kind, body string) {
	if strings.TrimSpace(body) == "" {
		b.bad = append(b.bad, b.refuse(where, "The configuration is empty."))
		return
	}
	var input string
	var prepareErr error
	switch kind {
	case "ze-ai-client":
		// This is a laptop ai.conf, outside the daemon's schema.
		b.clients++
		if err := client.ValidateAIConfig(body); err != nil {
			b.bad = append(b.bad, b.refuse(where, err.Error()))
		}
		return
	case "ze-ospf-ipsec", "ze-home", "ze-wireguard", "ze-second-round", stapleExampleKind:
		input, prepareErr = siteCredentialInput(kind, body)
	default:
		input, prepareErr = siteExampleInput(kind, body)
	}
	if prepareErr != nil {
		b.bad = append(b.bad, b.refuse(where, prepareErr.Error()))
		return
	}
	if err := checkSiteBusPrograms(kind, input); err != nil {
		b.bad = append(b.bad, b.refuse(where, err.Error()))
		return
	}
	if kind == siteContainerRootKind {
		b.rootInputs = append(b.rootInputs, input)
		b.rootLocations = append(b.rootLocations, where)
		return
	}
	b.inputs = append(b.inputs, input)
	b.locations = append(b.locations, where)
}

// validate answers how many examples were judged and every refusal. A refusal
// made before the validator ran stops the batch, so nobody waits for a build to
// read it.
func (b *exampleBatch) validate(ctx context.Context, repository string, validate exampleValidator) (int, []artifactRefusal, error) {
	locations := slices.Concat(b.locations, b.rootLocations)
	if len(b.bad) > 0 {
		return b.clients, b.bad, nil
	}
	if len(locations) == 0 {
		return b.clients, nil, nil
	}
	diagnostics, err := validate(ctx, repository, b.inputs, b.rootInputs)
	if err != nil {
		return 0, nil, fmt.Errorf("cannot validate the configuration examples: %w", err)
	}
	if len(diagnostics) != len(locations) {
		return 0, nil, fmt.Errorf("the Ze validator answered for %d of %d examples", len(diagnostics), len(locations))
	}
	for i, problem := range diagnostics {
		if problem != "" {
			b.bad = append(b.bad, b.refuse(locations[i], problem))
		}
	}
	return b.clients + len(locations), b.bad, nil
}
