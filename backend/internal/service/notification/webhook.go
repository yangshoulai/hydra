package notification

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
)

type webhookConfig struct {
	URL    string
	Format string
	Secret string
}

func (cfg webhookConfig) ready() bool {
	return strings.TrimSpace(cfg.URL) != ""
}

// TestWebhook 使用临时配置发送测试消息，不依赖已保存设置。
func (s *Service) TestWebhook(ctx context.Context, rawURL, format, secret string) error {
	if s == nil {
		return fmt.Errorf("通知服务未初始化")
	}
	cfg := webhookConfig{URL: strings.TrimSpace(rawURL), Format: strings.TrimSpace(format), Secret: strings.TrimSpace(secret)}
	if !cfg.ready() {
		return fmt.Errorf("Webhook 地址不能为空")
	}
	return s.sendWebhook(ctx, cfg, Event{
		Type:      "test",
		Title:     "测试通知",
		Fields:    []Field{{Name: "结果", Value: "Hydra 已成功连接 Webhook 通知渠道"}},
		CreatedAt: time.Now(),
	})
}

func (s *Service) sendWebhook(ctx context.Context, cfg webhookConfig, event Event) error {
	if !cfg.ready() {
		return fmt.Errorf("Webhook 配置未完成")
	}
	target, err := url.Parse(cfg.URL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return fmt.Errorf("Webhook 地址无效")
	}
	payload, err := buildWebhookPayload(cfg, target, event, time.Now())
	if err != nil {
		return err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("构造 Webhook 请求失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("创建 Webhook 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Hydra-Notifier/1.0")
	if cfg.Format == models.WebhookFormatGeneric && cfg.Secret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.Secret))
		mac.Write(body)
		req.Header.Set("X-Hydra-Signature", "sha256="+fmt.Sprintf("%x", mac.Sum(nil)))
	}

	resp, err := s.client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("调用 Webhook 失败: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Webhook 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return checkWebhookBusinessError(cfg.Format, respBody)
}

// buildWebhookPayload 按目标平台格式构造消息体；飞书/钉钉加签按各自官方规则计算。
func buildWebhookPayload(cfg webhookConfig, target *url.URL, event Event, now time.Time) (any, error) {
	text := formatPlainMessage(event)
	switch cfg.Format {
	case models.WebhookFormatFeishu:
		payload := map[string]any{"msg_type": "text", "content": map[string]string{"text": text}}
		if cfg.Secret != "" {
			timestamp := strconv.FormatInt(now.Unix(), 10)
			mac := hmac.New(sha256.New, []byte(timestamp+"\n"+cfg.Secret))
			payload["timestamp"] = timestamp
			payload["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
		return payload, nil
	case models.WebhookFormatWeCom:
		return map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}, nil
	case models.WebhookFormatDingTalk:
		if cfg.Secret != "" {
			timestamp := strconv.FormatInt(now.UnixMilli(), 10)
			mac := hmac.New(sha256.New, []byte(cfg.Secret))
			mac.Write([]byte(timestamp + "\n" + cfg.Secret))
			query := target.Query()
			query.Set("timestamp", timestamp)
			query.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			target.RawQuery = query.Encode()
		}
		return map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}, nil
	default:
		fields := make([]map[string]string, 0, len(event.Fields))
		for _, field := range event.Fields {
			if strings.TrimSpace(field.Value) == "" {
				continue
			}
			fields = append(fields, map[string]string{"name": field.Name, "value": field.Value})
		}
		created := event.CreatedAt
		if created.IsZero() {
			created = now
		}
		return map[string]any{
			"source":     "hydra",
			"event":      event.Type,
			"title":      eventTitle(event),
			"created_at": created.UTC().Format(time.RFC3339),
			"fields":     fields,
			"text":       text,
		}, nil
	}
}

// checkWebhookBusinessError 飞书/企业微信/钉钉在 HTTP 200 内返回业务错误码。
func checkWebhookBusinessError(format string, body []byte) error {
	if format == models.WebhookFormatGeneric || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	var parsed struct {
		Code    *int   `json:"code"`
		Msg     string `json:"msg"`
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	if parsed.Code != nil && *parsed.Code != 0 {
		return fmt.Errorf("Webhook 返回错误 %d: %s", *parsed.Code, parsed.Msg)
	}
	if parsed.ErrCode != nil && *parsed.ErrCode != 0 {
		return fmt.Errorf("Webhook 返回错误 %d: %s", *parsed.ErrCode, parsed.ErrMsg)
	}
	return nil
}

func eventTitle(event Event) string {
	title := strings.TrimSpace(event.Title)
	if title == "" {
		title = notificationEventLabel(event.Type)
	}
	return title
}

// formatPlainMessage 纯文本消息（Webhook 使用，不做 Markdown 转义）。
func formatPlainMessage(event Event) string {
	created := event.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	lines := []string{
		"【Hydra 通知】" + eventTitle(event),
		"时间：" + created.Format("2006-01-02 15:04:05"),
	}
	count := 0
	for _, field := range event.Fields {
		if count >= maxRenderedFieldLineCount {
			break
		}
		name := singleLine(strings.TrimSpace(field.Name))
		value := strings.TrimSpace(field.Value)
		if name == "" || value == "" {
			continue
		}
		lines = append(lines, name+"："+truncate(value, maxFieldValueLength))
		count++
	}
	return truncate(strings.Join(lines, "\n"), maxMessageLength)
}
