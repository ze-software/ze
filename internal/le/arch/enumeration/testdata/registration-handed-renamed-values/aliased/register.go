package aliased

import probecodes "github.com/ze-software/ze/shared"

func init() {
	diagnostic.Register(diagnostic.CodeMeta{Code: probecodes.First})
}
