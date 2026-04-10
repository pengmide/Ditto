# Go Refactor Main Flow Checklist

## Goal

先跑通最小主流程：

1. WebUI 发起对话消息
2. Go 侧构建 Claude Code 对应的 ACP task
3. 启动 Claude Code CLI
4. 收到流式回复
5. 把回复推回前端显示

## Current Conclusion

截至 `2026-04-10` 当前工作树的真实结论是：

- 本轮已经把 `common/chat.TMessage <-> process/services/database.TMessage` 的持久化桥接补齐：
  - `golang/src/process/utils/message.go`
  - `golang/src/process/utils/message_test.go`
- `AcpAgentManager.SendMessage()` 现在会在 ACP 初始化前：
  - 立即写入首条 user message
  - 立即向 renderer 发出 `user_content`
  - 因此新建 ACP conversation 不再是 `0 message`
- ACP runtime 的 fatal stderr 现在也能被收敛：
  - `golang/src/process/agent/acp/AcpConnection.go`
  - `golang/src/process/agent/acp/AcpConnection_test.go`
  - `UsageLimitExceeded` / auth 类错误会中断 pending prompt，而不是只卡住等待
- `AcpAgentManager.handleStreamEvent()` 现在会把非文本响应也走持久化路径，因此像 `tips/error` 这类首轮错误不再只存在于瞬时 websocket
- 对比 TS 后端与 Go 后端后，已确认并补齐一个真实后端差异：
  - TS 版 `AcpAgentManager.sendMessage()` 在 `initAgent()/sendMessage()` 抛错时，会持久化 `error` 并额外发出 `finish`
  - Go 版此前只返回 `{ success: false }`，没有把失败收敛成可见会话事件
  - 本轮已在 Go 侧补齐这条失败语义：
    - `golang/src/process/task/AcpAgentManager.go`
    - `golang/src/process/task/AcpAgentManager_test.go`
- 为了降低手测成本，Go WebUI 的默认 admin 密码现在固定为：
  - `admin / ab123456`
  - 相关文件：
    - `golang/src/process/webserver/index.go`
    - `golang/src/process/webserver/index_test.go`
- 当前 `go build ./...`、聚焦 `go test`、`go run ./src` 都通过
- 当前 `out/renderer` 已重新构建完成，`GET /` 已返回真实 `index.html`
- 已在 Go 承载页面上完成最新浏览器实测：
  - `/#/guid` 正常渲染
  - 选择 `Codex` 不再触发页面白屏
  - Guid 页发送按钮可以创建 ACP conversation，并跳转到 `/#/conversation/:id`
  - 首条 user message 已出现在页面并落库
  - 当 `codex-acp` 因外部额度限制报错时，页面会显示明确错误，数据库中也会落下 `tips(error)` 消息
- **现在已经可以把“最小 ACP assistant 回复链路已打通”作为结论**

本轮重新实测通过的门槛包括：

- `GOCACHE=$PWD/.gocache-build GOTMPDIR=$PWD/.gotmp-build GOFLAGS=-buildvcs=false go build ./...`
- `GOCACHE=$PWD/.gocache-unit GOTMPDIR=$PWD/.gotmp-unit GOFLAGS=-buildvcs=false go test ./src/process/task ./src/process/agent/acp ./src/process/utils`
- `JWT_SECRET=ws-test-secret go run ./src`
- `bun run build:renderer:web`
- `GET /healthz`
- `GET /`
- Playwright 烟测：
  - `/#/guid -> click Codex -> page stays healthy`
  - `/#/guid -> fill textarea -> click send -> /#/conversation/:id`
  - `/#/conversation/:id` 挂载后可以看到首条 user message
  - `codex-acp` 外部报错时页面不再静默

当前需要区分两件事：

- **最小主流程已经跑通**：编译、测试、启动、静态页面承载、Guid 入口、Codex 选择、建会话、首条 user message 回灌、assistant 流式回复、前端显示、消息落库都已被真实验证
- **当前剩下的是非主流程问题**：仍有若干非阻塞 provider / 资源 / PWA 告警，但不再阻断这个文档定义的最终目标

因此此刻正确判断是：

- **`refactor-main.md` 里的最小目标已经实现**
- **后续可以转入非主流程补缺和稳定性清理**

