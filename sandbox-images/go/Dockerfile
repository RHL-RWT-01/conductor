FROM golang:1.26-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
    git \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

RUN useradd -m -u 1000 -s /bin/bash factory \
    && mkdir -p /workspace /go/pkg/mod /home/factory/.cache \
    && chown -R factory:factory /workspace /go /home/factory

USER factory
WORKDIR /workspace
