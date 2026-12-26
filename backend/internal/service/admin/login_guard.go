package admin

import (
	"sync"
	"time"
)

const (
	loginFailureLimit  = 10
	loginFailureWindow = 15 * time.Minute
	loginGuardMaxKeys  = 10000
)

type loginFailures struct {
	count int
	since time.Time
}

// LoginGuard 按来源限制登录失败次数，防止暴力破解。状态仅保存在内存中，重启后清空。
type LoginGuard struct {
	mu       sync.Mutex
	failures map[string]loginFailures
	now      func() time.Time
}

// NewLoginGuard 创建登录失败限制器
func NewLoginGuard() *LoginGuard {
	return &LoginGuard{failures: make(map[string]loginFailures), now: time.Now}
}

// RetryAfter 返回还需等待的时长；0 表示允许尝试
func (g *LoginGuard) RetryAfter(source string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	item, ok := g.failures[source]
	if !ok || item.count < loginFailureLimit {
		return 0
	}
	if wait := item.since.Add(loginFailureWindow).Sub(g.now()); wait > 0 {
		return wait
	}
	delete(g.failures, source)
	return 0
}

// Fail 记录一次失败
func (g *LoginGuard) Fail(source string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if len(g.failures) >= loginGuardMaxKeys {
		for key, item := range g.failures {
			if now.Sub(item.since) >= loginFailureWindow {
				delete(g.failures, key)
			}
		}
		if len(g.failures) >= loginGuardMaxKeys {
			clear(g.failures) // 大量来源同时攻击时宁可重新计数，也不无限占用内存
		}
	}
	item := g.failures[source]
	if item.count == 0 || now.Sub(item.since) >= loginFailureWindow {
		item = loginFailures{since: now}
	}
	item.count++
	g.failures[source] = item
}

// Reset 登录成功后清除记录
func (g *LoginGuard) Reset(source string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.failures, source)
}