## Latest Update

### 本轮新增进展

这次继续推进后，新增确认了三件事：

1. ACP 首条 user message 已真正打通：
   - `Guid -> conversation -> acpConversation.sendMessage` 之后，不再只有 `conversations` 落库
   - 现在 `messages` 表会同步插入首条 `text` 记录
   - 页面会直接看到首条 user bubble

2. `common/chat` 与数据库消息类型断层已修掉：
   - `golang/src/process/utils/message.go`
   - 现在数据库写入不会再因为 `reflect: Call using *chat.IMessageText as type database.TMessage` 失败
   - 回读到内存的 message 也会恢复成 `common/chat` 的具体消息类型，而不是不可继续 merge 的匿名结构

3. 当前真实 runtime blocker 已明确外移到 Codex 账户额度：
   - 临时日志里已抓到 `codex-acp` stderr：
     - `Unhandled error during turn: You've hit your usage limit ... Some(UsageLimitExceeded)`
   - 所以当前没有 assistant 正文，并不是 Go 页面对消息“吞掉了”
   - 而是外部 Codex runtime 本身在 turn 中止
   - 本轮额外把这类 fatal stderr 接回了 prompt 失败路径，并把 `tips(error)` 持久化到会话里，避免页面静默无后续

### 本轮后端对齐修复

这次额外做了一轮 **TS 后端 vs Go 后端** 对比，确认并修掉了一个之前文档里没有单独指出的 Go 侧差异：

1. TS 版 `AcpAgentManager.sendMessage()` 在初始化或发送阶段抛错时，会做三件事：
   - 清理 busy/running 状态
   - 持久化一条 `error`
   - 向前端补发 `finish`

2. Go 版此前在 `InitAgent()` 失败时只做了：
   - `return { success: false, msg: ... }`
   - **没有**把错误变成会话里的可见消息
   - **没有**额外发出 `finish`

3. 这会导致首轮发送一旦死在 agent 初始化阶段时：
   - 页面只能拿到 provider 失败
   - 会话里可能看起来像“空会话 / 只有泛化错误”
   - 行为和 TS 版不一致

4. 本轮已在 Go 侧补齐：
   - `golang/src/process/task/AcpAgentManager.go`
   - `golang/src/process/task/AcpAgentManager_test.go`

本轮对齐后，至少可以确认：

- Go 后端不再把这条 init/send failure 只停留在 provider 返回值
- 失败会被收敛成会话级 `error + finish` 语义
- 这一步是 **后端问题修复**，不是前端 workaround

本轮代码级验证通过：

- `GOCACHE=$PWD/.gocache-build GOTMPDIR=$PWD/.gotmp-build GOFLAGS=-buildvcs=false go build ./...`
- `GOCACHE=$PWD/.gocache-unit GOTMPDIR=$PWD/.gotmp-unit GOFLAGS=-buildvcs=false go test ./src/process/task`
- `GOCACHE=$PWD/.gocache-build GOTMPDIR=$PWD/.gotmp-build GOFLAGS=-buildvcs=false go test ./src/process/agent/acp ./src/process/utils`

### 当前浏览器验证结论

当前在 Go 承载的真实页面上，已经实际验证到：

- `/#/guid` 正常打开
- `Codex` 可选，页面不再白屏
- 发送按钮可用，点击后能跳转到新的 `/#/conversation/:id`
- 会话页会消费 Guid 预存的 `acp_initial_message_<id>`
- conversation 已落到 `conversations` 表
- 首条 user message 已落到 `messages` 表
- 当 Codex runtime 返回额度错误时，页面会出现明确报错文本
- 最新复测样例 `conversation_id = d2238729` 的数据库状态：
  - `text` 1 条
  - `tips(error)` 1 条
- 这次最终复测已经拿到完整正向样例：
  - `conversation_id = 7e1247f2`
  - Guid 页选择 `Codex`
  - 输入：`Do not use tools. Reply with exactly OK.`
  - 回车发送后成功跳转到 `/#/conversation/7e1247f2`
  - 页面中 `OK` 文本可见
  - 数据库中该会话已有两条 `text`：
    - `right` user message
    - `left` assistant message `OK`
- 当前手测默认凭证：
  - username: `admin`
  - password: `ab123456`

