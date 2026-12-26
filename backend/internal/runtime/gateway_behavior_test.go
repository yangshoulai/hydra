package runtime

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
)

const (
	chatOK       = `{"id":"1","object":"chat.completion","model":"up","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`
	chatStreamOK = "data: {\"id\":\"1\",\"model\":\"up\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
)

type gateway struct {
	t    *testing.T
	app  *App
	logs *repository.RequestLogRepository
}

type route struct {
	name     string
	priority int
	convert  map[string]string
	handler  http.HandlerFunc
}

// newGateway 启动完整应用：每条 route 对应一个独立渠道，都为统一模型 m 提供服务
func newGateway(t *testing.T, routes ...route) *gateway {
	t.Helper()
	app, err := NewApp(1, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)), noopListener{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Stop(ctx)
	})
	ctx := context.Background()
	repos := app.Components.Repos
	g := &gateway{t: t, app: app, logs: repos.RequestLogRepo}
	for _, r := range routes {
		server := httptest.NewServer(r.handler)
		t.Cleanup(server.Close)
		channel := &models.Channel{Name: r.name, BaseURL: server.URL, Status: "active", Weight: 100,
			ChannelKeys: []models.ChannelKey{{ChannelKeyValue: "sk-" + r.name, Status: "active"}}}
		if err := repos.ChannelRepo.Create(ctx, channel); err != nil {
			t.Fatal(err)
		}
		config := &models.ChannelModelConfig{ChannelID: channel.ID, Model: "m", ChannelModel: "up", Weight: 100, Priority: r.priority, Status: "active",
			EndpointTypes: []string{endpoint.TypeOpenAIChatCompletions, endpoint.TypeAnthropicMessages}, ProtocolMap: r.convert}
		if err := repos.ModelConfigRepo.Create(ctx, config); err != nil {
			t.Fatal(err)
		}
	}
	if err := repos.AccessTokenRepo.Create(ctx, &models.AccessToken{Name: "t", Token: "tok", TokenHash: models.HashToken("tok"), Status: "active"}); err != nil {
		t.Fatal(err)
	}
	return g
}

func (g *gateway) do(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	g.app.Server.Handler.ServeHTTP(rec, req)
	return rec
}

// lastLog 等待异步写入完成，返回最近一条请求日志
func (g *gateway) lastLog() *repository.RequestLogFull {
	g.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items, _, err := g.logs.List(context.Background(), &repository.RequestLogFilter{PageSize: 1})
		if err != nil {
			g.t.Fatal(err)
		}
		if len(items) == 1 && items[0].ProcessingStatus == "completed" {
			full, err := g.logs.GetFull(context.Background(), items[0].TraceID)
			if err != nil {
				g.t.Fatal(err)
			}
			return full
		}
		time.Sleep(20 * time.Millisecond)
	}
	g.t.Fatal("request log was not completed")
	return nil
}

