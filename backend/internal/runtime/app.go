package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/api/admin"
	"github.com/yangshoulai/hydra/internal/api/proxy"
	"github.com/yangshoulai/hydra/internal/app"
	"github.com/yangshoulai/hydra/internal/middleware"
	"github.com/yangshoulai/hydra/internal/migration"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	adminService "github.com/yangshoulai/hydra/internal/service/admin"
	availabilityService "github.com/yangshoulai/hydra/internal/service/availability"
	balanceService "github.com/yangshoulai/hydra/internal/service/balance"
	"github.com/yangshoulai/hydra/internal/service/circuit"
	configService "github.com/yangshoulai/hydra/internal/service/config"
	loggerService "github.com/yangshoulai/hydra/internal/service/logger"
	metricsService "github.com/yangshoulai/hydra/internal/service/metrics"
	modelcatalogService "github.com/yangshoulai/hydra/internal/service/modelcatalog"
	modelsyncService "github.com/yangshoulai/hydra/internal/service/modelsync"
	modeltestService "github.com/yangshoulai/hydra/internal/service/modeltest"
	notificationService "github.com/yangshoulai/hydra/internal/service/notification"
	pricingService "github.com/yangshoulai/hydra/internal/service/pricing"
	proxyService "github.com/yangshoulai/hydra/internal/service/proxy"
	quotaService "github.com/yangshoulai/hydra/internal/service/quota"
	"github.com/yangshoulai/hydra/internal/service/requestlogfile"
	schedulerService "github.com/yangshoulai/hydra/internal/service/scheduler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"
)

const (
	dbFileName  = "hydra.db"
	logsSubDir  = "logs"
	logFileName = "hydra.log"
)

var buildInfo = struct {
	Version   string
	BuildTime string
}{
	Version:   "dev",
	BuildTime: "unknown",
}

func SetBuildInfo(version, buildTime string) {
	if strings.TrimSpace(version) != "" {
		buildInfo.Version = version
	}
	if strings.TrimSpace(buildTime) != "" {
		buildInfo.BuildTime = buildTime
	}
}

// App 代表一个可运行的应用实例
// 一个 App 包含完整的一套依赖（DB、服务、HTTP Server）。
type App struct {
	ID      int64
	DataDir string

	DB         *gorm.DB
	Logger     *slog.Logger
	Components *app.Components
	Server     *http.Server

	startErr  error
	startOnce sync.Once
	stopOnce  sync.Once

	lifecycle *lifecycleState
}

// lifecycleState 记录在途请求数与排空状态，供 /ready 与优雅关闭使用。
type lifecycleState struct {
	draining atomic.Bool
	inflight atomic.Int64
}

func (l *lifecycleState) middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		l.inflight.Add(1)
		defer l.inflight.Add(-1)
		c.Next()
	}
}

// InFlight 返回当前在途 HTTP 请求数
func (a *App) InFlight() int64 { return a.lifecycle.inflight.Load() }