因此当前正确结论是：

- **浏览器入口验证已经成立**
- **会话创建验证已经成立**
- **ACP 首条用户消息回灌已经成立**
- **assistant 流式正文回复已经成立**
- **assistant 正文前端显示已经成立**
- **assistant 正文数据库落库已经成立**
- **`refactor-main.md` 的最终目标已经完成**

### 当前非阻塞告警

本轮浏览器 / runtime 仍看到这些非阻塞问题：

- `GET /sw.js` 返回 `404`
- 页面 console 里仍有 `Failed to initialize language: TypeError: e.replace is not a function`
- 页面 console 里仍有 `Failed to load custom CSS: TypeError: e.trim is not a function`
- Go 启动日志里仍有 builtin assistant/resources 缺失告警
- 页面仍会请求一些未接通的非主流程 provider，例如：
  - `webui.get-status`
  - `cron.list-jobs`
  - `agent.config.storage.get`
- 这些告警当前 **不阻断** 最小主流程完成

### 当前下一步

如果后续继续推进，下一优先级应该调整为：

1. 清理非主流程 provider 缺口：
   - `webui.get-status`
   - `cron.list-jobs`
   - `agent.config.storage.get`
2. 清理页面非阻塞 console 告警：
   - `sw.js`
   - language init
   - custom CSS loader
3. 补充稳定性验证：
   - 连续多轮 Guid -> conversation -> auto initial send
   - 确认不存在偶发不跳转/不发送的时序问题

### 历史完成项

下面这一节保留此前已经做过的历史工作与历史验证，用于回顾，不代表当前工作树仍然可运行。

- 已收敛全仓 Go 编译失败包的当前阻塞：
  - `golang/src/common/api`
  - `golang/src/process/agent/gemini`
  - `golang/src/process/agent/gemini/cli`
  - `golang/src/process/agent/gemini/cli/tools`
  - `golang/src/process/agent/nanobot`
  - `golang/src/process/agent/openclaw`
  - `golang/src/process/channels/actions`
  - `golang/src/process/channels/gateway`
- 已把 `mcpServices` 的协议类型收口到单一来源，移除了 `McpService.go` / `McpOAuthService.go` / `agents` 里的重复声明
- 已把 `mcpServices/agents` 的共享协议与执行类型抽到统一文件：
  - `golang/src/process/services/mcpServices/agents/types.go`
- 已让目标包验证通过：
  - `go test ./src/common/api`
  - `go test ./src/process/agent/gemini/...`
  - `go test ./src/process/services/mcpServices/...`
- 已修复 channel/plugin 侧类型适配与命名不一致问题：
  - `golang/src/process/channels/actions/SystemActions.go`
  - `golang/src/process/channels/gateway/ActionExecutor.go`
- 已修复 openclaw / nanobot 侧的重复 helper 与类型冲突：
  - `golang/src/process/agent/openclaw/deviceIdentity.go`
  - `golang/src/process/agent/openclaw/index.go`
  - `golang/src/process/agent/nanobot/NanobotConnection.go`
- 已把 standalone conversation service 接回现有镜像文件：
  - `golang/src/process/services/conversationServiceSingleton.go`
- 已把 standalone worker task manager 接回现有镜像文件：
  - `golang/src/process/task/workerTaskManagerSingleton.go`
- 已把 `SqliteConversationRepository` 接回 standalone runtime：
  - `golang/src/standaloneRuntime.go`
  - `golang/src/process/services/database/SqliteConversationRepository.go`
- 已按现有 TS 镜像文件接入最小可用 bridge：
  - `golang/src/process/utils/initBridgeStandalone.go`
  - `golang/src/process/bridge/conversationBridge.go`
  - `golang/src/process/bridge/acpConversationBridge.go`
- 已把 `AcpDetector.Initialize()` 接回 standalone init：
  - `golang/src/process/agent/acp/AcpDetector.go`
- 已把 websocket ingress 接到现有 webserver 镜像文件：
  - `golang/src/process/webserver/adapter.go`
  - `golang/src/process/webserver/index.go`
  - `golang/src/process/webserver/websocket/WebSocketManager.go`
