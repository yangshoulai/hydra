<template>
  <div class="app-page settings-page">
    <n-alert v-if="loadError" type="error" :bordered="false">
      <n-space align="center" justify="space-between" style="width: 100%">
        <span>{{ loadError }}</span>
        <n-button text type="error" @click="loadSettings">重试</n-button>
      </n-space>
    </n-alert>

    <section v-if="isLoading" class="panel-card">
      <div class="panel-card__body">
        <n-skeleton text :repeat="8" />
      </div>
    </section>

    <template v-else>
      <div class="form-hint">配置状态：{{ applicationText }}<span v-if="application.listen_address"> · 当前监听 {{ application.listen_address }}</span><span v-if="application.error"> · {{ application.error }}</span></div>
      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">服务与网络</h3>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">
                服务端口
                <n-tag size="tiny" type="warning" :bordered="false">保存后自动重启</n-tag>
              </div>
              <div class="setting-row__desc">保存后服务将自动重启，存在约 1 秒不可用。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.server_port" :min="1" :max="65535" style="width: 100%" placeholder="1-65535" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">
                读取超时（秒）
                <n-tag size="tiny" type="warning" :bordered="false">保存后自动重启</n-tag>
              </div>
              <div class="setting-row__desc">保存后服务将自动重启，存在约 1 秒不可用。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.server_read_timeout" :min="1" :max="600" style="width: 100%" placeholder="1-600" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">
                写出超时（秒）
                <n-tag size="tiny" type="warning" :bordered="false">保存后自动重启</n-tag>
              </div>
              <div class="setting-row__desc">保存后服务将自动重启，存在约 1 秒不可用。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.server_write_timeout" :min="0" :max="600" style="width: 100%" placeholder="0-600" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">单次上游调用超时（秒）</div>
              <div class="setting-row__desc">限制单次上游 HTTP 调用的总时长，0 表示不限制；流式请求建议保持 0。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_request_timeout" :min="0" :max="300" style="width: 100%" placeholder="0-300" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">请求总预算（秒）</div>
              <div class="setting-row__desc">限制一次代理请求包含所有重试在内的总耗时，0 表示不限制；流式请求建议保持 0。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_total_timeout" :min="0" :max="3600" style="width: 100%" placeholder="0-3600" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">上游响应头超时（秒）</div>
              <div class="setting-row__desc">仅限制上游接受请求后迟迟未开始响应的等待时间；不限制正常持续输出的流，0 表示不限制。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_upstream_header_timeout" :min="0" :max="3600" style="width: 100%" placeholder="0-3600" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">流式上游空闲超时（秒）</div>
              <div class="setting-row__desc">流开始前或过程中持续未收到上游任何数据时终止；正常持续输出的长流不受限制，0 表示不限制。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_stream_idle_timeout" :min="0" :max="3600" style="width: 100%" placeholder="0-3600" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">流式保活间隔（秒）</div>
              <div class="setting-row__desc">0 表示禁用；大于 0 时仅对流式响应生效，间隔内未收到渠道数据则发送 <code>: keepalive</code> 注释帧。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_keepalive_interval" :min="0" :max="120" style="width: 100%" placeholder="0-120" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">非流式保活</div>
              <div class="setting-row__desc">默认关闭；启用后会在长时间无上游响应时写出 JSON 空白心跳，避免中间代理读超时。</div>
            </div>
            <div class="setting-row__control">
              <n-space align="center">
                <n-switch v-model:value="formData.proxy_non_stream_keepalive_enabled" />
                <n-tag :type="formData.proxy_non_stream_keepalive_enabled ? 'warning' : 'default'" :bordered="false" size="small">
                  {{ formData.proxy_non_stream_keepalive_enabled ? '已启用' : '已关闭' }}
                </n-tag>
              </n-space>
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">非流式首个保活延迟（秒）</div>
              <div class="setting-row__desc">从请求开始计时，超过该秒数仍未完成响应时写出第一个 JSON 空白心跳；写出后状态码锁定且不再重试。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number
                v-model:value="formData.proxy_non_stream_keepalive_first_delay"
                :min="1"
                :max="120"
                :disabled="!formData.proxy_non_stream_keepalive_enabled"
                style="width: 100%"
                placeholder="建议 80-90"
              />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">非流式保活间隔（秒）</div>
              <div class="setting-row__desc">第一个心跳写出后，按该间隔持续写出 JSON 空白心跳；建议小于 Cloudflare 读超时时间并留足余量。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number
                v-model:value="formData.proxy_non_stream_keepalive_interval"
                :min="1"
                :max="120"
                :disabled="!formData.proxy_non_stream_keepalive_enabled"
                style="width: 100%"
                placeholder="建议 25-30"
              />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">最大路由尝试数</div>
              <div class="setting-row__desc">单次请求最多尝试 N 个上游路由；0 表示失败后不再重试，仍会进行首次尝试。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_max_retry" :min="0" :max="10" style="width: 100%" placeholder="0-10" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">会话粘滞</div>
              <div class="setting-row__desc">优先识别 Codex、Claude Code 的原生会话标识，同一会话复用相同渠道和密钥；通用客户端未提供会话标识时，改为按访问令牌复用渠道和密钥。原路由不可用时自动选择兼容路由，服务重启后重新建立绑定。</div>
            </div>
            <div class="setting-row__control">
              <n-switch v-model:value="formData.proxy_session_affinity_enabled" aria-label="会话粘滞" />
            </div>
          </div>
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">会话空闲有效期（秒）</div>
              <div class="setting-row__desc">仅在开启会话粘滞时生效。会话连续空闲超过此时长后，下一次请求重新选路；每次请求会刷新有效期。范围为 60–86400 秒，与请求超时和日志保留期无关。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_session_affinity_ttl" :min="60" :max="86400" placeholder="默认 1800 秒（30 分钟）" style="width:100%" />
            </div>
          </div>
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">渠道负载策略（兼容保留）</div>
              <div class="setting-row__desc">当前代理会把所有可用渠道模型放入同一个候选池，并只按渠道模型权重加权随机；渠道权重仅作为新建渠道模型的初始权重。</div>
            </div>
            <div class="setting-row__control">
              <n-select
                v-model:value="formData.proxy_load_balance_strategy"
                :options="loadBalanceStrategyOptions"
                disabled
                placeholder="请选择负载策略"
              />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">网络代理地址</div>
              <div class="setting-row__desc">系统级上游代理地址，支持 HTTP / HTTPS / SOCKS5。仅对渠道配置中启用了“系统代理”的渠道生效，留空则所有渠道直连。</div>
            </div>
            <div class="setting-row__control setting-row__control--wide">
              <n-input
                v-model:value="formData.proxy_network_url"
                clearable
                placeholder="例如：http://127.0.0.1:7890 或 socks5://127.0.0.1:1080；仅作用于已启用系统代理的渠道"
                style="width: 100%"
              />
            </div>
          </div>
        </div>
      </section>

      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">安全与流量控制</h3>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row setting-row--block">
            <div class="setting-row__info">
              <div class="setting-row__label">
                JWT 签名密钥
                <n-tag size="tiny" type="warning" :bordered="false">保存后自动重启</n-tag>
              </div>
              <div class="setting-row__desc">用于管理后台 JWT 签名。初始化时会自动生成；修改后当前登录状态会失效，需要重新登录。</div>
            </div>
            <div class="setting-row__control setting-row__control--block">
              <div class="secret-row">
                <n-input
                  v-model:value="formData.security_jwt_secret"
                  type="password"
                  show-password-on="click"
                  placeholder="至少 32 个字符"
                  style="width: 100%"
                />
                <n-button @click="generateJWTSecret">重新生成</n-button>
              </div>
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">代理请求体上限（MB）</div>
              <div class="setting-row__desc">限制代理入口读取的请求体大小，0 表示不限制。保存后对新请求立即生效。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_max_body_mb" :min="0" :max="1024" :step="0.25" style="width: 100%" placeholder="0-1024" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">代理非流式响应上限（MB）</div>
              <div class="setting-row__desc">限制完整读取的上游 JSON、图片等响应，避免异常渠道耗尽内存；0 表示不限制。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.proxy_max_response_mb" :min="0" :max="1024" :step="0.25" style="width: 100%" placeholder="0-1024" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">代理限流</div>
              <div class="setting-row__desc">启用后按全局与访问令牌两个维度进行令牌桶限流；保存后立即生效。</div>
            </div>
            <div class="setting-row__control">
              <n-space align="center">
                <n-switch v-model:value="formData.proxy_rate_limit_enabled" />
                <n-tag :type="formData.proxy_rate_limit_enabled ? 'success' : 'default'" :bordered="false" size="small">
                  {{ formData.proxy_rate_limit_enabled ? '已启用' : '已关闭' }}
                </n-tag>
              </n-space>
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">全局限流（RPS / 突发）</div>
              <div class="setting-row__desc">全站代理请求共享的速率限制；RPS 为 0 表示不限制全局维度。</div>
            </div>
            <div class="setting-row__control setting-row__control--wide">
              <n-space style="width: 100%" :wrap="false">
                <n-input-number
                  v-model:value="formData.proxy_rate_limit_global_rps"
                  :min="0"
                  :max="100000"
                  :disabled="!formData.proxy_rate_limit_enabled"
                  placeholder="RPS"
                />
                <n-input-number
                  v-model:value="formData.proxy_rate_limit_global_burst"
                  :min="0"
                  :max="100000"
                  :disabled="!formData.proxy_rate_limit_enabled"
                  placeholder="突发"
                />
              </n-space>
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">单令牌限流（RPS / 突发）</div>
              <div class="setting-row__desc">按访问令牌隔离请求速率；RPS 为 0 表示不限制单令牌维度。</div>
            </div>
            <div class="setting-row__control setting-row__control--wide">
              <n-space style="width: 100%" :wrap="false">
                <n-input-number
                  v-model:value="formData.proxy_rate_limit_token_rps"
                  :min="0"
                  :max="100000"
                  :disabled="!formData.proxy_rate_limit_enabled"
                  placeholder="RPS"
                />
                <n-input-number
                  v-model:value="formData.proxy_rate_limit_token_burst"
                  :min="0"
                  :max="100000"
                  :disabled="!formData.proxy_rate_limit_enabled"
                  placeholder="突发"
                />
              </n-space>
            </div>
          </div>
        </div>
      </section>

      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">稳定性</h3>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">熔断失败阈值</div>
              <div class="setting-row__desc">密钥连续失败达到阈值后触发熔断，隔离故障密钥。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number
                v-model:value="formData.circuit_breaker_failure_threshold"
                :min="1"
                :max="100"
                style="width: 100%"
                placeholder="1-100"
              />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">熔断冷却时长（秒）</div>
              <div class="setting-row__desc">熔断触发后，冷却这段时间再尝试恢复。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number
                v-model:value="formData.circuit_breaker_cooling_duration"
                :min="10"
                :max="3600"
                style="width: 100%"
                placeholder="10-3600"
              />
            </div>
          </div>

        </div>
      </section>

      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">通知</h3>
          <n-tag size="small" :type="notificationStatusType" :bordered="false">{{ notificationStatusText }}</n-tag>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">全局通知开关</div>
              <div class="setting-row__desc">开启后，只有在渠道配置完整且通知点已勾选时才会发送通知。</div>
            </div>
            <div class="setting-row__control">
              <n-space align="center">
                <n-switch v-model:value="formData.notification_enabled" />
                <n-tag :type="formData.notification_enabled ? 'success' : 'default'" :bordered="false" size="small">
                  {{ formData.notification_enabled ? '已启用' : '已关闭' }}
                </n-tag>
              </n-space>
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">通知渠道</div>
              <div class="setting-row__desc">支持 Telegram 与 Webhook（通用 JSON、飞书、企业微信、钉钉），所有渠道共用同一套通知点配置。</div>
            </div>
            <div class="setting-row__control setting-row__control--wide">
              <div class="notification-channel-row">
                <n-select
                  v-model:value="formData.notification_channel"
                  :options="notificationChannelOptions"
                  placeholder="选择通知渠道"
                  style="width: 160px"
                />
                <n-button @click="showChannelConfigModal = true">配置 {{ formData.notification_channel === 'webhook' ? 'Webhook' : 'Telegram' }}</n-button>
                <n-tag :type="channelConfigured ? 'success' : 'default'" :bordered="false" size="small">
                  {{ channelConfigured ? '已配置' : '未配置' }}
                </n-tag>
              </div>
            </div>
          </div>

          <div class="setting-row setting-row--block">
            <div class="setting-row__info">
              <div class="setting-row__label">通知发送配置</div>
              <div class="setting-row__desc">勾选需要触发通知的事件；未勾选的事件不会发送，即使全局开关已开启。</div>
            </div>
            <div class="setting-row__control setting-row__control--block">
              <n-checkbox-group v-model:value="formData.notification_events">
                <div class="notification-event-grid">
                  <label v-for="item in notificationEventOptions" :key="item.value" class="notification-event-card">
                    <n-checkbox :value="item.value">{{ item.label }}</n-checkbox>
                    <span>{{ item.description }}</span>
                  </label>
                </div>
              </n-checkbox-group>
            </div>
          </div>
        </div>
      </section>

      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">监控指标</h3>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">Prometheus 指标</div>
              <div class="setting-row__desc">开启后在服务端口暴露 /metrics（请求数、延迟分布、Token、费用、熔断与写入队列），关闭时返回 404。</div>
            </div>
            <div class="setting-row__control">
              <n-switch v-model:value="formData.metrics_enabled" />
            </div>
          </div>
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">指标访问令牌</div>
              <div class="setting-row__desc">填写后抓取时需携带 Authorization: Bearer &lt;令牌&gt;；留空则不校验，仅建议在内网使用。</div>
            </div>
            <div class="setting-row__control setting-row__control--wide">
              <n-input
                v-model:value="formData.metrics_token"
                type="password"
                show-password-on="click"
                :disabled="!formData.metrics_enabled"
                placeholder="留空则不校验"
              />
            </div>
          </div>
        </div>
      </section>

      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">日志</h3>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">记录调用日志</div>
              <div class="setting-row__desc">记录客户端与渠道调用的完整请求、响应正文和流式内容，便于排障。日志可能包含敏感信息，排障完成后建议关闭。</div>
            </div>
            <div class="setting-row__control">
              <n-space align="center">
                <n-switch v-model:value="debugModeEnabled" />
                <n-tag :type="debugModeEnabled ? 'warning' : 'default'" :bordered="false" size="small">
                  {{ debugModeEnabled ? '已开启' : '已关闭' }}
                </n-tag>
              </n-space>
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">日志保留天数</div>
              <div class="setting-row__desc">请求记录及调用日志文件的保留天数，过期自动清理。</div>
            </div>
            <div class="setting-row__control">
              <n-input-number v-model:value="formData.log_retention_days" :min="1" :max="365" style="width: 100%" placeholder="1-365" />
            </div>
          </div>

          <div class="setting-row">
            <div class="setting-row__info">
              <div class="setting-row__label">日志输出格式</div>
              <div class="setting-row__desc">text 适合本地查看；json 适合接入 Loki、ELK、CloudWatch 等日志平台。</div>
            </div>
            <div class="setting-row__control">
              <n-select v-model:value="formData.log_format" :options="logFormatOptions" placeholder="请选择日志格式" />
            </div>
          </div>

        </div>
      </section>

      <section class="panel-card">
        <header class="panel-card__header">
          <h3 class="panel-card__title">模型测试</h3>
        </header>
        <div class="panel-card__body panel-card__body--flush">
          <div class="setting-row setting-row--block">
            <div class="setting-row__info">
              <div class="setting-row__label">默认测试提示词</div>
              <div class="setting-row__desc">
                渠道模型测试时默认使用的提示词。若某个渠道模型单独配置了测试提示词，将优先使用模型自己的配置。
              </div>
            </div>
            <div class="setting-row__control setting-row__control--block">
              <n-input
                v-model:value="formData.model_test_prompt"
                type="textarea"
                :autosize="{ minRows: 3, maxRows: 8 }"
                placeholder="例如：Hi"
                style="width: 100%"
              />
            </div>
          </div>

          <div class="setting-row setting-row--block">
            <div class="setting-row__info">
              <div class="setting-row__label">测试请求 User-Agent</div>
              <div class="setting-row__desc">用于模型测试、模型同步和渠道健康检查。启用代理请求头档案的渠道也会用它补充缺失的 User-Agent。</div>
            </div>
            <div class="setting-row__control setting-row__control--block">
              <n-input
                v-model:value="formData.model_test_user_agent"
                type="textarea"
                :autosize="{ minRows: 2, maxRows: 5 }"
                placeholder="例如：Mozilla/5.0 ..."
                style="width: 100%"
              />
            </div>
          </div>

          <div class="setting-row setting-row--block">
            <div class="setting-row__info">
              <div class="setting-row__label">客户端请求头配置档案</div>
              <div class="setting-row__desc">模型测试和渠道代理可选择这些档案。修改档案内容后，已绑定的渠道自动生效。</div>
            </div>
            <div class="setting-row__control setting-row__control--block">
              <div class="header-profiles">
                <article v-for="(profile, index) in headerProfiles" :key="profile.uid" class="header-profile">
                  <div class="header-profile__heading">
                    <div><strong>{{ profile.name || '未命名档案' }}</strong><span class="header-profile__count">{{ profile.headers.length }} 个附加请求头</span></div>
                    <div class="header-profile__actions">
                      <n-button size="small" secondary @click="duplicateProfile(profile)">复制</n-button>
                      <n-button size="small" quaternary type="error" @click="removeHeaderProfile(index)">删除</n-button>
                    </div>
                  </div>
                  <div class="header-profile__meta">
                    <n-input v-model:value="profile.id" placeholder="档案 ID，例如 claude_code" />
                    <n-input v-model:value="profile.name" placeholder="显示名称，例如 Claude Code" />
                  </div>
                  <div class="header-profile__table-head"><span>请求头名称</span><span>请求头值</span><span /></div>
                  <div v-for="(header, headerIndex) in profile.headers" :key="header.uid" class="header-profile__row">
                    <n-input v-model:value="header.name" placeholder="例如 anthropic-beta" />
                    <n-input v-model:value="header.value" placeholder="请输入值" />
                    <n-button size="small" quaternary type="error" @click="profile.headers.splice(headerIndex, 1)">移除</n-button>
                  </div>
                  <div class="header-profile__footer">
                    <n-button size="small" dashed :disabled="profile.headers.length >= 30" @click="addHeader(profile)">+ 添加请求头</n-button>
                    <span class="form-hint">仅保存附加头，鉴权和协议必需头由系统自动处理。</span>
                  </div>
                </article>
                <n-button size="small" dashed :disabled="headerProfiles.length >= 20" @click="addHeaderProfile">+ 添加请求头档案</n-button>
                <div class="header-profiles__hint form-hint">渠道按档案 ID 关联。修改 ID 或删除档案后，关联渠道将停止补充请求头。最多保存 20 个档案，每个档案最多 30 个请求头。</div>
              </div>
            </div>
          </div>
        </div>
      </section>

      <SystemTools :server-port="formData.server_port" />
      <section class="settings-footer">
 <n-button size="small" @click="restorePrevious">恢复上一批配置</n-button>
        <div class="settings-footer__actions">
          <n-button size="small" :disabled="isSaving" @click="handleReset">重置</n-button>
          <n-button size="small" type="primary" :loading="isSaving" @click="handleSave">保存设置</n-button>
        </div>
      </section>
    </template>

    <NotificationChannelModal
      v-model:show="showChannelConfigModal"
      :channel="formData.notification_channel"
      :value="channelConfig"
      @confirm="applyChannelConfig"
    />

    <n-modal v-model:show="showDebugModeConfirm" preset="dialog" title="开启调用日志记录">
      <n-space vertical :size="6">
        <n-text>调用日志会记录客户端与渠道的请求、响应正文和流式内容，可能包含敏感信息。</n-text>
        <n-text depth="3" style="font-size: 12px">· 仅建议在问题排查阶段临时开启</n-text>
        <n-text depth="3" style="font-size: 12px">· 可能产生大量日志，注意磁盘占用</n-text>
      </n-space>
      <template #action>
        <n-space>
          <n-button @click="cancelDebugMode">取消</n-button>
          <n-button type="primary" @click="confirmDebugMode">确认启用</n-button>
        </n-space>
      </template>
    </n-modal>

    <n-modal v-model:show="showNonStreamKeepaliveConfirm" preset="dialog" title="启用非流式保活">
      <n-space vertical :size="6">
        <n-text>非流式保活会提前向客户端写出 JSON 空白字符，用于绕过中间代理长时间无响应导致的读超时。</n-text>
        <n-text depth="3" style="font-size: 12px">· 首个心跳写出后，HTTP 状态码会被锁定为 200</n-text>
        <n-text depth="3" style="font-size: 12px">· 状态码锁定后即使上游失败，也不能再切换渠道重试</n-text>
        <n-text depth="3" style="font-size: 12px">· 上游失败时只能在 200 响应体内返回错误 JSON，可能影响部分客户端 SDK</n-text>
      </n-space>
      <template #action>
        <n-space>
          <n-button @click="cancelNonStreamKeepalive">取消</n-button>
          <n-button type="primary" @click="confirmNonStreamKeepalive">确认启用</n-button>
        </n-space>
      </template>
    </n-modal>
    <n-drawer v-model:show="showSavePreview" :width="Math.min(520, drawerWidth)" :mask-closable="true">
      <n-drawer-content title="应用配置修改" closable>
        <p class="form-hint">本次仅提交 {{ Object.keys(pendingPatch).length }} 个修改项。服务端会校验配置是否被其他页面修改。</p>
        <div v-for="(value,key) in pendingPatch" :key="key" class="setting-row">
          <div class="setting-row__info"><div class="setting-row__label">{{ settingLabels[String(key)] || key }}</div></div>
          <div>{{ displaySetting(String(key),savedPayload[key] || '') }} → {{ displaySetting(String(key),value) }}</div>
        </div>
        <template #footer><n-button type="primary" :loading="isSaving" @click="applySettings">确认应用</n-button></template>
      </n-drawer-content>
    </n-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  NAlert,
 NDrawer, NDrawerContent,
  NButton,
  NCheckbox,
  NCheckboxGroup,
  NInput,
  NInputNumber,
  NModal,
  NSelect,
  NSkeleton,
  NSpace,
  NSwitch,
  NTag,
  NText,
  useDialog,
  useMessage,
} from 'naive-ui'
import { settingsService } from '@/services/settingsService'
import SystemTools from '@/components/SystemTools.vue'
import NotificationChannelModal, {
  type NotificationChannel,
  type NotificationChannelConfig,
  type WebhookFormat,
} from '@/components/settings/NotificationChannelModal.vue'
import { DEFAULT_MODEL_TEST_CLIENT_HEADER_PROFILES_JSON, parseModelTestClientHeaderProfiles, type ModelTestClientHeaderProfile } from '@/utils/modelTestClientHeaders'

