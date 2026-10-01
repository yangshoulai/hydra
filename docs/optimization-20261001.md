# Hydra 优化实施记录

日期：2026-10-01。版本：2.4.0。范围：此前日志/端点调整与本轮用户批准的优化。

## 已实施

| 项目 | 处理 |
|---|---|
| 代理凭据保护 | 上游 HTTP 与通知 HTTP 不自动跟随重定向，通知错误不输出带 Token 的 URL |
| 配置整体应用 | 整批校验、单事务保存、完整快照发布、分类通知合并、连接池一次替换 |
| 服务可用性 | 同步监听、新端口预绑定、启动失败恢复原监听、停止与重启互斥 |
| 分类 Token | 可空分类计数、按协议合并 SSE、原始 usage 有界保存、归一化依据与版本 |
| 用量可靠性 | 每次尝试独立事实、唯一约束、事实与累计值同事务、有界重试、写入失败可见、停机排空 |
| 会话粘滞 | Claude/Codex 原生标识；无标识通用客户端按访问令牌粘滞；令牌隔离、渠道/密钥优先、失败回滚与版本保护、续接归属约束 |
| 请求日志 | 鉴权后 Pending、预处理后补元信息、始终保留脱敏头、完成后更新、文件下载 |
| 日志边界 | 错误正文大小/时间预算、流式采集上限、读取线程退出同步、Pending 删除与清理保护 |
| 仪表盘 | 模型日期折线、类型切换、表格、时区分桶、日志联动、图例选择保留、历史未知提示 |
| 统计与健康 | Pending 排除成功率分母、熔断快照健康度、无样本显示、延迟/首内容/重试统计 |
| 设置体验 | 仅提交改动、大小精度保留、并发编辑检测、差异预览、上一批配置恢复、头档案编辑/复制/预览 |
| 运维入口 | 路由只读诊断、客户端接入示例、存储和清理状态、脱敏导出、数据库备份/下载 |
| 通知 | 同对象五分钟合并，熔断恢复时通知一次 |
| 兼容升级 | 增量新增表/字段、旧列与累计值保留、版本标记、升级前 SQLite 一致性备份 |

## 使用与数据口径

- 会话粘滞升级默认关闭，默认空闲 1800 秒。有原生会话字段时按会话粘滞；Cherry Studio 等无会话字段的通用客户端按访问令牌粘滞。内存容量有限，重启会丢失绑定和响应归属。
- `previous_response_id` 原渠道/Key 不可用或归属未知时返回 409；外部创建的 `conversation` 暂不支持归属，需完整上下文或已知响应续接。
- 分类用量使用 NULL 表达未知。缓存与推理属于相应总量的子项，图表不重复累加。趋势汇总所有上游尝试，包含重试；日志主记录展示最终响应用量。
- 旧日志仅提供旧输入/输出口径。新用量事实独立保留，不随日志删除；当前没有自动清理用量事实，也没有计费逻辑。
- 首内容耗时排除 Hydra 的保活，表示开始转发上游正文，不保证是模型第一枚文本 Token。
- 流式渠道与客户端正文分别限 32 MiB，错误正文限 8 MiB 或更小的配置限制。当前没有整个日志目录硬配额，已有容量监控和按期清理。
- 用量有界重试仍无法替代供应商账单；进程崩溃、存储失败或上游缺失 usage 时可能有计量缺口。

## 验证

已执行：

- 后端 `go build ./...` 通过。
- 后端 `go vet ./...` 通过。
- 前端 `npm run build`（含 vue-tsc）通过；仍有既存 npm 配置、Browserslist 和大包提示。
- 针对 endpoint、upstreamhttp、proxy 的回归和竞态检查通过。
- 使用仅包含字面量 CTE 的 SQLite SELECT 验证时区分桶、重试总量、旧日志回退、P50/P95 与 Pending 排除；没有数据库表或记录变更。
- 工作中较早版本的后端全量现有测试通过，之后以编译、静态检查和针对性竞态检查验收最终变更。

待验证：临时副本中的实际升级、旧数据保留、配置事务/恢复、用量事务幂等及故障注入。已按 AGENTS.md 询问明确授权，尚未收到回复，因此没有执行本轮新增迁移验证。未操作仓库 data/ 或生产数据；没有发送真实通知或调用真实模型。

发布前再次运行后端 `go test ./...`、前端 `npm run build` 和 `git diff --check`，均通过。登录后的浏览器视觉/交互验收尚未完成，不能据编译成功认定完整本地验收通过。

## 文件清单

以下为本次工作区全部待提交文件，包含此前已存在的日志、Gemini 移除和响应探测移除修改。

### 新增

