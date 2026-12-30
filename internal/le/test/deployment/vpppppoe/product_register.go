// Design: docs/labs/pppoe-interop.md -- real-product lab command entry point.
// Related: register.go -- these actions share the established native lab area.
package testvpppppoe

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

func answerProduct(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the product PPPoE lab cannot find the checkout", "Its fresh daemon and independent peers cannot be prepared.", "./le test deployment vpp-pppoe product"))
		return nil, 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	report := RunProduct(ctx, root, args.One(imageKeyword))
	if report.Code != 0 {
		leaction.ReportError(opererr.New("the configured Ze PPPoE lab did not establish its IPv4 acceptance result", "Read the named scenario's evidence below; a setup, peer, state or cleanup failure cannot establish the product packet path.", "./le --name session test qemu docker-lab lab \"test deployment vpp-pppoe product\" timeout 3600s"))
	}
	return report, report.Code
}

func answerProductFramed(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the framed-route PPPoE lab cannot find the checkout", "Its fresh daemon, FreeRADIUS and independent peers cannot be prepared.", "./le test deployment vpp-pppoe product-framed"))
		return nil, 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	report := runProductSuite(ctx, root, args.One(imageKeyword), productSuiteFramed)
	if report.Code != 0 {
		leaction.ReportError(opererr.New("the configured Ze PPPoE lab did not establish its RADIUS Framed-Route result", "Read the named scenario's evidence below; only an attached native route through the session that carries traffic and leaves with it establishes the framed route.", "./le --name session test qemu docker-lab lab \"test deployment vpp-pppoe product-framed\" timeout 3600s"))
	}
	return report, report.Code
}

func answerProductRestart(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the VPP-restart PPPoE lab cannot find the checkout", "Its fresh daemon and independent peers cannot be prepared.", "./le test deployment vpp-pppoe product-restart"))
		return nil, 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	report := runProductSuite(ctx, root, args.One(imageKeyword), productSuiteRestart)
	if report.Code != 0 {
		leaction.ReportError(opererr.New("the configured Ze PPPoE lab did not establish its VPP restart recovery result", "Read the scenario evidence below; Ze must drain sessions on VPP SIGKILL, restart VPP with a new PID, clear backend-lost/reconcile warnings, and serve fresh sessions.", "./le --name session test qemu docker-lab lab \"test deployment vpp-pppoe product-restart\" timeout 3600s"))
	}
	return report, report.Code
}

func answerProductRate(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the policer CoA PPPoE lab cannot find the checkout", "Its fresh daemon, FreeRADIUS and independent peers cannot be prepared.", "./le test deployment vpp-pppoe product-rate"))
		return nil, 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	report := runProductSuite(ctx, root, args.One(imageKeyword), productSuiteRate)
	if report.Code != 0 {
		leaction.ReportError(opererr.New("the configured Ze PPPoE lab did not establish its VPP policer and CoA result", "Read the scenario evidence below; initial policy shaper rates and CoA updates must match VPP policers without restarting VPP.", "./le --name session test qemu docker-lab lab \"test deployment vpp-pppoe product-rate\" timeout 3600s"))
	}
	return report, report.Code
}
