# AionUi Headless Server Deployment Guide

Deploy AionUi WebUI on headless Linux servers — cloud VMs, Kubernetes Pods, and containers — with proxy auto-fallback support.

**Translations**: [中文版](#中文版--chinese-version) below.

## Table of Contents

- [Prerequisites](#prerequisites)
- [Installation](#installation)
- [Docker Deployment (Offline Image Transfer)](#docker-deployment-offline-image-transfer)
- [Production Recipe (Node 22 + Claude Built-In)](#production-recipe-node-22--claude-built-in)
- [Virtual Display (Xvfb)](#virtual-display-xvfb)
- [Service Management Script](#service-management-script)
- [Remote Access](#remote-access)
- [Proxy with Auto-Fallback](#proxy-with-auto-fallback)
- [Troubleshooting](#troubleshooting)
- [Architecture Overview](#architecture-overview)

---

## Prerequisites

- Linux x86_64 (Ubuntu 20.04+ / Debian 11+ recommended)
- At least 2GB RAM
- Either:
  - AionUi `.deb` package from [Releases](https://github.com/iOfficeAI/AionUi/releases), or
  - Docker installed on the target server for standalone WebUI container deployment

---

## Installation

```bash
# Download the latest .deb package
wget https://github.com/iOfficeAI/AionUi/releases/latest/download/AionUi-linux-amd64.deb

# Install
sudo dpkg -i AionUi-linux-amd64.deb
sudo apt-get install -f  # Fix missing dependencies
```

> **Container note**: If you encounter dependency errors for `libegl1` / `libgles2` (common with NVIDIA runtime in containers), use `dpkg --force-all -i` to force install.

---

## Docker Deployment (Offline Image Transfer)

Use this flow when you want to build the image locally, upload it to a server, and run it without pulling from a registry.

### What This Image Runs

The container runs the standalone AionUi WebUI server, not the Electron desktop app:

- No Xvfb required
- Default port: `3000`
- Persistent data directory inside the container: `/data`

### 1. Build the Image Locally

From the project root:

```bash
docker build -t aionui:latest .
```

### 2. Export the Image

```bash
docker save -o aionui-latest.tar aionui:latest
gzip aionui-latest.tar
```

This produces `aionui-latest.tar.gz`, which is convenient for transfer and backup.

### 3. Upload the Archive to the Server

```bash
scp aionui-latest.tar.gz user@YOUR_SERVER_IP:/opt/aionui/
```

### 4. Load the Image on the Server

```bash
cd /opt/aionui
gunzip -c aionui-latest.tar.gz | docker load
```

If you keep the tar uncompressed, use:

```bash
docker load -i aionui-latest.tar
```

### 5. Prepare the Persistent Data Directory

```bash
mkdir -p /opt/aionui/data
```

This directory stores the database, user configuration, and logs.

### 6. Run the Container

```bash
docker run -d \
  --name aionui \
  --restart unless-stopped \
  -p 3000:3000 \
  -e PORT=3000 \
  -e NODE_ENV=production \
  -e ALLOW_REMOTE=true \
  -e DATA_DIR=/data \
  -e LOGS_DIR=/data/logs \
  -v /opt/aionui/data:/data \
  aionui:latest
```

Then open:

```text
http://YOUR_SERVER_IP:3000
```

### 7. Check Logs and Stop/Start

```bash
docker logs -f aionui
docker restart aionui
docker stop aionui
docker start aionui
```

On first startup, check the logs for the initial admin credentials or QR login link.

### 8. Upgrade with a New Offline Image

After uploading a newer `aionui-latest.tar.gz`:

```bash
gunzip -c aionui-latest.tar.gz | docker load
docker rm -f aionui
docker run -d \
  --name aionui \
  --restart unless-stopped \
  -p 3000:3000 \
  -e PORT=3000 \
  -e NODE_ENV=production \
  -e ALLOW_REMOTE=true \
  -e DATA_DIR=/data \
  -e LOGS_DIR=/data/logs \
  -v /opt/aionui/data:/data \
  aionui:latest
```

As long as `/opt/aionui/data` is kept, user data survives container replacement.

---

## Production Recipe (Node 22 + Claude Built-In)

This is the final flow that was verified in production for the WebUI container with:

- `bun` inside the runtime image
- `Node 22` inside the runtime image
- `Claude Code` inside the runtime image
- `@zed-industries/claude-agent-acp@0.21.0` inside the runtime image

This avoids depending on a host-mounted Node.js installation. It is the recommended path when:

- the server cannot install Node 22 directly
- Claude ACP fails with `Node.js v18.x is too old`
- you want a repeatable offline deployment

### Runtime Requirements in `Dockerfile`

The runtime image should use `node:22-slim` and install the required tools globally:

```dockerfile
FROM node:22-slim AS runtime
WORKDIR /app

RUN npm install -g bun @anthropic-ai/claude-code @zed-industries/claude-agent-acp@0.21.0
```

This is the key difference from the earlier workaround that mounted `/opt/nodejs` from the host.

### Local Build

From the repository root:

```bash
docker build -t aionui:latest .
```

Optional local verification before export:

```bash
docker run --rm --entrypoint sh aionui:latest -lc \
  'node --version && npm --version && npx --version && claude --version && bun --version'
```

Expected outcome:

- `node` is `v22.x`
- `claude` is available
- `bun` is available

### Export the Image

```bash
docker save aionui:latest | gzip -1 > /tmp/aionui-latest-node22-claude.tar.gz
ls -lh /tmp/aionui-latest-node22-claude.tar.gz
```

### Upload to the Server

```bash
scp /tmp/aionui-latest-node22-claude.tar.gz root@YOUR_SERVER_IP:/tmp/aionui-latest-node22-claude.tar.gz
```

### Prepare Server Directories

```bash
ssh root@YOUR_SERVER_IP 'mkdir -p /tmp/aionui /tmp/aionui/data /tmp/aionui/gemini'
```

### Load the Image on the Server

```bash
ssh root@YOUR_SERVER_IP 'docker load -i /tmp/aionui-latest-node22-claude.tar.gz'
```

### Replace the Running Container

This is the exact runtime shape that was verified:

- host port: `3038`
- container port: `3000`
- persistent app data: `/tmp/aionui/data -> /data`
- Gemini auth cache: `/tmp/aionui/gemini -> /root/.gemini`
- Claude auth cache: `/root/.claude -> /root/.claude`
- npm cache: `/root/.npm -> /root/.npm`

```bash
ssh root@YOUR_SERVER_IP "
  docker rm -f aionui || true
  docker run -d -i \
    --name aionui \
    --restart unless-stopped \
    -p 3038:3000 \
    -e PORT=3000 \
    -e NODE_ENV=production \
    -e ALLOW_REMOTE=true \
    -e DATA_DIR=/data \
    -e LOGS_DIR=/data/logs \
    -v /tmp/aionui/data:/data \
    -v /tmp/aionui/gemini:/root/.gemini \
    -v /root/.claude:/root/.claude \
    -v /root/.npm:/root/.npm \
    aionui:latest
"
```

Important:

- Do **not** mount `/opt/nodejs` anymore for Claude ACP
- Do **not** override `PATH` to a host Node installation
- Keep `/root/.claude` mounted so Claude login state survives container replacement

### Post-Deployment Verification

Check runtime versions inside the container:

```bash
ssh root@YOUR_SERVER_IP "
  docker exec aionui sh -lc \
  'node --version && npm --version && npx --version && claude --version && bun --version'
"
```

Check the service:

```bash
ssh root@YOUR_SERVER_IP 'curl -I --max-time 20 http://127.0.0.1:3038'
ssh root@YOUR_SERVER_IP 'docker ps --filter name=aionui'
ssh root@YOUR_SERVER_IP 'docker logs --tail 120 aionui'
```

Expected outcome:

- `node` is `v22.x`
- container status is `Up`
- `curl` returns `HTTP/1.1 200 OK`
- the old Claude ACP error `Node.js v18.x is too old` no longer appears

### Quick Repeat Checklist

For future upgrades, repeat only these steps:

1. Update `Dockerfile` if needed.
2. Build locally: `docker build -t aionui:latest .`
3. Export: `docker save aionui:latest | gzip -1 > /tmp/aionui-latest-node22-claude.tar.gz`
4. Upload to the server with `scp`
5. `docker load` on the server
6. `docker rm -f aionui`
7. Re-run the verified `docker run` command above
8. Verify with `docker exec`, `curl`, and `docker logs`

---

## Virtual Display (Xvfb)

AionUi is an Electron app and requires a display server. On headless servers (no monitor), use Xvfb to create a virtual display:

```bash
sudo apt-get install -y xvfb
```

Xvfb is used automatically by the startup script below via `xvfb-run`.

---

## Service Management Script

Since many cloud/container environments lack systemd, use the following nohup-based script.

Create `/opt/AionUi/start-aionui.sh`:

```bash
#!/bin/bash
# AionUi WebUI headless startup script
# Usage: ./start-aionui.sh [start|stop|restart|status]

PIDFILE="/var/run/aionui.pid"
LOGFILE="/var/log/aionui.log"
WORKDIR="$HOME"  # Change to your workspace directory

start() {
    if [ -f "$PIDFILE" ] && kill -0 "$(cat $PIDFILE)" 2>/dev/null; then
        echo "AionUi is already running (PID: $(cat $PIDFILE))"
        return 1
    fi
    echo "Starting AionUi WebUI..."
    cd "$WORKDIR"

    nohup xvfb-run --auto-servernum --server-args="-screen 0 1920x1080x24" \
        /usr/bin/AionUi --webui --remote --no-sandbox \
        > "$LOGFILE" 2>&1 &
    echo $! > "$PIDFILE"
    sleep 3
    if kill -0 "$(cat $PIDFILE)" 2>/dev/null; then
        echo "AionUi started successfully (PID: $(cat $PIDFILE))"
        echo "WebUI: http://$(hostname -I | awk '{print $1}'):25808"
    else
        echo "AionUi failed to start. Check log: $LOGFILE"
        rm -f "$PIDFILE"
        return 1
    fi
}

stop() {
    if [ ! -f "$PIDFILE" ]; then
        echo "AionUi is not running (no PID file)"
        return 1
    fi
    PID=$(cat "$PIDFILE")
    echo "Stopping AionUi (PID: $PID)..."
    kill "$PID" 2>/dev/null
    sleep 2
    kill -9 "$PID" 2>/dev/null
    pkill -f "AionUi --webui" 2>/dev/null
    rm -f "$PIDFILE"
    echo "AionUi stopped."
}

restart() {
    stop
    sleep 1
    start
}

status() {
    if [ -f "$PIDFILE" ] && kill -0 "$(cat $PIDFILE)" 2>/dev/null; then
        echo "AionUi is running (PID: $(cat $PIDFILE))"
        ss -tlnp | grep 25808
    else
        echo "AionUi is not running."
        rm -f "$PIDFILE" 2>/dev/null
    fi
}

case "${1:-start}" in
    start)   start ;;
    stop)    stop ;;
    restart) restart ;;
    status)  status ;;
    *)       echo "Usage: $0 {start|stop|restart|status}" ;;
esac
```

```bash
chmod +x /opt/AionUi/start-aionui.sh
```

> **Tip**: `WORKDIR` determines the directory AionUi can access for file operations. Set it to your project workspace.

---

## Remote Access

AionUi WebUI listens on port **25808**. Choose a method based on your network setup:

### Option A: Direct Access (Public IP)

Open port 25808 in your cloud provider's security group or firewall, then access via `http://YOUR_SERVER_IP:25808`.

### Option B: ngrok Tunnel (NAT / K8s / No Public IP)

```bash
pip3 install pyngrok
ngrok config add-authtoken YOUR_TOKEN

# Start tunnel
nohup ngrok http 25808 --log=stdout > /var/log/ngrok.log 2>&1 &

# Get public URL
curl -s http://127.0.0.1:4040/api/tunnels | python3 -c "
import sys, json
[print(t['public_url']) for t in json.load(sys.stdin)['tunnels']]
"
```

> Note: ngrok free tier generates a new URL on each restart. You can claim a free static domain at [ngrok dashboard](https://dashboard.ngrok.com/).

### Option C: SSH Tunnel (From Your Local Machine)

```bash
ssh -L 25808:127.0.0.1:25808 user@YOUR_SERVER_IP
# Then access: http://localhost:25808
```

---

## Proxy with Auto-Fallback

If your server needs a proxy for certain APIs (e.g., via an SSH reverse tunnel to a local VPN), use the **PAC auto-fallback** approach: try proxy first, fall back to direct connection when the proxy is unavailable. No restart needed.

### Step 1: SSH Reverse Tunnel (Run on Your Local Machine)

Forward your local proxy port to the server:

```bash
ssh -R 7897:127.0.0.1:7897 user@YOUR_SERVER_IP
```

> Replace `7897` with your actual proxy port. The tunnel is active as long as the SSH session is open.

### Step 2: PAC File for AionUi (Electron / Chromium Layer)

Using `--proxy-server` is fragile — when the proxy goes down, **all** requests fail including the WebUI itself. Instead, use a **PAC (Proxy Auto-Configuration) file** that provides automatic fallback.

Create `/opt/AionUi/proxy.pac`:

```javascript
function FindProxyForURL(url, host) {
  // Localhost and private networks: always direct
  if (
    isPlainHostName(host) ||
    host === '127.0.0.1' ||
    host === 'localhost' ||
    shExpMatch(host, '10.*') ||
    shExpMatch(host, '192.168.*') ||
    shExpMatch(host, '172.16.*')
  ) {
    return 'DIRECT';
  }
  // All other requests: try proxy first, fallback to direct
  return 'PROXY 127.0.0.1:7897; DIRECT';
}
```

Then update the `nohup xvfb-run ...` line in your startup script:

```bash
    nohup xvfb-run --auto-servernum --server-args="-screen 0 1920x1080x24" \
        /usr/bin/AionUi --webui --remote --no-sandbox \
        --proxy-pac-url="file:///opt/AionUi/proxy.pac" \
        > "$LOGFILE" 2>&1 &
```

**How it works**:

- Chromium natively supports PAC proxy rules
- `"PROXY 127.0.0.1:7897; DIRECT"` means: try the proxy, and if it fails (connection refused / timeout), automatically fall back to a direct connection
- Failover is per-request and real-time — no restart needed when the SSH tunnel connects or disconnects

### Step 3: Auto-Detect Proxy for Shell Commands

Shell tools like `curl` and `wget` use `http_proxy` environment variables. Add automatic detection to `~/.bashrc` so the proxy env vars are set/unset dynamically before every command:

```bash
# === Proxy Auto-Detect ===
_auto_proxy() {
    if (echo > /dev/tcp/127.0.0.1/7897) 2>/dev/null; then
        export http_proxy=http://127.0.0.1:7897
        export https_proxy=http://127.0.0.1:7897
        export ALL_PROXY=socks5://127.0.0.1:7897
    else
        unset http_proxy https_proxy ALL_PROXY 2>/dev/null
    fi
}
_auto_proxy
PROMPT_COMMAND="_auto_proxy;${PROMPT_COMMAND}"
# === Proxy Auto-Detect End ===
```

**How it works**:

- `PROMPT_COMMAND` runs before every shell prompt, re-checking proxy availability
- SSH tunnel connected → proxy env vars set automatically
- SSH tunnel disconnected → proxy env vars cleared, commands use direct connection
- No manual intervention or terminal restart needed

### Step 4: AionUi Internal Proxy (Gemini API)

For Gemini API calls, configure the proxy inside AionUi WebUI:

**Settings → Gemini Settings → Proxy** → `http://127.0.0.1:7897`

> This proxy is handled by AionUi's Node.js layer (separate from the Chromium layer). When the SSH tunnel is down, Gemini API calls will fail, but the WebUI and other APIs remain functional.

---

## Troubleshooting

| Issue                                     | Solution                                                     |
| ----------------------------------------- | ------------------------------------------------------------ |
| `dpkg` dependency errors in containers    | `dpkg --force-all -i AionUi-linux-amd64.deb`                 |
| AionUi can only access `/tmp`             | Set `WORKDIR` in the startup script to your workspace path   |
| WebUI not accessible remotely             | Check firewall rules, or use ngrok / SSH tunnel              |
| All requests fail when proxy is down      | Use PAC file (`--proxy-pac-url`) instead of `--proxy-server` |
| `curl` fails after SSH tunnel disconnects | Add `PROMPT_COMMAND` auto-detect to `~/.bashrc` (see Step 3) |
| Port 25808 already in use                 | `kill $(lsof -t -i:25808)` then restart                      |
| Xvfb errors                               | `apt-get install -y xvfb libxkbcommon-x11-0`                 |

---

## Architecture Overview

```
┌──────────────────────────────────────────────────┐
│  Headless Linux Server / Container               │
│                                                  │
│  start-aionui.sh                                 │
│       │                                          │
│       ▼                                          │
│  xvfb-run (virtual display)                      │
│       │                                          │
│       ▼                                          │
│  ┌────────────────────────────┐                  │
│  │  AionUi (Electron)        │                   │
│  │  ├─ Chromium (port 25808) │                   │
│  │  │  └─ proxy.pac          │──► PAC decides:   │
│  │  │     per-request        │   PROXY or DIRECT │
│  │  └─ Node.js (API calls)   │                   │
│  └────────────────────────────┘                  │
│           │                                      │
│           ▼                                      │
│  ┌─────────────────────────┐                     │
│  │ SSH Reverse Tunnel      │                     │
│  │ 127.0.0.1:7897          │                     │
│  │ (when available)        │                     │
│  └─────────────────────────┘                     │
│           │                                      │
│  ┌────────┴───────┐                              │
│  │  ngrok tunnel  │ (optional, for public URL)   │
│  └────────────────┘                              │
└──────────────────────────────────────────────────┘
```

---

---

# 中文版 / Chinese Version

# AionUi 无头服务器部署指南

在无图形界面的 Linux 服务器（云主机、K8s Pod、容器）上部署 AionUi WebUI，支持代理自动回退。

## 前置条件

- Linux x86_64（推荐 Ubuntu 20.04+ / Debian 11+）
- 至少 2GB 内存
- AionUi `.deb` 安装包（[下载地址](https://github.com/iOfficeAI/AionUi/releases)）

## 安装

```bash
# 下载最新 .deb 包
wget https://github.com/iOfficeAI/AionUi/releases/latest/download/AionUi-linux-amd64.deb

# 安装
sudo dpkg -i AionUi-linux-amd64.deb
sudo apt-get install -f  # 修复依赖
```

> **容器环境**：若遇到 `libegl1` / `libgles2` 依赖错误（常见于 NVIDIA 运行时），可用 `dpkg --force-all -i` 强制安装。

## 生产可复用流程（内置 Node 22 + Claude）

这是这次已经验证通过的最终上线方案，适用于：

- 服务器宿主机本身装不了 Node 22
- Docker 容器里要直接使用 Claude Code
- 之前出现过 `Node.js v18.x is too old for Claude ACP bridge`

最终思路是：

- 在 `aionui` 运行时镜像里直接内置 `Node 22`
- 在同一个运行时镜像里直接内置 `bun`
- 在同一个运行时镜像里直接内置 `Claude Code`
- 在同一个运行时镜像里直接内置 `@zed-industries/claude-agent-acp@0.21.0`

这样就不再依赖宿主机的 `/opt/nodejs`。

### 1. Dockerfile 运行时要求

运行时镜像需要类似下面这段：

```dockerfile
FROM node:22-slim AS runtime
WORKDIR /app

RUN npm install -g bun @anthropic-ai/claude-code @zed-industries/claude-agent-acp@0.21.0
```

### 2. 本地构建镜像

在仓库根目录执行：

```bash
docker build -t aionui:latest .
```

建议先在本地验证容器内版本：

```bash
docker run --rm --entrypoint sh aionui:latest -lc \
  'node --version && npm --version && npx --version && claude --version && bun --version'
```

预期结果：

- `node` 是 `v22.x`
- `claude` 可执行
- `bun` 可执行

### 3. 本地导出压缩包

```bash
docker save aionui:latest | gzip -1 > /tmp/aionui-latest-node22-claude.tar.gz
ls -lh /tmp/aionui-latest-node22-claude.tar.gz
```

### 4. 上传到服务器

```bash
scp /tmp/aionui-latest-node22-claude.tar.gz root@YOUR_SERVER_IP:/tmp/aionui-latest-node22-claude.tar.gz
```

### 5. 服务器准备目录

```bash
ssh root@YOUR_SERVER_IP 'mkdir -p /tmp/aionui /tmp/aionui/data /tmp/aionui/gemini'
```

### 6. 服务器导入镜像

```bash
ssh root@YOUR_SERVER_IP 'docker load -i /tmp/aionui-latest-node22-claude.tar.gz'
```

### 7. 替换线上容器

这是本次最终上线成功的运行命令：

```bash
ssh root@YOUR_SERVER_IP "
  docker rm -f aionui || true
  docker run -d -i \
    --name aionui \
    --restart unless-stopped \
    -p 3038:3000 \
    -e PORT=3000 \
    -e NODE_ENV=production \
    -e ALLOW_REMOTE=true \
    -e DATA_DIR=/data \
    -e LOGS_DIR=/data/logs \
    -v /tmp/aionui/data:/data \
    -v /tmp/aionui/gemini:/root/.gemini \
    -v /root/.claude:/root/.claude \
    -v /root/.npm:/root/.npm \
    aionui:latest
"
```

这套挂载的含义：

- `/tmp/aionui/data:/data`
  持久化 AionUi 数据
- `/tmp/aionui/gemini:/root/.gemini`
  持久化 Gemini 登录信息
- `/root/.claude:/root/.claude`
  复用并持久化 Claude Code 登录信息
- `/root/.npm:/root/.npm`
  保留 npm 缓存

注意：

- 不要再挂载宿主机 `/opt/nodejs`
- 不要再手工覆盖 `PATH=/opt/nodejs/bin:...`
- 这次的 Node 22、Claude、ACP bridge 都在镜像内部

### 8. 上线后验收

验证容器内部版本：

```bash
ssh root@YOUR_SERVER_IP "
  docker exec aionui sh -lc \
  'node --version && npm --version && npx --version && claude --version && bun --version'
"
```

验证服务可访问：

```bash
ssh root@YOUR_SERVER_IP 'curl -I --max-time 20 http://127.0.0.1:3038'
ssh root@YOUR_SERVER_IP 'docker ps --filter name=aionui'
ssh root@YOUR_SERVER_IP 'docker logs --tail 120 aionui'
```

预期结果：

- `node` 是 `v22.x`
- `docker ps` 看到 `aionui` 状态为 `Up`
- `curl` 返回 `HTTP/1.1 200 OK`
- 日志里不再出现 `Node.js v18.x is too old for Claude ACP bridge`

### 9. 下次快速照做

以后按下面顺序重复即可：

1. 修改并确认 `Dockerfile`
2. 本地构建：`docker build -t aionui:latest .`
3. 本地导出：`docker save aionui:latest | gzip -1 > /tmp/aionui-latest-node22-claude.tar.gz`
4. 上传服务器：`scp ...`
5. 服务器导入：`docker load -i ...`
6. 删除旧容器：`docker rm -f aionui`
7. 执行上面的固定 `docker run` 命令
8. 用 `docker exec`、`curl`、`docker logs` 做验收

## 虚拟显示 (Xvfb)

AionUi 是 Electron 应用，需要显示服务。无头服务器需安装 Xvfb：

```bash
sudo apt-get install -y xvfb
```

## 服务管理脚本

许多云/容器环境没有 systemd，使用以下基于 nohup 的管理脚本。

创建 `/opt/AionUi/start-aionui.sh`：

```bash
#!/bin/bash
# AionUi WebUI 无头启动脚本
# 用法: ./start-aionui.sh [start|stop|restart|status]

PIDFILE="/var/run/aionui.pid"
LOGFILE="/var/log/aionui.log"
WORKDIR="$HOME"  # 改为你的工作目录

start() {
    if [ -f "$PIDFILE" ] && kill -0 "$(cat $PIDFILE)" 2>/dev/null; then
        echo "AionUi 已在运行 (PID: $(cat $PIDFILE))"
        return 1
    fi
    echo "正在启动 AionUi WebUI..."
    cd "$WORKDIR"

    nohup xvfb-run --auto-servernum --server-args="-screen 0 1920x1080x24" \
        /usr/bin/AionUi --webui --remote --no-sandbox \
        > "$LOGFILE" 2>&1 &
    echo $! > "$PIDFILE"
    sleep 3
    if kill -0 "$(cat $PIDFILE)" 2>/dev/null; then
        echo "AionUi 启动成功 (PID: $(cat $PIDFILE))"
        echo "WebUI: http://$(hostname -I | awk '{print $1}'):25808"
    else
        echo "AionUi 启动失败，请查看日志: $LOGFILE"
        rm -f "$PIDFILE"
        return 1
    fi
}

stop() {
    if [ ! -f "$PIDFILE" ]; then
        echo "AionUi 未在运行"
        return 1
    fi
    PID=$(cat "$PIDFILE")
    echo "正在停止 AionUi (PID: $PID)..."
    kill "$PID" 2>/dev/null
    sleep 2
    kill -9 "$PID" 2>/dev/null
    pkill -f "AionUi --webui" 2>/dev/null
    rm -f "$PIDFILE"
    echo "AionUi 已停止。"
}

restart() { stop; sleep 1; start; }

status() {
    if [ -f "$PIDFILE" ] && kill -0 "$(cat $PIDFILE)" 2>/dev/null; then
        echo "AionUi 运行中 (PID: $(cat $PIDFILE))"
        ss -tlnp | grep 25808
    else
        echo "AionUi 未在运行。"
        rm -f "$PIDFILE" 2>/dev/null
    fi
}

case "${1:-start}" in
    start) start ;; stop) stop ;; restart) restart ;; status) status ;;
    *) echo "用法: $0 {start|stop|restart|status}" ;;
esac
```

## 远程访问

AionUi WebUI 监听端口 **25808**，根据网络环境选择访问方式：

| 方式       | 适用场景              | 命令                                       |
| ---------- | --------------------- | ------------------------------------------ |
| 直接访问   | 有公网 IP             | 安全组开放 25808 端口                      |
| ngrok 穿透 | NAT / K8s / 无公网 IP | `ngrok http 25808`                         |
| SSH 隧道   | 仅个人使用            | `ssh -L 25808:127.0.0.1:25808 user@server` |

## 代理自动回退

当服务器需要通过代理访问某些 API（如通过 SSH 反向隧道连接本地 VPN）时，使用 **PAC 自动回退**：代理可用时走代理，不可用时自动直连，无需重启。

### 第一步：SSH 反向隧道（本地电脑执行）

```bash
ssh -R 7897:127.0.0.1:7897 user@YOUR_SERVER
```

### 第二步：PAC 代理文件（AionUi Electron 层）

`--proxy-server` 的问题：代理一断，**所有请求**全挂。改用 PAC 文件实现自动回退。

创建 `/opt/AionUi/proxy.pac`：

```javascript
function FindProxyForURL(url, host) {
  if (
    isPlainHostName(host) ||
    host === '127.0.0.1' ||
    host === 'localhost' ||
    shExpMatch(host, '10.*') ||
    shExpMatch(host, '192.168.*') ||
    shExpMatch(host, '172.16.*')
  ) {
    return 'DIRECT';
  }
  return 'PROXY 127.0.0.1:7897; DIRECT';
}
```

启动脚本中添加参数：`--proxy-pac-url="file:///opt/AionUi/proxy.pac"`

**原理**：Chromium 原生支持 PAC，`PROXY ...; DIRECT` 表示先尝试代理，失败自动直连，每个请求实时判断。

### 第三步：Shell 命令代理自动检测

在 `~/.bashrc` 中添加，让 `curl` 等命令也能自动检测代理：

```bash
# === Proxy Auto-Detect ===
_auto_proxy() {
    if (echo > /dev/tcp/127.0.0.1/7897) 2>/dev/null; then
        export http_proxy=http://127.0.0.1:7897
        export https_proxy=http://127.0.0.1:7897
        export ALL_PROXY=socks5://127.0.0.1:7897
    else
        unset http_proxy https_proxy ALL_PROXY 2>/dev/null
    fi
}
_auto_proxy
PROMPT_COMMAND="_auto_proxy;${PROMPT_COMMAND}"
# === Proxy Auto-Detect End ===
```

**原理**：`PROMPT_COMMAND` 在每次命令提示符前执行，自动检测代理端口是否可达，实时切换。

### 第四步：AionUi 内置代理（Gemini API）

在 WebUI 中设置：**Settings → Gemini Settings → Proxy** → `http://127.0.0.1:7897`

> 此代理由 Node.js 层处理，独立于 Chromium。隧道断开时仅 Gemini API 受影响。

## 常见问题

| 问题                   | 解决方案                              |
| ---------------------- | ------------------------------------- |
| 容器内 dpkg 依赖报错   | `dpkg --force-all -i` 强制安装        |
| AionUi 只能访问 /tmp   | 修改启动脚本中的 `WORKDIR`            |
| 远程无法访问 WebUI     | 检查防火墙/安全组，或使用 ngrok       |
| 代理断开后所有请求失败 | 用 PAC 文件替代 `--proxy-server`      |
| SSH 断开后 curl 失败   | bashrc 添加 `PROMPT_COMMAND` 自动检测 |
| 端口 25808 被占用      | `kill $(lsof -t -i:25808)` 后重启     |