func reply(status int, contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

const chatBody = `{"model":"m","messages":[{"role":"user","content":"hi"}]}`
const chatStreamBody = `{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`
const messagesBody = `{"model":"m","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`
const messagesStreamBody = `{"model":"m","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`

// 高优先级渠道的各种失败形态都应切换到低优先级渠道，且客户端只看到成功结果
func TestFailoverAcrossPriorityTiers(t *testing.T) {
	cases := map[string]struct {
		body    string
		primary http.HandlerFunc
	}{
		"5xx":                 {chatBody, reply(500, "application/json", `{"error":{"message":"boom"}}`)},
		"429":                 {chatBody, reply(429, "application/json", `{"error":{"message":"slow down"}}`)},
		"401":                 {chatBody, reply(401, "application/json", `{"error":{"message":"invalid api key"}}`)},
		"400":                 {chatBody, reply(400, "application/json", `{"error":{"message":"unknown parameter"}}`)},
		"200 with error body": {chatBody, reply(200, "application/json", `{"error":{"message":"quota exhausted"}}`)},
		"200 with html":       {chatBody, reply(200, "text/html", `<html>login</html>`)},
		"stream first event":  {chatStreamBody, reply(200, "text/event-stream", "data: {\"error\":{\"message\":\"overloaded\"}}\n\n")},
		"stream json error":   {chatStreamBody, reply(200, "application/json", `{"error":{"message":"bad"}}`)},
		"stream empty":        {chatStreamBody, reply(200, "text/event-stream", "")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := newGateway(t,
				route{name: "primary", priority: 10, handler: tc.primary},
				route{name: "backup", handler: func(w http.ResponseWriter, r *http.Request) {
					raw, _ := io.ReadAll(r.Body)
					if strings.Contains(string(raw), `"stream":true`) {
						reply(200, "text/event-stream", chatStreamOK)(w, r)
						return
					}
					reply(200, "application/json", chatOK)(w, r)
				}})
			rec := g.do(http.MethodPost, "/v1/chat/completions", tc.body)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok"`) || strings.Contains(rec.Body.String(), "error") {
				t.Fatalf("client got %d %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), `"up"`) || !strings.Contains(rec.Body.String(), `"m"`) {
				t.Fatalf("upstream model name leaked: %s", rec.Body.String())
			}
			full := g.lastLog()
			if !full.Log.Success || len(full.Attempts) != 2 || full.Attempts[0].ChannelName != "primary" || full.Attempts[1].ChannelName != "backup" {
				t.Fatalf("log = %+v attempts=%d", full.Log, len(full.Attempts))
			}
			if full.Log.FailureStage != "" || full.Log.FailureType != "" || full.Attempts[0].FailureStage == "" {
				t.Fatalf("recovered request should keep failure details on the attempt only: %+v", full.Log)
			}
			first, second := full.Attempts[0].Route, full.Attempts[1].Route
			if first == nil || first.Reason != models.RouteReasonSingle || first.Candidates[0].State != models.RouteStateSelected || first.Candidates[1].State != models.RouteStateLowerPriority {
				t.Fatalf("first route = %+v", first)
			}
			if second == nil || second.Candidates[0].ChannelName != "backup" {
				t.Fatalf("second route = %+v", second)
			}
			// 401 会直接停用密钥，主渠道不再是候选；其余情况应标明主渠道为何不可用
			if len(second.Candidates) > 1 && second.Candidates[1].State == models.RouteStateAvailable {
				t.Fatalf("failed channel still marked available: %+v", second)
			}
		})
	}
}

