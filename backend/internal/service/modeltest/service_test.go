package modeltest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fixture struct {
	svc       *Service
	channelID uint
}

func newFixture(t *testing.T, upstream http.HandlerFunc, keys ...models.ChannelKey) fixture {
	t.Helper()
	server := httptest.NewServer(upstream)
	t.Cleanup(server.Close)

	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.Channel{}, &models.ChannelKey{}, &models.ChannelModelConfig{}, &models.ChannelModelConfigEndpointType{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := context.Background()
	channelRepo := repository.NewChannelRepository(db)
	keyRepo := repository.NewChannelKeyRepository(db)
	configRepo := repository.NewChannelModelConfigRepository(db)

	channel := &models.Channel{Name: "c", BaseURL: server.URL, Status: "active", Weight: 100}
	if err := channelRepo.Create(ctx, channel); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if len(keys) == 0 {
		keys = []models.ChannelKey{{ChannelKeyValue: "sk-default"}}
	}
	for i := range keys {
		keys[i].ChannelID = channel.ID
		keys[i].Status = "active"
		if err := keyRepo.Create(ctx, &keys[i]); err != nil {
			t.Fatalf("create key: %v", err)
		}
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return fixture{
		svc:       NewService(channelRepo, keyRepo, configRepo, nil, nil, logger),
		channelID: channel.ID,
	}
}

func chatRequest() Request {
	return Request{ChannelModel: "gpt-test", Model: "gpt-test", EndpointType: endpoint.TypeOpenAIChatCompletions}
}

func TestNonStreamSuccessSkipsStream(t *testing.T) {
	var gotAuth, gotPrompt string
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload.Messages) > 0 {
			gotPrompt = payload.Messages[0].Content
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	})

	req := chatRequest()
	req.TestPrompt = "ping"
	resp, err := f.svc.Test(context.Background(), "trace", f.channelID, req)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if !resp.Success || !resp.NonStream.Success || resp.Stream.Tested {
		t.Fatalf("unexpected result %+v", resp)
	}
	if gotAuth != "Bearer sk-default" || gotPrompt != "ping" {
		t.Fatalf("upstream got auth=%q prompt=%q", gotAuth, gotPrompt)
	}
	if resp.NonStream.Content == nil || resp.NonStream.Content.Text != "pong" {
		t.Fatalf("unexpected content %+v", resp.NonStream.Content)
	}
}

func TestStreamFallbackAndTruncatedFailure(t *testing.T) {
	bigBody := strings.Repeat("错", 5000)
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"stream":true`) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, bigBody)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"po\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"ng\"}}]}\n\ndata: [DONE]\n\n")
	})

	resp, err := f.svc.Test(context.Background(), "trace", f.channelID, chatRequest())
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if !resp.Success || resp.NonStream.Success || !resp.Stream.Tested || !resp.Stream.Success {
		t.Fatalf("expected stream fallback success, got %+v", resp)
	}
	if resp.Stream.Content == nil || resp.Stream.Content.Text != "pong" {
		t.Fatalf("unexpected stream content %+v", resp.Stream.Content)
	}
	if n := utf8.RuneCountInString(resp.NonStream.Message); n > maxFailureBodyRunes+100 {
		t.Fatalf("failure message not truncated: %d runes", n)
	}
	if !strings.Contains(resp.NonStream.Message, "HTTP 502") {
		t.Fatalf("unexpected failure message %q", resp.NonStream.Message[:80])
	}
}

func TestConvertedModelIsTestedEndToEnd(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	stream := false
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotBody = r.URL.Path, map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		if gotBody["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"pong\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		if stream {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	})
	upstream := endpoint.TypeOpenAIChatCompletions
	req := Request{ChannelModel: "gpt-test", EndpointType: endpoint.TypeAnthropicMessages, UpstreamType: &upstream, TestPrompt: "ping"}
	for _, stream = range []bool{false, true} {
		resp, err := f.svc.Test(context.Background(), "trace", f.channelID, req)
		if err != nil {
			t.Fatalf("Test: %v", err)
		}
		if gotPath != "/v1/chat/completions" || gotBody["model"] != "gpt-test" {
			t.Fatalf("upstream got %s %v", gotPath, gotBody)
		}
		result := resp.NonStream
		if stream {
			result = resp.Stream
		}
		if !resp.Success || resp.UpstreamType != upstream || result.Content == nil || result.Content.Text != "pong" {
			t.Fatalf("stream=%v unexpected result %+v content=%+v", stream, resp, result.Content)
		}
	}

	unsupported := endpoint.TypeOpenAIEmbeddings
	req.UpstreamType = &unsupported
	var inputErr *InputError
	if _, err := f.svc.Test(context.Background(), "trace", f.channelID, req); !errors.As(err, &inputErr) {
		t.Fatalf("expected input error, got %v", err)
	}
}

func TestInputErrors(t *testing.T) {
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	})
	ctx := context.Background()

	if _, err := f.svc.Test(ctx, "trace", f.channelID+100, chatRequest()); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("expected ErrChannelNotFound, got %v", err)
	}

	var inputErr *InputError
	edit := Request{ChannelModel: "gpt-image", EndpointType: endpoint.TypeOpenAIImagesEdits}
	if _, err := f.svc.Test(ctx, "trace", f.channelID, edit); !errors.As(err, &inputErr) {
		t.Fatalf("expected input error for missing image, got %v", err)
	}

	badSize := chatRequest()
	badSize.ImageSize = "3x3"
	if _, err := f.svc.Test(ctx, "trace", f.channelID, badSize); !errors.As(err, &inputErr) {
		t.Fatalf("expected input error for image size, got %v", err)
	}
}

func TestValidateStreamTestResponse(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"ok", 200, "data: {\"x\":1}\n\ndata: [DONE]\n", true},
		{"empty", 200, "", false},
		{"only done", 200, "data: [DONE]\n", false},
		{"error frame", 200, "data: {\"error\":{\"message\":\"boom\"}}\n", false},
		{"bad status", 500, "data: {\"x\":1}\n", false},
	}
	for _, tc := range cases {
		if got, _ := validateStreamTestResponse(tc.status, []byte(tc.body)); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestExtractAnthropicStreamText(t *testing.T) {
	body := "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello \"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"world\"}}\n\n"
	if got := extractStreamResponseText(endpoint.TypeAnthropicMessages, []byte(body)); got != "Hello world" {
		t.Fatalf("got %q", got)
	}
}