- 已把现有 `setup + auth + static` routes 接回当前 Go 启动链路：
  - `golang/src/process/webserver/setup.go`
  - `golang/src/process/webserver/routes/authRoutes.go`
  - `golang/src/process/webserver/routes/staticRoutes.go`
  - `golang/src/process/webserver/auth/repository/UserRepository.go`
- 已把 `apiRoutes` 真正接回当前 Go 启动链路：
  - `golang/src/process/webserver/adapter.go`
  - `golang/src/process/webserver/index.go`
  - `golang/src/process/webserver/routes/apiRoutes.go`
  - `golang/src/process/webserver/directoryApi.go`
- 已补齐 `apiRoutes` 所需的 router adapter 语义：
  - `app.Use("/prefix", ...)`
  - `Use("/api", ...)` subtree middleware
  - `:param` 路由
  - mounted path trim（例如 `/api/ppt-proxy/:port/*` 在 handler 内看到的是子路径）
- 已把 `directoryApi` 收口为 `apiRoutes` 可直接挂载的 handler：
  - 不新增平行文件
  - 保持 `directoryApi.go` 仍是 route registrar 职责
- 已把 standalone IPC runtime 合并回现有镜像文件：
  - `golang/src/common/adapter/standalone.go`
- 已修复 `create-conversation` 在 Go 侧的 payload 回填问题：
  - `golang/src/process/bridge/conversationBridge.go`
- 已修复 `conversation.source` 落库时的字符串枚举兼容问题：
  - `golang/src/process/services/database/types.go`
- 已把 standalone `databaseBridge` 接回当前 bootstrap：
  - `golang/src/process/utils/initBridgeStandalone.go`
  - `golang/src/process/bridge/databaseBridge.go`
- 已把 standalone `taskBridge` 接回当前 bootstrap：
  - `golang/src/process/utils/initBridgeStandalone.go`
  - `golang/src/process/bridge/taskBridge.go`
  - `golang/src/common/adapter/ipcBridge.go`
- 已把 `SqliteChannelRepository` 接回 shared database runtime：
  - `golang/src/process/services/database/SqliteChannelRepository.go`
  - `golang/src/standaloneRuntime.go`
- 已把 standalone `channelBridge` 的只读 provider 接成真实可用：
  - `channel.get-plugin-status`
  - `channel.get-pending-pairings`
  - `channel.get-authorized-users`
  - `channel.get-active-sessions`
- 已补针对 `channelBridge` / `SqliteChannelRepository` 的回归测试：
  - `golang/src/process/bridge/channelBridge_test.go`
  - `golang/src/process/services/database/SqliteChannelRepository_test.go`
- 已清理 `channels` 当前 import cycle：
  - `core -> gateway -> actions -> core`
  - 通过把 `SystemActions` 对 `ChannelManager` 的直接依赖改成 runtime getter
  - 相关文件：
    - `golang/src/process/channels/actions/SystemActions.go`
    - `golang/src/process/channels/core/ChannelManager.go`
- 已补针对本轮改动的 Go 测试：
  - `golang/src/process/bridge/taskBridge_test.go`
  - `golang/src/process/utils/initBridgeStandalone_test.go`
- 已顺手修复全仓 `go test ./...` 的一个现存 vet 阻塞：
  - `golang/src/process/channels/agent/ChannelMessageService.go`

### 历史验证记录（当前已失效）

下面这些是此前某个可用工作树里已经实际跑通过的验证记录，保留作回顾。

但要明确：

- **这些不代表当前工作树仍然通过**
- 当前工作树已经因为新的 import cycle 回归而失效
- 在修复 compile blocker 之前，不能把这些历史记录当作“现在可以直接验证”的依据

已实际跑过的历史验证包括：

