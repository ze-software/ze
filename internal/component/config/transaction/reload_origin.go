// Design: docs/architecture/config/transaction-protocol.md -- why a reload runs, for the plan of a root
// Related: operation.go -- DecomposeRequest, which carries it to a registered decomposer

package transaction

import "context"

// ReloadCause says why a reload runs. The zero value is a reload that applies a config the
// operator chose.
type ReloadCause string

const (
	// ReloadApplies is a commit, or a reload of the stored config.
	ReloadApplies ReloadCause = ""
	// ReloadReverts brings back the config from before a trial: a confirmed commit that nobody
	// accepted, or that its owner aborted.
	ReloadReverts ReloadCause = "revert"
	// ReloadRejected brings back the config from before the last reload, which applied and was
	// rejected after that.
	ReloadRejected ReloadCause = "rejected"
)

// ReloadOrigin is what the place that starts a reload tells the planner about it.
//
// Trial numbers the confirmed-commit window that is open while the reload runs, or is 0 when
// none is. Every reload of one window has the same number, the one that ends it included, and
// no other window of the process has it.
type ReloadOrigin struct {
	Cause ReloadCause
	Trial uint64
}

type reloadOriginKey struct{}

// WithReloadOrigin answers a context that carries origin to the plan of the reload.
func WithReloadOrigin(ctx context.Context, origin ReloadOrigin) context.Context {
	return context.WithValue(ctx, reloadOriginKey{}, origin)
}

// ReloadOriginFrom answers the origin that ctx carries, or the zero value.
func ReloadOriginFrom(ctx context.Context) ReloadOrigin {
	origin, _ := ctx.Value(reloadOriginKey{}).(ReloadOrigin)
	return origin
}
