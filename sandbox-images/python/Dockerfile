FROM python:3.12-slim-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
    git \
    ca-certificates \
    build-essential \
    && rm -rf /var/lib/apt/lists/*

RUN useradd -m -u 1000 -s /bin/bash factory \
    && mkdir -p /workspace /home/factory/.cache \
    && chown -R factory:factory /workspace /home/factory

USER factory
WORKDIR /workspace
