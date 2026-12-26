package proxy

import (
	"context"
	"log/slog"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/app"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/middleware"
)

// RegisterRoutes 注册代理路由
func RegisterRoutes(
	router *gin.Engine,
	components *app.Components,
) {
	logger := components.Logger
	repos := components.Repos
	services := components.Services
	proxySvc := services.ProxyService
	settingService := services.SettingService

	// 创建通用 handlers
	modelsHandler := NewModelsHandler(logger, services.AvailabilityService)
	bodyLimitMiddleware := middleware.MaxBodyBytes(func() int64 {
		return settingService.GetProxyMaxBodyBytes(context.Background())
	})
	rateLimiter := middleware.NewProxyRateLimiter(settingService, logger)

	// 创建 v1 路由组
	v1 := router.Group("/v1")
	{
		// 应用中间件
		v1.Use(middleware.TraceID())
		v1.Use(middleware.RequestLogger(logger))
		v1.Use(bodyLimitMiddleware)
		v1.Use(middleware.Auth(repos.AccessTokenRepo, logger)) // 访问令牌认证
		v1.Use(proxySvc.RequestLogMiddleware())
		v1.Use(rateLimiter.Handle())
		v1.Use(middleware.QuotaGuard(services.QuotaManager))

		// 从显式端点列表注册路由
		for _, ep := range endpoint.DefaultEndpoints() {
			epPath := ep.GetPath()

			// 创建通用 handler
			handler := NewGenericHandler(logger, proxySvc, ep)

			// 去掉 /v1 前缀，因为已经在路由组中
			routePath := strings.TrimPrefix(epPath, "/v1")
			v1.POST(routePath, handler.Handle)

			logger.Info("注册端点路由",
				slog.String("name", ep.GetName()),
				slog.String("type", ep.GetType()),
				slog.String("path", "/v1"+routePath),
			)
		}

		// 注册 /models 端点
		v1.GET("/models", modelsHandler.Handle)
		v1.GET("/models/*model", modelsHandler.HandleOne)
	}

	logger.Info("代理路由注册成功", slog.String("prefix", "/v1"))
}
