package l2tp_test

// Loading a configuration refuses an interface backend that the build does not
// register, and `kernel` is the YANG default. The production binary links that
// backend through the generated composition root (internal/component/plugin/all).
// The other files here that link it are Linux only, so this one links it on
// every system the tests run on.
import _ "github.com/ze-software/ze/internal/plugins/iface/netlink"
