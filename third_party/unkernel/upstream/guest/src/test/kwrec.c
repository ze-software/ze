// SPDX-License-Identifier: GPL-2.0-or-later
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
//
// kwrec: record from ALSA hw:0,0 (kwsnd's capture substream,
// /dev/snd/pcmC0D0c) with the raw ioctls, as arecord -D hw:0,0 does, for
// the SDK's capture tests (test/api.test.ts). Static, no alsa-lib.
//
//   kwrec RATE CHANNELS s16|u8 FRAMES FILE|-
//
// Sets up the PCM (interleaved, periods of 16 ms, four of them), reads FRAMES frames with
// blocking READI_FRAMES (the stream starts with the first read), writes
// the raw samples to FILE (- for stdout) and prints, on stderr,
// "kwrec: N frames, X overrun(s)". An overrun (EPIPE) is recovered with
// PREPARE and counted. Exit status 0, or 1 if a step failed (named on
// stderr).
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <unistd.h>
#include <sound/asound.h>

static struct snd_mask *hw_mask(struct snd_pcm_hw_params *p, int var) { return &p->masks[var - SNDRV_PCM_HW_PARAM_FIRST_MASK]; }
static struct snd_interval *hw_iv(struct snd_pcm_hw_params *p, int var) { return &p->intervals[var - SNDRV_PCM_HW_PARAM_FIRST_INTERVAL]; }

static void hw_any(struct snd_pcm_hw_params *p)
{
	memset(p, 0, sizeof(*p));
	for (int i = 0; i <= SNDRV_PCM_HW_PARAM_LAST_MASK - SNDRV_PCM_HW_PARAM_FIRST_MASK; i++)
		memset(p->masks[i].bits, 0xff, sizeof(p->masks[i].bits));
	for (int i = 0; i <= SNDRV_PCM_HW_PARAM_LAST_INTERVAL - SNDRV_PCM_HW_PARAM_FIRST_INTERVAL; i++)
		p->intervals[i].max = UINT32_MAX;
	p->rmask = ~0u;
	p->info = ~0u;
}

static void hw_set(struct snd_pcm_hw_params *p, int var, unsigned v)
{
	if (var <= SNDRV_PCM_HW_PARAM_LAST_MASK) {
		struct snd_mask *m = hw_mask(p, var);
		memset(m->bits, 0, sizeof(m->bits));
		m->bits[v / 32] = 1u << (v % 32);
	} else {
		struct snd_interval *i = hw_iv(p, var);
		i->min = i->max = v;
		i->openmin = i->openmax = 0;
		i->integer = 1;
	}
}

static int fail(const char *what)
{
	fprintf(stderr, "kwrec: %s: %s\n", what, strerror(errno));
	return 1;
}

int main(int argc, char **argv)
{
	struct snd_pcm_hw_params hw;
	struct snd_pcm_sw_params sw = { 0 };
	unsigned long overruns = 0, got = 0;
	int pver = SNDRV_PCM_VERSION;

	if (argc != 6 || (strcmp(argv[3], "s16") && strcmp(argv[3], "u8"))) {
		fprintf(stderr, "usage: kwrec RATE CHANNELS s16|u8 FRAMES FILE|-\n");
		return 2;
	}
	unsigned rate = (unsigned)atoi(argv[1]), ch = (unsigned)atoi(argv[2]);
	int s16 = !strcmp(argv[3], "s16");
	unsigned long frames = strtoul(argv[4], NULL, 10);
	unsigned fb = ch * (s16 ? 2 : 1), period = rate * 16 / 1000 > 64 ? rate * 16 / 1000 : 64;
	int out = strcmp(argv[5], "-") ? open(argv[5], O_WRONLY | O_CREAT | O_TRUNC, 0644) : 1;
	int fd = open("/dev/snd/pcmC0D0c", O_RDONLY | O_CLOEXEC);

	if (out < 0)
		return fail(argv[5]);
	if (fd < 0)
		return fail("/dev/snd/pcmC0D0c");
	ioctl(fd, SNDRV_PCM_IOCTL_USER_PVERSION, &pver);
	hw_any(&hw);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_ACCESS, SNDRV_PCM_ACCESS_RW_INTERLEAVED);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_FORMAT, s16 ? SNDRV_PCM_FORMAT_S16_LE : SNDRV_PCM_FORMAT_U8);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_SUBFORMAT, SNDRV_PCM_SUBFORMAT_STD);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_CHANNELS, ch);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_RATE, rate);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_PERIOD_SIZE, period);
	hw_set(&hw, SNDRV_PCM_HW_PARAM_PERIODS, 4);
	if (ioctl(fd, SNDRV_PCM_IOCTL_HW_PARAMS, &hw) < 0)
		return fail("HW_PARAMS");
	unsigned buffer = hw_iv(&hw, SNDRV_PCM_HW_PARAM_BUFFER_SIZE)->min;
	sw.tstamp_mode = SNDRV_PCM_TSTAMP_NONE;
	sw.period_step = 1;
	sw.avail_min = period;
	sw.xfer_align = 1;
	sw.start_threshold = 1;		/* start with the first read */
	sw.stop_threshold = buffer;	/* stop (XRUN) when the buffer is full */
	if (ioctl(fd, SNDRV_PCM_IOCTL_SW_PARAMS, &sw) < 0)
		return fail("SW_PARAMS");
	if (ioctl(fd, SNDRV_PCM_IOCTL_PREPARE) < 0)
		return fail("PREPARE");
	uint8_t *buf = malloc((size_t)period * fb);
	if (!buf)
		return fail("malloc");
	while (got < frames) {
		struct snd_xferi x = { .buf = buf, .frames = frames - got < period ? frames - got : period };
		if (ioctl(fd, SNDRV_PCM_IOCTL_READI_FRAMES, &x) < 0) {
			if (errno != EPIPE || ioctl(fd, SNDRV_PCM_IOCTL_PREPARE) < 0)
				return fail("READI_FRAMES");
			overruns++;
			continue;
		}
		for (size_t off = 0, n = (size_t)x.result * fb; off < n;) {
			ssize_t w = write(out, buf + off, n - off);
			if (w < 0)
				return fail("write");
			off += (size_t)w;
		}
		got += (unsigned long)x.result;
	}
	close(fd);
	if (out != 1)
		close(out);
	fprintf(stderr, "kwrec: %lu frames, %lu overrun(s)\n", got, overruns);
	return 0;
}
