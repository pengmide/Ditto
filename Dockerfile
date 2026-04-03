FROM node:22-slim AS builder
WORKDIR /app

# Install bun
RUN npm install -g bun

# Install all dependencies (including devDeps for build)
# Copy patch files and the postinstall entry before installing so bun can
# resolve patched packages and run lifecycle scripts in the minimal layer.
COPY package.json bun.lock ./
COPY patches ./patches
COPY scripts/postinstall.js ./scripts/postinstall.js
RUN CI=true bun install --frozen-lockfile

# Copy source
COPY . .

# Build renderer (no Electron needed) and server bundle
RUN bun run build:renderer:web
RUN node scripts/build-server.mjs

# ---- Runtime image ----
# Run the standalone server on a Node 22 base so ACP backends such as Claude
# can rely on a modern node/npm/npx runtime inside the same container.
FROM node:22-slim AS runtime
WORKDIR /app

# Install Bun for the standalone server entrypoint, Claude Code itself, and
# prewarm the Claude ACP bridge package so runtime startup does not depend on
# pulling npm packages from the server environment.
RUN npm install -g bun @anthropic-ai/claude-code @zed-industries/claude-agent-acp@0.21.0

# Reuse the dependency tree from the builder stage to avoid rerunning package
# lifecycle scripts in the runtime image. This keeps native modules such as
# better-sqlite3 aligned with the Node 22 build environment while keeping Bun
# available for the standalone server entrypoint.
COPY --from=builder /app/package.json ./package.json
COPY --from=builder /app/node_modules ./node_modules
COPY --from=builder /app/dist-server ./dist-server
COPY --from=builder /app/out/renderer ./out/renderer



ENV PORT=3000
ENV NODE_ENV=production
ENV ALLOW_REMOTE=true
ENV DATA_DIR=/data
ENV LOGS_DIR=/data/logs

# SQLite data volume — mount with: -v $(pwd)/data:/data
VOLUME ["/data"]
EXPOSE 3000

CMD ["bun", "dist-server/server.mjs"]