const dialog = useDialog()
const message = useMessage()

interface HeaderDraft {
  uid: number
  name: string
  value: string
}

interface HeaderProfileDraft {
  uid: number
  id: string
  name: string
  headers: HeaderDraft[]
}
let nextHeaderUID = 0
const headerProfiles = ref<HeaderProfileDraft[]>([])

function loadHeaderProfiles(raw: string) {
  headerProfiles.value = parseModelTestClientHeaderProfiles(raw).map((profile) => ({
    uid: ++nextHeaderUID,
    id: profile.id,
    name: profile.name,
    headers: Object.entries(profile.headers).map(([name, value]) => ({ uid: ++nextHeaderUID, name, value })),
  }))
}

function addHeaderProfile() {
  let suffix = headerProfiles.value.length + 1
  while (headerProfiles.value.some((item) => item.id === `profile_${suffix}`)) suffix++
  headerProfiles.value.push({ uid: ++nextHeaderUID, id: `profile_${suffix}`, name: '', headers: [] })
}

function removeHeaderProfile(index: number) {
  headerProfiles.value.splice(index, 1)
}

function addHeader(profile: HeaderProfileDraft) {
  profile.headers.push({ uid: ++nextHeaderUID, name: '', value: '' })
}

function serializeHeaderProfiles(): string | null {
  if (headerProfiles.value.length > 20) {
    message.error('最多支持 20 个档案')
    return null
  }
  const ids = new Set<string>()
  const profiles: ModelTestClientHeaderProfile[] = []
  for (const draft of headerProfiles.value) {
    const id = draft.id.trim()
    const name = draft.name.trim()
    if (!id || !name) {
      message.error('请填写档案 ID 和显示名称')
      return null
    }
    if (ids.has(id)) {
      message.error(`档案 ID 重复：${id}`)
      return null
    }
    ids.add(id)
    if (draft.headers.length > 30) {
      message.error(`档案 ${name} 最多支持 30 个请求头`)
      return null
    }
    const headers: Record<string, string> = {}
    const names = new Set<string>()
    for (const header of draft.headers) {
      const key = header.name.trim()
      if (!key) {
        message.error(`档案 ${name} 存在空的请求头名称`)
        return null
      }
      if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(key)) {
        message.error(`请求头名称无效：${key}`)
        return null
      }
      if (['authorization', 'x-api-key', 'x-goog-api-key', 'cookie', 'set-cookie', 'content-type', 'content-length', 'host'].includes(key.toLowerCase())) {
        message.error(`不允许配置受保护请求头：${key}`)
        return null
      }
      if (names.has(key.toLowerCase())) {
        message.error(`档案 ${name} 存在重复请求头：${key}`)
        return null
      }
      if (header.value.length > 2000 || /[\r\n]/.test(header.value)) {
        message.error(`请求头值无效：${key}`)
        return null
      }
      names.add(key.toLowerCase())
      headers[key] = header.value.trim()
    }
    profiles.push({ id, name, headers })
  }
  return JSON.stringify(profiles)
}

