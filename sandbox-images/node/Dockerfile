FROM node:22-bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    git \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && corepack enable

RUN mkdir -p /workspace \
    && chown -R node:node /workspace

USER node
WORKDIR /workspace