- `GOCACHE=$PWD/.gocache-build GOTMPDIR=$PWD/.gotmp-build GOFLAGS=-buildvcs=false go build ./...`
- `GOCACHE=$PWD/.gocache-test GOTMPDIR=$PWD/.gotmp-test GOFLAGS=-buildvcs=false go test ./...`
- `GOCACHE=$PWD/.gocache-unit GOTMPDIR=$PWD/.gotmp-unit GOFLAGS=-buildvcs=false go test ./src/process/services/database ./src/process/bridge ./src/process/channels/core`
- `GOCACHE=$PWD/.gocache GOTMPDIR=$PWD/.gotmp GOFLAGS=-buildvcs=false go test ./src/process/bridge ./src/process/utils`
- `go test ./src/process/services/database ./src/process/bridge ./src/process/services ./src/process/task ./src/process/webserver`
- `go test ./src/process/webserver/...`
- `go run ./src`
- `GET /healthz`
- `GET /api/auth/status`
- `POST /login`
- `GET /api/auth/user`
- `GET /api/ws-token`
- `GET /api`（带 auth）返回 `API endpoint - bridge integration working`
- `GET /api/directory/shortcuts`（带 auth）返回快捷目录列表
- `GET /api/ppt-proxy/99999/foo?x=1`（带 auth）返回 `404 PPT preview session not found`
- `POST /api/upload`（带 auth + multipart）成功落到 temp upload 路径
- `POST /api/stt`（带 auth + multipart）已不再因 runtime wiring 缺失报 TODO/panic；当前返回 `STT_DISABLED`
- websocket `subscribe-acp.check.env`
- websocket `subscribe-chat.stop.stream`
- websocket `subscribe-create-conversation`
- websocket `subscribe-chat.send.message`
- 实际收到：
  - `conversation.list-changed`
  - `chat.response.stream`
  - `subscribe.callback-chat.send.message... success=true`
- 已额外确认：
  - 登录 cookie 可以驱动 `GET /api/auth/user`
  - 同一个 `aionui-session` cookie 可以完成 websocket 握手并跑通 `create-conversation -> sendMessage -> stream`
  - `http://localhost:3000/` 已走真实 `staticRoutes`，未起前端时会返回 Vite proxy `502`
  - server log 已看到 mounted path trim 生效：
    - `GET /api/directory/shortcuts` -> handler 内路径为 `/shortcuts`
    - `GET /api/ppt-proxy/99999/foo?x=1` -> handler 内路径为 `/foo?x=1`

### 历史上确认过的最小链路（当前已失效）

当前文档仍保留历史上确认可用的最小闭环，供后续回归后对照：

1. Go standalone 启动
2. SQLite database runtime 初始化
3. websocket 接入 bridge runtime
4. `conversationBridge.create`
5. `conversationBridge.sendMessage`
6. `WorkerTaskManager.GetOrBuildTask`
7. `AcpAgentManager.SendMessage`
8. ACP runtime 流式回推 `chat.response.stream`
9. 最终 send callback 成功返回

## Current Status

### 1. 当前完成了什么

- ✅ 历史上已经完成过一轮 Go standalone + websocket + ACP 主链路联调
- ✅ 历史上已经完成过 `authRoutes` / `staticRoutes` / `apiRoutes` 基础接线
- ✅ 历史上已经完成过 `databaseBridge` / `taskBridge` / `channelBridge` 只读 provider 接线
- ✅ 历史上已经做过一轮 `create-conversation -> sendMessage -> response stream` 真实验证
- ✅ 当前已经修复 `channelSendProtocol` 新引入的 import cycle
- ✅ 当前已经重新验证：
  - `go build ./...`
  - `go test ./...`
  - `go run ./src`
- ✅ `ChannelManager` 本轮启动日志中已显示 `Initialized successfully`
- ✅ 当前已经重新构建 `out/renderer`
- ✅ 当前 `GET /healthz` 返回正常
- ✅ 当前 `GET /` 已返回真实 renderer `index.html`
- ✅ 当前已经在真实浏览器里重新确认登录流程
- ✅ 当前已经在真实浏览器里重新确认登录后主界面可渲染
- ✅ 当前已经重新具备网页版继续验证的条件

### 2. 还未完成什么

- ❌ 本轮还没有在真实页面里重新确认 `create conversation -> send message -> stream`
- ❌ 本轮还没有重新确认 websocket 在页面点击链路上的最终表现
- ❌ extension API route module loader 仍未接，扩展型 `apiRoutes` 还不是完整能力
- ❌ channel 写操作相关 runtime 仍未补最终实测结论
- ❌ builtin assistant/resources 路径仍有缺失告警

### 当前仍然存在的非主链路问题

当前 compile/test/start 的前置阻塞已经恢复，剩余问题重新回到运行时和页面联调层面：

