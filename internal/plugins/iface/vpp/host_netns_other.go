// Design: docs/research/vpp-deployment-reference.md -- the network namespace of the LCP TAPs
// Overview: host_netns.go -- the seams this file refuses on a system without VPP

//go:build !linux

package ifacevpp

// inHostNetns refuses: only Linux has network namespaces and the devices of LCP
// pairs.
func inHostNetns(string, func() error) error { return errNetnsNotLinux }

func hostDevice(string) (index int, found bool, err error) { return 0, false, errNetnsNotLinux }

func setHostIPv6(_, _, _ string) error { return errNetnsNotLinux }

func hostDeviceDown(string) (bool, error) { return false, errNetnsNotLinux }