interface SettingsData {
 proxy_session_affinity_enabled: boolean
 proxy_session_affinity_ttl: number
  security_jwt_secret: string
  server_port: number
  server_read_timeout: number
  server_write_timeout: number
  circuit_breaker_failure_threshold: number
  circuit_breaker_cooling_duration: number
  proxy_network_url: string
  proxy_request_timeout: number
  proxy_total_timeout: number
  proxy_upstream_header_timeout: number
  proxy_stream_idle_timeout: number
  proxy_keepalive_interval: number
  proxy_non_stream_keepalive_enabled: boolean
  proxy_non_stream_keepalive_first_delay: number
  proxy_non_stream_keepalive_interval: number
  proxy_max_retry: number
  proxy_load_balance_strategy: 'weighted_random' | 'round_robin'
  proxy_max_body_mb: number
  proxy_max_response_mb: number
  proxy_rate_limit_enabled: boolean
  proxy_rate_limit_global_rps: number
  proxy_rate_limit_global_burst: number
  proxy_rate_limit_token_rps: number
  proxy_rate_limit_token_burst: number
  log_retention_days: number
  log_format: 'text' | 'json'
  log_debug_enabled: boolean
  model_test_prompt: string
  model_test_user_agent: string
  model_test_client_header_profiles: string
  notification_enabled: boolean
  notification_channel: NotificationChannel
  notification_events: string[]
  notification_telegram_bot_token: string
  notification_telegram_chat_id: string
  notification_webhook_url: string
  notification_webhook_format: WebhookFormat
  notification_webhook_secret: string
  metrics_enabled: boolean
  metrics_token: string
}

