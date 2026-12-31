# Hydra 项目指南

面向 AI 代理的项目上下文与约定。

## 项目概述

Hydra 是一个 AI 网关管理平台，结构：
- `backend/` — Go 后端（API / 代理 / 中间件 / 服务 / 数据迁移）
- `frontend/` — Vue 3 + TypeScript + Naive UI 管理控制台
- `deployments/` — 部署脚本
- `data/` — 本地数据

## 前端 UI 约定（frontend/）

UI 框架为 **Naive UI 2.43+**，整体风格黑白极简。下面是几条在本项目里被反复验证过、必须遵守的规则：

### 表单

- **所有表单只用 `placeholder` 进行输入提示**，不在 label 下放描述文字或 tooltip。
  - 原因：Naive UI 的 `n-form-item-feedback-wrapper` 会在校验触发时出现并抢占 14px 高度，引发整页"抖动"。
  - 实现：已在 `src/style.css` 全局隐藏 `feedback-wrapper`（`display: none !important`）。校验失败的反馈通过 toast（`message.error` / `feedback.message?.error`）而非行内文字。
  - **不要**在单个组件里把 feedback-wrapper 恢复显示。
- 额外的字段说明需要显示时，使用 `.form-hint` class（定义在全局 `style.css`）放在输入控件之下作为静态说明。

### 布局

- 页面容器：`div.app-page`（已在 style.css 定义，列布局 + 12px gap）。
- 卡片：`section.panel-card` + `header.panel-card__header` + `div.panel-card__body`。
- 列表页统一结构：
  - 顶部 `metric-grid`（可选，4 列 KPI）
  - `panel-card > panel-card__header` 里放 `table-toolbar`：左侧 `table-toolbar__filters`（筛选控件 + 查询/重置），右侧 `table-toolbar__actions`（主操作按钮）
  - `panel-card__body` 里放 `n-data-table` + 分页
- 不要把 "新建 xxx" 按钮放在独立的顶部工具栏——全部融合到表格头工具栏右侧。
- 表格头不再放 "xx列表" 标题；筛选控件直接放进 `table-toolbar__filters`，不要再用 body 里的 `table-inline-search` 框。
- `table-toolbar__filters` 为 `flex: 1 1 0`：筛选项多时在自身区域内换行，主操作始终停在右上角。
- 分页容器统一用 `div.table-pagination`，不要写行内 style。
- 路由标题由 `DefaultLayout.vue` 的 `app-header` 统一渲染，页面内不再重复展示标题/副标题。
- 顶栏固定，只有内容区滚动；页面内不要再建整页级滚动容器。
- `n-grid` 使用 `s:` / `m:` 等断点写法时必须加 `item-responsive` 与 `responsive="screen"`，否则子项断点不生效。

### 按钮

- 主题为黑白单色：`info` / `warning` 在主题里是近黑色，**不要**用 `type="info"` / `type="warning"` 做按钮（会变成第二个"主按钮"）。
- 每个工具栏只有一个实心主按钮（`type="primary"`）；筛选区的「查询」用 `type="primary" secondary`，「重置」用 `quaternary`。
- 次要操作用默认按钮或 `secondary`；破坏性操作用 `type="error"`（主题里唯一保留的克制红色，`quaternary`/`secondary` 变体）。
- 弹窗按钮不使用 `size="large"` / `strong`。

### 侧边栏（DefaultLayout.vue）

- 折叠态宽度固定 64px，logo 区居中，菜单项居中。
- 折叠切换时：
  - 使用 `v-show` 而非 `v-if` 展示 brand meta，避免宽度抖动。
  - `app-brand--collapsed` 类统一 padding/gap，避免 logo 横向跳动。
  - 深度覆盖 `.n-menu-item-content--collapsed`：`justify-content: center`，图标 `position: static`，让图标真正居中。
- 不使用绝对定位的侧边栏页脚（会随内容变化抖动）。

### 弹窗 / 抽屉

- **新建/编辑类 Drawer 默认允许点击遮罩关闭**（`:mask-closable="true"`）。破坏性确认才用 `false`。
- 弹窗里避免使用 `n-alert` 堆叠说明文字，能放在按钮边、label 边或表单后 hint 即可。
- Token 管理等"可选多模型"的下拉选择：下拉框占满宽度，"不配置时默认不限制模型"这种提示放在下拉框 **下面**，用 `.form-hint` class。

### 表格列宽

