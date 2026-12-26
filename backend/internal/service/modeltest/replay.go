package modeltest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/service/bodyrules"
	"github.com/yangshoulai/hydra/internal/service/convert"
	"github.com/yangshoulai/hydra/internal/service/upstreamhttp"
)

const maxReplayPreviewBytes = 64 << 10

// ReplayRequest 使用历史请求体对指定渠道模型配置重新发起一次调用
type ReplayRequest struct {
	ModelConfigID uint
	EndpointType  string // 原请求的客户端端点类型
	Body          []byte // 原始客户端请求体
	ContentType   string
}

// ReplayResult 重放结果
type ReplayResult struct {
	Success        bool              `json:"success"`
	StatusCode     int               `json:"status_code"`
	LatencyMS      int64             `json:"latency_ms"`
	ChannelID      uint              `json:"channel_id"`
	ChannelName    string            `json:"channel_name"`
	ChannelModel   string            `json:"channel_model"`
	UpstreamURL    string            `json:"upstream_url"`
	UpstreamType   string            `json:"upstream_type"`
	Message        string            `json:"message"`
	ResponseHeader map[string]string `json:"response_headers"`
	ResponseBody   string            `json:"response_body"`
	Truncated      bool              `json:"truncated"`
}

// Replay 重放请求：按模型配置替换模型名、必要时做协议转换，并应用渠道的请求体改写规则。
// 不经过负载均衡与熔断器，也不写请求日志，结果仅用于排障对比。
func (s *Service) Replay(ctx context.Context, traceID string, req ReplayRequest) (*ReplayResult, error) {
	config, err := s.modelConfigRepo.FindByID(ctx, req.ModelConfigID)
	if err != nil {
		return nil, fmt.Errorf("查询渠道模型配置失败: %w", err)
	}
	if config == nil {
		return nil, inputError("渠道模型配置不存在")
	}
	channel, err := s.channelRepo.FindByID(ctx, config.ChannelID)
	if err != nil {
		return nil, fmt.Errorf("查询渠道失败: %w", err)
	}
	if channel == nil {
		return nil, ErrChannelNotFound
	}
	apiKey, err := s.pickKey(ctx, channel.ID)
	if err != nil {
		return nil, err
	}

	body := req.Body
	targetType := req.EndpointType
	if upstream := config.ProtocolMap[req.EndpointType]; upstream != "" {
		if converter, ok := convert.Get(req.EndpointType, upstream); ok {
			converted, err := converter.ConvertRequest(body, config.ChannelModel)
			if err != nil {
				return nil, inputError("协议转换失败: %s", err.Error())
			}
			body = converted
			targetType = upstream
			req.ContentType = "application/json"
		}
	}
	ep, err := endpoint.Get(targetType)
	if err != nil {
		return nil, inputError("不支持的端点类型: %s", targetType)
	}
	url := endpoint.JoinURL(channel.BaseURL, ep.GetPath())
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, err
	}
	contentType := req.ContentType
	if contentType == "" {
		contentType = "application/json"
	}
	httpReq.Header.Set("Content-Type", contentType)
	upstreamhttp.ApplyUserAgent(httpReq, s.userAgent(ctx))
	finalBody, err := ep.ConfigureRequest(httpReq, apiKey, config.ChannelModel, body)
	if err != nil {
		return nil, inputError("构造上游请求失败: %s", err.Error())
	}
	finalBody, _ = bodyrules.Apply(finalBody, contentType, targetType, channel.BodyRules)
	httpReq.Body = io.NopCloser(bytes.NewReader(finalBody))
	httpReq.ContentLength = int64(len(finalBody))

	result := &ReplayResult{
		ChannelID: channel.ID, ChannelName: channel.Name, ChannelModel: config.ChannelModel,
		UpstreamURL: url, UpstreamType: targetType, ResponseHeader: map[string]string{},
	}
	started := time.Now()
	resp, err := s.httpClient.DoWithProxy(httpReq, traceID, channel.UseProxy)
	result.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Message = "上游调用失败: " + err.Error()
		return result, nil
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxReplayPreviewBytes+1))
	result.LatencyMS = time.Since(started).Milliseconds()
	if len(data) > maxReplayPreviewBytes {
		data = data[:maxReplayPreviewBytes]
		result.Truncated = true
	}
	result.StatusCode = resp.StatusCode
	for _, name := range []string{"Content-Type", "X-Request-Id", "Retry-After", "X-Ratelimit-Remaining-Requests", "X-Ratelimit-Remaining-Tokens"} {
		if value := resp.Header.Get(name); value != "" {
			result.ResponseHeader[name] = value
		}
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "audio/") {
		result.ResponseBody = fmt.Sprintf("[音频数据 %d 字节]", len(data))
	} else {
		result.ResponseBody = string(data)
	}
	if readErr != nil {
		result.Message = "读取响应失败: " + readErr.Error()
		return result, nil
	}
	result.Success = resp.StatusCode >= 200 && resp.StatusCode < 300
	if result.Success {
		result.Message = "重放成功"
	} else {
		result.Message = fmt.Sprintf("上游返回 HTTP %d", resp.StatusCode)
	}
	return result, nil
}