const DEFAULT_MODEL_TEST_USER_AGENT =
  'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) CherryStudio/1.7.13 Chrome/140.0.7339.249 Electron/38.7.0 Safari/537.36'

const isLoading = ref(false)
const isSaving = ref(false)
const loadError = ref('')
const debugModeEnabled = ref(false)
const showDebugModeConfirm = ref(false)
const showNonStreamKeepaliveConfirm = ref(false)
const showChannelConfigModal = ref(false)
const isConfirming = ref(false)

const formData = ref<SettingsData>({
  proxy_session_affinity_enabled: false,
 proxy_session_affinity_ttl: 1800,
 security_jwt_secret: '',
  server_port: 8080,
  server_read_timeout: 120,
  server_write_timeout: 0,
  circuit_breaker_failure_threshold: 3,
  circuit_breaker_cooling_duration: 60,
  proxy_network_url: '',
  proxy_request_timeout: 0,
  proxy_total_timeout: 0,
  proxy_upstream_header_timeout: 60,
  proxy_stream_idle_timeout: 120,
  proxy_keepalive_interval: 0,
  proxy_non_stream_keepalive_enabled: false,
  proxy_non_stream_keepalive_first_delay: 80,
  proxy_non_stream_keepalive_interval: 30,
  proxy_max_retry: 3,
  proxy_load_balance_strategy: 'weighted_random',
  proxy_max_body_mb: 50,
  proxy_max_response_mb: 50,
  proxy_rate_limit_enabled: true,
  proxy_rate_limit_global_rps: 300,
  proxy_rate_limit_global_burst: 600,
  proxy_rate_limit_token_rps: 60,
  proxy_rate_limit_token_burst: 120,
  log_retention_days: 30,
  log_format: 'text',
  log_debug_enabled: false,
  model_test_prompt: 'Hi',
  model_test_user_agent: DEFAULT_MODEL_TEST_USER_AGENT,
  model_test_client_header_profiles: DEFAULT_MODEL_TEST_CLIENT_HEADER_PROFILES_JSON,
  notification_enabled: false,
  notification_channel: 'telegram',
  notification_events: [],
  notification_telegram_bot_token: '',
  notification_telegram_chat_id: '',
  notification_webhook_url: '',
  notification_webhook_format: 'generic',
  notification_webhook_secret: '',
  metrics_enabled: false,
  metrics_token: '',
})

