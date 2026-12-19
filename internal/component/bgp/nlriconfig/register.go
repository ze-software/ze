// Design: docs/architecture/config/syntax.md -- compact keyed rows.
package nlriconfig

import "github.com/ze-software/ze/internal/component/config"

func init() {
	config.RegisterRowCodec("bgp-nlri", Parse, Format)
}
