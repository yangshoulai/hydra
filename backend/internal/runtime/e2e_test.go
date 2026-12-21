package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
)

type noopListener struct{}

func (noopListener) OnConfigChanged(context.Context, string) {}

// fakeOpenAI 模拟 OpenAI 兼容上游，记录最近一次请求
type fakeOpenAI struct {
	mu   sync.Mutex
	last map[string]any
	path string
}

func (f *fakeOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.last, f.path = body, r.URL.Path
	f.mu.Unlock()
	model, _ := body["model"].(string)
	switch {
	case r.URL.Path == "/v1/embeddings":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"embedding":[0.1],"index":0}],"model":"`+model+`","usage":{"prompt_tokens":5,"total_tokens":5}}`)
	case body["stream"] == true:
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"id":"chatcmpl-1","model":"` + model + `","choices":[{"delta":{"role":"assistant","content":"Hel"}}]}`,
			`{"choices":[{"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":11,"completion_tokens":2}}`,
		} {
			_, _ = io.WriteString(w, "data: "+chunk+"\n\n")
			w.(http.Flusher).Flush()
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-2","model":"`+model+`","choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":1}}`)
	}
}

func (f *fakeOpenAI) lastRequest() (string, map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.path, f.last
}

func TestEndToEndGateway(t *testing.T) {
	upstream := &fakeOpenAI{}
	upstreamSrv := httptest.NewServer(upstream)
	defer upstreamSrv.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := NewApp(1, t.TempDir(), logger, noopListener{})
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Stop(ctx)
	}()
	ctx := context.Background()
	repos := app.Components.Repos

	channel := &models.Channel{Name: "fake", BaseURL: upstreamSrv.URL, Status: "active", Weight: 100,
		BodyRules: []models.BodyRule{{Op: models.BodyRuleMax, Path: "max_tokens", Value: float64(64)}}}
	if err := repos.ChannelRepo.Create(ctx, channel); err != nil {
		t.Fatal(err)
	}
	if err := repos.ChannelKeyRepo.Create(ctx, &models.ChannelKey{ChannelID: channel.ID, ChannelKeyValue: "sk-up", Status: "active", ChannelKeyGroup: "Default"}); err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []*models.ChannelModelConfig{
		{ChannelID: channel.ID, Model: "claude-x", ChannelModel: "gpt-up", Weight: 100, Status: "active",
			EndpointTypes: []string{endpoint.TypeAnthropicMessages}, KeyGroups: []string{"Default"},
			ProtocolMap: map[string]string{endpoint.TypeAnthropicMessages: endpoint.TypeOpenAIChatCompletions}},
		{ChannelID: channel.ID, Model: "embed-x", ChannelModel: "embed-up", Weight: 100, Status: "active",
			EndpointTypes: []string{endpoint.TypeOpenAIEmbeddings}, KeyGroups: []string{"Default"}},
	} {
		if err := repos.ModelConfigRepo.Create(ctx, cfg); err != nil {
			t.Fatal(err)
		}
	}
	token := &models.AccessToken{Name: "e2e", Token: "hydra-e2e", TokenHash: models.HashToken("hydra-e2e"), Status: "active", RPMLimit: 3}
	if err := repos.AccessTokenRepo.Create(ctx, token); err != nil {
		t.Fatal(err)
	}

	handler := app.Server.Handler
	call := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer hydra-e2e")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Anthropic-Version", "2023-06-01")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Messages 非流式 → 上游 Chat
	rec := call("/v1/messages", `{"model":"claude-x","max_tokens":1000,"messages":[{"role":"user","content":"ping"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("messages non-stream: %d %s", rec.Code, rec.Body.String())
	}
	var msg map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &msg)
	if msg["type"] != "message" || msg["model"] != "claude-x" || msg["content"].([]any)[0].(map[string]any)["text"] != "pong" {
		t.Fatalf("unexpected messages response: %s", rec.Body.String())
	}
	path, last := upstream.lastRequest()
	if path != "/v1/chat/completions" || last["model"] != "gpt-up" || last["max_tokens"].(float64) != 64 {
		t.Fatalf("upstream request wrong: %s %v", path, last)
	}

	// 2. Messages 流式 → 上游 Chat 流
	rec = call("/v1/messages", `{"model":"claude-x","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"ping"}]}`)
	streamBody := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(streamBody, "event: message_start") || !strings.Contains(streamBody, `"text":"lo"`) || !strings.Contains(streamBody, "event: message_stop") {
		t.Fatalf("messages stream: %d %s", rec.Code, streamBody)
	}

	// 3. Embeddings
	rec = call("/v1/embeddings", `{"model":"embed-x","input":"hi"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"embed-x"`) {
		t.Fatalf("embeddings: %d %s", rec.Code, rec.Body.String())
	}

	// 4. RPM=3：第 4 次请求被拒绝
	rec = call("/v1/embeddings", `{"model":"embed-x","input":"hi"}`)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "rate_limit_exceeded") || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("rpm limit: %d %s", rec.Code, rec.Body.String())
	}

	// 5. /metrics 默认关闭；开启后输出累计指标
	metricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsRec := httptest.NewRecorder()
	handler.ServeHTTP(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusNotFound {
		t.Fatalf("metrics should be disabled by default: %d", metricsRec.Code)
	}
	if err := app.Components.Services.SettingService.Set(ctx, models.SettingMetricsEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	metricsRec = httptest.NewRecorder()
	handler.ServeHTTP(metricsRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if metricsRec.Code != http.StatusOK || !strings.Contains(metricsRec.Body.String(), `hydra_requests_total{endpoint="AnthropicMessages",model="claude-x",channel="fake",outcome="success"} 2`) {
		t.Fatalf("metrics output: %d\n%s", metricsRec.Code, metricsRec.Body.String())
	}

	// 6. 配置包导出（管理接口需要 JWT，这里直接走仓储）与日志筛选查询
	bundle, err := repos.ConfigTransferRepo.Export(ctx, false)
	if err != nil || len(bundle.Channels) != 1 || len(bundle.Channels[0].ModelConfigs) != 2 {
		t.Fatalf("export: %v %+v", err, bundle)
	}
	data, _ := json.Marshal(bundle)
	if bytes.Contains(data, []byte("sk-up")) {
		t.Fatal("export without secrets leaked key")
	}
	// 7. 新增的日志筛选：按端点 + 状态码过滤（异步写入，轮询等待）
	deadline := time.Now().Add(3 * time.Second)
	for {
		items, total, err := repos.RequestLogRepo.List(ctx, &repository.RequestLogFilter{EndpointType: endpoint.TypeAnthropicMessages, StatusCode: 200, SortBy: "first_content_ms"})
		if err != nil {
			t.Fatal(err)
		}
		if total == 2 {
			if items[0].FirstContentMS == nil {
				t.Fatalf("first content ms should be recorded: %+v", items[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected 2 logs, got %d", total)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