// NewApp 创建应用实例（不会阻塞启动监听）
func NewApp(id int64, dataDir string, bootstrapLogger *slog.Logger, restartListener configService.ConfigListener) (*App, error) {
	if dataDir == "" {
		return nil, errors.New("data dir is required")
	}
	if err := ensureDataDir(dataDir); err != nil {
		return nil, err
	}

	sqlitePath := filepath.Join(dataDir, dbFileName)
	db, err := initSQLite(sqlitePath)
	if err != nil {
		return nil, err
	}

	if err := migration.RunMigrations(db); err != nil {
		_ = closeDatabase(db)
		return nil, fmt.Errorf("执行数据库迁移失败: %w", err)
	}

	repos := &app.Repositories{
		AdminUserRepo:      repository.NewAdminUserRepository(db),
		AccessTokenRepo:    repository.NewAccessTokenRepository(db),
		ChannelRepo:        repository.NewChannelRepository(db),
		ChannelKeyRepo:     repository.NewChannelKeyRepository(db),
		ModelConfigRepo:    repository.NewChannelModelConfigRepository(db),
		SystemSettingRepo:  repository.NewSystemSettingRepository(db),
		ModelRepo:          repository.NewModelRepository(db),
		ModelCatalogRepo:   repository.NewModelCatalogRepository(db),
		RequestLogRepo:     repository.NewRequestLogRepository(db),
		CircuitEventRepo:   repository.NewCircuitEventRepository(db),
		ConfigTransferRepo: repository.NewConfigTransferRepository(db),
	}

	// 首次运行写入默认系统设置
	if err := initSystemSettings(repos.SystemSettingRepo, bootstrapLogger); err != nil {
		_ = closeDatabase(db)
		return nil, fmt.Errorf("初始化系统设置失败: %w", err)
	}

	// 先用 bootstrap logger 构建配置服务，读取 DB 中日志配置
	settingService := configService.NewSettingService(bootstrapLogger, repos.SystemSettingRepo)
	runtimeLogger, err := initRuntimeLogger(settingService, dataDir)
	if err != nil {
		_ = closeDatabase(db)
		return nil, fmt.Errorf("初始化日志系统失败: %w", err)
	}

	// 使用运行时 logger 重新创建配置服务（日志输出更加一致）
	settingService = configService.NewSettingService(runtimeLogger, repos.SystemSettingRepo)
	settingService.RegisterListener(restartListener)

	ctx := context.Background()
	if err := repos.RequestLogRepo.MarkInterrupted(ctx); err != nil {
		_ = closeDatabase(db)
		return nil, fmt.Errorf("恢复中断请求日志失败: %w", err)
	}
	attemptLogStore := requestlogfile.Store{Dir: filepath.Join(dataDir, logsSubDir, "requests")}
	runtimeMetrics := metricsService.NewRuntimeMetrics()
	notificationSvc := notificationService.NewService(runtimeLogger, settingService)

	failureThreshold, coolingDuration := settingService.GetCircuitBreakerConfig(ctx)
	circuitManager := circuit.NewCircuitManager(
		db,
		runtimeLogger,
		repos.ChannelKeyRepo,
		repos.ModelConfigRepo,
		settingService,
		notificationSvc,
		failureThreshold,
		coolingDuration,
	)
	circuitManager.SetEventRepository(repos.CircuitEventRepo)

	cronScheduler := schedulerService.NewCronScheduler(runtimeLogger)
	if err := cronScheduler.AddJob("circuit-breaker-cleanup", schedulerService.EveryHour, func(ctx context.Context) error {
		circuitManager.CleanupOrphanBreakers(ctx)
		return nil
	}); err != nil {
		runtimeLogger.Warn("添加熔断器清理任务失败", slog.String("error", err.Error()))
	}
	// 每天 03:17 清理过期请求日志
	if err := cronScheduler.AddJob("request-log-cleanup", "0 17 3 * * *", func(ctx context.Context) error {
		days := settingService.GetInt(ctx, models.SettingLogRetentionDays, 30)
		if days < 1 {
			days = 1
		}
		before := time.Now().AddDate(0, 0, -days)
		deleted, err := repos.RequestLogRepo.DeleteOlderThan(ctx, before)
		if err != nil {
			return err
		}
		if _, err := repos.CircuitEventRepo.DeleteOlderThan(ctx, before); err != nil {
			runtimeLogger.Warn("清理过期熔断事件失败", slog.String("error", err.Error()))
		}
		pending, err := repos.RequestLogRepo.PendingTraceIDs(ctx)
		if err != nil {
			return err
		}
		protected := make(map[string]bool, len(pending))
		for _, id := range pending {
			protected[id] = true
		}
		if removed, fileErr := attemptLogStore.RemoveOlderThanKeeping(before, protected); fileErr != nil {
			return fileErr
		} else if removed > 0 {
			runtimeLogger.Info("已清理过期调用日志文件", slog.Int("deleted", removed))
		}
		if deleted > 0 {
			runtimeLogger.Info("已清理过期请求日志",
				slog.Int64("deleted", deleted),
				slog.Int("retention_days", days),
			)
		}
		return nil
	}); err != nil {
		runtimeLogger.Warn("添加请求日志清理任务失败", slog.String("error", err.Error()))
	}

	requestTimeout, totalTimeout, upstreamHeaderTimeout, streamIdleTimeout, keepaliveInterval, networkProxyURL, maxRetry, loadBalanceStrategy := settingService.GetProxyConfig(ctx)
	nonStreamKeepalive := settingService.GetNonStreamKeepaliveConfig(ctx)
	maxResponseBytes := settingService.GetProxyMaxResponseBytes(ctx)
	requestLogRecorder := proxyService.NewRequestLogRecorder(runtimeLogger, repos.RequestLogRepo, 1024, 2)
	proxySvc := proxyService.NewProxyService(
		runtimeLogger,
		repos.ChannelRepo,
		repos.ChannelKeyRepo,
		repos.ModelConfigRepo,
		repos.AccessTokenRepo,
		circuitManager,
		&proxyService.ProxyServiceConfig{
			MaxRetries:                   maxRetry,
			RetryDelay:                   500 * time.Millisecond,
			RequestTimeout:               requestTimeout,
			TotalTimeout:                 totalTimeout,
			UpstreamHeaderTimeout:        upstreamHeaderTimeout,
			StreamIdleTimeout:            streamIdleTimeout,
			StreamKeepaliveInterval:      keepaliveInterval,
			MaxResponseBytes:             maxResponseBytes,
			NonStreamKeepaliveEnabled:    nonStreamKeepalive.Enabled,
			NonStreamKeepaliveFirstDelay: nonStreamKeepalive.FirstDelay,
			NonStreamKeepaliveInterval:   nonStreamKeepalive.Interval,
			NetworkProxy:                 networkProxyURL,
			LoadBalanceStrategy:          loadBalanceStrategy,
		},
		settingService,
		runtimeMetrics,
		requestLogRecorder,
	)
	proxySvc.SetAttemptLogStore(attemptLogStore)
	proxySvc.SetNotifier(notificationSvc)
	prom := metricsService.NewPrometheus()
	proxySvc.SetPrometheus(prom)
	circuitManager.SetEventHook(func(event models.CircuitEvent) {
		prom.Add("hydra_circuit_events_total", 1, event.Kind, event.Event)
	})
	quotaManager := quotaService.NewManager(repos.AccessTokenRepo, newBudgetAlert(notificationSvc))
	proxySvc.SetQuotaManager(quotaManager)
	registerNotificationJobs(cronScheduler, runtimeLogger, db, proxySvc, notificationSvc, repos.RequestLogRepo)
	priceBook := pricingService.NewBook(repos.ModelRepo, runtimeLogger)
	proxySvc.SetPriceBook(priceBook)
	availabilitySvc := availabilityService.NewService(repos.ModelRepo, circuitManager)

	balanceSvc := balanceService.NewService(runtimeLogger, repos.ChannelRepo, repos.ChannelKeyRepo, proxySvc.GetHTTPClient(), notificationSvc, circuitManager)
	if err := cronScheduler.AddJob("channel-balance-refresh", "0 11,41 * * * *", func(ctx context.Context) error {
		return balanceSvc.RefreshAll(ctx)
	}); err != nil {
		runtimeLogger.Warn("添加渠道余额查询任务失败", slog.String("error", err.Error()))
	}
	syncService := modelsyncService.NewSyncService(runtimeLogger, repos.ChannelRepo, repos.ModelConfigRepo, repos.ChannelKeyRepo, settingService, proxySvc.GetHTTPClient())
	syncService.SetBreakerRemover(circuitManager)
	jwtService, err := adminService.NewJWTService(settingService.GetJWTSecret(ctx))
	if err != nil {
		_ = closeDatabase(db)
		return nil, fmt.Errorf("初始化 JWT 服务失败: %w", err)
	}
	authService := adminService.NewAuthService(runtimeLogger, repos.AdminUserRepo, jwtService)
	probeHandler := circuit.NewProbeHandler(runtimeLogger, settingService, proxySvc.GetHTTPClient())
	healthCheckService := adminService.NewHealthCheckService(runtimeLogger, repos.ChannelRepo, probeHandler)
	dashboardService := adminService.NewDashboardService(
		runtimeLogger,
		repos.ChannelRepo,
		repos.ChannelKeyRepo,
		repos.ModelConfigRepo,
		repos.ModelRepo,
		repos.RequestLogRepo,
		circuitManager,
		runtimeMetrics,
	)
	dashboardService.SetSettings(settingService)
	dashboardService.SetAvailability(availabilitySvc)
	modelService := adminService.NewModelService(repos.ModelRepo, repos.ModelConfigRepo, repos.ModelCatalogRepo, repos.AccessTokenRepo, runtimeLogger)
	modelService.SetAvailability(availabilitySvc)
	modelService.SetPriceBook(priceBook)
	modelTestService := modeltestService.NewService(repos.ChannelRepo, repos.ChannelKeyRepo, repos.ModelConfigRepo, settingService, proxySvc.GetHTTPClient(), runtimeLogger)
	modelCatalogService := modelcatalogService.NewService(runtimeLogger, repos.ModelCatalogRepo, repos.ModelRepo, settingService, proxySvc.GetHTTPClient())
	modelCatalogService.OnModelsChanged(priceBook.Invalidate)
	// 每小时检查一次，开启自动同步且超过同步间隔时拉取模型库
	if err := cronScheduler.AddJob("model-catalog-sync", "0 7 * * * *", func(context.Context) error {
		err := modelCatalogService.SyncIfDue(modelCatalogService.BackgroundContext())
		notifyCatalogSyncFailure(notificationSvc, err)
		return err
	}); err != nil {
		runtimeLogger.Warn("添加模型库同步任务失败", slog.String("error", err.Error()))
	}

	components := &app.Components{
		DB:     db,
		Logger: runtimeLogger,
		Repos:  repos,
		Services: &app.Services{
			SettingService:      settingService,
			NotificationService: notificationSvc,
			CircuitManager:      circuitManager,
			CronScheduler:       cronScheduler,
			ProxyService:        proxySvc,
			AuthService:         authService,
			JWTService:          jwtService,
			HealthCheckService:  healthCheckService,
			SyncService:         syncService,
			DashboardService:    dashboardService,
			ModelService:        modelService,
			ModelCatalogService: modelCatalogService,
			ModelTestService:    modelTestService,
			AvailabilityService: availabilitySvc,
			PriceBook:           priceBook,
			CircuitProbeHandler: probeHandler,
			QuotaManager:        quotaManager,
			BalanceService:      balanceSvc,
			Prometheus:          prom,
		},
	}

	configService.RegisterConfigListeners(settingService, []configService.ConfigListener{
		circuitManager,
		proxySvc,
	})

	lifecycle := &lifecycleState{}
	router := setupRouter(runtimeLogger, components, lifecycle)
	port, readTimeout, writeTimeout, maxHeaderBytes := settingService.GetServerConfig(ctx)

	srv := &http.Server{
		Addr:           fmt.Sprintf(":%d", port),
		Handler:        router,
		ReadTimeout:    readTimeout,
		WriteTimeout:   writeTimeout,
		MaxHeaderBytes: maxHeaderBytes,
	}

	return &App{
		ID:         id,
		DataDir:    dataDir,
		DB:         db,
		Logger:     runtimeLogger,
		Components: components,
		Server:     srv,
		lifecycle:  lifecycle,
	}, nil
}

