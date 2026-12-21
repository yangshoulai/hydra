// Package balance 定期查询上游渠道密钥余额，余额不足时通知，可选在耗尽时自动停用密钥。
package balance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	notificationService "github.com/yangshoulai/hydra/internal/service/notification"
	"github.com/yangshoulai/hydra/internal/service/upstreamhttp"
)

const (
	queryTimeout    = 15 * time.Second
	maxResponseSize = 1 << 20
)

// Result 单个密钥的余额查询结果
type Result struct {
	KeyID    uint     `json:"key_id"`
	Balance  *float64 `json:"balance"`
	Currency string   `json:"currency"`
	Error    string   `json:"error,omitempty"`
}

// KeyDisabler 停用密钥（同时清理熔断器等内存状态）
type KeyDisabler interface {
	RemoveKeyBreaker(keyID uint)
}

// Service 余额查询服务
type Service struct {
	logger     *slog.Logger
	channels   *repository.ChannelRepository
	keys       *repository.ChannelKeyRepository
	httpClient *upstreamhttp.HTTPClient
	notifier   *notificationService.Service
	breakers   KeyDisabler
}

// NewService 创建余额查询服务
func NewService(logger *slog.Logger, channels *repository.ChannelRepository, keys *repository.ChannelKeyRepository,
	httpClient *upstreamhttp.HTTPClient, notifier *notificationService.Service, breakers KeyDisabler) *Service {
	return &Service{logger: logger, channels: channels, keys: keys, httpClient: httpClient, notifier: notifier, breakers: breakers}
}

// RefreshAll 查询所有配置了余额提供方的启用渠道（后台任务调用）
func (s *Service) RefreshAll(ctx context.Context) error {
	channels, err := s.channels.FindAll(ctx)
	if err != nil {
		return err
	}
	for i := range channels {
		channel := channels[i]
		if channel.BalanceProvider == "" || !channel.IsActive() {
			continue
		}
		s.RefreshChannel(ctx, channel)
	}
	return nil
}

// RefreshChannel 查询单个渠道全部启用密钥的余额并落库
func (s *Service) RefreshChannel(ctx context.Context, channel *models.Channel) []Result {
	results := make([]Result, 0, len(channel.ChannelKeys))
	if channel.BalanceProvider == "" {
		return results
	}
	for _, key := range channel.ChannelKeys {
		if !key.IsActive() {
			continue
		}
		result := s.queryKey(ctx, channel, key)
		results = append(results, result)
		if err := s.keys.UpdateBalance(ctx, key.ID, result.Balance, result.Currency, result.Error, time.Now().UTC()); err != nil {
			s.logger.Warn("保存密钥余额失败", slog.Uint64("key_id", uint64(key.ID)), slog.String("error", err.Error()))
		}
		s.handleThreshold(ctx, channel, key, result)
	}
	return results
}

func (s *Service) handleThreshold(ctx context.Context, channel *models.Channel, key models.ChannelKey, result Result) {
	if result.Balance == nil {
		return
	}
	balance := *result.Balance
	label := key.Remark
	if label == "" {
		label = fmt.Sprintf("#%d", key.ID)
	}
	if balance <= 0 && channel.BalanceAutoDisable {
		if err := s.keys.UpdateStatus(ctx, key.ID, "inactive"); err == nil {
			if s.breakers != nil {
				s.breakers.RemoveKeyBreaker(key.ID)
			}
			s.logger.Info("密钥余额耗尽，已自动停用", slog.Uint64("key_id", uint64(key.ID)), slog.Uint64("channel_id", uint64(channel.ID)))
		}
	}
	if channel.BalanceThreshold == nil || balance >= *channel.BalanceThreshold || s.notifier == nil {
		return
	}
	action := "请及时充值"
	if balance <= 0 && channel.BalanceAutoDisable {
		action = "余额已耗尽，密钥已自动停用"
	}
	s.notifier.NotifyAsync(notificationService.Event{
		Type: models.NotificationEventKeyBalanceLow, Title: "渠道密钥余额不足", CreatedAt: time.Now(),
		DedupKey: fmt.Sprintf("%d", key.ID), DedupWindow: 12 * time.Hour,
		Fields: []notificationService.Field{
			{Name: "渠道", Value: fmt.Sprintf("%s (#%d)", channel.Name, channel.ID)},
			{Name: "密钥", Value: label},
			{Name: "余额", Value: fmt.Sprintf("%.4f %s", balance, result.Currency)},
			{Name: "阈值", Value: fmt.Sprintf("%.4f", *channel.BalanceThreshold)},
			{Name: "处理", Value: action},
		},
	})
}

