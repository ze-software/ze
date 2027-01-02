package rpki_test

// Loading a configuration refuses an interface backend that the build does not register, and
// `kernel` is the YANG default. This test binary links the interface component through the
// firewall. The production binary links that backend through the generated composition root
// (internal/component/plugin/all).
import _ "github.com/ze-software/ze/internal/plugins/iface/netlink"
