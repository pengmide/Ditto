# Go Refactor Main Flow Checklist

## Goal

先跑通最小主流程：

1. WebUI 发起对话消息
2. Go 侧构建 Claude Code 对应的 ACP task
3. 启动 Claude Code CLI
4. 收到流式回复
5. 把回复推回前端显示

当前结论：**启动闭环和 standalone 数据库 runtime 已跑通，但 Claude Code 对话主流程仍未跑通。**

入口层 fatal 已经被移除，数据库 concrete runtime 也已接通；当前 blocker 已收敛到真实 webserver route / websocket glue、conversation/task wiring、ACP 响应回传链路，以及全仓非主路径编译错误。

## Latest Update

### 本轮完成了什么

- 已为 standalone 模式补齐 pure-Go SQLite runtime：
  - 使用 `modernc.org/sqlite`
  - 接到 `BetterSqlite3Driver` 抽象层
  - 启动时由 `standaloneRuntime` 显式注册，不再依赖隐式 runtime
- 已让 standalone 启动真正使用 SQLite 数据库，而不是 fallback 到 file-based storage
- 已验证数据库启动链路：
  - schema 初始化成功
  - migrations `v1 -> v22` 成功执行
  - 日志中不再出现 `sqlite driver initialization failed`
- 已补 driver 级测试：
  - roundtrip 读写
  - pragma 读写
  - transaction commit / rollback
- 已完成本轮定向验证：
  - `go test ./src/process/services/database/drivers`
  - `go test ./src ./src/common/platform ./src/common/adapter ./src/process/utils ./src/process/webserver ./src/process/services/database`
  - `go run ./src`
  - `GET /`
  - `GET /healthz`

### 这一次仍未完成什么

- `workerTaskManagerSingleton` 仍未接通 concrete conversation repository
- standalone bootstrap 仍未注册最小可用的 `conversationBridge` / `acpConversationBridge`
- webserver 仍然只是 bootstrap fallback server，不是实际的 WebUI route / auth / websocket glue
- `conversationBridge.sendMessage -> WorkerTaskManager -> AcpAgentManager` 主链路还没联调
- `responseStream` 回到 renderer 的链路还没验证
- `go test ./src/...` 仍未收敛
- builtin assistant/resources 路径仍有缺失告警；这不阻塞启动，但会阻塞真实资源加载

## Current Status

### 已确认的事实

- `golang` 目录下执行 `go run ./src` 当前可以完成 standalone 启动，不再因为未注册 standalone runtime 直接退出
- `go run ./src` 启动后：
  - `/` 返回 bootstrap 页面
  - `/healthz` 返回 `{"status":"ok","mode":"standalone-bootstrap"}`
- `golang` 目录下执行以下定向测试当前通过：
  - `go test ./src/process/services/database/drivers`
  - `go test ./src ./src/common/platform ./src/common/adapter ./src/process/utils ./src/process/webserver ./src/process/services/database`
- `golang` 目录下执行 `go test ./src/...` 当前仍失败
- 当前全仓失败已不再卡在 `server.go` 入口，而是主要卡在非主路径包：
  - `process/agent/gemini*` 的 EOF / 重复定义
  - `common/api` 的重复定义 / 类型冲突
  - `process/services/mcpServices*` 的重复定义
  - `process/team*` 的未定义符号
  - `process/channels*` 的类型与表达式错误
  - `process/webserver/routes` 的未使用 import
- standalone 启动阶段数据库现在已经真正可用：
  - `drivers.CreateDriver()` 已能打开 concrete SQLite backend
  - `go run ./src` 启动日志会执行 schema 初始化和 v1-v22 migrations
  - 当前运行时不再报 `sqlite driver initialization failed`
  - `InitStorage` 不再 fallback 到 file-based storage

### 已完成进展

- ✅ `golang/src/server.go`
  - standalone 启动顺序、reset password 模式和 shutdown 骨架已在
  - 已不再在入口报 `wire standalone runtime dependencies for src/server.ts`
- ✅ `golang/src/standaloneRuntime.go`
  - 已新增 concrete standalone runtime 注册方
  - 已把 platform / adapter / storage / webserver / database cleanup 接入启动链路
