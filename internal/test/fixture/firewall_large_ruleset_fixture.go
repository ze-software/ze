// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- writes a firewall of many terms and judges that the kernel holds every one in order
// Related: register_firewall_large_ruleset.go -- the registration of these fixtures
// Related: netfilter_fixture_firewall.go -- orderedTCPDportCount, shared with the live reload fixture

package fixture

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// largeRulesetSampleLines is how much of a wrong chain the failure prints. The
// whole chain is over a thousand lines.
const largeRulesetSampleLines = 8

// largeRuleset is one generated ruleset: term N accepts TCP to port base + N,
// so a rule's port says where in the chain it belongs.
type largeRuleset struct {
	terms int
	base  int
}

func parseLargeRuleset(terms, base string) (largeRuleset, error) {
	count, err := strconv.Atoi(terms)
	if err != nil {
		return largeRuleset{}, fmt.Errorf("terms: %w", err)
	}
	first, err := strconv.Atoi(base)
	if err != nil {
		return largeRuleset{}, fmt.Errorf("base port: %w", err)
	}
	if count < 1 {
		return largeRuleset{}, fmt.Errorf("terms is %d, want 1 or more", count)
	}
	if first < 0 {
		return largeRuleset{}, fmt.Errorf("base port is %d, want 0 or more", first)
	}
	if count > math.MaxUint16-first {
		return largeRuleset{}, fmt.Errorf("term %d would need port %d, over %d", count, first+count, math.MaxUint16)
	}
	return largeRuleset{terms: count, base: first}, nil
}

// config answers the firewall block of one table whose input chain holds the
// ruleset. table is the configured name, without the ze_ the kernel adds.
func (r largeRuleset) config(table string) string {
	var out textbuf.Buffer
	out.Str("firewall { table ").Str(table).Str(" { family inet; chain input {\n")
	out.Str("type filter; hook input; priority 0; policy accept;\n")
	for term := 1; term <= r.terms; term++ {
		out.Str("term t").Int(int64(term)).Str(" { when { protocol tcp; destination-port ").
			Int(int64(r.base + term)).Str("; } then { accept; } }\n")
	}
	return out.Str("} } }\n").String()
}

// judge answers an error unless the listing of the chain holds exactly the
// ruleset, in order.
func (r largeRuleset) judge(listing string) error {
	count, ordered := orderedTCPDportCount(listing, r.base, r.terms)
	if ordered {
		return nil
	}
	sample := strings.SplitN(listing, "\n", largeRulesetSampleLines+1)
	if len(sample) > largeRulesetSampleLines {
		sample = sample[:largeRulesetSampleLines]
	}
	return fmt.Errorf("want %d rules in order from port %d, the order held for %d:\n%s",
		r.terms, r.base+1, count, strings.Join(sample, "\n"))
}

// largeRulesetConfig writes the configuration of a generated ruleset by rename.
func largeRulesetConfig(_ context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New("firewall/large-ruleset-config takes a table name, a number of terms, a base port and an output file")
	}
	ruleset, err := parseLargeRuleset(args[1], args[2])
	if err != nil {
		return err
	}
	if err := writeAtomicFile(args[3], []byte(ruleset.config(args[0])), 0o600); err != nil {
		return err
	}
	var out textbuf.Buffer
	return out.Str("OK: wrote ").Str(args[3]).Str(" with ").Int(int64(ruleset.terms)).Str(" terms\n").StdOut()
}

// largeRulesetCheck reads the input chain of one kernel table once and judges
// it. The table is the kernel's name, ze_ included, as netfilter/nft-check
// takes it.
func largeRulesetCheck(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("firewall/large-ruleset-check takes the kernel name of an inet table, a number of terms and a base port")
	}
	ruleset, err := parseLargeRuleset(args[1], args[2])
	if err != nil {
		return err
	}
	listing, err := nftCheckRead(ctx, "nft", "list", nftChain, nftFamilyInet, args[0], nftChainInput)
	if err != nil {
		return err
	}
	if err := ruleset.judge(listing); err != nil {
		return err
	}
	var out textbuf.Buffer
	return out.Str("Kernel holds all ").Int(int64(ruleset.terms)).Str(" rules in order\n").StdOut()
}
