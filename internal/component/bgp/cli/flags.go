// Design: docs/architecture/bgp/README.md — BGP CLI flag parsing

package cli

import "github.com/ze-software/ze/internal/core/textbuf"

// pluginFlags collects multiple --plugin flag values.
type pluginFlags []string

func (p *pluginFlags) String() string {
	return textbuf.Join(*p, ",")
}

func (p *pluginFlags) Set(value string) error {
	*p = append(*p, value)
	return nil
}