- ✅ `golang/src/common/platform/register-node.go`
  - `RegisterNodePlatform()` 已被 standalone runtime 真正接入启动链路
- ✅ `golang/src/common/platform/index.go`
  - 已补 `IsElectronRuntime()`，供 standalone 路径判断使用
- ✅ `golang/src/common/adapter/standalone.go`
  - 已完成 concrete dependency registration 接入
  - bridge emitter / broadcaster 已进入启动链路
- ✅ `golang/src/common/adapter/registry.go`
  - broadcaster / bridge emitter 共享注册已被 standalone runtime 复用
- ✅ `golang/src/process/utils/utils.go`
  - `HasElectronAppPath()` / `GetTempPath()` / `GetDataPath()` / `GetConfigPath()` 已改为走 platform/config 实现
  - 不再是 Electron placeholder panic
- ✅ `golang/src/process/utils/initStorage.go`
  - 已接到 `database.GetDatabase()`
  - 启动时数据库失败会降级，不再是 TODO panic
- ✅ `golang/src/process/utils/resetPasswordCLI.go`
  - 已接到 `database.GetDatabase()` / `database.CloseDatabase()` / `auth.HashPassword()`
- ✅ `golang/src/process/utils/initBridgeStandalone.go`
  - 已从“全量初始化 + TODO panic”改为“bootstrap allowlist + skip log”
  - 当前不会因为 bridge TODO 中断启动
- ✅ `golang/src/process/webserver/index.go`
  - 当前可启动 HTTP 服务
  - 保留端口回退
  - 已增加 bootstrap fallback routes：
    - `/`
    - `/healthz`
- ✅ `golang/src/process/services/database/index.go`
  - 已接通 data path 解析
  - 已增加 `drivers.CreateDriver()` 适配层
  - 当前 database 已能在 standalone 下完成 schema + migration 初始化
- ✅ `golang/src/process/services/database/drivers/ModerncSqliteRuntime.go`
  - 已新增 pure-Go SQLite raw runtime
  - 已接到 `BetterSqlite3Driver` 抽象层
  - 已支持 `Prepare` / `Exec` / `Pragma` / `Transaction` / `Close`
- ✅ `golang/src/process/services/database/drivers/ModerncSqliteRuntime_test.go`
  - 已覆盖 roundtrip / pragma / transaction rollback driver 测试
- ✅ 启动最小子集验证
  - targeted go test 通过
  - `go run ./src` 可起服务
  - 根路由和 health check 可访问
  - database schema + migrations 可执行成功

### 当前最关键的主链路缺口

- webserver 目前只有 bootstrap fallback，不是真实 WebUI static / auth / api route glue
- `initBridgeStandalone` 现在只是“跳过未实现 bridge”，还没有把 `conversationBridge` / `acpConversationBridge` 真正接上
- `workerTaskManagerSingleton` 仍没有 conversation repository
- `conversationBridge` 还没验证能拿到 task 并执行 `SendMessage`
- `AcpAgentManager` 到 renderer 的 `responseStream` emit 还没验证
- builtin assistant/resources 路径当前仍有缺失告警，真实资源加载还未收敛
- `process/bridge` 包级联编问题仍在，不能直接作为下一步依赖面
- 全仓 `go test ./src/...` 仍被非主路径包错误拖住

## Files That Must Be Fully Ready

这些文件属于主流程最小闭环的必经链路，必须达到“可运行、可联调”状态。

### 启动与运行时

- `golang/src/server.go`
- `golang/src/standaloneRuntime.go`
- `golang/src/common/platform/register-node.go`
- `golang/src/common/platform/index.go`
- `golang/src/common/adapter/standalone.go`
- `golang/src/common/adapter/registry.go`
- `golang/src/process/utils/initBridgeStandalone.go`
- `golang/src/process/webserver/index.go`

#### 启动与运行时：当前状态

- `golang/src/server.go`
  - ✅ 已能跑完整启动顺序
  - ✅ 不再在入口直接退出

- `golang/src/standaloneRuntime.go`
  - ✅ 已提供 concrete `serverRuntime`
  - ✅ 已完成基础 dependency wiring

- `golang/src/common/platform/register-node.go`
  - ✅ 已接入 standalone 启动链路

