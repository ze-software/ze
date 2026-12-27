// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Related: listener_migrate.go -- moves the listeners on a reload
// Related: main.go -- runYANGConfig, which makes the follower before SSH opens

package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/ze"
)

// codeListenUnavailable is registered by internal/component/doctor. A listener of a named
// network instance is reported under it.
const codeListenUnavailable = "doctor-listen-unavailable"

// errLinksUnread is in each error of the Links of the listener follower, and tells it from the
// error of a listener that cannot open its socket.
var errLinksUnread = errors.New("Ze cannot tell whether the VRF device of a listener exists") //nolint:staticcheck // The product name opens the sentence.

// startListenerFollower starts the one follower of the VRF devices that the listeners of the
// hub are bound to. The caller MUST call stop after it stopped every server that has it.
func startListenerFollower(bus ze.EventBus) (follower *vrffollow.Follower, stop func()) {
	log := slogutil.Logger("daemon.reload")
	follower = vrffollow.NewFollower(vrffollow.FollowerInputs{
		Bus:    bus,
		Clock:  clock.RealClock{},
		Links:  readListenerLinks,
		Looked: reportUnreadLinks(log),
		Unread: func(err error) {
			log.Warn("an interface event could not be read, so Ze looks at every VRF device of a listener",
				"code", diagnostic.CodeDoctorInternalDefect, "error", err)
		},
	})
	stopFollower := follower.Start()
	cfg := slogutil.ActiveSystemLogConfig()
	stopSyslog := registerSyslogVRFFollower(follower, &cfg)
	stop = func() {
		stopSyslog()
		stopFollower()
	}
	return follower, stop
}

// syslogWatchedInstances returns the sorted set of unique non-default network
// instances configured on active remote syslog collectors.
func syslogWatchedInstances(cfg *slogutil.SystemLogConfig) []string {
	if cfg == nil {
		return nil
	}
	if !cfg.Syslog.Enabled {
		return nil
	}
	seen := make(map[string]struct{}, len(cfg.Syslog.Hosts))
	for _, h := range cfg.Syslog.Hosts {
		inst := slogutil.NormalizeSyslogNetworkInstance(h.NetworkInstance)
		if inst == "" {
			continue
		}
		seen[inst] = struct{}{}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for inst := range seen {
		out = append(out, inst)
	}
	slices.Sort(out)
	return out
}

// registerSyslogVRFFollower registers each named network instance used by
// configured syslog collectors with follower so device arrival or recreation
// wakes the syslog dispatcher immediately.
func registerSyslogVRFFollower(follower *vrffollow.Follower, cfg *slogutil.SystemLogConfig) (stop func()) {
	if follower == nil {
		return func() {}
	}
	instances := syslogWatchedInstances(cfg)
	if len(instances) == 0 {
		return func() {}
	}
	withdraws := make([]func(), 0, len(instances))
	for _, inst := range instances {
		withdraw := follower.Register(inst, func(_ int) error {
			slogutil.WakePendingSyslogInstance(inst)
			return nil
		})
		withdraws = append(withdraws, withdraw)
	}
	return func() {
		for _, withdraw := range withdraws {
			withdraw()
		}
	}
}

// readListenerLinks is vrffollow.LinkIndexes with an error that reportUnreadLinks knows.
func readListenerLinks() (map[string]int, error) {
	indexes, err := vrffollow.LinkIndexes()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errLinksUnread, err)
	}
	return indexes, nil
}

// reportUnreadLinks answers what the follower calls after each look. It logs that the links
// could not be read, once until a look reads them. It does not log a listener that could not
// open its socket, because the server of that listener does (vrffollow.ListenerInputs.Waiting).
// The worker of the follower is the only one that calls the answer.
func reportUnreadLinks(log *slog.Logger) func(error) {
	reported := false
	return func(err error) {
		unread := errors.Is(err, errLinksUnread)
		if unread && !reported {
			log.Warn("the listeners in a network instance stay as they are, and Ze looks again",
				"code", codeListenUnavailable, "error", err, "fix", "ze show doctor")
		}
		reported = unread
	}
}

const listenerServiceLookingGlass = "looking-glass"

// listenerServiceName maps the migrator's short service name to the ze:listener
// schema name used by zeconfig.ListenerEntryPath.
func listenerServiceName(migratorName string) string {
	switch migratorName {
	case svcGRPC:
		return "api-server-grpc"
	case svcLG:
		return listenerServiceLookingGlass
	default:
		return migratorName
	}
}

// nameRefusedEntry puts the config entry of the listener in err when err refuses a listener
// whose VRF device does not exist. A server gets endpoints and no entries, so only the hub can
// name the entry that the operator wrote. Each other error is answered as it is.
func nameRefusedEntry(change *serviceChange, err error) error {
	absent, isAbsent := errors.AsType[*vrffollow.NoDeviceError](err)
	if !isAbsent {
		return err
	}
	refusal, forOperator := errors.AsType[*opererr.Error](err)
	if !forOperator {
		return err
	}
	if change.tree == nil {
		return err
	}
	schema, schemaErr := zeconfig.YANGSchema()
	if schemaErr != nil {
		return errors.Join(err, schemaErr)
	}
	entry, found := zeconfig.ListenerEntryPath(change.tree, schema, listenerServiceName(change.name), absent.Endpoint)
	if !found {
		return err
	}
	var problem textbuf.Buffer
	return opererr.Wrap(absent,
		problem.Str(entry).Str(": ").Str(refusal.Problem()).String(), refusal.Why(), refusal.Fix())
}

// listenContext is the context that a reload gives to a server that moves its listeners. A
// commit refuses a listener whose VRF device does not exist. A reload that brings an earlier
// config back does not: it opens that listener when the device is made again, because a refused
// return would leave the router on the config that nobody accepted.
func listenContext(ctx context.Context) context.Context {
	if transaction.ReloadOriginFrom(ctx).Cause == transaction.ReloadApplies {
		return ctx
	}
	return vrffollow.WithWait(ctx)
}