const telegramConfigured = computed(
  () => formData.value.notification_telegram_bot_token.trim().length > 0 && formData.value.notification_telegram_chat_id.trim().length > 0,
)
const webhookConfigured = computed(() => /^https?:\/\//i.test(formData.value.notification_webhook_url.trim()))
const channelConfigured = computed(() =>
  formData.value.notification_channel === 'webhook' ? webhookConfigured.value : telegramConfigured.value,
)
const channelConfig = computed<NotificationChannelConfig>(() => ({
  telegram_bot_token: formData.value.notification_telegram_bot_token,
  telegram_chat_id: formData.value.notification_telegram_chat_id,
  webhook_url: formData.value.notification_webhook_url,
  webhook_format: formData.value.notification_webhook_format,
  webhook_secret: formData.value.notification_webhook_secret,
}))
function applyChannelConfig(value: NotificationChannelConfig) {
  formData.value.notification_telegram_bot_token = value.telegram_bot_token
  formData.value.notification_telegram_chat_id = value.telegram_chat_id
  formData.value.notification_webhook_url = value.webhook_url
  formData.value.notification_webhook_format = value.webhook_format
  formData.value.notification_webhook_secret = value.webhook_secret
}
const notificationReady = computed(
  () =>
    formData.value.notification_enabled &&
    channelConfigured.value &&
    formData.value.notification_events.length > 0,
)
const notificationStatusType = computed(() => {
  if (!formData.value.notification_enabled) return 'default'
  return notificationReady.value ? 'success' : 'warning'
})
const notificationStatusText = computed(() => {
  if (!formData.value.notification_enabled) return '未启用'
  return notificationReady.value ? '可发送' : '待完善'
})

const loadBalanceStrategyOptions = [
  { label: '兼容保留：加权随机', value: 'weighted_random' },
  { label: '兼容保留：轮询', value: 'round_robin' },
]

const logFormatOptions = [
  { label: 'Text（本地查看）', value: 'text' },
  { label: 'JSON（日志平台采集）', value: 'json' },
]

const notificationChannelOptions = [
  { label: 'Telegram', value: 'telegram' },
  { label: 'Webhook', value: 'webhook' },
]

const notificationEventOptions = [
  {
    label: '代理渠道或密钥熔断',
    value: 'circuit_breaker',
    description: '渠道模型配置进入冷却、密钥进入冷却或被停用时通知。',
  },
  {
    label: '管理员登录',
    value: 'admin_login',
    description: '管理员成功登录后台后通知，包含来源 IP 与 User-Agent。',
  },
  {
    label: '管理员修改密码',
    value: 'admin_password_change',
    description: '当前管理员密码修改成功后通知，用于安全审计。',
  },
  {
    label: '模型无可用路由',
    value: 'route_unavailable',
    description: '客户端请求的模型没有任何可用渠道时通知，同一模型与端点 10 分钟内只通知一次。',
  },
  {
    label: '令牌预算告警',
    value: 'token_budget',
    description: '访问令牌的周期费用达到预算 80% 与 100% 时各通知一次。',
  },
  {
    label: '密钥余额不足',
    value: 'key_balance_low',
    description: '开启余额查询的渠道中，密钥余额低于告警阈值时通知。',
  },
  {
    label: '日志写入丢弃',
    value: 'recorder_dropped',
    description: '异步写入队列已满导致请求日志或用量记录被丢弃时通知（每分钟检查）。',
  },
  {
    label: '模型库同步失败',
    value: 'model_catalog_sync_failed',
    description: '定时或手动同步 models.dev 模型库失败时通知。',
  },
  {
    label: '每日用量摘要',
    value: 'daily_summary',
    description: '每天 09:03 发送前一天的请求量、成功率、Token 与估算费用。',
  },
]

const supportedNotificationEvents = new Set(notificationEventOptions.map((item) => item.value))

const parseNotificationEvents = (value?: string) => {
  if (!value) return []
  try {
    const parsed = JSON.parse(value)
    if (!Array.isArray(parsed)) return []
    return Array.from(new Set(parsed.filter((item): item is string => typeof item === 'string' && supportedNotificationEvents.has(item))))
  } catch {
    return []
  }
}

const savedPayload = ref<Record<string,string>>({})
const pendingPatch = ref<Record<string,string>>({})
const showSavePreview = ref(false)
const drawerWidth = window.innerWidth
const settingLabels: Record<string,string> = {"proxy_session_affinity_enabled": "会话粘滞", "proxy_session_affinity_ttl": "会话空闲有效期（秒）", "security_jwt_secret": "管理员登录签名密钥", "server_port": "服务端口", "server_read_timeout": "服务读取超时（秒）", "server_write_timeout": "服务写入超时（秒）", "circuit_breaker_failure_threshold": "熔断失败阈值", "circuit_breaker_cooling_duration": "熔断冷却时长（秒）", "proxy_network_url": "网络代理地址", "proxy_request_timeout": "单次调用超时（秒）", "proxy_total_timeout": "请求总时长（秒）", "proxy_upstream_header_timeout": "上游响应头超时（秒）", "proxy_stream_idle_timeout": "流式空闲超时（秒）", "proxy_keepalive_interval": "流式保活间隔（秒）", "proxy_non_stream_keepalive_enabled": "非流式保活", "proxy_non_stream_keepalive_first_delay": "非流式首次保活等待（秒）", "proxy_non_stream_keepalive_interval": "非流式保活间隔（秒）", "proxy_max_retry": "最大重试次数", "proxy_load_balance_strategy": "分配策略", "proxy_max_body_bytes": "请求体大小限制", "proxy_max_response_bytes": "响应体大小限制", "proxy_rate_limit_enabled": "请求限流", "proxy_rate_limit_global_rps": "全局每秒请求数", "proxy_rate_limit_global_burst": "全局突发请求数", "proxy_rate_limit_token_rps": "单令牌每秒请求数", "proxy_rate_limit_token_burst": "单令牌突发请求数", "log_retention_days": "请求日志保留天数", "log_format": "运行日志格式", "log_debug_enabled": "记录调用日志", "model_test_prompt": "默认测试提示词", "model_test_user_agent": "测试客户端标识", "model_test_client_header_profiles": "客户端请求头档案", "notification_enabled": "通知开关", "notification_channel": "通知渠道", "notification_events": "通知事件", "notification_telegram_bot_token": "Telegram Bot Token", "notification_telegram_chat_id": "Telegram Chat ID", "notification_webhook_url": "Webhook 地址", "notification_webhook_format": "Webhook 格式", "notification_webhook_secret": "Webhook 签名密钥", "metrics_enabled": "Prometheus 指标", "metrics_token": "指标访问令牌"}
const application = ref<{state:string;error?:string;listen_address?:string}>({state:'applied'})
let applicationTimer: ReturnType<typeof setTimeout> | undefined
const applicationText = computed(() => ({applied:'已生效',pending_restart:'已保存，等待重启',failed:'配置应用失败'}[application.value.state] || application.value.state))
function buildSettings(serializedHeaderProfiles: string): Record<string,string> { return {
        proxy_session_affinity_enabled: formData.value.proxy_session_affinity_enabled.toString(),
 proxy_session_affinity_ttl: formData.value.proxy_session_affinity_ttl.toString(),
 security_jwt_secret: formData.value.security_jwt_secret.trim(),
        server_port: formData.value.server_port.toString(),
        server_read_timeout: formData.value.server_read_timeout.toString(),
        server_write_timeout: formData.value.server_write_timeout.toString(),
        circuit_breaker_failure_threshold: formData.value.circuit_breaker_failure_threshold.toString(),
        circuit_breaker_cooling_duration: formData.value.circuit_breaker_cooling_duration.toString(),
        proxy_network_url: formData.value.proxy_network_url.trim(),
        proxy_request_timeout: formData.value.proxy_request_timeout.toString(),
        proxy_total_timeout: Math.max(0, formData.value.proxy_total_timeout).toString(),
        proxy_upstream_header_timeout: Math.max(0, formData.value.proxy_upstream_header_timeout).toString(),
        proxy_stream_idle_timeout: Math.max(0, formData.value.proxy_stream_idle_timeout).toString(),
        proxy_keepalive_interval: formData.value.proxy_keepalive_interval.toString(),
        proxy_non_stream_keepalive_enabled: formData.value.proxy_non_stream_keepalive_enabled.toString(),
        proxy_non_stream_keepalive_first_delay: Math.max(0, formData.value.proxy_non_stream_keepalive_first_delay).toString(),
        proxy_non_stream_keepalive_interval: Math.max(0, formData.value.proxy_non_stream_keepalive_interval).toString(),
        proxy_max_retry: formData.value.proxy_max_retry.toString(),
        proxy_load_balance_strategy: formData.value.proxy_load_balance_strategy,
        proxy_max_body_bytes: Math.round(Math.max(0, formData.value.proxy_max_body_mb) * 1024 * 1024).toString(),
        proxy_max_response_bytes: Math.round(Math.max(0, formData.value.proxy_max_response_mb) * 1024 * 1024).toString(),
        proxy_rate_limit_enabled: formData.value.proxy_rate_limit_enabled.toString(),
        proxy_rate_limit_global_rps: Math.max(0, formData.value.proxy_rate_limit_global_rps).toString(),
        proxy_rate_limit_global_burst: Math.max(0, formData.value.proxy_rate_limit_global_burst).toString(),
        proxy_rate_limit_token_rps: Math.max(0, formData.value.proxy_rate_limit_token_rps).toString(),
        proxy_rate_limit_token_burst: Math.max(0, formData.value.proxy_rate_limit_token_burst).toString(),
        log_retention_days: formData.value.log_retention_days.toString(),
        log_format: formData.value.log_format,
        log_debug_enabled: debugModeEnabled.value.toString(),
        model_test_prompt: formData.value.model_test_prompt.trim(),
        model_test_user_agent: formData.value.model_test_user_agent.trim(),
        model_test_client_header_profiles: serializedHeaderProfiles,
        notification_enabled: formData.value.notification_enabled.toString(),
        notification_channel: formData.value.notification_channel,
        notification_events: JSON.stringify(formData.value.notification_events),
        notification_telegram_bot_token: formData.value.notification_telegram_bot_token.trim(),
        notification_telegram_chat_id: formData.value.notification_telegram_chat_id.trim(),
        notification_webhook_url: formData.value.notification_webhook_url.trim(),
        notification_webhook_format: formData.value.notification_webhook_format,
        notification_webhook_secret: formData.value.notification_webhook_secret.trim(),
        metrics_enabled: formData.value.metrics_enabled.toString(),
        metrics_token: formData.value.metrics_token.trim(),
      } }
function displaySetting(key:string,value:string) {
  if (/secret|token|profiles|network_url/.test(key)) return value ? '已配置（内容隐藏）' : '未配置'
  return value
}
async function refreshApplication() {
  if (applicationTimer) clearTimeout(applicationTimer)
  try {
    application.value = await settingsService.getApplicationStatus()
  } catch { application.value = {state:'pending_restart',error:'暂未连接到服务；若修改了端口，请使用新端口访问后台'} }
  if (application.value.state === 'pending_restart') applicationTimer = setTimeout(() => { void refreshApplication() },1500)
}
async function restorePrevious() {
 dialog.warning({title:'恢复上一批配置',content:'将恢复最近一次保存前的配置值，并重新应用相关服务。',positiveText:'恢复',negativeText:'取消',onPositiveClick:async()=>{try{await settingsService.restorePrevious();message.success('已恢复上一批配置');await loadSettings()}catch(err:any){message.error(err?.response?.data?.message||'恢复配置失败')}}})
}
async function applySettings() {
  isSaving.value = true
  try {
    const expected = Object.fromEntries(Object.keys(pendingPatch.value).map(key => [key,savedPayload.value[key] || '']))
    const result = await settingsService.updateSettings({settings:pendingPatch.value,expected_settings:expected})
    Object.assign(savedPayload.value,pendingPatch.value)
    application.value = result.application || {state:'applied'}
    showSavePreview.value = false
    message.success(application.value.state === 'pending_restart' ? '配置已保存，正在应用' : '配置已保存并生效')
    if (applicationTimer) clearTimeout(applicationTimer)
    applicationTimer = setTimeout(() => { void refreshApplication() },1500)
  } catch (error: any) { message.error(error?.response?.data?.message || '保存设置失败') }
  finally { isSaving.value = false }
}
function duplicateProfile(profile:HeaderProfileDraft) {
  if(headerProfiles.value.length>=20)return
  let id = `${profile.id}_copy`;while(headerProfiles.value.some(p=>p.id===id))id += '_copy'
  headerProfiles.value.push({uid:++nextHeaderUID,id,name:`${profile.name} 副本`,headers:profile.headers.map(h=>({uid:++nextHeaderUID,name:h.name,value:h.value}))})
}
onUnmounted(() => { if(applicationTimer)clearTimeout(applicationTimer) })

const loadSettings = async () => {
  isLoading.value = true
  loadError.value = ''
  try {
    const settings = await settingsService.getAllSettings()
    if (settings.proxy_session_affinity_enabled !== undefined) formData.value.proxy_session_affinity_enabled = settings.proxy_session_affinity_enabled === 'true'
    if (settings.proxy_session_affinity_ttl !== undefined) formData.value.proxy_session_affinity_ttl = Number(settings.proxy_session_affinity_ttl)


    isConfirming.value = true

    if (settings.security_jwt_secret !== undefined) {
      formData.value.security_jwt_secret = settings.security_jwt_secret || ''
    }
    if (settings.server_port) formData.value.server_port = parseInt(settings.server_port)
    if (settings.server_read_timeout) formData.value.server_read_timeout = parseInt(settings.server_read_timeout)
    if (settings.server_write_timeout !== undefined) formData.value.server_write_timeout = parseInt(settings.server_write_timeout)
    if (settings.circuit_breaker_failure_threshold) {
      formData.value.circuit_breaker_failure_threshold = parseInt(settings.circuit_breaker_failure_threshold)
    }
    if (settings.circuit_breaker_cooling_duration) {
      formData.value.circuit_breaker_cooling_duration = parseInt(settings.circuit_breaker_cooling_duration)
    }
    if (settings.proxy_request_timeout !== undefined) {
      formData.value.proxy_request_timeout = Math.max(0, parseInt(settings.proxy_request_timeout) || 0)
    }
    if (settings.proxy_total_timeout !== undefined) {
      formData.value.proxy_total_timeout = Math.min(3600, Math.max(0, parseInt(settings.proxy_total_timeout) || 0))
    }
    if (settings.proxy_upstream_header_timeout !== undefined) {
      formData.value.proxy_upstream_header_timeout = Math.min(3600, Math.max(0, parseInt(settings.proxy_upstream_header_timeout) || 0))
    }
    if (settings.proxy_stream_idle_timeout !== undefined) {
      formData.value.proxy_stream_idle_timeout = Math.min(3600, Math.max(0, parseInt(settings.proxy_stream_idle_timeout) || 0))
    }
    if (settings.proxy_keepalive_interval !== undefined) {
      formData.value.proxy_keepalive_interval = Math.min(120, Math.max(0, parseInt(settings.proxy_keepalive_interval) || 0))
    }
    if (settings.proxy_non_stream_keepalive_enabled !== undefined) {
      formData.value.proxy_non_stream_keepalive_enabled = settings.proxy_non_stream_keepalive_enabled === 'true'
    }
    if (settings.proxy_non_stream_keepalive_first_delay !== undefined) {
      formData.value.proxy_non_stream_keepalive_first_delay = Math.min(
        120,
        Math.max(0, parseInt(settings.proxy_non_stream_keepalive_first_delay) || 0),
      )
    }
    if (settings.proxy_non_stream_keepalive_interval !== undefined) {
      formData.value.proxy_non_stream_keepalive_interval = Math.min(
        120,
        Math.max(0, parseInt(settings.proxy_non_stream_keepalive_interval) || 0),
      )
    }
    if (settings.proxy_network_url !== undefined) formData.value.proxy_network_url = settings.proxy_network_url || ''
    if (settings.proxy_max_retry !== undefined) {
      formData.value.proxy_max_retry = Math.max(0, parseInt(settings.proxy_max_retry) || 0)
    }
    if (settings.proxy_load_balance_strategy !== undefined) {
      formData.value.proxy_load_balance_strategy =
        settings.proxy_load_balance_strategy === 'round_robin' ? 'round_robin' : 'weighted_random'
    }
    if (settings.proxy_max_body_bytes !== undefined) {
      const bytes = Math.max(0, parseInt(settings.proxy_max_body_bytes) || 0)
      formData.value.proxy_max_body_mb = bytes / 1024 / 1024
    }
    if (settings.proxy_max_response_bytes !== undefined) {
      const bytes = Math.max(0, parseInt(settings.proxy_max_response_bytes) || 0)
      formData.value.proxy_max_response_mb = bytes / 1024 / 1024
    }
    if (settings.proxy_rate_limit_enabled !== undefined) {
      formData.value.proxy_rate_limit_enabled = settings.proxy_rate_limit_enabled === 'true'
    }
    if (settings.proxy_rate_limit_global_rps !== undefined) {
      formData.value.proxy_rate_limit_global_rps = Math.max(0, parseInt(settings.proxy_rate_limit_global_rps) || 0)
    }
    if (settings.proxy_rate_limit_global_burst !== undefined) {
      formData.value.proxy_rate_limit_global_burst = Math.max(0, parseInt(settings.proxy_rate_limit_global_burst) || 0)
    }
    if (settings.proxy_rate_limit_token_rps !== undefined) {
      formData.value.proxy_rate_limit_token_rps = Math.max(0, parseInt(settings.proxy_rate_limit_token_rps) || 0)
    }
    if (settings.proxy_rate_limit_token_burst !== undefined) {
      formData.value.proxy_rate_limit_token_burst = Math.max(0, parseInt(settings.proxy_rate_limit_token_burst) || 0)
    }
    if (settings.log_retention_days) formData.value.log_retention_days = parseInt(settings.log_retention_days)
    if (settings.log_format !== undefined) {
      formData.value.log_format = settings.log_format === 'json' ? 'json' : 'text'
    }
    if (settings.log_debug_enabled !== undefined) {
      debugModeEnabled.value = settings.log_debug_enabled === 'true'
    }
    if (settings.model_test_prompt !== undefined) {
      formData.value.model_test_prompt = settings.model_test_prompt || 'Hi'
    }
    if (settings.model_test_user_agent !== undefined) {
      formData.value.model_test_user_agent = settings.model_test_user_agent || DEFAULT_MODEL_TEST_USER_AGENT
    }
    if (settings.model_test_client_header_profiles !== undefined) {
      formData.value.model_test_client_header_profiles =
        settings.model_test_client_header_profiles || DEFAULT_MODEL_TEST_CLIENT_HEADER_PROFILES_JSON
    }
    loadHeaderProfiles(formData.value.model_test_client_header_profiles)
    if (settings.notification_enabled !== undefined) {
      formData.value.notification_enabled = settings.notification_enabled === 'true'
    }
    if (settings.notification_channel !== undefined) {
      formData.value.notification_channel = settings.notification_channel === 'webhook' ? 'webhook' : 'telegram'
    }
    if (settings.notification_events !== undefined) {
      formData.value.notification_events = parseNotificationEvents(settings.notification_events)
    }
    if (settings.notification_telegram_bot_token !== undefined) {
      formData.value.notification_telegram_bot_token = settings.notification_telegram_bot_token || ''
    }
    if (settings.notification_telegram_chat_id !== undefined) {
      formData.value.notification_telegram_chat_id = settings.notification_telegram_chat_id || ''
    }
    formData.value.notification_webhook_url = settings.notification_webhook_url || ''
    formData.value.notification_webhook_format = (['generic', 'feishu', 'wecom', 'dingtalk'].includes(settings.notification_webhook_format || '')
      ? settings.notification_webhook_format
      : 'generic') as WebhookFormat
    formData.value.notification_webhook_secret = settings.notification_webhook_secret || ''
    formData.value.metrics_enabled = settings.metrics_enabled === 'true'
    formData.value.metrics_token = settings.metrics_token || ''

    savedPayload.value = buildSettings(serializeHeaderProfiles() || '[]')
    void refreshApplication()
    setTimeout(() => {
      isConfirming.value = false
    }, 0)
  } catch {
    loadError.value = '加载系统设置失败'
    message.error(loadError.value)
    isConfirming.value = false
  } finally {
    isLoading.value = false
  }
}

watch(debugModeEnabled, (newValue, oldValue) => {
  if (isConfirming.value) return

  if (newValue && !oldValue) {
    isConfirming.value = true
    debugModeEnabled.value = false
    showDebugModeConfirm.value = true
    setTimeout(() => {
      isConfirming.value = false
    }, 0)
  }
})

watch(
  () => formData.value.proxy_non_stream_keepalive_enabled,
  (newValue, oldValue) => {
    if (isConfirming.value) return
    if (!newValue || oldValue === undefined) return

    isConfirming.value = true
    formData.value.proxy_non_stream_keepalive_enabled = false
    showNonStreamKeepaliveConfirm.value = true
    setTimeout(() => {
      isConfirming.value = false
    }, 0)
  },
)

const confirmDebugMode = () => {
  isConfirming.value = true
  debugModeEnabled.value = true
  showDebugModeConfirm.value = false
  setTimeout(() => {
    isConfirming.value = false
  }, 0)
}

const cancelDebugMode = () => {
  showDebugModeConfirm.value = false
}

const confirmNonStreamKeepalive = () => {
  isConfirming.value = true
  if (formData.value.proxy_non_stream_keepalive_first_delay <= 0) {
    formData.value.proxy_non_stream_keepalive_first_delay = 80
  }
  if (formData.value.proxy_non_stream_keepalive_interval <= 0) {
    formData.value.proxy_non_stream_keepalive_interval = 30
  }
  formData.value.proxy_non_stream_keepalive_enabled = true
  showNonStreamKeepaliveConfirm.value = false
  setTimeout(() => {
    isConfirming.value = false
  }, 0)
}

const cancelNonStreamKeepalive = () => {
  showNonStreamKeepaliveConfirm.value = false
}

const generateJWTSecret = () => {
  const bytes = new Uint8Array(32)
  window.crypto.getRandomValues(bytes)
  formData.value.security_jwt_secret = btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/g, '')
}