func (s *Service) queryKey(ctx context.Context, channel *models.Channel, key models.ChannelKey) Result {
	result := Result{KeyID: key.ID}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	balance, currency, err := s.fetch(ctx, channel, key.ChannelKeyValue)
	if err != nil {
		result.Error = truncate(err.Error(), 300)
		return result
	}
	result.Balance = &balance
	result.Currency = currency
	return result
}

func (s *Service) fetch(ctx context.Context, channel *models.Channel, apiKey string) (float64, string, error) {
	base := strings.TrimRight(channel.BaseURL, "/")
	switch channel.BalanceProvider {
	case models.BalanceProviderOpenRouter:
		var body struct {
			Data struct {
				TotalCredits float64 `json:"total_credits"`
				TotalUsage   float64 `json:"total_usage"`
			} `json:"data"`
		}
		if err := s.getJSON(ctx, channel, base+"/v1/credits", apiKey, &body); err != nil {
			return 0, "", err
		}
		return body.Data.TotalCredits - body.Data.TotalUsage, "USD", nil
	case models.BalanceProviderDeepSeek:
		var body struct {
			BalanceInfos []struct {
				Currency     string `json:"currency"`
				TotalBalance string `json:"total_balance"`
			} `json:"balance_infos"`
		}
		if err := s.getJSON(ctx, channel, base+"/user/balance", apiKey, &body); err != nil {
			return 0, "", err
		}
		if len(body.BalanceInfos) == 0 {
			return 0, "", errors.New("响应中没有余额信息")
		}
		var amount float64
		if _, err := fmt.Sscanf(body.BalanceInfos[0].TotalBalance, "%g", &amount); err != nil {
			return 0, "", fmt.Errorf("解析余额失败: %w", err)
		}
		return amount, body.BalanceInfos[0].Currency, nil
	case models.BalanceProviderSiliconFlow:
		var body struct {
			Data struct {
				TotalBalance string `json:"totalBalance"`
			} `json:"data"`
		}
		if err := s.getJSON(ctx, channel, base+"/v1/user/info", apiKey, &body); err != nil {
			return 0, "", err
		}
		var amount float64
		if _, err := fmt.Sscanf(body.Data.TotalBalance, "%g", &amount); err != nil {
			return 0, "", fmt.Errorf("解析余额失败: %w", err)
		}
		return amount, "CNY", nil
	case models.BalanceProviderMoonshot:
		var body struct {
			Data struct {
				AvailableBalance float64 `json:"available_balance"`
			} `json:"data"`
		}
		if err := s.getJSON(ctx, channel, base+"/v1/users/me/balance", apiKey, &body); err != nil {
			return 0, "", err
		}
		return body.Data.AvailableBalance, "CNY", nil
	case models.BalanceProviderOpenAICompatible:
		var sub struct {
			HardLimitUSD float64 `json:"hard_limit_usd"`
		}
		if err := s.getJSON(ctx, channel, base+"/v1/dashboard/billing/subscription", apiKey, &sub); err != nil {
			return 0, "", err
		}
		now := time.Now()
		usageURL := fmt.Sprintf("%s/v1/dashboard/billing/usage?start_date=%s&end_date=%s", base,
			now.AddDate(0, 0, -99).Format("2006-01-02"), now.AddDate(0, 0, 1).Format("2006-01-02"))
		var usage struct {
			TotalUsage float64 `json:"total_usage"` // 美分
		}
		if err := s.getJSON(ctx, channel, usageURL, apiKey, &usage); err != nil {
			return 0, "", err
		}
		return sub.HardLimitUSD - usage.TotalUsage/100, "USD", nil
	default:
		return 0, "", fmt.Errorf("不支持的余额查询方式：%s", channel.BalanceProvider)
	}
}

func (s *Service) getJSON(ctx context.Context, channel *models.Channel, url, apiKey string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.DoWithProxy(req, "", channel.UseProxy)
	if err != nil {
		return fmt.Errorf("请求余额接口失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return fmt.Errorf("读取余额响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("余额接口返回 HTTP %d: %s", resp.StatusCode, truncate(strings.TrimSpace(string(body)), 200))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("解析余额响应失败: %w", err)
	}
	return nil
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}