// Start 启动应用实例
func (a *App) Start() error { return a.startWithListener(nil) }

func (a *App) startWithListener(listener net.Listener) error {
	a.startOnce.Do(func() {
		if listener == nil {
			listener, a.startErr = net.Listen("tcp", a.Server.Addr)
		}
		if a.startErr != nil {
			return
		}
		go a.Components.Services.CronScheduler.Start()
		go a.syncModelCatalogOnStartup()
		go func() {
			a.Logger.Info("App 启动 HTTP 服务", slog.Int64("app_id", a.ID), slog.String("addr", a.Server.Addr))
			if err := a.Server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				a.Logger.Error("HTTP 服务异常退出", slog.String("error", err.Error()))
			}
		}()
	})
	return a.startErr
}

// Stop 优雅停止应用实例
func (a *App) Stop(ctx context.Context) error {
	var stopErr error
	a.stopOnce.Do(func() {
		// 先标记排空：/ready 立即返回 503，让上游负载均衡停止派发新流量；
		// Server.Shutdown 会停止接收新连接并等待在途请求（含流式响应）结束。
		a.lifecycle.draining.Store(true)
		a.Logger.Info("开始停止 App", slog.Int64("app_id", a.ID), slog.Int64("inflight", a.InFlight()))

		a.Components.Services.CronScheduler.Stop()
		a.Components.Services.ModelCatalogService.Close()

		if err := a.Server.Shutdown(ctx); err != nil {
			stopErr = err
			a.Logger.Warn("优雅关闭超时，强制断开剩余连接", slog.Int64("inflight", a.InFlight()))
			// Shutdown 超时不会主动断开仍在执行的流连接；在释放 DB/代理资源前强制收尾。
			if closeErr := a.Server.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
				a.Logger.Warn("强制关闭 HTTP 服务失败", slog.String("error", closeErr.Error()))
			}
		}

		if a.Components.Services.ProxyService != nil {
			a.Components.Services.ProxyService.Close()
		}
		a.Components.Services.CircuitManager.Stop()

		if err := closeDatabase(a.DB); err != nil && stopErr == nil {
			stopErr = err
		}

		a.Logger.Info("App 已停止", slog.Int64("app_id", a.ID))
	})

	return stopErr
}