- `channelBridge` 只读链路已接好，但 channel 写路径 runtime 仍未补最终实测
- 真实页面点击链路还没有补最终结论
- extension API route loader 仍未接
- 一些 bridge / builtin resource 路径仍处于 skip 或告警状态

### 3. 下一次具体要做什么

下一步先只做一件事：

- **直接做真实页面业务链路验证，并把结果回写本文档**

这一步的完成标准是：

1. 启动 Go：
   - `JWT_SECRET=ws-test-secret go run ./src`
2. 确认 renderer 由 Go 真实承载：
   - `GET /` 返回 `index.html`
3. 在浏览器里验证：
   - 新建 conversation
   - 发送消息
   - 页面出现流式回复
   - websocket 在真实点击链路上正常工作
4. 再决定是否继续补：
   - extension api route loader
   - `ChannelManager` 写路径 runtime
   - 其余 builtin resource 告警

### 4. pengmd 进度

`pengmd` 当前进度更新为：

- 已收敛 `common/api` 的当前编译错误
- 已收敛 `process/agent/gemini*` 的当前编译错误
- 已收敛 `process/agent/nanobot` / `process/agent/openclaw` 的当前编译错误
- 已收敛 `process/channels/actions` / `process/channels/gateway` 的当前编译错误
- 已收敛 `mcpServices` 与 `mcpServices/agents` 的当前编译错误
- 已验证 `go test ./src/process/services/mcpServices/...` 通过
- 已验证 `go build ./...` 通过（当前工作区下使用 `GOFLAGS=-buildvcs=false`）
- 已验证 `go test ./...` 通过
- 已完成 `apiRoutes` 接入当前 Go 启动链路
- 已完成 `directoryApi -> apiRoutes` handler 对接收口
- 已完成 router adapter 的 `Use("/prefix", ...)` / subtree middleware / `:param` 支持
- 已完成 standalone `databaseBridge` / `taskBridge` 接线
- 已完成 standalone `channelBridge` 只读 provider 接线
- 已完成 `SqliteChannelRepository` database runtime 接线
- 已清理 `channels` 当前 import cycle
- 已完成 `apiRoutes` 相关最小实机验证：
  - `/api`
  - `/api/directory/shortcuts`
  - `/api/ppt-proxy/:port/*`
  - `/api/upload`
  - `/api/stt`
- 当前阶段性结论：
  - full repo compile/test 当前已再次恢复
  - 当前工作树已重新通过网页版入口烟测
  - 当前真正待补的结论重新回到真实页面业务链路

## Manual Verification

这一节现在恢复为“你当前如何做验证”。

### 当前验证门槛

当前这三条已经重新通过：

1. `GOCACHE=$PWD/.gocache-build GOTMPDIR=$PWD/.gotmp-build GOFLAGS=-buildvcs=false go build ./...`
2. `GOCACHE=$PWD/.gocache-test GOTMPDIR=$PWD/.gotmp-test GOFLAGS=-buildvcs=false go test ./...`
3. `go run ./src`

### 当前验证边界

当前有三种验证方式：

1. **Go 主链路验证**
   - 这是当前推荐方式
   - 验证的是 Go backend + websocket + ACP 执行链
   - 这是我已经验证通过的路径

2. **Go 承载的真实页面验证**
   - 这是现在已经可以直接继续做的验证
   - 需要先准备 renderer build 或起 Vite dev server
   - 验证的是 Go backend + Go auth/static routes + 浏览器 cookie/websocket

3. **TS 前端页面验证**
   - 这是单独跑 TS 链路
   - 不要和 Go backend 验证混在一起

如果你的目标是验证“当前工作树里的主流程已通”，现在已经可以直接进入这三种验证方式；当前推荐优先做第 2 种，并且从“登录后发送一条真实消息”开始补最终结论。

## How To Verify The Go Main Flow

### 前置条件

在开始之前，先确认这些条件：

1. 你已经在仓库根目录安装过 JS 依赖：

```bash
bun install
```

2. 你已经在 Go 子目录准备过依赖：

```bash
cd golang
go mod download
```

3. 你的机器上已经有可用的 Codex / Claude Code 相关 CLI 环境。

至少先看一下：

```bash
codex --version
```

