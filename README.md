# Hydra - 个人 AI 渠道中转站

Hydra 是一个面向个人使用的 AI 渠道中转网关，提供统一模型管理、渠道路由、密钥分组、熔断恢复与可视化管理后台。

## 功能特性

- **统一模型视图**：把多个上游渠道的不同模型名归并为同一个对外模型，客户端只关心统一模型名
- **多渠道负载均衡**：按优先级与健康状态挑选渠道与密钥，失败自动切换
- **密钥级熔断**：对密钥与模型配置分别做软/硬故障归因，冷却后自动恢复
- **响应处理**：空流式响应可触发重试并归因
- **管理后台**：渠道、密钥、模型、访问令牌、仪表盘全部在 Web UI 管理
- **SQLite 持久化**：单文件部署，零外部依赖
- **系统设置热更新**：日志、代理等类别即时生效；涉及监听端口的设置触发 AppManager 优雅重启
- **模型测试**：一键测试模型可用性，自动覆盖流式与非流式两种模式
- **结构化日志**：slog + lumberjack 滚动，便于聚合分析

## 界面预览

| 仪表盘 | 渠道管理 |
|---|---|
| ![仪表盘](screenshots/仪表盘.png) | ![渠道管理](screenshots/渠道管理.png) |

| 系统配置 | 请求日志 |
|---|---|
| ![系统配置](screenshots/系统配置.png) | ![请求日志](screenshots/请求日志.png) |

## 快速开始

### 本地运行

```bash
cd backend
go run ./cmd/hydra --data-dir ../data
```

启动后：

- 管理后台: <http://localhost:8080>
- 代理入口: <http://localhost:8080/v1>
- 默认管理员: `hydra / 123456`

### 前端开发

```bash
cd frontend
pnpm install
pnpm run dev
```

### 一键构建

```bash
# 修改版本号（前后端构建都会读取它）
vim VERSION

make build
make run
```

## Docker 运行

```bash
docker buildx build --platform linux/amd64 --load \
  --build-arg VERSION=$(cat VERSION) \
  -t hydra:local \
  -f deployments/Dockerfile .

docker run -d --name hydra \
  -p 8080:8080 \
  -v "$(pwd)/data:/app/data" \
  hydra:local
```

也可以直接使用：

```bash
make docker-build
```

如果要构建 `linux/arm64`：

```bash
make docker-build DOCKER_PLATFORM=linux/arm64
```

如果要构建多架构并推送到仓库：

```bash
make docker-build DOCKER_PLATFORM=linux/amd64,linux/arm64 DOCKER_OUTPUT=--push
```

容器内的数据目录固定为 `/app/data`，挂载宿主机目录即可持久化。

## 数据目录

所有运行时数据都落在 `--data-dir` 指向的目录中。未指定时默认使用可执行文件同级的 `data/`。

```
<data-dir>/
├── hydra.db           # SQLite 数据库
├── backups/           # 升级前和手动创建的一致性数据库备份
└── logs/
    ├── hydra.log      # 滚动日志文件
    └── requests/      # 调试模式下按 Trace ID 和尝试序号保存调用报文
```

目录不存在会在启动时自动创建。可以用 `--data-dir /opt/hydra` 指向任意位置。

## 系统设置

所有可配置项保存在数据库的 `system_settings` 表：

- 首次启动写入默认值
- 在管理后台「系统设置」页修改并保存
- 日志、代理等类别的设置即时生效
- 涉及监听端口等基础项的设置会触发 AppManager 优雅重启，期间允许短暂中断

## 日志

- **控制台**：结构化 slog 输出
- **文件**：`<data-dir>/logs/hydra.log`，通过 lumberjack 轮转（大小、保留天数、压缩等策略在系统设置中配置）
- **请求记录**：鉴权后创建 Pending 记录；请求与响应头始终保存在 SQLite 中。
- **调用报文**：启用 `log_debug_enabled` 后，正文写入 `<data-dir>/logs/requests/<trace_id>_<尝试序号>.log`，可从请求详情下载。文件与请求记录按「日志保留天数」清理。
- 启用 `log_debug_enabled` 后，运行日志级别也会切换为 debug。

升级现有部署前请准备可恢复的备份。已有数据库首次升级到 `20261001_usage_v1` 时，会在 `backups/` 生成包含 WAL 内容的一致性快照；备份失败会阻止升级。请为备份和增量迁移预留磁盘空间。启动时会增量增加请求状态和思考程度字段；历史请求正文仍可在数据库中查看，直至按保留期限清理。混合协议的渠道模型配置会移除 Gemini 协议关联，仅配置 Gemini 协议的条目会停用并保留原配置内容，需改选受支持协议后才能重新启用。已废弃的响应嗅探设置会在启动时清理。