const handleSave = async () => {
  if (formData.value.security_jwt_secret.trim().length < 32) {
    message.error('JWT 签名密钥至少需要 32 个字符')
    return
  }
  if (!formData.value.log_retention_days || formData.value.log_retention_days < 1) {
    message.error('日志保留天数必须大于 0')
    return
  }
  const serializedHeaderProfiles = serializeHeaderProfiles()
  if (serializedHeaderProfiles === null) return
  if (formData.value.notification_enabled) {
    if (!channelConfigured.value) {
      message.error(formData.value.notification_channel === 'webhook' ? '开启通知前请先配置 Webhook 地址' : '开启通知前请先完成 Telegram Bot Token 和 Chat ID 配置')
      return
    }
    if (formData.value.notification_events.length === 0) {
      message.error('开启通知前请至少勾选一个通知发送配置')
      return
    }
  }

  isSaving.value = true
  try {
    const draft = buildSettings(serializedHeaderProfiles)
    const patch = Object.fromEntries(Object.entries(draft).filter(([key,value]) => savedPayload.value[key] !== value))
    if (!Object.keys(patch).length) { message.info('没有需要保存的修改'); return }
    pendingPatch.value = patch
    showSavePreview.value = true

  } catch {
    message.error('保存设置失败')
  } finally {
    isSaving.value = false
  }
}