- ID 70px，状态 86~90px，时间列 160~170px。
- 名称/主字段用 `minWidth`，其它列用定宽，保证视觉节奏一致。
- 名称旁带标签的单元格：名称可收缩并省略（`min-width: 0` + `title`），标签 `flex-shrink: 0`，不要用不换行的 `NSpace`，否则会溢出到相邻列；表格至少一列设置 `ellipsis` 以启用固定布局。
- 操作列（含「测试」「下载」「查看日志」等行内操作所在列）一律 fixed:'right'，弹窗 / 抽屉内的表格同样适用，并设置 `scroll-x`（等于各列宽之和，不要更大，以免出现多余的横向滚动）；宽度 140~170px，操作按钮用 `class="table-action-btn"` + `NTooltip` 圆形图标。
- 每个 `n-data-table` 都要用 `<template #empty><TableEmpty :text="..." /></template>`（`components/TableEmpty.vue`）说明「为什么为空 / 下一步做什么」，加载中显示「加载中...」。Naive UI 的 `n-data-table` 没有 `locale` 属性，写 `locale.emptyText` 不生效。
- 行内圆形图标按钮统一用 `utils/tableActions.ts` 的 `renderActionIcon`。时间、耗时、字节统一用 `utils/format.ts`；下载统一用 `services/download.ts`。
- **表格空值直接留空**：render 返回 `''`，不要用 `—`、`-`、「未设置 / 未上报」等占位符。复合单元格只展示已知部分（如只有输入价时显示「输入 $1.2」）。后端日志摘要里的 `-` 占位符不得入库；历史数据中的 `-` 在展示层视同为空。

### 组件拆分

- 大页面按功能块拆分：令牌相关放 `components/token/`，设置页子块放 `components/settings/`，可复用的纯函数放 `src/utils/` 并配 `__tests__` 单测。
- 渠道的新建与编辑只有一个入口 `components/channel/ChannelWorkbench.vue`（连接与密钥 / 模型 / 高级）：选择上游模型、批量测试、路由参数都在其中完成，不要再为渠道模型另建页面或弹窗。
- 新增渠道模型时只自动匹配已有统一模型（忽略大小写与厂商前缀），匹配不到则留空并在保存时要求选择；新建统一模型必须由用户明确操作（输入新名称或「按上游名称新建」），不要默认用上游模型名建档。
- 令牌的新建与编辑共用 `components/token/TokenEditorDrawer.vue`。
- 请求日志：筛选条件的定义与 URL 同步在 `utils/requestLogFilters.ts`，状态 / 失败标签与转换判断在 `utils/requestLog.ts`，列表与详情共用；路由过程展示在 `components/request-logs/`（`logs` 目录名会被 `.gitignore` 与 `.dockerignore` 忽略，不要使用）。
- 系统设置：`utils/settings.ts` 是字段定义（标题、单位、范围、说明）的唯一来源，新增设置改这里，不要在页面里手写表单项。
- 列表页通过 `composables/useRouteSearch` 支持 `?q=关键字`（预填名称筛选）与 `?open=<id>`（打开编辑器），⌘K 全局搜索（`CommandPalette.vue`）依赖这一约定，新增列表页时一并接入。

### 前端工具链

- 包管理器为 pnpm（`pnpm-lock.yaml` 为准）。
- `pnpm lint`（ESLint 9 flat config + vue/ts 推荐规则）、`pnpm test`（Vitest，`src/**/*.test.ts`）、`pnpm build`（含 vue-tsc 类型检查）。

## 后端（backend/）

使用 Go + Gin（底层由标准 `net/http` Server 承载），结构：
- `api/` — 路由处理器
- `middleware/` — 鉴权等中间件
- `service/proxy/` — 代理核心
- `service/modelcatalog/` — 公开模型库同步（models.dev）
- `service/modeltest/` — 渠道模型可用性测试（请求构造、上游调用、响应预览解析）；`api/admin` 的 handler 只做参数绑定与错误码映射，业务逻辑不要再写回 handler
- 批量写操作（如渠道模型「应用同步结果」`modelsync.ApplyChanges`）必须先整体校验、再在单个事务内写入（删除 → 更新 → 新增），并校验每条记录属于当前渠道；熔断器等内存状态只在事务提交后清理
- `migration/` — 数据迁移
- `models/` — GORM 模型
- `service/convert/` — 协议转换（Anthropic Messages ⇄ OpenAI Chat，含流式）
- `service/bodyrules/` — 渠道请求体规则（代理与模型测试共用）
- `endpoint/` — 端点定义、用量采集、按客户端协议输出错误（`client_error.go`）、上游地址拼接（`url.go` 的 `JoinURL`：地址已带版本段时不重复追加 `/v1`）
- `service/quota/` — 令牌预算 / RPM / TPM / 并发（内存滑动窗口）
- `service/balance/` — 渠道密钥余额查询
- `service/metrics/` — Prometheus 文本指标（无第三方依赖）

