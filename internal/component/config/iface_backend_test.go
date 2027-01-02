package config_test

// The firewall finds the device of each interface that a rule names, so a test binary that
// links it also links the interface component. Loading a configuration then refuses an
// interface backend that the build does not register, and `kernel` is the YANG default. The
// production binary links that backend through the generated composition root
// (internal/component/plugin/all).
import _ "github.com/ze-software/ze/internal/plugins/iface/netlink"