func TestFinalFailureIsReportedInClientProtocol(t *testing.T) {
	toChat := map[string]string{endpoint.TypeAnthropicMessages: endpoint.TypeOpenAIChatCompletions}
	t.Run("client error passes through", func(t *testing.T) {
		g := newGateway(t, route{name: "a", convert: toChat, handler: reply(400, "application/json", `{"error":{"message":"max_tokens too large","type":"invalid_request_error"}}`)})
		rec := g.do(http.MethodPost, "/v1/messages", messagesBody)
		var payload struct {
			Type  string
			Error struct{ Type, Message string }
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
		if rec.Code != 400 || payload.Type != "error" || payload.Error.Type != "invalid_request_error" || !strings.Contains(payload.Error.Message, "max_tokens too large") {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("rate limit keeps status and retry-after", func(t *testing.T) {
		g := newGateway(t, route{name: "a", handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "7")
			reply(429, "application/json", `{"error":{"message":"slow down"}}`)(w, r)
		}})
		rec := g.do(http.MethodPost, "/v1/chat/completions", chatBody)
		if rec.Code != 429 || rec.Header().Get("Retry-After") != "7" {
			t.Fatalf("got %d %v %s", rec.Code, rec.Header(), rec.Body.String())
		}
	})
	t.Run("upstream auth failure is not blamed on the client", func(t *testing.T) {
		g := newGateway(t, route{name: "a", handler: reply(401, "application/json", `{"error":{"message":"bad key"}}`)})
		if rec := g.do(http.MethodPost, "/v1/chat/completions", chatBody); rec.Code != 502 {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("unknown model", func(t *testing.T) {
		g := newGateway(t, route{name: "a", handler: reply(200, "application/json", chatOK)})
		rec := g.do(http.MethodPost, "/v1/messages", strings.Replace(messagesBody, `"m"`, `"missing"`, 1))
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"not_found_error"`) {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("no available route", func(t *testing.T) {
		g := newGateway(t, route{name: "a", handler: reply(200, "application/json", chatOK)})
		g.app.Components.Services.CircuitManager.BlockKeyUntil(1, 1, "a", time.Now().Add(time.Minute), "test", "")
		rec := g.do(http.MethodPost, "/v1/messages", messagesBody)
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"type":"error"`) {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
		if full := g.lastLog(); full.Log.Success || full.Log.RouteFailure == nil || full.Log.RouteFailure.Candidates[0].State != models.RouteStateKeyUnavailable {
			t.Fatalf("route failure not recorded: %+v", full.Log)
		}
	})
}

// 已向客户端输出内容后上游中断：必须以错误事件结束，不能伪装成正常完成
func TestInterruptedStreamEndsWithError(t *testing.T) {
	truncated := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"par\"}}]}\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		panic(http.ErrAbortHandler)
	}
	toChat := map[string]string{endpoint.TypeAnthropicMessages: endpoint.TypeOpenAIChatCompletions}
	g := newGateway(t, route{name: "a", convert: toChat, handler: truncated})
	for path, body := range map[string]string{"/v1/chat/completions": chatStreamBody, "/v1/messages": messagesStreamBody} {
		rec := g.do(http.MethodPost, path, body)
		out := rec.Body.String()
		if !strings.Contains(out, "par") || !strings.Contains(out, `"error"`) || strings.Contains(out, "message_stop") || strings.Contains(out, "[DONE]") {
			t.Fatalf("%s: %s", path, out)
		}
		if full := g.lastLog(); full.Log.Success || full.Log.FailureStage != "stream_interrupted" {
			t.Fatalf("%s log: success=%v stage=%s", path, full.Log.Success, full.Log.FailureStage)
		}
	}
}

// 上游在流中途主动返回错误事件：原样转发一次，并记为失败
func TestUpstreamErrorEventMidStreamIsLoggedAsFailure(t *testing.T) {
	g := newGateway(t, route{name: "a", handler: reply(200, "text/event-stream",
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"par\"}}]}\n\ndata: {\"error\":{\"message\":\"overloaded\"}}\n\n")})
	rec := g.do(http.MethodPost, "/v1/chat/completions", chatStreamBody)
	if strings.Count(rec.Body.String(), `"error"`) != 1 {
		t.Fatalf("client got %s", rec.Body.String())
	}
	if full := g.lastLog(); full.Log.Success || !strings.Contains(full.Log.ErrorMessage, "overloaded") {
		t.Fatalf("log: %+v", full.Log)
	}
}

func TestModelListFollowsClientProtocol(t *testing.T) {
	g := newGateway(t, route{name: "a", handler: reply(200, "application/json", chatOK)})
	if _, err := g.app.Components.Services.ModelService.EnsureModels(context.Background(), []string{"m"}); err != nil {
		t.Fatal(err)
	}
	if rec := g.do(http.MethodGet, "/v1/models", ""); !strings.Contains(rec.Body.String(), `"object":"list"`) || !strings.Contains(rec.Body.String(), `"id":"m"`) {
		t.Fatalf("openai list: %s", rec.Body.String())
	}
	if rec := g.do(http.MethodGet, "/v1/models", "", "Anthropic-Version", "2023-06-01"); !strings.Contains(rec.Body.String(), `"has_more":false`) || !strings.Contains(rec.Body.String(), `"type":"model"`) {
		t.Fatalf("anthropic list: %s", rec.Body.String())
	}
	if rec := g.do(http.MethodGet, "/v1/models/m", ""); rec.Code != 200 {
		t.Fatalf("retrieve: %d", rec.Code)
	}
	if rec := g.do(http.MethodGet, "/v1/models/nope", ""); rec.Code != 404 {
		t.Fatalf("retrieve missing: %d", rec.Code)
	}
	if rec := g.do(http.MethodPost, "/v1/messages", messagesBody, "Authorization", "Bearer wrong"); rec.Code != 401 || !strings.Contains(rec.Body.String(), `"authentication_error"`) {
		t.Fatalf("auth error: %d %s", rec.Code, rec.Body.String())
	}
}