- `golang/src/common/adapter/standalone.go`
  - ✅ 已完成 concrete registration 接入
  - ⚠️ 仍未接真实 bridge provider/runtime

- `golang/src/common/adapter/registry.go`
  - ✅ 已在 standalone 链路中生效

- `golang/src/process/utils/initBridgeStandalone.go`
  - ✅ 已不再全量 panic
  - ⚠️ 当前仍是 skip-only bootstrap，不是可用 provider 集合

- `golang/src/process/webserver/index.go`
  - ✅ 已达到“可启动、可探活”
  - ⚠️ 还没达到“可登录、可承载真实 websocket bridge / WebUI routes”

### standalone 路径与数据库

- `golang/src/process/utils/utils.go`
- `golang/src/process/utils/initStorage.go`
- `golang/src/process/services/database/index.go`
- `golang/src/process/services/database/drivers/createDriver.go`
- `golang/src/process/services/database/drivers/ModerncSqliteRuntime.go`

#### standalone 路径与数据库：当前状态

- `golang/src/process/utils/utils.go`
  - ✅ standalone 路径层已跑通

- `golang/src/process/utils/initStorage.go`
  - ✅ 已不会因为数据库 TODO 直接 panic
  - ✅ standalone 下不再 fallback 到 file-based storage

- `golang/src/process/services/database/index.go`
  - ✅ path / driver adapter 已接通
  - ✅ concrete SQLite backend 已接通
  - ✅ schema / migrations 已能在 standalone 启动中执行

- `golang/src/process/services/database/drivers/createDriver.go`
  - ✅ driver 选择入口已被 database 使用
  - ✅ standalone 已显式注册 BetterSqlite3 raw runtime

- `golang/src/process/services/database/drivers/ModerncSqliteRuntime.go`
  - ✅ pure-Go SQLite backend 已可用
  - ✅ pragma / transaction / row decode 基本语义已验证

### WebServer runtime glue

- `golang/src/process/webserver/adapter.go`
- `golang/src/process/webserver/setup.go`
- `golang/src/process/webserver/routes/authRoutes.go`
- `golang/src/process/webserver/routes/apiRoutes.go`
- `golang/src/process/webserver/routes/staticRoutes.go`

#### WebServer runtime glue：当前状态

- `golang/src/process/webserver/index.go`
  - ✅ bootstrap server 可用

- `golang/src/process/webserver/adapter.go`
  - ⚠️ 仍未打通真实 websocket ingress

- `golang/src/process/webserver/setup.go`
  - ⚠️ 中间件接口存在，但还不是完整可运行 glue

- `golang/src/process/webserver/routes/*.go`
  - ⚠️ 真实 auth / api / static routes 还没进入当前启动链路
  - ⚠️ routes 子包仍有编译问题

### WebUI 到对话桥接

- `golang/src/process/bridge/conversationBridge.go`
- `golang/src/process/bridge/acpConversationBridge.go`

### 会话与任务构建

- `golang/src/process/task/WorkerTaskManager.go`
- `golang/src/process/task/workerTaskManagerSingleton.go`
- `golang/src/process/task/AgentFactory.go`

### Claude Code / ACP 执行链路

- `golang/src/process/task/AcpAgentManager.go`
- `golang/src/process/agent/acp/index.go`
- `golang/src/process/agent/acp/AcpConnection.go`
- `golang/src/process/agent/acp/AcpDetector.go`

### 会话数据依赖

- `golang/src/process/services/ConversationServiceImpl.go`
- `golang/src/process/services/database/SqliteConversationRepository.go`
- `golang/src/process/services/database/index.go`

## Not Ready Yet

### 明确 blocker

- `golang/src/process/services/database/drivers/*`
  - ✅ standalone concrete SQLite runtime 已接通
  - ⚠️ 数据库层本身不再是当前第一 blocker
  - ⚠️ 下一步 blocker 已转为 conversation repository / task wiring

- `golang/src/process/webserver/adapter.go`
  - websocket manager 仍没有真实 upgrader / ingress

- `golang/src/process/webserver/routes/*.go`
  - 真实 auth / api / static routes 还没进入当前启动链路
  - routes 子包仍有编译问题

- `golang/src/process/task/workerTaskManagerSingleton.go`
  - `newWorkerTaskManagerSingletonConversationRepository()` 仍返回 TODO

