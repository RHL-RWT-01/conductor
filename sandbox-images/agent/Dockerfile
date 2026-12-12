FROM node:22-bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    git \
    ca-certificates \
    ripgrep \
    && rm -rf /var/lib/apt/lists/* \
    && npm install -g @anthropic-ai/claude-code @openai/codex @google/gemini-cli

RUN mkdir -p /workspace /factory-cache /home/node/.claude /home/node/.codex /home/node/.gemini \
    && chown -R node:node /workspace /factory-cache /home/node

USER node
WORKDIR /workspace