// syncModelCatalogOnStartup 启动后稍作等待再检查模型库，首次部署时即可获得模型数据
func (a *App) syncModelCatalogOnStartup() {
	svc := a.Components.Services.ModelCatalogService
	ctx := svc.BackgroundContext()
	select {
	case <-ctx.Done():
		return
	case <-time.After(15 * time.Second):
	}
	if err := svc.SyncIfDue(ctx); err != nil && ctx.Err() == nil {
		a.Logger.Warn("启动时同步模型库失败", slog.String("error", err.Error()))
		notifyCatalogSyncFailure(a.Components.Services.NotificationService, err)
	}
}

func setupRouter(logger *slog.Logger, components *app.Components, lifecycle *lifecycleState) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(lifecycle.middleware())
	router.Use(middleware.CORS())

	startedAt := time.Now()
	healthHandler := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":     "ok",
			"uptime_sec": int64(time.Since(startedAt).Seconds()),
		})
	}
	router.GET("/health", healthHandler)
	router.GET("/metrics", metricsHandler(components, lifecycle, startedAt))
	router.GET("/healthz", healthHandler)
	router.GET("/ready", func(c *gin.Context) {
		statusCode := http.StatusOK
		dbStatus := "ok"
		openBreakers := 0
		if lifecycle.draining.Load() {
			statusCode = http.StatusServiceUnavailable
			dbStatus = "draining"
		} else if components == nil || components.DB == nil {
			statusCode = http.StatusServiceUnavailable
			dbStatus = "unavailable"
		} else if sqlDB, err := components.DB.DB(); err != nil {
			statusCode = http.StatusServiceUnavailable
			dbStatus = err.Error()
		} else {
			pingCtx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
			defer cancel()
			if err := sqlDB.PingContext(pingCtx); err != nil {
				statusCode = http.StatusServiceUnavailable
				dbStatus = err.Error()
			}
		}
		if components != nil && components.Services != nil && components.Services.CircuitManager != nil {
			openBreakers = len(components.Services.CircuitManager.SnapshotBreakers())
		}

		c.JSON(statusCode, gin.H{
			"status":     statusFromCode(statusCode),
			"uptime_sec": int64(time.Since(startedAt).Seconds()),
			"version":    buildInfo.Version,
			"build_time": buildInfo.BuildTime,
			"database":   dbStatus,
			"draining":   lifecycle.draining.Load(),
			"inflight":   lifecycle.inflight.Load(),
			"circuit_breakers": gin.H{
				"open_count": openBreakers,
			},
		})
	})

	proxy.RegisterRoutes(router, components)
	admin.RegisterRoutes(router, components)
	registerStaticRoutes(router, logger)

	logger.Info("路由注册成功")
	return router
}

