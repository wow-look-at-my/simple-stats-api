# The published image. build/stats-api is the binary CI just tested. Ubuntu
# supplies the glibc that the nvidia-smi injected by the NVIDIA hook links
# against, which buildhost's synthesized busybox image lacks. The binary is an
# APE, so it starts through a shell.
FROM ubuntu:24.04
COPY build/stats-api /usr/local/bin/stats-api
ENTRYPOINT ["/bin/sh", "/usr/local/bin/stats-api"]
