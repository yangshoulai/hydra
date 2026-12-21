package balance

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/service/upstreamhttp"
)

func TestFetchProviders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user/balance":
			_, _ = io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"12.50"}]}`)
		case "/v1/credits":
			_, _ = io.WriteString(w, `{"data":{"total_credits":10,"total_usage":3.5}}`)
		case "/v1/dashboard/billing/subscription":
			_, _ = io.WriteString(w, `{"hard_limit_usd":20}`)
		case "/v1/dashboard/billing/usage":
			_, _ = io.WriteString(w, `{"total_usage":550}`)
		case "/v1/user/info":
			_, _ = io.WriteString(w, `{"data":{"totalBalance":"8.8"}}`)
		case "/v1/users/me/balance":
			_, _ = io.WriteString(w, `{"data":{"available_balance":3.3}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(logger, nil, nil, upstreamhttp.NewHTTPClient(upstreamhttp.DefaultHTTPClientConfig(), logger), nil, nil)
	cases := map[string]float64{
		models.BalanceProviderDeepSeek:         12.5,
		models.BalanceProviderOpenRouter:       6.5,
		models.BalanceProviderOpenAICompatible: 14.5,
		models.BalanceProviderSiliconFlow:      8.8,
		models.BalanceProviderMoonshot:         3.3,
	}
	for provider, want := range cases {
		got, _, err := svc.fetch(context.Background(), &models.Channel{BaseURL: srv.URL + "/", BalanceProvider: provider}, "sk-test")
		if err != nil || got != want {
			t.Errorf("%s: got %v err %v, want %v", provider, got, err, want)
		}
	}
	if _, _, err := svc.fetch(context.Background(), &models.Channel{BaseURL: srv.URL, BalanceProvider: models.BalanceProviderDeepSeek}, "bad"); err == nil {
		t.Error("expected auth failure")
	}
}