const handleReset = () => {
  dialog.warning({
    title: '重置确认',
    content: '确定重新加载并恢复当前系统设置吗？',
    positiveText: '确认',
    negativeText: '取消',
    onPositiveClick: async () => {
      await loadSettings()
      message.info('已恢复当前系统设置')
    },
  })
}

onMounted(() => {
  loadSettings()
})
</script>

<style scoped>
.settings-page {
  max-width: 1100px;
}

.settings-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 4px 0 8px;
}

.settings-footer__actions { display: flex; align-items: center; gap: 8px; }

.panel-card__body--flush {
  padding: 0 18px;
}

.setting-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 320px;
  gap: 32px;
  align-items: center;
  padding: 16px 0;
  border-bottom: 1px solid var(--hydra-border);
}

.setting-row:last-child {
  border-bottom: none;
}

.setting-row__info {
  min-width: 0;
}

.setting-row__label {
  font-size: 13px;
  font-weight: 620;
  color: var(--hydra-text);
  line-height: 1.3;
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.setting-row__desc {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.55;
  color: var(--hydra-text-tertiary);
}

.setting-row__control {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  min-width: 0;
}

.setting-row__control--wide {
  width: 100%;
}

/* textarea 这类高控件：上下结构（信息在上，控件在下占满宽度） */
.setting-row--block {
  grid-template-columns: minmax(0, 1fr);
  align-items: stretch;
  gap: 10px;
}

.setting-row--block .setting-row__control {
  justify-content: stretch;
  width: 100%;
}

.setting-row__control--block {
  width: 100%;
}

.secret-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.notification-channel-row {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  width: 100%;
}

.notification-event-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  width: 100%;
}

