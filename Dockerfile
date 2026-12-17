FROM scratch
ARG HUB_ARCH
COPY --chmod=0555 clock-linux-${HUB_ARCH} /clock
USER 10001:10001
ENTRYPOINT ["/clock"]
