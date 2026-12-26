// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: listener_lockout.go -- judgeSessionListenerCommit

package hub

import "github.com/ze-software/ze/internal/core/sourceaccess"

func init() {
	err := sourceaccess.RegisterCommitCheck(sourceaccess.CommitCheck{
		Name:  commitCheckSessionListener,
		Roots: []string{"environment"},
		Judge: judgeSessionListenerCommit,
	})
	if err != nil {
		panic("BUG: hub: register session listener commit check: " + err.Error())
	}
}