如果后面 `sendMessage` 卡住、报认证错误、或者只有 runtime diagnostics 没有流式回复，优先检查：

- Codex CLI 是否已安装
- Codex CLI 是否已登录
- 相关 API key / session 是否可用

### 第 1 步：启动 Go 后端

开一个终端，在仓库根目录执行：

```bash
cd golang
JWT_SECRET=ws-test-secret go run ./src
```

预期结果：

- 服务成功启动
- 日志里出现 database schema 初始化
- 日志里出现 `WebSocketManager Initialized`
- 最后会看到真实启动 URL。
- 如果 `3000` 已被占用，服务会自动回退到别的端口。
- 以终端打印的实际 URL 为准，例如 `http://localhost:3001`。

```text
WebUI running on http://localhost:3000
```

### 第 2 步：检查健康状态

开第二个终端执行。端口请替换成上一步实际启动端口：

```bash
curl -s http://127.0.0.1:3000/healthz
```

预期返回：

```json
{ "status": "ok", "mode": "standalone-bootstrap" }
```

### 第 3 步：用 renderer 等价 websocket 客户端验证主链路

当前最准确的人工验证方式，是直接发和前端一致的 websocket 消息。

在第三个终端执行下面这段命令：

```bash
tmpdir=$(mktemp -d)
cat > "$tmpdir/main.go" <<'EOF'
package main

import (
    "encoding/json"
    "fmt"
    "net/http"
    "os"
    "time"

    "github.com/gorilla/websocket"

    authrepository "ditto-golang/src/process/webserver/auth/repository"
    authservice "ditto-golang/src/process/webserver/auth/service"
)

type wsMessage struct {
    Name string `json:"name"`
    Data any    `json:"data"`
}

func main() {
    token := authservice.GenerateToken(&authrepository.AuthUser{
        ID:       "ws-smoke",
        Username: "ws-smoke",
    })

    header := http.Header{}
    header.Set("Authorization", "Bearer "+token)

    conn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:3000", header)
    if err != nil {
        panic(err)
    }
    defer conn.Close()

    workspace := os.TempDir()
    createID := fmt.Sprintf("create-%d", time.Now().UnixNano())
    sendID := fmt.Sprintf("send-%d", time.Now().UnixNano())

    err = conn.WriteJSON(wsMessage{
        Name: "subscribe-create-conversation",
        Data: map[string]any{
            "id": createID,
            "data": map[string]any{
                "type":  "acp",
                "model": map[string]any{},
                "extra": map[string]any{
                    "backend":   "codex",
                    "workspace": workspace,
                },
            },
        },
    })
    if err != nil {
        panic(err)
    }

    conversationID := ""
    createCallbackName := "subscribe.callback-create-conversation" + createID
    sendCallbackName := "subscribe.callback-chat.send.message" + sendID

    deadline := time.Now().Add(20 * time.Second)
    for time.Now().Before(deadline) {
        var msg wsMessage
        _ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
        if err := conn.ReadJSON(&msg); err != nil {
            panic(err)
        }

        encoded, _ := json.Marshal(msg.Data)
        fmt.Printf("recv name=%s data=%s\n", msg.Name, string(encoded))

        if msg.Name == createCallbackName {
            if payload, ok := msg.Data.(map[string]any); ok {
                if id, ok := payload["id"].(string); ok {
                    conversationID = id
                    break
                }
            }
        }
    }

    if conversationID == "" {
        panic("create callback missing conversation id")
    }

    err = conn.WriteJSON(wsMessage{
        Name: "subscribe-chat.send.message",
        Data: map[string]any{
            "id": sendID,
            "data": map[string]any{
                "conversation_id": conversationID,
                "msg_id":          "smoke-msg-long",
                "input":           "hello from websocket smoke long wait",
                "files":           []string{},
            },
        },
    })
    if err != nil {
        panic(err)
    }

    deadline = time.Now().Add(90 * time.Second)
    for time.Now().Before(deadline) {
        var msg wsMessage
        _ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
        if err := conn.ReadJSON(&msg); err != nil {
            panic(err)
        }

        encoded, _ := json.Marshal(msg.Data)
        fmt.Printf("recv name=%s data=%s\n", msg.Name, string(encoded))

        if msg.Name == sendCallbackName {
            return
        }
    }

    panic("send callback missing")
}
EOF

cd golang
JWT_SECRET=ws-test-secret go run "$tmpdir/main.go"
```