func statusFromCode(statusCode int) string {
	if statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices {
		return "ok"
	}
	return "unavailable"
}

func registerStaticRoutes(router *gin.Engine, logger *slog.Logger) {
	staticDir := "./static"
	if _, err := os.Stat(staticDir); os.IsNotExist(err) {
		logger.Warn("静态文件目录不存在，仅提供 API 服务", slog.String("static_dir", staticDir))
		return
	}

	router.Static("/static", staticDir)
	router.Static("/assets", staticDir+"/assets")
	router.StaticFile("/", staticDir+"/index.html")
	router.StaticFile("/favicon.svg", staticDir+"/favicon.svg")

	router.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api") || strings.HasPrefix(path, "/admin/api") {
			c.JSON(http.StatusNotFound, gin.H{"error": "Not Found"})
			return
		}

		if strings.HasPrefix(path, "/assets/") || strings.HasPrefix(path, "/static/") {
			c.Status(http.StatusNotFound)
			return
		}

		c.File(staticDir + "/index.html")
	})
}

// ensureDataDir 创建数据目录与日志子目录
func ensureDataDir(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, logsSubDir), 0o755); err != nil {
		return fmt.Errorf("创建日志目录失败: %w", err)
	}
	return nil
}

func initSQLite(sqlitePath string) (*gorm.DB, error) {
	// _txlock=immediate：事务开始即获取写锁。WAL 下 DEFERRED 事务“先读后写”时若有其它写入已提交，
	// SQLite 会立即返回 database is locked 而不走 busy_timeout（例如保存设置与日志写入并发）。
	dsn := sqlitePath + "?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on&_txlock=immediate"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormLogger.Default.LogMode(gormLogger.Silent),
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
	})
	if err != nil {
		return nil, fmt.Errorf("连接 SQLite 失败: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库实例失败: %w", err)
	}

	if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		return nil, fmt.Errorf("启用 SQLite WAL 模式失败: %w", err)
	}
	if err := db.Exec("PRAGMA busy_timeout=5000").Error; err != nil {
		return nil, fmt.Errorf("设置 SQLite busy_timeout 失败: %w", err)
	}

	// WAL 模式允许读写并发。连接数保持保守，避免 SQLite 写锁竞争过度放大。
	sqlDB.SetMaxOpenConns(8)
	sqlDB.SetMaxIdleConns(4)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)
	sqlDB.SetConnMaxIdleTime(2 * time.Minute)

	return db, nil
}