- `backend/internal/api/admin/system_tools.go`
- `backend/internal/endpoint/token_usage_types.go`
- `backend/internal/endpoint/usage_collector.go`
- `backend/internal/endpoint/usage_collector_test.go`
- `backend/internal/migration/upgrade_safety.go`
- `backend/internal/models/setting_revision.go`
- `backend/internal/models/token_usage.go`
- `backend/internal/repository/usage_repo.go`
- `backend/internal/repository/usage_trend_repo.go`
- `backend/internal/service/admin/usage_trend.go`
- `backend/internal/service/proxy/reasoning_effort.go`
- `backend/internal/service/proxy/request_file_logging.go`
- `backend/internal/service/proxy/session_affinity.go`
- `backend/internal/service/proxy/session_affinity_test.go`
- `backend/internal/service/requestlogfile/store.go`
- `backend/internal/service/upstreamhttp/client_test.go`
- `docs/optimization-20261001.md`
- `frontend/src/components/GatewayPerformance.vue`
- `frontend/src/components/ModelUsageChart.vue`
- `frontend/src/components/SystemTools.vue`
- `frontend/src/components/TokenUsageDetails.vue`

### 修改

- `README.md`
- `backend/internal/api/admin/channel_models.go`
- `backend/internal/api/admin/dashboard.go`
- `backend/internal/api/admin/model_sync.go`
- `backend/internal/api/admin/request_logs.go`
- `backend/internal/api/admin/router.go`
- `backend/internal/api/admin/settings.go`
- `backend/internal/api/proxy/models.go`
- `backend/internal/api/proxy/router.go`
- `backend/internal/endpoint/endpoints.go`
- `backend/internal/endpoint/response_validation_test.go`
- `backend/internal/endpoint/token_usage.go`
- `backend/internal/endpoint/types.go`
- `backend/internal/middleware/auth.go`
- `backend/internal/middleware/trace.go`
- `backend/internal/migration/migration.go`
- `backend/internal/models/request_log.go`
- `backend/internal/models/system_setting.go`
- `backend/internal/repository/channel_model_config_repo.go`
- `backend/internal/repository/request_log_repo.go`
- `backend/internal/repository/system_setting_repo.go`
- `backend/internal/runtime/app.go`
- `backend/internal/runtime/app_manager.go`
- `backend/internal/service/admin/dashboard_service.go`
- `backend/internal/service/admin/success_rate_calculator.go`
- `backend/internal/service/circuit/channel_key_breaker.go`
- `backend/internal/service/circuit/channel_model_config_breaker.go`
- `backend/internal/service/circuit/circuit_manager.go`
- `backend/internal/service/circuit/probe_handler.go`
- `backend/internal/service/config/initializer.go`
- `backend/internal/service/config/setting_service.go`
- `backend/internal/service/logger/slog.go`
- `backend/internal/service/logger/url_log_test.go`
- `backend/internal/service/notification/service.go`
- `backend/internal/service/proxy/body_helper.go`
- `backend/internal/service/proxy/errors.go`
- `backend/internal/service/proxy/failure_classifier_test.go`
- `backend/internal/service/proxy/load_balancer.go`
- `backend/internal/service/proxy/non_stream_keepalive.go`
- `backend/internal/service/proxy/proxy_attempt.go`
- `backend/internal/service/proxy/proxy_helpers.go`
- `backend/internal/service/proxy/proxy_logging.go`
- `backend/internal/service/proxy/proxy_service.go`
- `backend/internal/service/proxy/request_builder.go`
- `backend/internal/service/proxy/request_log_recorder.go`
- `backend/internal/service/proxy/response_forwarder.go`
- `backend/internal/service/proxy/response_forwarder_test.go`
- `backend/internal/service/proxy/retry_coordinator.go`
- `backend/internal/service/proxy/token_usage_recorder.go`
- `backend/internal/service/scheduler/cron.go`
- `backend/internal/service/upstreamhttp/client.go`
- `frontend/src/components/BodySection.vue`
- `frontend/src/components/RequestLogDetailDrawer.vue`
- `frontend/src/pages/Dashboard.vue`
- `frontend/src/pages/RequestLogs.vue`
- `frontend/src/pages/Settings.vue`
- `frontend/src/services/dashboardService.ts`
- `frontend/src/services/requestLogService.ts`
- `frontend/src/services/settingsService.ts`

### 删除

- `backend/internal/endpoint/google_gemini.go`
- `backend/internal/endpoint/google_gemini_test.go`
- `backend/internal/service/proxy/response_sniffer.go`
- `backend/internal/service/proxy/response_sniffer_rules.go`
- `backend/internal/service/proxy/response_sniffer_test.go`
