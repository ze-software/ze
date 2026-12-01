// SPDX-License-Identifier: GPL-2.0-or-later
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
/*
 * kwhotplug: the modes of device nodes that come after boot (static
 * aarch64 musl), `kwbox hotplug` in the base's kw layer (kwbox.c), which
 * /usr/lib/kw/rc starts. The guest has no udev, devtmpfs makes every node
 * root's with mode 0600, and rc gives the console user the devices the
 * drivers make at boot; this does the same for the ones a hot-plugged
 * device brings, which are kwusb's (the host's USB devices):
 *
 *   /dev/bus/usb/BBB/DDD   0666: usbfs, for libusb programs (adb, fastboot,
 *                          dfu-util, openocd, rtl-sdr)
 *   /dev/ttyUSB*           group dialout (where the root has it), 0666, as
 *                          rc gives /dev/ttyACM*: the images' user is not
 *                          in dialout
 *
 * It listens to the kernel's uevents (NETLINK_KOBJECT_UEVENT, group 1: the
 * kernel makes the node before it sends "add") and sets a node's mode on
 * its "add"; the nodes that are there when it starts (a device attached
 * before rc ran), and all of them again after the socket lost events
 * (ENOBUFS), get theirs from a scan of /dev. It sleeps in recv() otherwise.
 *
 *   kwhotplug        bind the socket, then run in the background (the
 *                    call returns once events can no longer be missed)
 *   kwhotplug -f     stay in the foreground
 *   kwhotplug -1     only scan /dev once and exit
 * Errors print "kwhotplug: WHAT: strerror" and exit 1.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <glob.h>
#include <grp.h>
#include <stdio.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <unistd.h>
#include <linux/netlink.h>

static gid_t dialout = (gid_t)-1;

/* A usbfs node, by its name under /dev. */
static int is_usbfs(const char *name)
{
	return !strncmp(name, "bus/usb/", 8);
}

static int is_usb_tty(const char *name)
{
	return !strncmp(name, "ttyUSB", 6);
}

/* The node /dev/NAME of a device in SUBSYSTEM (DEVTYPE may be NULL). */
static void node(const char *subsystem, const char *devtype, const char *name)
{
	char path[300];

	if (strstr(name, "..") || snprintf(path, sizeof(path), "/dev/%s", name) >= (int)sizeof(path))
		return;
	if (!strcmp(subsystem, "usb") && devtype && !strcmp(devtype, "usb_device") && is_usbfs(name)) {
		chmod(path, 0666);
	} else if (!strcmp(subsystem, "tty") && is_usb_tty(name)) {
		if (dialout != (gid_t)-1)
			chown(path, (uid_t)-1, dialout);
		chmod(path, 0666);
	}
}

/* The nodes that are there now. */
static void scan(void)
{
	static const struct { const char *pattern, *subsystem, *devtype; } sets[] = {
		{ "/dev/bus/usb/*/*", "usb", "usb_device" }, { "/dev/ttyUSB*", "tty", NULL },
	};
	glob_t g;
	size_t i, j;

	for (i = 0; i < sizeof(sets) / sizeof(sets[0]); i++) {
		if (!glob(sets[i].pattern, 0, NULL, &g)) {
			for (j = 0; j < g.gl_pathc; j++)
				node(sets[i].subsystem, sets[i].devtype, g.gl_pathv[j] + 5);
			globfree(&g);
		}
	}
}

/* One uevent: "add@/devices/...", then KEY=value strings, each ending in a NUL. */
static void event(const char *buf, size_t len)
{
	const char *action = NULL, *subsystem = NULL, *devtype = NULL, *name = NULL;
	const char *p = buf, *end = buf + len;

	while (p < end) {
		size_t n = strnlen(p, end - p);

		if (p + n == end)
			break;
		if (!strncmp(p, "ACTION=", 7))
			action = p + 7;
		else if (!strncmp(p, "SUBSYSTEM=", 10))
			subsystem = p + 10;
		else if (!strncmp(p, "DEVTYPE=", 8))
			devtype = p + 8;
		else if (!strncmp(p, "DEVNAME=", 8))
			name = p + 8;
		p += n + 1;
	}
	if (action && subsystem && name && !strcmp(action, "add"))
		node(subsystem, devtype, name);
}

static int fail(const char *what)
{
	fprintf(stderr, "kwhotplug: %s: %s\n", what, strerror(errno));
	return 1;
}

int main(int argc, char **argv)
{
	struct sockaddr_nl addr = { .nl_family = AF_NETLINK, .nl_groups = 1 };
	const char *opt = argc > 1 ? argv[1] : "";
	struct group *gr = getgrnam("dialout");
	static char buf[16384];
	int fd, null;

	if (argc > 2 || (*opt && strcmp(opt, "-f") && strcmp(opt, "-1"))) {
		fprintf(stderr, "usage: kwhotplug [-f | -1]\n");
		return 2;
	}
	if (gr)
		dialout = gr->gr_gid;
	if (!strcmp(opt, "-1")) {
		scan();
		return 0;
	}
	fd = socket(AF_NETLINK, SOCK_DGRAM | SOCK_CLOEXEC, NETLINK_KOBJECT_UEVENT);
	if (fd < 0 || bind(fd, (struct sockaddr *)&addr, sizeof(addr)) < 0)
		return fail("uevent socket");
	if (!*opt) {
		switch (fork()) {
		case -1:
			return fail("fork");
		case 0:
			break;
		default:
			return 0;
		}
		setsid();
		if (chdir("/") < 0)
			return fail("/");
		null = open("/dev/null", O_RDWR);
		if (null >= 0) {
			dup2(null, 0);
			dup2(null, 1);
			dup2(null, 2);
			if (null > 2)
				close(null);
		}
	}
	scan();
	for (;;) {
		struct sockaddr_nl from = { 0 };
		struct iovec iov = { buf, sizeof(buf) };
		struct msghdr msg = { .msg_name = &from, .msg_namelen = sizeof(from), .msg_iov = &iov, .msg_iovlen = 1 };
		ssize_t n = recvmsg(fd, &msg, 0);

		if (n < 0) {
			if (errno == EINTR)
				continue;
			if (errno == ENOBUFS) {
				scan();
				continue;
			}
			return fail("recv");
		}
		/* The kernel's own (pid 0, group 1), not another process's message. */
		if (from.nl_pid != 0 || from.nl_groups != 1)
			continue;
		event(buf, (size_t)n);
	}
}
