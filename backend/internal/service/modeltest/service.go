// Package modeltest 渠道模型可用性测试：向上游发送一次真实调用，
// 非流式失败时回退流式测试，并提取响应内容供管理后台预览。
package modeltest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/bodyrules"
	configservice "github.com/yangshoulai/hydra/internal/service/config"
	"github.com/yangshoulai/hydra/internal/service/convert"
	loggerutil "github.com/yangshoulai/hydra/internal/service/logger"
	"github.com/yangshoulai/hydra/internal/service/upstreamhttp"
)

const (
	// maxTestResponseBytes 测试响应读取上限：图片 base64 可达数 MB，留足余量的同时避免异常上游撑爆内存
	maxTestResponseBytes = 32 << 20
	// maxFailureBodyRunes 失败信息中附带的上游响应正文长度上限
	maxFailureBodyRunes = 2000
)

// ErrChannelNotFound 渠道不存在
var ErrChannelNotFound = errors.New("channel not found")

// InputError 请求参数或渠道配置不满足测试条件（对应 HTTP 400）
type InputError struct {
	Message string
}

func (e *InputError) Error() string { return e.Message }

func inputError(format string, args ...any) error {
	return &InputError{Message: fmt.Sprintf(format, args...)}
}

// Request 测试模型请求
type Request struct {
	ChannelModel string `json:"channel_model" binding:"required"`
	Model        string `json:"model"`
	EndpointType string `json:"endpoint_type" binding:"required"`
	// UpstreamType 协议转换的上游协议：nil 使用已保存的模型配置，空串表示不转换（用于测试未保存的修改）
	UpstreamType          *string `json:"upstream_type"`
	TestPrompt            string  `json:"test_prompt" binding:"omitempty,max=4000"`
	ImageData             string  `json:"image_data"`
	ImageSize             string  `json:"image_size" binding:"omitempty,max=50"`
	ImageQuality          string  `json:"image_quality" binding:"omitempty,max=50"`
	ClientHeaderProfileID string  `json:"client_header_profile_id" binding:"omitempty,max=64"`
}

// Response 测试模型响应
type Response struct {
	Success      bool       `json:"success"`
	Message      string     `json:"message"`
	ChannelModel string     `json:"channel_model"`
	Model        string     `json:"model"`
	Latency      string     `json:"latency,omitempty"` // 等于非流式延迟
	EndpointType string     `json:"endpoint_type"`
	UpstreamType string     `json:"upstream_type,omitempty"` // 发生协议转换时的上游协议
	NonStream    ModeResult `json:"non_stream"`
	Stream       ModeResult `json:"stream"`
}

// ModeResult 单种调用模式的测试结果
type ModeResult struct {
	Tested  bool             `json:"tested"`
	Success bool             `json:"success"`
	Message string           `json:"message"`
	Latency string           `json:"latency,omitempty"`
	Content *ResponseContent `json:"content,omitempty"`
}