### 模型与模型库

- 已不再有"厂商管理"：`providers` 表与 `models.provider_id` 列仅为回滚保留，代码不再读写。厂商用 `models.vendor`（小写标识，如 `openai`、`zhipuai`），图标取 `https://models.dev/logos/<vendor>.svg`。
- `model_catalog` 表是 models.dev 的本地缓存，按 `canonical_model_id`（如 `anthropic/claude-opus-4-5`）去重；同一模型优先采用厂商自身数据，其次 OpenRouter 等聚合源。只来自转售平台、无规范 ID 的条目不收录。
- 同步：启动 15 秒后与每小时第 7 分检查一次，开启自动同步且超过间隔（固定 24 小时）才拉取；也可在模型管理页手动同步。设置键 `model_catalog_*`。解析结果少于 50 条时拒绝覆盖。
- 统一模型 `auto_sync=true` 时，同步会用模型库数据覆盖能力/模态/上下文/价格；未关联时按名称精确匹配（多厂商重名时用 vendor 消歧，仍不唯一则不关联）。关闭 `auto_sync` 即可手动维护元数据。
- 统一模型改名会在同一事务里级联更新 `channel_model_configs.model` 与令牌 `allowed_models`，并清空令牌缓存——新增按模型名引用的地方时也要纳入级联。
- 价格单位统一为「美元 / 百万 Token」，`nil` 表示未知。

### 对外模型列表与费用

- `/v1/models` 与管理后台的「可调用」「可路由」统一由 `service/availability` 计算，判定必须与代理路由（`ChannelRepository.FindByModel` + `LoadBalancer.collectCandidates`）保持一致：渠道与渠道模型配置启用、至少一个端点类型、存在启用的密钥、配置与密钥均未熔断；再按访问令牌白名单过滤（权限信息缺失时不返回模型）。修改路由条件时必须同步修改 `ModelRepository.ListServableRoutes`。
- 费用由 `service/pricing` 在写入时按当时的模型价格估算并快照到 `request_usage_records.cost_usd`（每次尝试，含重试）、`request_logs.cost_usd`（最终响应）、`request_log_attempts.cost_usd`，并累加到 `access_tokens.cost_usd`。输入/输出用量不完整或价格未知时为 NULL，不要当 0 处理；历史记录不回填。
- 计费口径：输入总量含缓存读写，非缓存输入 × 输入价 + 缓存读 × 缓存读价 + 缓存写 × 缓存写价（缺省按输入价）+ 输出（含推理）× 输出价。模型价格变化后需调用 `pricing.Book.Invalidate()`（模型服务与模型库同步已接入）。

### 路由、熔断与稳定性

- 没有密钥分组：渠道的所有启用密钥服务该渠道的全部模型。需要不同密钥对应不同模型时建多个渠道。旧列 `channel_keys.channel_key_group`、`channel_model_configs.key_groups` 仅为回滚保留，代码不再读写；迁移 `20261226_drop_key_groups` 会拆分混用分组的渠道。
- 每次选路产生 `models.RouteTrace`（候选、所选优先级层、未选原因）并写入请求日志；新增过滤条件时必须同时给出原因，否则详情页无法解释。
- 最终失败的状态码：未知模型 / 端点 404，无可用路由 503，上游 400/413/422 原样透传，429 带 `Retry-After`，其余 502。返回给客户端的错误用 `endpoint` 的协议格式与英文文案，内部错误与日志用中文。
- 上游返回 200 但内容为空、是错误正文、是 HTML，或流的首个事件即错误，都视为失败并重试；已向客户端输出后不能再重试，只能输出错误事件。
- 渠道模型配置有 `priority`（-100..100，越大越优先）：只在最高优先级的可用候选里按权重分配，整层不可用才降级。非严格会话粘滞仅在最高层内生效。路由诊断（系统设置）会标出生效层。
- `protocol_map`（客户端端点 → 上游端点）启用协议转换：请求体在 `request_builder` 中转换、路径切换为上游端点路径，响应 / SSE 在用量采集之后再转换回客户端协议。可用组合由 `convert.Supported` 定义并经 `GET /admin/api/endpoints/conversions` 暴露，保存时用 `convert.SanitizeProtocolMap` 校验。不支持与 Responses 互转。修改转换逻辑后必须跑 `convert_semantics_test.go` 与 `runtime/gateway_behavior_test.go`，工具调用、思考、用量、流中断都要覆盖。模型测试（`modeltest`）走同一套转换，`upstream_type` 表示实际请求的上游端点。
- 渠道 `body_rules` 在协议转换后作用于上游 JSON 请求体（set / default / delete / max / min），`model` 字段受保护；数字用 `UseNumber` 解析以免精度丢失。
- 413 / 422 与 400 一样视为软失败：会换渠道重试，但不计入熔断。
- 上游 429/503 的 `Retry-After`（及 `x-ratelimit-reset-*`、`anthropic-ratelimit-*-reset`）会让对应密钥进入限流冷却（`BlockKeyUntil`，1 秒 ~ 1 小时），期间不参与路由、不消耗失败计数。
- 熔断状态每次转换写入 `circuit_events`（冷却、停用、限流、恢复、手动清除），随请求日志保留期清理；仪表盘有事件时间线。
- 关停时先进入 draining：`/ready` 返回 503，等待在途请求结束后再关闭。
- SQLite DSN 使用 `_txlock=immediate`，避免 WAL 下「先读后写」的事务在并发写入时立即报 database is locked；不要移除。

