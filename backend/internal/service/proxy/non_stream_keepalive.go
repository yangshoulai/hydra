package proxy

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	configService "github.com/yangshoulai/hydra/internal/service/config"
)

type nonStreamResponseResult struct {
	resp *http.Response
	err  error
}

type nonStreamBodyResult struct {
	body []byte
	err  error
}

type nonStreamKeepaliveController struct {
	ps       *ProxyService
	c        *gin.Context
	proxyCtx *ProxyContext
	cfg      configService.NonStreamKeepaliveConfig

	committed bool

	firstTimer *time.Timer
	firstC     <-chan time.Time
	ticker     *time.Ticker
	tickerC    <-chan time.Time
}

func newNonStreamKeepaliveController(
	ps *ProxyService,
	c *gin.Context,
	proxyCtx *ProxyContext,
	cfg configService.NonStreamKeepaliveConfig,
) *nonStreamKeepaliveController {
	delay := cfg.FirstDelay - time.Since(proxyCtx.StartTime)
	if delay < 0 {
		delay = 0
	}

	firstTimer := time.NewTimer(delay)
	return &nonStreamKeepaliveController{
		committed:  proxyCtx.ResponseStatusLocked, // 前一次尝试可能已经提交过响应头
		ps:         ps,
		c:          c,
		proxyCtx:   proxyCtx,
		cfg:        cfg,
		firstTimer: firstTimer,
		firstC:     firstTimer.C,
	}
}

func (kc *nonStreamKeepaliveController) stop() {
	if kc.firstTimer != nil {
		if !kc.firstTimer.Stop() {
			select {
			case <-kc.firstTimer.C:
			default:
			}
		}
	}
	if kc.ticker != nil {
		kc.ticker.Stop()
	}
}

func (kc *nonStreamKeepaliveController) waitForResponse(resultCh <-chan nonStreamResponseResult) (nonStreamResponseResult, error) {
	for {
		select {
		case <-kc.c.Request.Context().Done():
			return nonStreamResponseResult{}, kc.c.Request.Context().Err()
		case <-kc.firstC:
			if err := kc.handleKeepaliveTick(); err != nil {
				return nonStreamResponseResult{}, err
			}
		case <-kc.tickerC:
			if err := kc.writeKeepaliveWhitespace(); err != nil {
				return nonStreamResponseResult{}, err
			}
		case result := <-resultCh:
			return result, nil
		}
	}
}

func (kc *nonStreamKeepaliveController) waitForBody(resultCh <-chan nonStreamBodyResult) (nonStreamBodyResult, error) {
	for {
		select {
		case <-kc.c.Request.Context().Done():
			return nonStreamBodyResult{}, kc.c.Request.Context().Err()
		case <-kc.firstC:
			if err := kc.handleKeepaliveTick(); err != nil {
				return nonStreamBodyResult{}, err
			}
		case <-kc.tickerC:
			if err := kc.writeKeepaliveWhitespace(); err != nil {
				return nonStreamBodyResult{}, err
			}
		case result := <-resultCh:
			return result, nil
		}
	}
}

func (kc *nonStreamKeepaliveController) handleKeepaliveTick() error {
	kc.firstC = nil
	if kc.firstTimer != nil {
		if !kc.firstTimer.Stop() {
			select {
			case <-kc.firstTimer.C:
			default:
			}
		}
		kc.firstTimer = nil
	}

	if err := kc.writeKeepaliveWhitespace(); err != nil {
		return err
	}

	if kc.cfg.Interval > 0 {
		kc.ticker = time.NewTicker(kc.cfg.Interval)
		kc.tickerC = kc.ticker.C
	}
	return nil
}

