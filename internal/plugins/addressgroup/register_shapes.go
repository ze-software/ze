// Design: docs/architecture/address-group-owner.md -- in-core answer shape declarations for address-group commands
// Related: register.go -- commandDecls shared with Stage 1 plugin registration
// Related: register_cmd.go -- daemon-side command forwarders

package addressgroup

import "github.com/ze-software/ze/internal/component/command"

func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: address-group: answer shapes: " + err.Error())
	}
}
