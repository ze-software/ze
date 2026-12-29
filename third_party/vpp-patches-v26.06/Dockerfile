# Unified patched FD.io VPP v26.06 image for the deployment run and PPPoE
# mechanism lab (README.md). No DPDK is installed, so the dpdk plugin that
# patch 0107 changes is not compiled. Pass VPP_PLUGINS to restrict plugins
# (e.g. af_packet,linux_cp,policer,pppoe); leave empty to build every plugin
# the installed libraries allow. Not Ze's appliance or DPDK package.
FROM ubuntu:24.04 AS build

ARG VPP_COMMIT=c3200b88dc46bd380f00a49ca3392a102cc1980b
ARG VPP_SHA256=ee226ca1336c69ebe8b1e14535bd09bcab3ab46fbf341a69fa57e16d340af305
ARG VPP_PLUGINS=""

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates clang cmake curl gcc git make ninja-build patch \
    libelf-dev libmnl-dev libnl-3-dev libnl-route-3-dev libnuma-dev \
    libpcap-dev libssl-dev libunwind-dev python3-dev python3-jsonschema \
    python3-pip python3-ply python3-setuptools python3-wheel python3-yaml \
    && rm -rf /var/lib/apt/lists/*

# One compile job per core of the Docker host, capped at one per 1.5 GiB of
# available memory and never below one: a two-GiB host builds serially, a
# larger lab guest uses its cores. Every compile step below reads it.
RUN printf '%s\n' '#!/bin/sh' \
    'awk -v cpus="$(nproc)" '"'"'/^MemAvailable:/ { j = int($2 / 1572864); if (j > cpus) j = cpus; if (j < 1) j = 1; print j }'"'"' /proc/meminfo' \
    > /usr/local/bin/vpp-build-jobs \
    && chmod 0755 /usr/local/bin/vpp-build-jobs \
    && vpp-build-jobs

WORKDIR /src/vpp
RUN curl -fSL "https://codeload.github.com/FDio/vpp/tar.gz/${VPP_COMMIT}" -o /src/vpp.tar.gz \
    && echo "${VPP_SHA256}  /src/vpp.tar.gz" | sha256sum -c - \
    && tar -xzf /src/vpp.tar.gz --strip-components=1 \
    && rm /src/vpp.tar.gz \
    && printf 'v26.06-0-g%s\n' "${VPP_COMMIT}" > src/scripts/.version

COPY *.patch /patches/
# Patch filenames carry their application order. The build fails on any
# rejected hunk; fuzz is forbidden so changed upstream context is visible.
RUN cat /patches/*.patch | patch --batch --forward --fuzz=0 -p1

RUN set -- -S src -B build -G Ninja \
    -DCMAKE_BUILD_TYPE=release -DCMAKE_INSTALL_PREFIX=/usr \
    -DCMAKE_INSTALL_LIBDIR=lib -DVPP_PPPOE_FRAME_TESTS=ON \
    -DVPP_BUILD_NATIVE_ONLY=ON; \
    if [ -n "${VPP_PLUGINS}" ]; then set -- "$@" "-DVPP_PLUGINS=${VPP_PLUGINS}"; fi; \
    cmake "$@" && cmake --build build --parallel "$(vpp-build-jobs)"

# Keep the executable's failure status and require its complete success output.
RUN crc_output="$(build/bin/test_crc32c_scalar 2>&1)" \
    || { crc_status=$?; printf '%s\n' "$crc_output" >&2; exit "$crc_status"; }; \
    printf '%s\n' "$crc_output"; \
    test "$crc_output" = 'VPP CRC32C scalar helpers: 29 cases passed'

# Lab API regressions follow the cached root-patch compile. Reconfiguration
# reuses its configured options; the test patch does not change the producer.
COPY ze/ /patches/ze/
RUN cat /patches/ze/*.patch | patch --batch --forward --fuzz=0 -p1 \
    && cmake -S src -B build \
    && cmake --build build --parallel "$(vpp-build-jobs)"

COPY proof/ /proof/
ARG VPP_PROOF_VARIANT=baseline
RUN case "${VPP_PROOF_VARIANT}" in \
      baseline) ;; \
      missing-frame-metadata) \
        patch --batch --forward --fuzz=0 -p1 < /proof/missing-frame-metadata.diff \
        && test -s src/plugins/pppoe/pppoe_frame.h \
        && grep -Fx '  (void) out; // MUTATION-APPLIED: proof-only missing-frame-metadata variant.' src/plugins/pppoe/pppoe_frame.h \
        && cmake --build build --parallel "$(vpp-build-jobs)" ;; \
      without-0108) \
        patch -R --batch --forward --fuzz=0 -p1 < /patches/0108-linux-cp-keep-entries-after-failed-resync.patch \
        && test -s src/plugins/linux-cp/lcp_nl.c \
        && ! grep -Fq 'Synchronization with the kernel failed' src/plugins/linux-cp/lcp_nl.c \
        && cmake --build build --parallel "$(vpp-build-jobs)" ;; \
      *) printf 'Unsupported VPP proof variant: %s\n' "${VPP_PROOF_VARIANT}" >&2; exit 2 ;; \
    esac

RUN DESTDIR=/out cmake --install build \
    && mkdir -p /out/usr/share/doc/vpp \
    && printf '%s\n' "${VPP_PROOF_VARIANT}" > /out/usr/share/doc/vpp/proof-variant

FROM ubuntu:24.04
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
    iproute2 iputils-ping libelf1t64 libmnl0 libnl-3-200 libnl-route-3-200 \
    libnuma1 libpcap0.8t64 libssl3t64 libunwind8 tcpdump \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/ /
COPY LICENSE /usr/share/doc/vpp/LICENSE
RUN ldconfig
CMD ["vpp", "-c", "/run/vpp/startup.conf"]
