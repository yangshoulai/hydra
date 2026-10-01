package proxy

import (
	"net/http"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

func TestNativeSessionAndTokenIsolation(t *testing.T) {
	headers := http.Header{}
	headers.Set("x-claude-code-session-id", "claude-session")
	id, source, _, _ := nativeSession(headers, nil, endpoint.TypeAnthropicMessages)
	if id != "claude-session" || source != "claude_code" {
		t.Fatal("未识别 Claude 原生会话头")
	}
	headers = http.Header{}
	body := []byte(`{"prompt_cache_key":"cache","previous_response_id":"resp_1"}`)
	id, _, _, previous := nativeSession(headers, body, endpoint.TypeOpenAIResponses)
	if id != "" || previous != "resp_1" {
		t.Fatal("不能将通用缓存键或 response ID 当作 session")
	}
	headers.Set("User-Agent", "codex_cli")
	id, source, _, _ = nativeSession(headers, body, endpoint.TypeOpenAIResponses)
	if id != "cache" || source != "codex" || sessionDigest(1, source, id) == sessionDigest(2, source, id) {
		t.Fatal("Codex 回退或访问令牌隔离失败")
	}
	headers.Set("Session-Id", "native")
	id, _, _, _ = nativeSession(headers, body, endpoint.TypeOpenAIResponses)
	if id != "native" {
		t.Fatal("应优先原生 Session-Id")
	}
}

func TestSessionAttemptRollbackIgnoresLateResults(t *testing.T) {
	confirmed := routeAffinity{ChannelID: 1, KeyID: 2}
	entry := &sessionEntry{route: routeAffinity{ChannelID: 3, KeyID: 4}, confirmed: confirmed, version: 2}
	ps := &ProxyService{}
	ps.finishSessionAttempt(&ProxyContext{SessionEntry: entry, SessionVersion: 1}, &AttemptRecord{Success: true})
	if entry.confirmed != confirmed {
		t.Fatal("迟到请求不应覆盖新版本")
	}
	ps.finishSessionAttempt(&ProxyContext{SessionEntry: entry, SessionVersion: 2}, &AttemptRecord{})
	if entry.route != confirmed {
		t.Fatal("失败时应恢复已确认路由")
	}
}

func TestTokenAffinityDigestIsolatedByAccessToken(t *testing.T) {
	first := sessionDigest(101, "access_token", "access-token")
	second := sessionDigest(202, "access_token", "access-token")
	if first == second {
		t.Fatal("访问令牌级粘滞不能跨令牌共享")
	}
}