## 核心端点

| 端点 | 协议 |
|---|---|
| `POST /v1/chat/completions` | OpenAI Chat Completions |
| `POST /v1/responses` | OpenAI Responses |
| `POST /v1/messages` | Anthropic Messages |
| `GET /v1/models` | 模型列表 |

## 开发命令

```bash
# 后端测试
cd backend && go test ./...

# 前端构建
cd frontend && pnpm run build
```

## 会话粘滞

系统设置提供 `proxy_session_affinity_enabled`（升级默认关闭）与 `proxy_session_affinity_ttl`（默认 1800 秒）。自动识别 Claude Code 的 `x-claude-code-session-id`、Codex 的 `session-id` / `thread-id`，确认 Codex 客户端后才使用 `prompt_cache_key` 回退。对于 Cherry Studio 等未发送会话标识的通用客户端，改用访问令牌级粘滞：同一访问令牌在 TTL 内复用渠道和密钥，不同访问令牌不会共享绑定。无需客户端添加自定义头。

同一访问令牌下的会话优先复用原渠道与密钥；密钥不可用时优先同渠道的其他兼容密钥，再按正常权重路由。每次仍检查模型、端点、分组、权限和熔断。选路失败会按版本回滚临时绑定，迟到结果不会覆盖较新的绑定。没有会话标识的请求沿用普通路由。

`previous_response_id` 涉及上游保存的状态，必须复用原渠道和密钥；未知、过期或原路由不可用时返回 409，并提示重新发送完整上下文。归属映射为有界内存缓存，服务重启后消失。当前不支持外部创建的 Responses `conversation` 归属，会明确拒绝该续接方式。粘滞不能保证供应商缓存命中。

## Token 用量和仪表盘

- 保留 `prompt_tokens` / `completion_tokens` 旧字段和累计值；增加带版本的分类用量，区分输入、输出、缓存读取、缓存写入及期限、推理与已报告的多模态细项。
- 可空字段区分“未上报”和真实 0；旧日志缺失的分类信息不回填 0。OpenAI 缓存属于输入子项、推理属于输出子项；Anthropic 普通输入与缓存读写按协议归一化，避免重复加总。
- 新增独立 `request_usage_records` 表，按 `trace_id + attempt_num` 唯一保存每次尝试的已报告消耗，包括失败/取消尝试。事实与派生累计值在同一事务提交，重复提交不会重复累计。
- 用量事实不随请求日志删除或过期清理；当前不自动过期，存储页面可查看数据库大小。尚未增加价格、扣费或账单功能，缺失的上游用量和进程崩溃仍可能造成计量缺口。
- 仪表盘模型折线图默认最近 7 个自然日，受日志保留天数约束，最多 30 天；按浏览器时区显示，排除已知零使用模型。可切换输入、输出、缓存及推理维度，查看数据表，点击数据点筛选当天日志。渠道用量合计包含重试尝试。
- Pending 单独展示，不计入已结束请求成功率分母；延迟统计提供最近 24 小时的 P50/P95、首内容耗时与重试恢复率。首内容指开始向客户端转发上游正文，排除网关保活，不等同模型首个文本 Token。

## 配置应用与运维

批量设置经整批校验后单事务保存，发布完整配置快照，每个分类通知一次。页面只提交改动项，并检查是否被其他页面修改；确认前可查看差异。服务端返回应用状态，监听端口变更会先预绑定，失败保留原入口。可恢复上一批保存前的配置。

系统设置的“运行与存储”提供日志与数据库容量、清理任务状态、写入失败计数、脱敏配置导出、数据库一致性备份及下载。“路由诊断”只检查现有配置、令牌权限和熔断，不发起模型调用或消耗探测名额。接入示例包含 Models、Responses、Messages。

备份含渠道密钥、访问令牌和配置，请妥善保管。恢复流程：停止服务 → 保留当前数据库及配套 WAL/SHM 文件 → 使用备份替换数据库 → 移开旧 WAL/SHM → 使用对应版本启动并核对数据。不要将备份与仍在运行的数据库直接混用。

调用日志包含客户端/渠道的请求与响应头（凭据脱敏）及调试正文。流式渠道与客户端正文各采集最多 32 MiB，错误正文最多 8 MiB 或配置的更小限制，并有 5 秒采集预算；达到上限会标注截断，正常流式转发继续。调用文件按请求日志保留期清理，进行中的请求及其临时文件不会参与清理。当前没有整个日志目录的硬容量配额，可通过存储状态监控并调整保留期。

详细实施与验收范围见 [本轮优化记录](docs/optimization-20261001.md)。
