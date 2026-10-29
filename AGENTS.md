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
- 操作列 fixed:'right'，宽度 140~170px，操作按钮用 `class="table-action-btn"` + `NTooltip` 圆形图标。
- **表格空值直接留空**：render 返回 `''`，不要用 `—`、`-`、「未设置 / 未上报」等占位符。复合单元格只展示已知部分（如只有输入价时显示「输入 $1.2」）。后端日志摘要里的 `-` 占位符不得入库；历史数据中的 `-` 在展示层视同为空。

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

### 模型与模型库

- 已不再有"厂商管理"：`providers` 表与 `models.provider_id` 列仅为回滚保留，代码不再读写。厂商用 `models.vendor`（小写标识，如 `openai`、`zhipuai`），图标取 `https://models.dev/logos/<vendor>.svg`。
- `model_catalog` 表是 models.dev 的本地缓存，按 `canonical_model_id`（如 `anthropic/claude-opus-4-5`）去重；同一模型优先采用厂商自身数据，其次 OpenRouter 等聚合源。只来自转售平台、无规范 ID 的条目不收录。
- 同步：启动 15 秒后与每小时第 7 分检查一次，开启自动同步且超过间隔（默认 24 小时）才拉取；也可在模型管理页手动同步。设置键 `model_catalog_*`。解析结果少于 50 条时拒绝覆盖。
- 统一模型 `auto_sync=true` 时，同步会用模型库数据覆盖能力/模态/上下文/价格；未关联时按名称精确匹配（多厂商重名时用 vendor 消歧，仍不唯一则不关联）。关闭 `auto_sync` 即可手动维护元数据。
- 统一模型改名会在同一事务里级联更新 `channel_model_configs.model` 与令牌 `allowed_models`，并清空令牌缓存——新增按模型名引用的地方时也要纳入级联。
- 价格单位统一为「美元 / 百万 Token」，`nil` 表示未知。

### 对外模型列表与费用

- `/v1/models` 与管理后台的「可调用」「可路由」统一由 `service/availability` 计算，判定必须与代理路由（`ChannelRepository.FindByModel` + `ChannelSelector`）保持一致：渠道与渠道模型配置启用、至少一个端点类型、存在启用且分组匹配的密钥、配置与密钥均未熔断；再按访问令牌白名单过滤（权限信息缺失时不返回模型）。修改路由条件时必须同步修改 `ModelRepository.ListServableRoutes`。
- 费用由 `service/pricing` 在写入时按当时的模型价格估算并快照到 `request_usage_records.cost_usd`（每次尝试，含重试）、`request_logs.cost_usd`（最终响应）、`request_log_attempts.cost_usd`，并累加到 `access_tokens.cost_usd`。输入/输出用量不完整或价格未知时为 NULL，不要当 0 处理；历史记录不回填。
- 计费口径：输入总量含缓存读写，非缓存输入 × 输入价 + 缓存读 × 缓存读价 + 缓存写 × 缓存写价（缺省按输入价）+ 输出（含推理）× 输出价。模型价格变化后需调用 `pricing.Book.Invalidate()`（模型服务与模型库同步已接入）。

## 本地开发

```bash
# 前端
cd frontend
npm install
npm run dev
npm run build   # 会先跑 vue-tsc 类型检查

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