func closeDatabase(db *gorm.DB) error {
	if db == nil {
		return nil
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func initSystemSettings(systemSettingRepo *repository.SystemSettingRepository, logger *slog.Logger) error {
	initializer := configService.NewInitializer(logger, systemSettingRepo)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return initializer.Initialize(ctx)
}

func initRuntimeLogger(settingService *configService.SettingService, dataDir string) (*slog.Logger, error) {
	ctx := context.Background()
	cfg := &loggerService.LoggerConfig{
		Level:      settingService.GetEffectiveLogLevel(ctx),
		Format:     settingService.GetLogFormat(ctx),
		AddSource:  settingService.GetBool(ctx, models.SettingLogAddSource, false),
		EnableFile: settingService.GetBool(ctx, models.SettingLogFileEnabled, true),
		FilePath:   filepath.Join(dataDir, logsSubDir, logFileName),
		MaxSize:    settingService.GetInt(ctx, models.SettingLogFileMaxSize, 100),
		MaxBackups: settingService.GetInt(ctx, models.SettingLogFileMaxBackups, 10),
		MaxAge:     settingService.GetInt(ctx, models.SettingLogFileMaxAge, 30),
		Compress:   settingService.GetBool(ctx, models.SettingLogFileCompress, true),
	}
	return loggerService.InitLogger(cfg)
}
