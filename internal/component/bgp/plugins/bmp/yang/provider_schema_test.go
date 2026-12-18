// Design: docs/architecture/api/commands.md -- self-contained BMP command schema

package yang

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: ze-bmp-cmd.yang owns the hidden request bmp rib provider-query
// command of the bmp protocol provider of show rib so removing bgp-bmp removes
// the provider's RPC schema together with its handler.
// PREVENTS: the provider's hidden RPC leaking into a shared schema or losing
// its ze:hidden declaration.
func TestBMPCmdSchemaOwnsRIBProviderQuery(t *testing.T) {
	source := ZeBMPCmd.SourceText()
	for _, want := range []string{
		"container request",
		"container bmp",
		"container rib",
		"container provider-query",
		"ze:hidden true;",
		`ze:command "ze-bgp:bmp-rib-provider-query";`,
	} {
		if !strings.Contains(source, want) {
			t.Errorf("ze-bmp-cmd.yang must declare %q for the bmp show-rib provider", want)
		}
	}

	request := ZeBMPCmd.Root("request")
	if request == nil {
		t.Fatal("ze-bmp-cmd.yang must compile container request")
	}
	bmp := request.Child("bmp")
	if bmp == nil {
		t.Fatal("ze-bmp-cmd.yang must compile container request/bmp")
	}
	rib := bmp.Child("rib")
	if rib == nil {
		t.Fatal("ze-bmp-cmd.yang must compile container request/bmp/rib")
	}
	pq := rib.Child("provider-query")
	if pq == nil {
		t.Fatal("ze-bmp-cmd.yang must compile container request/bmp/rib/provider-query")
	}
	cmdExt, hasCmd := pq.Extension(model.QualifiedName{Module: "ze-extensions", Local: "command"})
	if !hasCmd {
		t.Fatalf("provider-query missing ze:command extension")
	}
	if cmdExt.Argument != "ze-bgp:bmp-rib-provider-query" {
		t.Errorf("provider-query ze:command = %q, want ze-bgp:bmp-rib-provider-query", cmdExt.Argument)
	}
	hiddenExt, hasHidden := pq.Extension(model.QualifiedName{Module: "ze-extensions", Local: "hidden"})
	if !hasHidden {
		t.Fatalf("provider-query missing ze:hidden extension")
	}
	if hiddenExt.Argument != "true" {
		t.Errorf("provider-query ze:hidden = %q, want true", hiddenExt.Argument)
	}
}