### 第 4 步：看输出是否符合预期

如果主链路正常，你应该至少看到这些阶段性输出：

1. 创建对话成功：

```text
recv name=conversation.list-changed ...
recv name=subscribe.callback-create-conversation... data={"id":"...","type":"acp",...}
```

2. ACP runtime 启动：

```text
recv name=app.log-stream data=...
```

3. 流式返回：

```text
recv name=chat.response.stream data=...
```

你会看到很多 `type":"content"` 的增量消息。

4. 最终 send callback 成功：

```text
recv name=subscribe.callback-chat.send.message... data={"data":{},"success":true}
```

只要你看到了这一步，就说明当前 Go 主链路已经按预期跑通了。

### 第 5 步：同时观察后端日志

在第 1 步启动的后端终端里，你应该能看到类似日志：

- `Client connected`
- `Runtime diagnostics`
- `session capabilities parsed`
- `Emitting model info`

如果链路成功，这些日志通常会出现在流式回复之前。

## How To Verify Through The Real Go UI

如果你想直接在浏览器里点页面，先准备 renderer。有两种方式。

### 方式 A：用打包后的 renderer

在仓库根目录执行：

```bash
bun run build:renderer:web
```

然后启动 Go：

```bash
cd golang
go run ./src
```

再打开实际启动端口：

```text
http://127.0.0.1:3000/
```

如果这一步正常，页面应该由 Go 直接静态承载，不再依赖 5173。

### 方式 B：用 Vite dev server

在仓库根目录开一个终端执行：

```bash
bunx vite --config vite.renderer.config.ts --host 127.0.0.1 --port 5173
```

再开第二个终端启动 Go：

```bash
cd golang
go run ./src
```

然后打开实际启动端口：

```text
http://127.0.0.1:3000/
```

如果 Go 侧 `staticRoutes` 正常，而 Vite 没起来，你会看到 `502 Bad Gateway`，内容里会明确写：

```text
[WebUI] Vite dev server (localhost:5173) unavailable
```

这说明请求已经进入 Go 的 `staticRoutes` proxy 逻辑，不是 bootstrap fallback。

### 页面内你应该怎么点

1. 打开实际启动 URL，例如 `http://127.0.0.1:3000/` 或 `http://127.0.0.1:3001/`
2. 如果未登录，先在登录页输入控制台里打印的初始账号：
   - username: `admin`
   - password: 启动 Go 时终端打印的初始密码
3. 登录成功后，确认页面不再跳回登录页
4. 打开浏览器 DevTools:
   - `Network` 里应该能看到 `/api/auth/user` 成功返回 `200`
   - `Application -> Cookies` 里应该能看到 `aionui-session`
   - `Network -> WS` 里应该能看到到 `ws://127.0.0.1:3000/` 的 websocket 连接成功
5. 在页面里新建一个 ACP conversation，然后发送一条消息
6. 预期现象：
   - 会话创建成功
   - 页面出现流式回复
   - Go 后端日志里出现 `Client connected`、ACP runtime diagnostics、以及流式回复相关日志

### 当前页面验证的已知边界

下面这些还不能算“已经完全验证结束”：

- `apiRoutes` 基础接线已经完成，但扩展型 route loader 还没接，所以页面里某些非主链功能仍可能报错
- 我这轮已经验证了 auth/static/cookie/ws 主路径，但还没有把“所有页面按钮都点一遍”

## If You Still Want To Start The TS Frontend

如果你只是想单独跑 TS 自己的 WebUI 链路，可以在仓库根目录执行：

```bash
bun run webui
```

但要注意：

- 这验证的是 TS WebUI / TS 启动链
- **这不是当前 Go 主链路的验证方式**
- 不要把它和上面那套 Go websocket smoke 验证混在一起判断

## Next Work

下一阶段不要再扩任务面，直接按下面顺序推进：

1. 先做真实页面点击发送消息验证
2. 把页面链路的真实结论回写到本文档
3. 再决定是继续补 `ChannelManager` 写路径 runtime、extension api route loader，还是其余非主链运行时缺口