// ResponseContent 渠道测试响应内容预览
type ResponseContent struct {
	Type     string `json:"type,omitempty"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Raw      string `json:"raw,omitempty"`
}

// testInput 单次上游调用的参数
type testInput struct {
	Converter           convert.Converter // 需要协议转换时非空
	Prompt              string
	ImageData           string
	ImageSize           string
	ImageQuality        string
	HeaderProfileID     string
	HeaderProfileName   string
	HeaderProfileValues map[string]string
}

// Service 渠道模型测试服务
type Service struct {
	channelRepo     *repository.ChannelRepository
	channelKeyRepo  *repository.ChannelKeyRepository
	modelConfigRepo *repository.ChannelModelConfigRepository
	settings        *configservice.SettingService
	httpClient      *upstreamhttp.HTTPClient
	logger          *slog.Logger
}

// NewService 创建渠道模型测试服务
func NewService(
	channelRepo *repository.ChannelRepository,
	channelKeyRepo *repository.ChannelKeyRepository,
	modelConfigRepo *repository.ChannelModelConfigRepository,
	settings *configservice.SettingService,
	httpClient *upstreamhttp.HTTPClient,
	logger *slog.Logger,
) *Service {
	if httpClient == nil {
		httpClient = upstreamhttp.NewHTTPClient(upstreamhttp.DefaultHTTPClientConfig(), logger)
	}
	return &Service{
		channelRepo:     channelRepo,
		channelKeyRepo:  channelKeyRepo,
		modelConfigRepo: modelConfigRepo,
		settings:        settings,
		httpClient:      httpClient,
		logger:          logger,
	}
}

// Test 测试渠道下的某个模型：先非流式调用，失败且端点支持时回退流式调用。
func (s *Service) Test(ctx context.Context, traceID string, channelID uint, req Request) (*Response, error) {
	channel, err := s.channelRepo.FindByID(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("查询渠道失败: %w", err)
	}
	if channel == nil {
		return nil, ErrChannelNotFound
	}

	// 模型配置用于默认的协议转换与测试提示词
	modelConfig, err := s.modelConfigRepo.FindByChannelAndChannelModel(ctx, channelID, req.ChannelModel)
	if err != nil {
		return nil, fmt.Errorf("查询渠道模型配置失败: %w", err)
	}

	apiKey, err := s.pickKey(ctx, channelID)
	if err != nil {
		return nil, err
	}
	input, err := s.buildInput(ctx, req, channel, modelConfig)
	if err != nil {
		return nil, err
	}
	upstreamType := ""
	if input.Converter != nil {
		upstreamType = input.Converter.UpstreamType()
	}

	nonStream, err := s.callUpstream(ctx, traceID, channel, apiKey, req.ChannelModel, req.EndpointType, false, input)
	if err != nil {
		return nil, fmt.Errorf("模型测试失败：%w", err)
	}

	stream := ModeResult{Message: "非流式测试成功，已跳过流式回退测试"}
	if !nonStream.Success {
		if supportsStreamTest(req.EndpointType) {
			stream, err = s.callUpstream(ctx, traceID, channel, apiKey, req.ChannelModel, req.EndpointType, true, input)
			if err != nil {
				return nil, fmt.Errorf("流式模型测试失败：%w", err)
			}
		} else {
			stream = ModeResult{Message: "该端点类型不支持流式测试，已跳过"}
		}
	}

	resp := &Response{
		Success:      nonStream.Success || (stream.Tested && stream.Success),
		Message:      buildCombinedTestMessage(nonStream.Success, nonStream.Message, stream),
		ChannelModel: req.ChannelModel,
		Model:        req.Model,
		Latency:      nonStream.Latency,
		EndpointType: req.EndpointType,
		UpstreamType: upstreamType,
		NonStream:    nonStream,
		Stream:       stream,
	}

	attrs := []any{
		slog.Uint64("channel_id", uint64(channelID)),
		slog.String("channel_name", channel.Name),
		slog.String("channel_model", req.ChannelModel),
		slog.String("model", req.Model),
		slog.Bool("non_stream_success", nonStream.Success),
		slog.String("non_stream_latency", nonStream.Latency),
		slog.Bool("stream_tested", stream.Tested),
		slog.Bool("stream_success", stream.Success),
		slog.String("stream_latency", stream.Latency),
		slog.String("client_header_profile_id", input.HeaderProfileID),
		slog.String("client_header_profile_name", input.HeaderProfileName),
	}
	if resp.Success {
		s.logger.Info("模型测试成功", attrs...)
	} else {
		attrs = append(attrs, slog.String("non_stream_message", nonStream.Message), slog.String("stream_message", stream.Message))
		s.logger.Warn("渠道模型测试失败", attrs...)
	}
	return resp, nil
}

// pickKey 选取渠道的第一个启用密钥
func (s *Service) pickKey(ctx context.Context, channelID uint) (string, error) {
	keys, err := s.channelKeyRepo.FindActiveByChannelID(ctx, channelID)
	if err != nil {
		return "", fmt.Errorf("查询渠道密钥失败: %w", err)
	}
	if len(keys) == 0 {
		return "", inputError("该渠道没有启用的密钥")
	}
	return keys[0].ChannelKeyValue, nil
}

// resolveConverter 确定测试使用的协议转换，与代理路由保持一致
func resolveConverter(req Request, modelConfig *models.ChannelModelConfig) (convert.Converter, error) {
	upstream := ""
	switch {
	case req.UpstreamType != nil:
		upstream = strings.TrimSpace(*req.UpstreamType)
	case modelConfig != nil:
		upstream = modelConfig.ProtocolMap[req.EndpointType]
	}
	if upstream == "" || upstream == req.EndpointType {
		return nil, nil
	}
	converter, ok := convert.Get(req.EndpointType, upstream)
	if !ok {
		return nil, inputError("不支持的协议转换：%s → %s", req.EndpointType, upstream)
	}
	return converter, nil
}

func (s *Service) buildInput(ctx context.Context, req Request, channel *models.Channel, modelConfig *models.ChannelModelConfig) (testInput, error) {
	imageSize, err := resolveImageTestSize(req.ImageSize)
	if err != nil {
		return testInput{}, &InputError{Message: err.Error()}
	}
	imageQuality, err := resolveImageTestQuality(req.ImageQuality)
	if err != nil {
		return testInput{}, &InputError{Message: err.Error()}
	}
	imageData := strings.TrimSpace(req.ImageData)
	if req.EndpointType == endpoint.TypeOpenAIImagesEdits && imageData == "" {
		return testInput{}, inputError("测试图片编辑接口需要先上传图片")
	}

	converter, err := resolveConverter(req, modelConfig)
	if err != nil {
		return testInput{}, err
	}
	input := testInput{
		Converter:    converter,
		Prompt:       s.resolvePrompt(ctx, req.TestPrompt, modelConfig),
		ImageData:    imageData,
		ImageSize:    imageSize,
		ImageQuality: imageQuality,
	}
	if s.settings != nil {
		// 未指定档案时沿用渠道配置，使测试与真实转发一致；渠道引用的档案已删除时忽略
		profileID := req.ClientHeaderProfileID
		fromChannel := profileID == "" && channel.ProxyHeaderProfileID != nil && *channel.ProxyHeaderProfileID != ""
		if fromChannel {
			profileID = *channel.ProxyHeaderProfileID
		}
		profile, ok := s.settings.GetModelTestClientHeaderProfile(ctx, profileID)
		if !ok && fromChannel {
			profile, ok = nil, true
		}
		if !ok {
			return testInput{}, inputError("所选的请求头档案不存在")
		}
		if profile != nil {
			input.HeaderProfileID = profile.ID
			input.HeaderProfileName = profile.Name
			input.HeaderProfileValues = profile.Headers
		}
	}
	return input, nil
}

// resolvePrompt 测试提示词优先级：请求 > 渠道模型配置 > 系统设置
func (s *Service) resolvePrompt(ctx context.Context, requestPrompt string, modelConfig *models.ChannelModelConfig) string {
	if prompt := strings.TrimSpace(requestPrompt); prompt != "" {
		return prompt
	}
	if modelConfig != nil {
		if prompt := strings.TrimSpace(modelConfig.TestPrompt); prompt != "" {
			return prompt
		}
	}
	if s.settings == nil {
		return "Hi"
	}
	return s.settings.GetModelTestPrompt(ctx)
}

func (s *Service) userAgent(ctx context.Context) string {
	if s.settings == nil {
		return models.DefaultModelTestUserAgent
	}
	return s.settings.GetModelTestUserAgent(ctx)
}

// callUpstream 发送一次测试调用。
//
// 返回的 error 仅表示请求无法构造或网络失败；上游返回错误状态或内容不合法时
// 以 ModeResult.Success=false 表达，便于前端展示上游原文。
func (s *Service) callUpstream(
	ctx context.Context,
	traceID string,
	channel *models.Channel,
	apiKey, upstreamModel, endpointType string,
	stream bool,
	input testInput,
) (ModeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	result := ModeResult{Tested: true}
	fail := func(message string, err error) (ModeResult, error) {
		result.Message = message
		return result, err
	}

	ep, err := endpoint.Get(endpointType)
	if err != nil {
		return fail(fmt.Sprintf("不支持的端点类型: %s", endpointType), err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.JoinURL(channel.BaseURL, ep.GetPath()), nil)
	if err != nil {
		return fail("无法创建测试请求", err)
	}
	if endpointType == endpoint.TypeOpenAIImagesEdits {
		if err := applyImageEditTestPayload(req, apiKey, upstreamModel, input.Prompt, input.ImageData, input.ImageSize, input.ImageQuality); err != nil {
			return fail(fmt.Sprintf("配置图像编辑测试请求异常: %v", err), err)
		}
	} else {
		if err := ep.ConfigureTestRequest(req, apiKey, upstreamModel); err != nil {
			return fail("配置测试请求异常", err)
		}
		if err := applyPromptToTestRequest(req, endpointType, input.Prompt); err != nil {
			return fail(fmt.Sprintf("设置测试提示词异常: %v", err), err)
		}
		if endpointType == endpoint.TypeOpenAIImagesGenerations {
			if err := applyImageGenerationTestOptions(req, input.ImageSize, input.ImageQuality); err != nil {
				return fail(fmt.Sprintf("设置图像生成测试参数异常: %v", err), err)
			}
		}
	}
	if stream {
		if err := applyStreamMode(req, endpointType); err != nil {
			return fail(fmt.Sprintf("配置流式测试请求异常: %v", err), err)
		}
	}
	if req, err = finalizeUpstreamRequest(req, channel, apiKey, upstreamModel, input.Converter, endpointType); err != nil {
		return fail(fmt.Sprintf("协议转换失败: %v", err), err)
	}
	upstreamhttp.ApplyUserAgent(req, s.userAgent(ctx))
	applyModelTestClientHeaders(req, input.HeaderProfileValues)

	startTime := time.Now()
	resp, err := s.httpClient.DoWithProxy(req, traceID, channel.UseProxy)
	if err != nil {
		return fail(fmt.Sprintf("请求失败: %v", err), err)
	}
	defer func() { _ = resp.Body.Close() }()
	result.Latency = fmt.Sprintf("%dms", time.Since(startTime).Milliseconds())

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes+1))
	if err != nil {
		return fail(fmt.Sprintf("无法读取响应内容: %v", err), err)
	}
	truncated := len(body) > maxTestResponseBytes
	if truncated {
		body = body[:maxTestResponseBytes]
	}
	rawBody := body
	var convertErr error
	if input.Converter != nil && endpoint.IsSuccessStatusCode(resp.StatusCode) {
		body, convertErr = convertTestResponse(input.Converter, body, upstreamModel, stream)
	}
	result.Content = buildResponseContent(endpointType, stream, body)

	logAttrs := []any{
		slog.String("component", "admin"),
		slog.String("event", "model_sync.test.completed"),
		slog.Uint64("channel_id", uint64(channel.ID)),
		slog.String("channel_name", channel.Name),
		slog.String("channel_model", upstreamModel),
		slog.String("endpoint_type", endpointType),
		slog.Bool("stream", stream),
		slog.String("url", loggerutil.SafeURLValueForLog(req.URL)),
		slog.Int("status_code", resp.StatusCode),
		slog.Bool("body_truncated", truncated),
		slog.String("client_header_profile_id", input.HeaderProfileID),
		slog.String("client_header_profile_name", input.HeaderProfileName),
		slog.Int("client_header_count", len(input.HeaderProfileValues)),
	}
	logAttrs = append(logAttrs, loggerutil.ResponseBodyLogAttrs(rawBody)...)
	s.logger.Info("模型测试完成", logAttrs...)

	if truncated {
		result.Message = fmt.Sprintf("上游响应超过 %d MiB 上限，已中止读取", maxTestResponseBytes>>20)
		return result, nil
	}

	bodyText := truncatePreviewText(string(rawBody), maxFailureBodyRunes)
	prefix := ""
	if stream {
		prefix = "流式"
	}
	var valid bool
	var errMsg string
	if stream {
		valid, errMsg = validateStreamTestResponse(resp.StatusCode, body)
	} else {
		valid, errMsg = ep.ValidateResponse(resp.StatusCode, body)
	}
	switch {
	case convertErr != nil:
		result.Message = fmt.Sprintf("%s协议转换失败: %v（上游响应：%s）", prefix, convertErr, bodyText)
	case valid:
		result.Success = true
		result.Message = prefix + "模型测试成功"
	case resp.StatusCode != http.StatusOK:
		result.Message = fmt.Sprintf("%s上游返回 HTTP %d：%s", prefix, resp.StatusCode, bodyText)
	default:
		result.Message = fmt.Sprintf("%s模型测试失败：%s（上游响应：%s）", prefix, errMsg, bodyText)
	}
	return result, nil
}

// finalizeUpstreamRequest 按需转换协议并应用渠道的请求体改写规则，与代理转发使用相同的处理顺序
func finalizeUpstreamRequest(
	req *http.Request, channel *models.Channel, apiKey, upstreamModel string,
	converter convert.Converter, endpointType string,
) (*http.Request, error) {
	if converter == nil && len(channel.BodyRules) == 0 {
		return req, nil
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	if converter != nil {
		ep, err := endpoint.Get(converter.UpstreamType())
		if err != nil {
			return nil, err
		}
		if body, err = converter.ConvertRequest(body, upstreamModel); err != nil {
			return nil, err
		}
		converted, err := http.NewRequestWithContext(req.Context(), http.MethodPost, endpoint.JoinURL(channel.BaseURL, ep.GetPath()), nil)
		if err != nil {
			return nil, err
		}
		converted.Header.Set("Content-Type", "application/json")
		if body, err = ep.ConfigureRequest(converted, apiKey, upstreamModel, body); err != nil {
			return nil, err
		}
		req, endpointType = converted, ep.GetType()
	}
	body, _ = bodyrules.Apply(body, req.Header.Get("Content-Type"), endpointType, channel.BodyRules)
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	return req, nil
}

func convertTestResponse(converter convert.Converter, body []byte, model string, stream bool) ([]byte, error) {
	if !stream {
		return converter.ConvertResponse(body, model, nil)
	}
	return io.ReadAll(converter.ConvertStream(io.NopCloser(bytes.NewReader(body)), model, nil))
}

// callTimeout 单次测试或重放的时限；图片等模型生成较慢，因此留得较宽
const callTimeout = 5 * time.Minute