.notification-event-card {
  display: flex;
  min-height: 86px;
  flex-direction: column;
  gap: 6px;
  padding: 12px;
  border: 1px solid var(--hydra-border);
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.66);
  cursor: pointer;
  transition:
    border-color 0.2s ease,
    background 0.2s ease,
    transform 0.2s ease;
}

.notification-event-card:hover {
  border-color: var(--hydra-text);
  background: rgba(255, 255, 255, 0.92);
  transform: translateY(-1px);
}

.notification-event-card span {
  color: var(--hydra-text-tertiary);
  font-size: 12px;
  line-height: 1.45;
}

.header-profiles,
.header-profile {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}
.header-profiles__hint { padding: 10px 12px; border: 1px dashed var(--hydra-border); border-radius: 8px; background: rgba(248,248,248,.72); }

.header-profile {
  padding: 16px;
  border: 1px solid var(--hydra-border);
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.7);
}

.header-profile__heading,
.header-profile__meta,
.header-profile__row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
  gap: 8px;
  align-items: center;
}

.header-profile__heading { display: flex; justify-content: space-between; }
.header-profile__heading strong { font-size: 14px; font-weight: 650; }
.header-profile__count { margin-left: 8px; color: var(--hydra-text-tertiary); font-size: 12px; }
.header-profile__actions { display: flex; gap: 6px; }
.header-profile__meta { grid-template-columns: 1fr 1fr; margin-top: 12px; }
.header-profile__table-head { display: grid; grid-template-columns: 1fr 1fr auto; gap: 8px; margin-top: 14px; color: var(--hydra-text-tertiary); font-size: 11px; }
.header-profile__footer { display: flex; align-items: center; gap: 10px; margin-top: 10px; }

.header-profile > .n-button {
  align-self: flex-start;
}

@media (max-width: 820px) {
  .setting-row {
    grid-template-columns: 1fr;
    gap: 10px;
  }

  .setting-row__control {
    justify-content: stretch;
    width: 100%;
  }

  .secret-row {
    flex-direction: column;
    align-items: stretch;
  }

  .notification-channel-row {
    flex-direction: column;
    align-items: stretch;
  }

  .notification-event-grid {
    grid-template-columns: 1fr;
  }
  .header-profile__meta,
  .header-profile__row {
    grid-template-columns: 1fr;
  }
  .header-profile__table-head { display: none; }
  .header-profile__footer { align-items: flex-start; flex-direction: column; }
}
</style>