- `golang/src/process/bridge/`
  - 当前主链路依赖如果直接导入 bridge 包，仍会被 `teamBridge` 等包级依赖拖住

- `golang/src/process/task/AcpAgentManager.go`
  - `responseStream` 主链路还未验证贯通
  - message persistence / event bus / renderer emit 仍待确认

- `golang/src/process/resources/*`
  - standalone 启动时仍有 builtin resource 路径缺失告警
  - 当前不阻塞 bootstrap server 和数据库初始化
  - 但会影响真实 assistant rules / skills / office resources 加载

- 全仓编译
  - `go test ./src/...` 仍失败
  - 当前 failures 主要集中在 `common/api`、`process/agent/gemini*`、`process/services/mcpServices*`、`process/team*`、`process/channels*`、`process/webserver/routes`

### 部分就绪，但还不能单独支撑主流程

- `golang/src/process/bridge/conversationBridge.go`
  - ✅ provider 框架已在
  - ⚠️ 还没有被 standalone bootstrap 真正注册并联调

- `golang/src/process/bridge/acpConversationBridge.go`
  - ✅ agent 检测、health check、mode / model provider 已有
  - ⚠️ 还未进入当前 bootstrap runtime

- `golang/src/process/task/WorkerTaskManager.go`
  - ✅ task 生命周期主逻辑基本存在
  - ⚠️ 依赖 singleton repo 真实可用

- `golang/src/process/task/AgentFactory.go`
  - ✅ 工厂结构完整
  - ⚠️ 能否工作仍取决于 conversation repo / manager constructor / build path 完整接线

- `golang/src/process/agent/acp/AcpConnection.go`
  - ✅ ACP CLI 连接、session、prompt 主逻辑已有
  - ⚠️ 还没被 `sendMessage` 主链路实际跑到

- `golang/src/process/agent/acp/AcpDetector.go`
  - ✅ CLI 探测主逻辑已有
  - ⚠️ 依赖 `ProcessConfig`、extension registry、enhanced env 的实际数据面还未联调

## Minimum Implementation Order

按当前状态，下一阶段建议严格按这个顺序推进：

1. 接通 `workerTaskManagerSingleton` 的 conversation repository
2. 让 standalone bootstrap 能安全注册最小 `conversationBridge` / `acpConversationBridge`
3. 收敛 webserver real routes / auth glue / websocket ingress，替换 bootstrap fallback
4. 验证 `conversationBridge.sendMessage` -> `WorkerTaskManager` -> `AcpAgentManager`
5. 验证 `AcpConnection` 能拉起 Claude Code CLI 并创建 session
6. 验证 `responseStream` 能回到 renderer
7. 最后再处理 full repo compile、team、channels、mcp、gemini 等非主路径问题

## Done Criteria

### 已满足

- ✅ Go 工程最小运行子集能编译通过
- ✅ `go run ./src` 不再因为 standalone runtime / bridge TODO 直接 fatal
- ✅ standalone HTTP bootstrap server 能启动
- ✅ 有可用的根路由与 health check
- ✅ 日志中不再出现启动主链路相关的 `wire standalone runtime dependencies` fatal
- ✅ `initBridgeStandalone` 不再因为 TODO panic 中断启动
- ✅ standalone database runtime 已接通
- ✅ 启动时 schema / migrations 会执行成功
- ✅ 日志中不再出现 `sqlite driver initialization failed`
- ✅ `InitStorage` 不再 fallback 到 file-based storage

### 仍未满足

- `acpConversation.sendMessage` 真实可用
- Go 侧能成功构建可工作的 `AcpAgentManager`
- `AcpConnection` 能被主链路实际拉起 Claude Code CLI
- 发送 `hi` 后前端能收到非空回复
- 对话结束后不会因为未实现 provider / event emit 中断
- full repo / full path 编译问题收敛到不阻塞主流程联调

## Suggested Scope Control

这一阶段只聚焦“Claude Code WebUI 主流程打通”，先不要求同时打通：

- Gemini
- Codex
- OpenClaw
- Team
- Channels
- Preview
- Cron
- 完整 MCP 扩展能力

为缩短路径，当前建议继续默认只以 standalone 模式为目标，不先覆盖 Electron 全链路。
