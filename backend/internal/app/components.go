package app

import (
	"log/slog"

	"github.com/yangshoulai/hydra/internal/repository"
	adminService "github.com/yangshoulai/hydra/internal/service/admin"
	availabilityService "github.com/yangshoulai/hydra/internal/service/availability"
	balanceService "github.com/yangshoulai/hydra/internal/service/balance"
	"github.com/yangshoulai/hydra/internal/service/circuit"
	configService "github.com/yangshoulai/hydra/internal/service/config"
	metricsService "github.com/yangshoulai/hydra/internal/service/metrics"
	modelcatalogService "github.com/yangshoulai/hydra/internal/service/modelcatalog"
	modelsyncService "github.com/yangshoulai/hydra/internal/service/modelsync"
	modeltestService "github.com/yangshoulai/hydra/internal/service/modeltest"
	notificationService "github.com/yangshoulai/hydra/internal/service/notification"
	pricingService "github.com/yangshoulai/hydra/internal/service/pricing"
	proxyService "github.com/yangshoulai/hydra/internal/service/proxy"
	quotaService "github.com/yangshoulai/hydra/internal/service/quota"
	schedulerService "github.com/yangshoulai/hydra/internal/service/scheduler"
	"gorm.io/gorm"
)

// Repositories 应用内共享的仓储实例
type Repositories struct {
	AdminUserRepo      *repository.AdminUserRepository
	AccessTokenRepo    *repository.AccessTokenRepository
	ChannelRepo        *repository.ChannelRepository
	ChannelKeyRepo     *repository.ChannelKeyRepository
	ModelConfigRepo    *repository.ChannelModelConfigRepository
	SystemSettingRepo  *repository.SystemSettingRepository
	ModelRepo          *repository.ModelRepository
	ModelCatalogRepo   *repository.ModelCatalogRepository
	RequestLogRepo     *repository.RequestLogRepository
	CircuitEventRepo   *repository.CircuitEventRepository
	ConfigTransferRepo *repository.ConfigTransferRepository
}

// Services 应用内共享的服务实例
type Services struct {
	SettingService      *configService.SettingService
	NotificationService *notificationService.Service
	CircuitManager      *circuit.CircuitManager
	CronScheduler       *schedulerService.CronScheduler
	ProxyService        *proxyService.ProxyService
	AuthService         *adminService.AuthService
	JWTService          *adminService.JWTService
	HealthCheckService  *adminService.HealthCheckService
	SyncService         *modelsyncService.SyncService
	DashboardService    *adminService.DashboardService
	ModelService        *adminService.ModelService
	ModelCatalogService *modelcatalogService.Service
	ModelTestService    *modeltestService.Service
	AvailabilityService *availabilityService.Service
	PriceBook           *pricingService.Book
	CircuitProbeHandler *circuit.ProbeHandler
	QuotaManager        *quotaService.Manager
	BalanceService      *balanceService.Service
	Prometheus          *metricsService.Prometheus
}

// Components 应用启动后共享的核心组件
type Components struct {
	DB       *gorm.DB
	Logger   *slog.Logger
	Repos    *Repositories
	Services *Services
}
