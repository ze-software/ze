// SPDX-License-Identifier: GPL-2.0-or-later
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
//
// kwcap: capture from a V4L2 camera (/dev/video0: kwcam) with the raw
// ioctls, as v4l2-ctl --stream-mmap does, for the SDK's camera tests
// (test/api.test.ts, test/camera-check.mjs). Static, no libv4l2.
//
//   kwcap i420|nv12|yuyv|h264 WIDTH HEIGHT FPS COUNT [FILE|-] [read|mmap] [DEVICE] [OPTION...]
//
// Sets the format and the frame rate (S_FMT, S_PARM), requests four MMAP
// buffers, checks that buffer 0 exports as a dma-buf (EXPBUF), streams
// COUNT frames (poll, DQBUF, QBUF) and prints one line per frame on
// stdout:
//
//   frame I seq S bytes B fnv XXXXXXXX ms T
//
// (fnv: FNV-1a 32 of the frame's bytes; ms: its timestamp relative to the
// first frame's), then on stderr "kwcap: N frames in X s (Y fps), format
// F WxH, Z fps asked, expbuf ok|failed". With FILE (- for stdout, which
// then has no frame lines) the frames' bytes are written there, one after
// another. With `read` it reads frames with read() instead of streaming
// (no seq, no timestamps, no expbuf). Exit status 0, or 1 if a step
// failed (named on stderr).
//
// h264 (a compressed stream: each buffer one chunk, bytesused its size):
// the format must be listed with V4L2_FMT_FLAG_COMPRESSED and set with
// bytesperline 0, and KWCAM_IOC_FRAME must refuse its buffers (ENOENT);
// each frame line ends with " key K" (V4L2_BUF_FLAG_KEYFRAME; a buffer
// with neither KEYFRAME nor PFRAME, or both, fails), and the summary adds
// "compressed, sizeimage N, frameioc refused". With `read`, a read() of
// the buffer's size gives one chunk. OPTIONs (after DEVICE, which may be
// given as "" for /dev/video0): bitrate=B and gop=G set those controls
// before streaming, force=N sets V4L2_CID_MPEG_VIDEO_FORCE_KEY_FRAME after
// frame N, stall=N:MS stops taking buffers for MS ms after frame N (the
// queued ones fill up and the host's chunks wait), nbuf=N requests N
// buffers (2 to 32, default 4).
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>
#include <linux/v4l2-controls.h>
#include <linux/videodev2.h>

#define NBUF_DEFAULT 4
#define NBUF_MAX 32

/* <linux/kwcam.h> (KWCAM_IOC_FRAME, copied here) */
struct kwcam_frame {
	int32_t fd;
	uint32_t index, flags, sequence, pixelformat, width, height, bytesperline, bytesused, reserved[3];
	uint8_t id[16];
};
#define KWCAM_IOC_FRAME _IOWR('V', 192, struct kwcam_frame)

static int fail(const char *what)
{
	fprintf(stderr, "kwcap: %s: %s\n", what, strerror(errno));
	return 1;
}

static uint32_t fnv1a(const uint8_t *p, size_t n)
{
	uint32_t h = 2166136261u;

	for (size_t i = 0; i < n; i++) {
		h ^= p[i];
		h *= 16777619u;
	}
	return h;
}

static double now_s(void)
{
	struct timespec t;

	clock_gettime(CLOCK_MONOTONIC, &t);
	return t.tv_sec + t.tv_nsec / 1e9;
}

static int xioctl(int fd, unsigned long req, void *arg)
{
	int r;

	do
		r = ioctl(fd, req, arg);
	while (r < 0 && errno == EINTR);
	return r;
}

static int set_ctrl(int fd, uint32_t id, int32_t value, const char *what)
{
	struct v4l2_control c = { .id = id, .value = value };

	if (xioctl(fd, VIDIOC_S_CTRL, &c))
		return fail(what);
	return 0;
}

