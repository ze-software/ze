// Design: docs/architecture/api/architecture.md -- shared bus filter and delivery graph helpers.

package busgraph

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// CLIPrefixMatchesFold matches a CLI command prefix against a full command
// case-insensitively at a word boundary (exact match or followed by a single
// space).
func CLIPrefixMatchesFold(prefix, full string) bool {
	return cliPrefixMatchesFold(prefix, full)
}

func cliPrefixMatchesFold(prefix, full string) bool {
	lp := strings.ToLower(prefix)
	lf := strings.ToLower(full)
	return cliPrefixMatches(lp, lf)
}

func eventTagsToRPCTags(tags []events.TagDef) []rpc.MessageTagDecl {
	if len(tags) == 0 {
		return nil
	}
	out := make([]rpc.MessageTagDecl, len(tags))
	for i := range tags {
		out[i] = rpc.MessageTagDecl{
			Name:   tags[i].Name,
			Values: slices.Clone(tags[i].Values),
		}
	}
	return out
}

func findEndpointFilter(compiled *CompiledBus, epName, epPath string) *CompiledParticipantFilter {
	if compiled == nil {
		return nil
	}
	if f := compiled.Filter(epPath); f != nil {
		return f
	}
	return compiled.EndpointFilter(epName)
}

func enrichDormantReason(msg, baseReason string) string {
	if msg == "" {
		return baseReason
	}
	if strings.Contains(baseReason, "bus { endpoint ") {
		return baseReason
	}
	senders := compiledSendersForMessage(msg)
	if len(senders) == 0 {
		return baseReason
	}
	sender := senders[0]
	var tb textbuf.Buffer
	if baseReason != "" {
		tb.Str(baseReason).Str("; ")
	}
	tb.Str("load ").Str(sender).Str(" with: bus { endpoint ").Str(sender).
		Str(" { internal ").Str(sender).Str("; } }")
	return tb.String()
}

func compiledSendersForMessage(msg string) []string {
	var senders []string
	for _, reg := range registry.AllWithoutYANG() {
		for i := range reg.Sends {
			if reg.Sends[i].Message == msg {
				senders = append(senders, reg.Name)
				break
			}
		}
	}
	slices.Sort(senders)
	return senders
}