func (kc *nonStreamKeepaliveController) writeKeepaliveWhitespace() error {
	flusher, ok := kc.c.Writer.(http.Flusher)
	if !ok {
		return io.ErrUnexpectedEOF
	}

	if !kc.committed {
		kc.c.Header("Content-Type", "application/json; charset=utf-8")
		kc.c.Header("Cache-Control", "no-cache, no-transform")
		kc.c.Header("X-Accel-Buffering", "no")
		kc.c.Status(http.StatusOK)
		kc.proxyCtx.ResponseStatusLocked = true
		kc.committed = true
		kc.ps.logTraceInfo(kc.proxyCtx.TraceID, "非流式保活已提交响应状态码",
			slog.Duration("first_delay", kc.cfg.FirstDelay),
			slog.Duration("interval", kc.cfg.Interval),
			slog.Duration("elapsed", time.Since(kc.proxyCtx.StartTime)),
		)
	}

	if _, err := kc.c.Writer.Write([]byte("\n")); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

// handleNonStreamAttemptWithKeepalive 为非流式请求提供 JSON whitespace 保活。
// 保活只写出 JSON 允许的空白字符，因此即使状态码已锁定为 200，失败后仍可换渠道重试；
// 全部失败时在响应体中返回错误 JSON。
func (ps *ProxyService) handleNonStreamAttemptWithKeepalive(
	c *gin.Context,
	proxyCtx *ProxyContext,
	routeResult *RouteResult,
	upstreamReq *http.Request,
	cfg configService.NonStreamKeepaliveConfig,
) error {
	attempt := proxyCtx.CurrentAttempt()
	keepalive := newNonStreamKeepaliveController(ps, c, proxyCtx, cfg)
	defer keepalive.stop()

	stopCh := make(chan struct{})
	defer close(stopCh)

	respCh := make(chan nonStreamResponseResult)
	go func() {
		resp, err := ps.httpClient.DoWithProxy(upstreamReq, proxyCtx.TraceID, routeResult.Channel.UseProxy)
		result := nonStreamResponseResult{resp: resp, err: err}
		select {
		case respCh <- result:
		case <-stopCh:
			drainAndCloseBody(resp)
		}
	}()

	respResult, waitErr := keepalive.waitForResponse(respCh)
	if waitErr != nil {
		return ps.handleNonStreamKeepaliveWaitError(c, proxyCtx, routeResult, attempt, waitErr)
	}

	upstreamResp := respResult.resp
	if respResult.err == nil && upstreamResp == nil {
		respResult.err = ErrUpstreamCallFailed
	}

	if isClientCancelled(c, respResult.err) {
		if upstreamResp != nil {
			ps.captureUpstreamResponse(attempt, upstreamResp, false)
		}
		drainAndCloseBody(upstreamResp)
		ps.finalizeAttempt(attempt, upstreamResp, false, "client cancelled")
		return ps.markClientCancelled(c, proxyCtx, respResult.err)
	}
	if ps.isTotalBudgetExceeded(c, proxyCtx, respResult.err) {
		if upstreamResp != nil {
			ps.captureUpstreamResponse(attempt, upstreamResp, false)
		}
		drainAndCloseBody(upstreamResp)
		ps.finalizeAttempt(attempt, upstreamResp, false, ErrRequestTotalTimeout.Error())
		return ps.finishTotalBudgetExceeded(c, proxyCtx, routeResult, attempt, respResult.err)
	}

	failureType, failureScope, errMsg := ps.classifyResponseErrorWithBody(proxyCtx, upstreamResp, respResult.err)
	if failureType != FailureTypeNone {
		ps.applyUpstreamRetryAfter(proxyCtx, routeResult, upstreamResp, errMsg)
		ps.captureUpstreamResponse(attempt, upstreamResp, proxyCtx.DebugMode)
		drainAndCloseBody(upstreamResp)
		ps.markAttemptRetry(attempt, upstreamResp, failureType, failureScope, stageUpstreamCall, errMsg)
		return NewRetryableProxyError(NewUpstreamCallError(errMsg), failureType, failureScope, stageUpstreamCall)
	}

	if attempt != nil {
		attempt.UpstreamResponseHeaders = upstreamResp.Header.Clone()
		attempt.UpstreamStatusCode = upstreamResp.StatusCode
	}

	bodyCh := make(chan nonStreamBodyResult)
	go func(body io.ReadCloser) {
		bodyBytes, readErr := readResponseBody(body, ps.getMaxResponseBytes())
		_ = body.Close()
		result := nonStreamBodyResult{body: bodyBytes, err: readErr}
		select {
		case bodyCh <- result:
		case <-stopCh:
		}
	}(upstreamResp.Body)

	bodyResult, waitErr := keepalive.waitForBody(bodyCh)
	if waitErr != nil {
		_ = upstreamResp.Body.Close()
		return ps.handleNonStreamKeepaliveWaitError(c, proxyCtx, routeResult, attempt, waitErr)
	}

	return ps.finishNonStreamBody(c, proxyCtx, routeResult, upstreamResp, bodyResult.body, bodyResult.err)
}

func (ps *ProxyService) handleNonStreamKeepaliveWaitError(
	c *gin.Context,
	proxyCtx *ProxyContext,
	routeResult *RouteResult,
	attempt *AttemptRecord,
	err error,
) error {
	if ps.isTotalBudgetExceeded(c, proxyCtx, err) {
		ps.finalizeAttempt(attempt, nil, false, ErrRequestTotalTimeout.Error())
		return ps.finishTotalBudgetExceeded(c, proxyCtx, routeResult, attempt, err)
	}
	// 等待期间的其余错误来自向客户端写保活数据失败，等同于客户端断开
	ps.finalizeAttempt(attempt, nil, false, "client cancelled")
	return ps.markClientCancelled(c, proxyCtx, err)
}

// finishNonStreamBody 处理读取完成的非流式响应：用量采集 → 错误识别与协议转换 → 转发 → 成功统计
func (ps *ProxyService) finishNonStreamBody(
	c *gin.Context,
	proxyCtx *ProxyContext,
	routeResult *RouteResult,
	upstreamResp *http.Response,
	body []byte,
	readErr error,
) error {
	attempt := proxyCtx.CurrentAttempt()
	committed := proxyCtx.ResponseStatusLocked
	ps.captureAttemptUsage(proxyCtx, attempt, routeResult, body)

	if readErr != nil {
		if ps.isTotalBudgetExceeded(c, proxyCtx, readErr) {
			ps.finalizeAttempt(attempt, upstreamResp, false, ErrRequestTotalTimeout.Error())
			return ps.finishTotalBudgetExceeded(c, proxyCtx, routeResult, attempt, readErr)
		}
		if isClientCancelled(c, readErr) {
			ps.finalizeAttempt(attempt, upstreamResp, false, "client cancelled")
			return ps.markClientCancelled(c, proxyCtx, readErr)
		}
		ps.markAttemptRetry(attempt, upstreamResp, FailureTypeSoft, FailureScopeModelConfig, stageNonStreamRead, readErr.Error())
		return NewRetryableProxyError(readErr, FailureTypeSoft, FailureScopeModelConfig, stageNonStreamRead)
	}

	if attempt != nil {
		attempt.UpstreamResponseBodySize = int64(len(body))
	}
	if attempt != nil && proxyCtx.DebugMode {
		attempt.UpstreamResponseBody = append([]byte(nil), body...)
	}

	body, convertErr := ps.convertNonStreamBody(proxyCtx, routeResult, upstreamResp, body)
	if convertErr != nil {
		ps.markAttemptRetry(attempt, upstreamResp, FailureTypeSoft, FailureScopeModelConfig, stageResponseInvalid, convertErr.Error())
		return NewRetryableProxyError(convertErr, FailureTypeSoft, FailureScopeModelConfig, stageResponseInvalid)
	}

	responseReadyAt := time.Now()
	var (
		forwardResult *NonStreamForwardResult
		forwardErr    error
	)
	if committed {
		preparedBody := ps.responseForwarder.prepareNonStreamBody(
			upstreamResp, body, routeResult.ChannelModel, routeResult.Model,
		)
		forwardResult, forwardErr = ps.responseForwarder.ForwardLockedNonStreamBody(c, preparedBody)
	} else {
		forwardResult, forwardErr = ps.responseForwarder.ForwardNonStreamResponse(
			c, upstreamResp, body, routeResult.ChannelModel, routeResult.Model, proxyCtx.TraceID,
		)
	}

	if forwardErr != nil {
		if ps.isTotalBudgetExceeded(c, proxyCtx, forwardErr) {
			ps.finalizeAttempt(attempt, upstreamResp, false, ErrRequestTotalTimeout.Error())
			return ps.finishTotalBudgetExceeded(c, proxyCtx, routeResult, attempt, forwardErr)
		}
		// 完整响应已经拿到，写出失败只可能是客户端断开
		ps.finalizeAttempt(attempt, upstreamResp, false, "client cancelled")
		return ps.markClientCancelled(c, proxyCtx, forwardErr)
	}

	if proxyCtx.DebugMode {
		proxyCtx.ResponseBody = []byte(forwardResult.ResponseBody)
	}
	if len(body) > 0 {
		first := responseReadyAt.Sub(proxyCtx.StartTime).Milliseconds()
		proxyCtx.FirstContentMS = &first
	}
	ps.finalizeAttempt(attempt, upstreamResp, true, "")

	promptTokens, completionTokens := ps.recordAttemptSuccess(c, proxyCtx, routeResult, forwardResult.ResponseBody, false)
	ps.logTraceInfo(proxyCtx.TraceID, "上游响应处理完成（非流式）",
		slog.Int("attempt", attemptNumber(attempt)),
		slog.Duration("duration", time.Since(proxyCtx.AttemptStartTime)),
		slog.Bool("keepalive_committed", committed),
		slog.Int64("prompt_tokens", promptTokens),
		slog.Int64("completion_tokens", completionTokens),
	)
	return nil
}