int main(int argc, char **argv)
{
	if (argc < 6) {
		fprintf(stderr, "usage: kwcap i420|nv12|yuyv|h264 WIDTH HEIGHT FPS COUNT [FILE|-] [read|mmap] [DEVICE] [OPTION...]\n");
		return 2;
	}
	int h264 = strcmp(argv[1], "h264") == 0;
	uint32_t fourcc = h264 ? V4L2_PIX_FMT_H264 : strcmp(argv[1], "nv12") == 0 ? V4L2_PIX_FMT_NV12
		: strcmp(argv[1], "i420") == 0 ? V4L2_PIX_FMT_YUV420 : V4L2_PIX_FMT_YUYV;
	unsigned w = atoi(argv[2]), h = atoi(argv[3]), fps = atoi(argv[4]), count = atoi(argv[5]);
	const char *file = argc > 6 && strcmp(argv[6], "") ? argv[6] : NULL;
	int use_read = argc > 7 && strcmp(argv[7], "read") == 0;
	const char *dev = argc > 8 && strcmp(argv[8], "") ? argv[8] : "/dev/video0";
	long bitrate = -1, gop = -1, force_at = -1, stall_at = -1, stall_ms = 0;
	unsigned nbuf = NBUF_DEFAULT;
	for (int i = 9; i < argc; i++) {
		if (!strncmp(argv[i], "bitrate=", 8))
			bitrate = atol(argv[i] + 8);
		else if (!strncmp(argv[i], "gop=", 4))
			gop = atol(argv[i] + 4);
		else if (!strncmp(argv[i], "force=", 6))
			force_at = atol(argv[i] + 6);
		else if (!strncmp(argv[i], "stall=", 6) && strchr(argv[i], ':')) {
			stall_at = atol(argv[i] + 6);
			stall_ms = atol(strchr(argv[i], ':') + 1);
		} else if (!strncmp(argv[i], "nbuf=", 5))
			nbuf = atoi(argv[i] + 5);
		else {
			fprintf(stderr, "kwcap: unknown option %s\n", argv[i]);
			return 2;
		}
	}
	if (nbuf < 2 || nbuf > NBUF_MAX) {
		fprintf(stderr, "kwcap: nbuf=%u (2 to %d)\n", nbuf, NBUF_MAX);
		return 2;
	}
	FILE *out = NULL;
	int fd = open(dev, O_RDWR);

	if (fd < 0)
		return fail(dev);
	if (file)
		out = strcmp(file, "-") ? fopen(file, "wb") : stdout;
	if (file && !out)
		return fail(file);

	struct v4l2_capability cap = { 0 };
	if (xioctl(fd, VIDIOC_QUERYCAP, &cap))
		return fail("QUERYCAP");
	if (!(cap.device_caps & V4L2_CAP_VIDEO_CAPTURE)) {
		fprintf(stderr, "kwcap: %s is not a capture device\n", dev);
		return 1;
	}
	if (h264) {
		struct v4l2_fmtdesc d = { .type = V4L2_BUF_TYPE_VIDEO_CAPTURE };
		int found = 0;

		for (d.index = 0; !xioctl(fd, VIDIOC_ENUM_FMT, &d); d.index++) {
			if (d.pixelformat != V4L2_PIX_FMT_H264)
				continue;
			found = 1;
			if (!(d.flags & V4L2_FMT_FLAG_COMPRESSED)) {
				fprintf(stderr, "kwcap: H.264 is listed without V4L2_FMT_FLAG_COMPRESSED\n");
				return 1;
			}
		}
		if (!found) {
			fprintf(stderr, "kwcap: %s does not list H.264\n", dev);
			return 1;
		}
	}
	struct v4l2_format fmt = { .type = V4L2_BUF_TYPE_VIDEO_CAPTURE };
	fmt.fmt.pix.pixelformat = fourcc;
	fmt.fmt.pix.width = w;
	fmt.fmt.pix.height = h;
	fmt.fmt.pix.field = V4L2_FIELD_NONE;
	if (xioctl(fd, VIDIOC_S_FMT, &fmt))
		return fail("S_FMT");
	if (fmt.fmt.pix.pixelformat != fourcc) {
		fprintf(stderr, "kwcap: S_FMT gave another format\n");
		return 1;
	}
	if (h264 && fmt.fmt.pix.bytesperline) {
		fprintf(stderr, "kwcap: H.264 with bytesperline %u\n", fmt.fmt.pix.bytesperline);
		return 1;
	}
	struct v4l2_streamparm parm = { .type = V4L2_BUF_TYPE_VIDEO_CAPTURE };
	parm.parm.capture.timeperframe.numerator = 1;
	parm.parm.capture.timeperframe.denominator = fps;
	if (xioctl(fd, VIDIOC_S_PARM, &parm))
		return fail("S_PARM");
	if (bitrate >= 0 && set_ctrl(fd, V4L2_CID_MPEG_VIDEO_BITRATE, bitrate, "S_CTRL bitrate"))
		return 1;
	if (gop >= 0 && set_ctrl(fd, V4L2_CID_MPEG_VIDEO_GOP_SIZE, gop, "S_CTRL gop"))
		return 1;
	size_t size = fmt.fmt.pix.sizeimage;
	unsigned got_fps = parm.parm.capture.timeperframe.denominator / (parm.parm.capture.timeperframe.numerator ?: 1);
	char fcc[5] = { fmt.fmt.pix.pixelformat, fmt.fmt.pix.pixelformat >> 8, fmt.fmt.pix.pixelformat >> 16, fmt.fmt.pix.pixelformat >> 24, 0 };
	const char *expbuf = "n/a", *frameioc = "n/a";
	double t0 = now_s(), t1 = t0;
	unsigned n = 0;

	if (use_read) {
		uint8_t *buf = malloc(size);

		if (!buf)
			return fail("malloc");
		for (; n < count; n++) {
			size_t have = 0;

			while (have < size) {
				ssize_t r = read(fd, buf + have, size - have);

				if (r < 0 && errno == EINTR)
					continue;
				if (r <= 0)
					return fail("read");
				have += r;
				if (h264)
					break;	/* one chunk a read() */
			}
			if (n == 0)
				t0 = now_s();
			if (out)
				fwrite(buf, 1, have, out);
			if (out != stdout)
				printf("frame %u seq - bytes %zu fnv %08x ms -\n", n, have, fnv1a(buf, have));
		}
		t1 = now_s();
	} else {
		struct v4l2_requestbuffers req = { .count = nbuf, .type = V4L2_BUF_TYPE_VIDEO_CAPTURE, .memory = V4L2_MEMORY_MMAP };
		uint8_t *map[NBUF_MAX];
		size_t len[NBUF_MAX];

		if (xioctl(fd, VIDIOC_REQBUFS, &req))
			return fail("REQBUFS");
		if (req.count < 2 || req.count > nbuf) {
			fprintf(stderr, "kwcap: REQBUFS gave %u buffers\n", req.count);
			return 1;
		}
		for (unsigned i = 0; i < req.count; i++) {
			struct v4l2_buffer b = { .index = i, .type = req.type, .memory = req.memory };

			if (xioctl(fd, VIDIOC_QUERYBUF, &b))
				return fail("QUERYBUF");
			len[i] = b.length;
			map[i] = mmap(NULL, b.length, PROT_READ | PROT_WRITE, MAP_SHARED, fd, b.m.offset);
			if (map[i] == MAP_FAILED)
				return fail("mmap");
			if (xioctl(fd, VIDIOC_QBUF, &b))
				return fail("QBUF");
		}
		struct v4l2_exportbuffer eb = { .type = req.type, .index = 0, .flags = O_RDONLY | O_CLOEXEC };
		if (xioctl(fd, VIDIOC_EXPBUF, &eb) == 0 && eb.fd >= 0) {
			struct kwcam_frame fr = { .fd = eb.fd };

			expbuf = "ok";
			if (h264) {
				/* a compressed stream's buffers hold chunks, which the host keeps no frame of */
				if (ioctl(fd, KWCAM_IOC_FRAME, &fr) == 0 || errno != ENOENT) {
					fprintf(stderr, "kwcap: KWCAM_IOC_FRAME on an H.264 buffer did not refuse it (ENOENT)\n");
					return 1;
				}
				frameioc = "refused";
			}
			close(eb.fd);
		} else {
			expbuf = "failed";
		}
		int type = req.type;
		if (xioctl(fd, VIDIOC_STREAMON, &type))
			return fail("STREAMON");
		uint64_t ts0 = 0;
		for (; n < count; n++) {
			struct pollfd p = { .fd = fd, .events = POLLIN };
			struct v4l2_buffer b = { .type = req.type, .memory = req.memory };

			if (poll(&p, 1, 5000) <= 0) {
				fprintf(stderr, "kwcap: no frame within 5 s\n");
				return 1;
			}
			if (xioctl(fd, VIDIOC_DQBUF, &b))
				return fail("DQBUF");
			uint64_t ts = (uint64_t)b.timestamp.tv_sec * 1000000 + b.timestamp.tv_usec;
			if (n == 0) {
				ts0 = ts;
				t0 = now_s();
			}
			if (b.bytesused > len[b.index]) {
				fprintf(stderr, "kwcap: bytesused %u of a %zu-byte buffer\n", b.bytesused, len[b.index]);
				return 1;
			}
			if (out)
				fwrite(map[b.index], 1, b.bytesused, out);
			if (h264) {
				unsigned kf = !!(b.flags & V4L2_BUF_FLAG_KEYFRAME), pf = !!(b.flags & V4L2_BUF_FLAG_PFRAME);

				if (kf == pf || (b.flags & V4L2_BUF_FLAG_BFRAME)) {
					fprintf(stderr, "kwcap: frame %u has flags 0x%x (one of KEYFRAME and PFRAME)\n", n, b.flags);
					return 1;
				}
				if (out != stdout)
					printf("frame %u seq %u bytes %u fnv %08x ms %.1f key %u\n", n, b.sequence, b.bytesused,
					       fnv1a(map[b.index], b.bytesused), (ts - ts0) / 1000.0, kf);
			} else if (out != stdout)
				printf("frame %u seq %u bytes %u fnv %08x ms %.1f\n", n, b.sequence, b.bytesused,
				       fnv1a(map[b.index], b.bytesused), (ts - ts0) / 1000.0);
			if ((long)n == force_at && set_ctrl(fd, V4L2_CID_MPEG_VIDEO_FORCE_KEY_FRAME, 1, "S_CTRL force_key_frame"))
				return 1;
			if ((long)n == stall_at) {
				struct timespec d = { stall_ms / 1000, (stall_ms % 1000) * 1000000L };

				nanosleep(&d, NULL);
			}
			if (xioctl(fd, VIDIOC_QBUF, &b))
				return fail("QBUF");
		}
		t1 = now_s();
		if (xioctl(fd, VIDIOC_STREAMOFF, &type))
			return fail("STREAMOFF");
		for (unsigned i = 0; i < req.count; i++)
			munmap(map[i], len[i]);
	}
	if (out && out != stdout)
		fclose(out);
	close(fd);
	fflush(stdout);
	fprintf(stderr, "kwcap: %u frames in %.2f s (%.1f fps), format %s %ux%u, %u fps asked, expbuf %s",
		n, t1 - t0, n > 1 && t1 > t0 ? (n - 1) / (t1 - t0) : 0.0, fcc, fmt.fmt.pix.width, fmt.fmt.pix.height, got_fps, expbuf);
	if (h264)
		fprintf(stderr, ", compressed, sizeimage %u, frameioc %s", fmt.fmt.pix.sizeimage, frameioc);
	fprintf(stderr, "\n");
	return 0;
}