### 令牌配额

- `access_tokens` 的 `budget_usd`/`budget_period`（total/monthly/daily）、`rpm_limit`、`tpm_limit`、`max_concurrency`，0 / NULL 表示不限制。由 `middleware.QuotaGuard` 在限流之后检查，超限返回 OpenAI 风格 429（`rate_limit_exceeded` / `insufficient_quota` / `concurrency_limit_exceeded`）。
- 预算按写入时估算的费用累计（价格未知的请求不计），用量在每次尝试结束时 `quota.AddUsage`。修改令牌配额后调用 `quota.Manager.Invalidate`。
- 令牌修改只有 `PATCH /admin/api/tokens/:id`（名称、状态、过期时间、模型、配额均可选）。`AccessTokenRepository.Update` 只写可编辑列，不要改回整行 `Save`，否则会覆盖并发累加的用量与费用。时间一律用 RFC3339。

### 系统设置与后台安全

- 设置键必须在 `models/system_setting.go` 定义并在 `service/config/setting_service.go` 校验，未知键返回 400；废弃的键加入 `service/config/initializer.go` 的 `obsoleteSettingKeys`。优先使用合理的固定值，只有用户确实需要调整时才增加设置项。JWT 密钥不返回前端。
- 登录限制在 `service/admin/login_guard.go`（同一 IP 15 分钟内失败 10 次）。`SetTrustedProxies` 只信任回环与内网地址，不要放宽，否则来源 IP 可伪造。
- 修改密码会更新 `admin_users.password_changed_at`，此前签发的刷新令牌全部失效。

### 诊断与运维

- 调试模式下保存原始客户端请求体（`<trace>_request.body.log`），请求详情可「重放」到任意渠道模型（不经熔断 / 负载均衡、不写日志）。
- 失败统计不含客户端取消与中断（`cancelled` / `interrupted` 单独筛选）。最终成功的请求不带失败字段，失败细节只保留在各次尝试上。
- 请求日志支持按状态、是否转换、失败类型 / 范围、状态码、首字延迟等筛选与排序，`GET /request-logs/export` 导出 CSV（最多 5 万行）。
- `/metrics` 由设置 `metrics_enabled` 控制（默认关闭，返回 404），`metrics_token` 非空时要求 Bearer 鉴权。
- 通知渠道为 telegram 或 webhook（generic / feishu / wecom / dingtalk，可签名）；新增通知事件需同时加到 `models.SupportedNotificationEvents` 与设置页事件列表。需要去重的事件用 `Event.DedupKey` + `DedupWindow`。
- 配置包（`/system/config-bundle`）导入在单事务内按名称合并、已存在则跳过；渠道克隆不复制密钥且默认停用。

## 本地开发

```bash
# 前端
cd frontend
pnpm install
pnpm dev
pnpm lint
pnpm test
pnpm build   # 会先跑 vue-tsc 类型检查

# 后端
cd backend
go run ./cmd/...
```

## 修改 UI 时的自查清单

1. 有没有在 `n-form-item` 下放 `<p>` 或 `<n-alert>` 类的说明文字？如果有，改成 placeholder 或 `.form-hint`。
2. 表格页是否使用统一的 `table-toolbar` 结构？
3. 新建/编辑按钮是否放在表格头工具栏右侧？是否只有一个实心主按钮、没有 info/warning 按钮？
4. 折叠菜单栏在切换时是否有宽度抖动？
5. 新建类弹窗/抽屉是否允许点击遮罩关闭？
6. 表格是否设置了空态文案？表格操作图标是否避免了 `info` / `warning` 类型？
