package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/config"
	adminHandler "github.com/maas-platform/backend/internal/handler/admin"
	apiHandler "github.com/maas-platform/backend/internal/handler/api"
	"github.com/maas-platform/backend/internal/middleware"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/internal/service/billing"
	"github.com/maas-platform/backend/internal/service/channel"
	"github.com/maas-platform/backend/internal/service/statistics"
	"github.com/maas-platform/backend/pkg/response"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径 (默认从环境变量读取)")
	flag.Parse()

	// 1) 加载配置
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("[startup] config load failed: %v", err)
	}
	log.Printf("[startup] config loaded: server port=%d, db=%s:%d",
		cfg.Server.Port, cfg.Database.Host, cfg.Database.Port)

	// 2) 初始化数据库
	db, err := model.InitDatabase(&cfg.Database)
	if err != nil {
		log.Fatalf("[startup] database init failed: %v", err)
	}

	// 3) 自动迁移
	if err := model.AutoMigrate(db); err != nil {
		log.Printf("[startup] migration warning: %v", err)
	}

	// 4) 初始化 Redis
	redisClient, err := model.InitRedis(&cfg.Redis)
	if err != nil {
		log.Printf("[startup] redis init failed: %v, continuing without redis features", err)
		redisClient = nil // 降级：限流/实时计数不可用，其余功能正常
	}

	// 5) 初始化 Repository
	userRepo := repository.NewUserRepo(db)
	channelRepo := repository.NewChannelRepo(db)
	keyRepo := repository.NewApiKeyRepo(db)
	usageRepo := repository.NewUsageRepo(db)

	// 每日统计聚合任务（每 5 分钟把明细汇总到 usage_stats_daily）
	aggCtx, aggCancel := context.WithCancel(context.Background())
	defer aggCancel()
	go statistics.NewAggregator(db).Run(aggCtx, 5*time.Minute)

	// 6) 初始化默认管理员
	defaultAdminUser := envOrDefault("DEFAULT_ADMIN_USER", "admin")
	defaultAdminPwd := envOrDefault("DEFAULT_ADMIN_PASS", "maas123456")
	adminHandler.InitializeDefaultAdmin(userRepo, defaultAdminUser, defaultAdminPwd)

	// 7) 初始化 Service
	var billService *billing.BillingService
	if redisClient != nil {
		billService = billing.NewBillingService(redisClient, keyRepo, userRepo, channelRepo, usageRepo)
	} else {
		billService = billing.NewBillingService(nil, keyRepo, userRepo, channelRepo, usageRepo)
	}

	// 渠道路由器
	router := channel.NewRouter(channelRepo)

	// 8) 初始化 Handler
	proxyHandler := apiHandler.NewProxyHandler(channelRepo, billService, router)
	authHandler := adminHandler.NewAuthHandler(userRepo, &cfg.JWT)
	channelHandler := adminHandler.NewChannelHandler(channelRepo)
	keyHandler := adminHandler.NewApiKeyHandler(keyRepo, userRepo)
	usageHandler := adminHandler.NewUsageHandler(usageRepo)
	userHandler := adminHandler.NewUserHandler(userRepo)

	// 9) 设置 Gin
	if cfg.Server.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(middleware.CORS())
	r.Use(middleware.RequestLogger())

	// 10) 健康检查
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"time":    time.Now().Format(time.RFC3339),
			"version": "v1.0.0",
		})
	})

	// API 文档占位
	r.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"name":    "MaaS Platform",
			"version": "v1.0.0",
			"docs":    "/docs  (开发中)",
			"endpoints": gin.H{
				"api_v1": "/v1/chat/completions",
				"admin":  "/admin/api/*",
				"health": "/health",
			},
		})
	})

	// =====================================================================
	// 对外 API —— /v1/* （OpenAI 兼容接口）
	// =====================================================================
	v1 := r.Group("/v1")
	v1.Use(middleware.ApiKeyAuth(redisClient, keyRepo, userRepo))
	v1.Use(middleware.QuotaCheck(redisClient))
	v1.Use(middleware.KeyRateLimit(redisClient))

	{
		v1.POST("/chat/completions", proxyHandler.ChatCompletions)
		v1.POST("/completions", proxyHandler.Completions) // 兼容旧版补全接口
		v1.POST("/embeddings", proxyHandler.Embeddings)
		v1.GET("/models", proxyHandler.ListModels)
		v1.GET("/models/:model", proxyHandler.RetrieveModel)
	}

	// =====================================================================
	// 管理后台 API —— /admin/api/*
	// =====================================================================
	admin := r.Group("/admin/api")
	{
		// 公开路由（登录前）
		admin.POST("/auth/login", authHandler.Login)

		// 需要 JWT 鉴权的路由
		adminAuth := admin.Group("")
		adminAuth.Use(middleware.JWTAuth(&cfg.JWT, userRepo))
		{
			adminAuth.GET("/auth/me", authHandler.CurrentUser)
			adminAuth.POST("/auth/password", authHandler.ChangePassword)

			// 渠道管理
			adminAuth.GET("/channels", channelHandler.List)
			adminAuth.POST("/channels", channelHandler.Create)
			adminAuth.GET("/channels/:id", channelHandler.Get)
			adminAuth.PUT("/channels/:id", channelHandler.Update)
			adminAuth.DELETE("/channels/:id", channelHandler.Delete)
			adminAuth.POST("/channels/:id/test", channelHandler.Test)
			adminAuth.GET("/channels/:id/models", channelHandler.ListModels)
			adminAuth.POST("/channels/:id/models", channelHandler.AddModel)
			adminAuth.PUT("/channels/models/:model_id", channelHandler.UpdateModel)
			adminAuth.DELETE("/channels/models/:model_id", channelHandler.DeleteModel)

			// API Key 管理
			adminAuth.GET("/keys", keyHandler.List)
			adminAuth.POST("/keys", keyHandler.Create)
			adminAuth.PUT("/keys/:id", keyHandler.Update)
			adminAuth.DELETE("/keys/:id", keyHandler.Delete)
			adminAuth.POST("/keys/:id/reset", keyHandler.ResetKey)

			// 统计看板
			adminAuth.GET("/usage/today", usageHandler.TodaySummary)
			adminAuth.GET("/usage/daily", usageHandler.DailyStats)
			adminAuth.GET("/usage/models", usageHandler.ModelStats)
			adminAuth.GET("/usage/channels", usageHandler.ChannelStats)
			adminAuth.GET("/usage/overview", usageHandler.QuickOverview)
			adminAuth.GET("/logs", usageHandler.ListLogs)

			// 用户管理（仅管理员）
			adminAuth.GET("/users", middleware.AdminRequired(), userHandler.List)
			adminAuth.POST("/users", middleware.AdminRequired(), userHandler.Create)
			adminAuth.PUT("/users/:id", middleware.AdminRequired(), userHandler.Update)
			adminAuth.DELETE("/users/:id", middleware.AdminRequired(), userHandler.Delete)
		}
	}

	// 404 兜底
	r.NoRoute(func(c *gin.Context) {
		if len(c.Request.URL.Path) >= 3 && c.Request.URL.Path[:3] == "/v1" {
			// OpenAI 格式 404
			response.OpenAIError(c, http.StatusNotFound, "API endpoint not found: "+c.Request.URL.Path)
		} else {
			response.NotFound(c, "接口不存在: "+c.Request.URL.Path)
		}
	})

	// 11) 启动服务
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	server := &http.Server{
		Addr:           addr,
		Handler:        r,
		ReadTimeout:    time.Duration(cfg.Server.ReadTimeout) * time.Second,
		WriteTimeout:   time.Duration(cfg.Server.WriteTimeout) * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	// 优雅关机
	go func() {
		log.Printf("[startup] MaaS Platform starting on %s", addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[startup] server failed: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("[shutdown] shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("[shutdown] server shutdown error: %v", err)
	}
	log.Println("[shutdown] server exited")
}

func envOrDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
