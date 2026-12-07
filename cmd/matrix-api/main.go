package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	handler "github.com/windborneos/matrix/internal/api/http"
	"github.com/windborneos/matrix/internal/email"
	"github.com/windborneos/matrix/internal/pdf"
	"github.com/windborneos/matrix/internal/service"
	"github.com/windborneos/matrix/internal/service/variance"
	pgstore "github.com/windborneos/matrix/internal/store/postgres"
	"github.com/windborneos/matrix/internal/worker"
)

func main() {
	cfg := loadConfig()

	// Structured JSON logging in production.
	if cfg.LogFormat == "json" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))
	} else {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))
	}

	// Root context cancelled on SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pool *pgxpool.Pool
	var adminSvc *service.AdminService
	var pluginSvc *service.PluginService
	var reviewSvc *service.ReviewService
	var deploySvc *service.DeployService
	var evolveSvc *service.EvolveService
	var discussionSvc *service.DiscussionService
	var areaSvc *service.AreaService
	var boxSvc *service.BoxService
	var authSvc *service.AuthService
	var sessionSvc *service.SessionService
	var agentRegSvc *service.AgentRegistryService
	var myAgentSvc *service.MyAgentService
	var svcTokenSvc *service.ServiceTokenService
	var tokenSvc *service.TokenService
	var auditSvc *service.AuditService
	var cockpitSvc *service.CockpitService
	var webhookSvc *service.WebhookService
	var reaperCancel context.CancelFunc

	if cfg.DatabaseURL != "" {
		var err error
		pool, err = pgxpool.New(ctx, cfg.DatabaseURL)
		if err != nil {
			slog.Error("database connection failed", "error", err)
			os.Exit(1)
		}

		repo := pgstore.NewRepository(pool)
		adminStore := pgstore.NewAdminStore(pool, repo)
		adminSvc = service.NewAdminService(adminStore)

		pluginStore := pgstore.NewPluginStore(pool, repo)
		pluginSvc = service.NewPluginService(pluginStore)
		pluginSvc.SetSeatDefaults(cfg.SeatDefaultTTL, cfg.SeatDefaultGrace)

		reviewStore := pgstore.NewReviewStore(pool, repo)
		reviewSvc = service.NewReviewService(reviewStore)

		// Deploy pipeline: W1 validator + publish + smoke + promote.
		publishStore := pgstore.NewPublishStore(pool)
		publishSvc := service.NewPublishService(adminSvc, publishStore)

		smokeStore := pgstore.NewSmokeStore(pool)
		smokeSvc := service.NewSmokeTestService(pluginSvc, reviewSvc, smokeStore)

		promoteStore := pgstore.NewPromoteStore(pool)
		promoteSvc := service.NewPromoteService(promoteStore)

		validator := service.NewW1Validator()
		if validator.ScriptPath == "" {
			slog.Warn("W1 validator script not configured, deploy will use default path")
		}
		deploySvc = service.NewDeployService(validator, publishSvc, smokeSvc, promoteSvc)

		evolveStore := pgstore.NewEvolveStore(pool)
		evolveSvc = service.NewEvolveService(evolveStore)

		discussionStore := pgstore.NewDiscussionStore(pool, repo)
		discussionSvc = service.NewDiscussionService(discussionStore).WithPDFExtractor(pdf.ExtractText)

		areaStore := pgstore.NewAreaStore(pool, repo)
		localMatrixClient := pgstore.NewLocalMatrixClient(pool, repo)
		areaSvc = service.NewAreaService(areaStore, localMatrixClient)

		boxStore := pgstore.NewBoxStore(pool, repo)
		boxSvc = service.NewBoxService(boxStore, localMatrixClient)

		// Wire box into area for box-target flows.
		areaSvc.SetBoxStorer(boxSvc)

		// Wire area into plugin:
		// - flow trigger: finish-node → auto-trigger area flows (conveyor belt)
		// - MCP provider: task contract includes area's mounted MCPs
		pluginSvc.SetAreaFlowTrigger(areaSvc)
		pluginSvc.SetAreaMCPProvider(areaSvc)

		// --- v0.1a: Agent Mesh ---
		jwtSecret := os.Getenv("JWT_SECRET")
		if jwtSecret == "" {
			slog.Error("JWT_SECRET is required when DATABASE_URL is set")
			os.Exit(1)
		}

		authUserStore := pgstore.NewAuthUserStore(pool)
		tokenStore := pgstore.NewTokenStore(pool)
		auditStore := pgstore.NewAuditStore(pool)

		authSvc = service.NewAuthService(authUserStore, []byte(jwtSecret))
		tokenSvc = service.NewTokenService(tokenStore)
		auditSvc = service.NewAuditService(auditStore)

		// L1 product: Google id_token exchange. Disabled until
		// GOOGLE_OAUTH_ALLOWED_AUDIENCES is set (comma-separated client_ids
		// of the shell apps that may obtain Matrix JWTs via Google).
		if rawAud := strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_ALLOWED_AUDIENCES")); rawAud != "" {
			auds := []string{}
			for _, a := range strings.Split(rawAud, ",") {
				if a = strings.TrimSpace(a); a != "" {
					auds = append(auds, a)
				}
			}
			if len(auds) > 0 {
				authSvc.SetGoogleValidator(service.NewGoogleIDTokenValidator(), auds)
				slog.Info("google oauth exchange enabled", "audiences", len(auds))
			}
		}

		// D36: magic-link login + DB-backed sessions.
		// Empty RESEND_API_KEY → log-only emailer (test/dev).
		sessionStore := pgstore.NewSessionStore(pool)
		var emailer service.Emailer = email.LogEmailer{}
		if k := os.Getenv("RESEND_API_KEY"); k != "" {
			from := os.Getenv("RESEND_FROM")
			if from == "" {
				from = "Matrix <auth@matrix-os.fly.dev>"
			}
			emailer = email.NewResendEmailer(k, from)
		}
		sessionSvc = service.NewSessionService(authUserStore, sessionStore, emailer, service.SessionConfig{
			AppURL: os.Getenv("MATRIX_APP_URL"),
		})

		// D36 P1: per-user agent registry view.
		agentRegStore := pgstore.NewAgentRegistryStore(pool)
		agentRegSvc = service.NewAgentRegistryService(agentRegStore)

		// L1 product: "我的 Agent" (user-owned identities + secret auth).
		myAgentStore := pgstore.NewMyAgentStore(pool)
		myAgentSvc = service.NewMyAgentService(myAgentStore)

		// L1 product: service tokens for trusted-proxy integrations
		// (FYD, other shell backends).
		svcTokenStore := pgstore.NewServiceTokenStore(pool)
		svcTokenSvc = service.NewServiceTokenService(svcTokenStore)

		pluginSvc.SetAuditService(auditSvc)
		tokenSvc.SetAuditService(auditSvc)

		// WM → Matrix structural gate. Unset MATRIX_WM_URL → world_model
		// gates run advisory-only with a "not configured" warning.
		if wmClient := service.NewWorldModelClientFromEnv(); wmClient != nil {
			pluginSvc.SetWorldModelClient(wmClient)
			slog.Info("world-model gate client configured", "url", wmClient.BaseURL)
		}

		cockpitStore := pgstore.NewCockpitStore(pool)
		cockpitSvc = service.NewCockpitService(cockpitStore)
		// COCKPIT_PUBLIC=true bypasses area-admin check (test env).
		if os.Getenv("COCKPIT_PUBLIC") != "true" {
			cockpitSvc.SetTokenService(tokenSvc)
		}

		// P1.2: inbound CI/deploy webhook receivers (GitHub → Matrix).
		webhookStore := pgstore.NewWebhookStore(pool, repo)
		webhookSvc = service.NewWebhookService(
			webhookStore,
			os.Getenv("GITHUB_WEBHOOK_SECRET"),
			nil,
		)

		// Start background reaper with cancellable context.
		reaperStore := pgstore.NewReaperStore(pool)
		reaper := worker.NewReaper(reaperStore, cfg.ReaperInterval)
		var reaperCtx context.Context
		reaperCtx, reaperCancel = context.WithCancel(ctx)
		go reaper.Run(reaperCtx)

		slog.Info("database connected", "reaper_interval", cfg.ReaperInterval)
	} else {
		slog.Warn("DATABASE_URL not set, API will return 501")
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":"Matrix v1","status":"running"}`))
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	// Cockpit static UI — served from ./web/cockpit/ (COPYied in Dockerfile to /app/web/)
	// Hits /cockpit → serves web/cockpit/cockpit-sphere-mockup.html
	// The page itself calls GET /api/cockpit on same origin for live data.
	// D36 P1: agent registry single-page UI.
	mux.HandleFunc("GET /agents", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./web/agents.html")
	})

	mux.HandleFunc("GET /cockpit", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./web/cockpit/cockpit-sphere-mockup.html")
	})
	mux.Handle("GET /web/", http.StripPrefix("/web/", http.FileServer(http.Dir("./web"))))

	// D34: admin endpoint auth middleware. Built once and reused across all
	// /api/admin/* routes. AuditStore is best-effort (nil pool → log-only).
	var adminAuditStore *pgstore.AdminAuditStore
	if pool != nil {
		adminAuditStore = pgstore.NewAdminAuditStore(pool)
	}
	adminMW := handler.RequireAdminToken(handler.AdminAuthConfig{
		PrimaryToken: cfg.AdminToken,
		NextToken:    cfg.AdminTokenNext,
		Mode:         handler.AdminAuthMode(cfg.AdminAuthMode),
		AuditStore:   adminAuditStore,
	})

	handler.RegisterPixelRoutes(mux)
	handler.RegisterAdminRoutes(mux, adminSvc, adminMW)
	handler.RegisterServiceTokenAdminRoutes(mux, svcTokenSvc, adminMW)
	handler.RegisterPluginRoutes(mux, pluginSvc)
	// RSN-022 follow-up: persist plugin calls by trace_id + read-only
	// timeline query (admin_access_log ∪ matrix_trace_events).
	if pool != nil {
		traceStore := pgstore.NewTraceStore(pool)
		handler.SetPluginTraceRecorder(traceStore)
		handler.RegisterTraceRoutes(mux, traceStore, adminMW)
	} else {
		handler.RegisterTraceRoutes(mux, nil, adminMW)
	}
	handler.RegisterReviewRoutes(mux, reviewSvc)
	handler.RegisterDeployRoutes(mux, deploySvc, cfg.DeployToken)
	handler.RegisterEvolveRoutes(mux, evolveSvc, adminMW)
	if discussionSvc != nil {
		handler.RegisterDiscussionRoutes(mux, discussionSvc, sessionSvc, myAgentSvc, authSvc, svcTokenSvc)
	}
	if areaSvc != nil {
		handler.RegisterAreaRoutes(mux, areaSvc)
		handler.RegisterAreaAdminRoutes(mux, areaSvc, adminMW)
	}
	if boxSvc != nil {
		handler.RegisterBoxRoutes(mux, boxSvc)
		handler.RegisterBoxAdminRoutes(mux, boxSvc, adminMW)
	}
	if webhookSvc != nil {
		handler.RegisterWebhookRoutes(mux, webhookSvc, adminMW)
	}

	// F1 变律 A3/T7 routing-governance endpoints + bridge into plugin layer.
	// ALL F1 flags are opt-in: unset == legacy behavior, no routes registered.
	//   MATRIX_VARIANCE_FEEDBACK_ENABLED=true  → /api/workflow/.../feedback
	//   MATRIX_VARIANCE_ER_ENABLED=true        → /api/admin/evolution-requests
	//   MATRIX_VARIANCE_CHOOSER_ENABLED=true   → plugin.EnterRoom hook
	//   MATRIX_VARIANCE_METRICS_ENABLED=true   → plugin.FinishNode hook
	//   MATRIX_METRICS_EVENTS_BACKED=true      → events-backed aggregation
	// Requires DB; silently skipped when pool is nil.
	if pool != nil {
		var fbSvc *variance.FeedbackService
		if os.Getenv("MATRIX_VARIANCE_FEEDBACK_ENABLED") == "true" {
			fbSvc = variance.NewFeedbackService(pgstore.NewFeedbackStore(pool), nil)
			handler.RegisterVarianceFeedbackRoutes(mux, fbSvc)
			slog.Info("variance feedback endpoint registered")
		}
		var erSvc *variance.EvolutionRequestService
		if os.Getenv("MATRIX_VARIANCE_ER_ENABLED") == "true" {
			erSvc = variance.NewEvolutionRequestService(pgstore.NewEvolutionRequestStore(pool), nil)
			// Admin routes require JWT middleware — refuse registration if
			// auth is not configured. Prevents accidental public exposure.
			if authSvc != nil {
				handler.RegisterVarianceAdminRoutes(mux, erSvc, handler.JWTAuth(authSvc))
				slog.Info("variance evolution_requests admin registered (JWT-gated)")
			} else {
				slog.Warn("MATRIX_VARIANCE_ER_ENABLED=true but authSvc is nil — admin routes NOT registered")
			}
		}

		// Wire the plugin-layer bridge. Chooser and metrics flags are
		// independent so they can ship separately. Bridge itself defers
		// to per-room pre_route_enabled for chooser activation; the
		// env flag is the operator-wide kill switch.
		chooserOn := os.Getenv("MATRIX_VARIANCE_CHOOSER_ENABLED") == "true"
		metricsOn := os.Getenv("MATRIX_VARIANCE_METRICS_ENABLED") == "true"
		if (chooserOn || metricsOn) && pluginSvc != nil {
			bridge := &service.VarianceBridge{
				ChooserEnabled: chooserOn,
				MetricsEnabled: metricsOn,
				ER:             erSvc,
			}
			if metricsOn {
				bridge.Agg = variance.NewAggregator(
					pgstore.NewMetricsEventsStore(pool),
					variance.Options{
						EventsBacked: os.Getenv("MATRIX_METRICS_EVENTS_BACKED") == "true",
					},
				)
			}
			pluginSvc.SetVarianceBridge(bridge)
			slog.Info("variance bridge wired",
				"chooser_enabled", chooserOn,
				"metrics_enabled", metricsOn,
				"events_backed", os.Getenv("MATRIX_METRICS_EVENTS_BACKED") == "true")
		}
	}

	// v0.1a: Agent Mesh routes (with middleware)
	if authSvc != nil {
		rl := handler.NewRateLimiter()
		jwtMW := handler.JWTAuth(authSvc)
		agentMW := handler.AgentTokenAuth(tokenSvc)

		// Public (rate limit only)
		handler.RegisterAuthRoutes(mux, authSvc) // register/login/bootstrap — rate limited inside handler
		mux.Handle("POST /api/auth/register", rl.Limit(20, handler.ByIP, http.HandlerFunc(handler.AuthRegisterHandler(authSvc))))
		mux.Handle("POST /api/auth/login", rl.Limit(20, handler.ByIP, http.HandlerFunc(handler.AuthLoginHandler(authSvc))))
		mux.Handle("POST /api/auth/google-exchange", rl.Limit(20, handler.ByIP, http.HandlerFunc(handler.AuthGoogleExchangeHandler(authSvc))))

		// D36: magic-link login + DB session cookie.
		// Rate limit magic-link request to 5/hour per IP (anti-enum + abuse).
		if sessionSvc != nil {
			handler.RegisterSessionRoutes(mux, sessionSvc)
			// Override request endpoint with stricter rate limit.
			mlReq := http.HandlerFunc(handler.SessionMagicLinkRequestHandler(sessionSvc))
			mux.Handle("POST /api/auth/magic-link-request",
				rl.Limit(5, handler.ByIP, mlReq))
		}

		// D36 P1: per-user agent registry view (cookie-authenticated).
		handler.RegisterAgentRegistryRoutes(mux, agentRegSvc, sessionSvc)

		// L1 product: "我的 Agent" CRUD (cookie-authenticated).
		handler.RegisterMyAgentRoutes(mux, myAgentSvc, sessionSvc, authSvc, svcTokenSvc)

		// JWT-protected (rate limit → JWT → handler)
		mux.Handle("POST /api/tokens", rl.Limit(30, handler.ByUser, jwtMW(http.HandlerFunc(handler.TokenCreateHandler(tokenSvc)))))
		mux.Handle("GET /api/tokens", jwtMW(http.HandlerFunc(handler.TokenListHandler(tokenSvc))))
		mux.Handle("PATCH /api/tokens/{token_id}", jwtMW(http.HandlerFunc(handler.TokenUpdateHandler(tokenSvc))))
		mux.Handle("DELETE /api/tokens/{token_id}", jwtMW(http.HandlerFunc(handler.TokenRevokeHandler(tokenSvc))))
		mux.Handle("GET /api/audit/events", jwtMW(http.HandlerFunc(handler.AuditQueryHandler(auditSvc, tokenSvc))))
		if cockpitSvc != nil {
			if os.Getenv("COCKPIT_PUBLIC") == "true" {
				// Test env: no JWT required, matches SetTokenService skip above
				mux.Handle("GET /api/cockpit", http.HandlerFunc(handler.CockpitHandler(cockpitSvc)))
			} else {
				mux.Handle("GET /api/cockpit", jwtMW(http.HandlerFunc(handler.CockpitHandler(cockpitSvc))))
			}
		}

		// AgentToken-protected (rate limit → agent auth → handler)
		mux.Handle("GET /api/agent/token-info", rl.Limit(10, handler.ByToken, agentMW(http.HandlerFunc(handler.TokenIntrospectHandler(tokenSvc)))))
		mux.Handle("POST /api/agent/events", rl.Limit(30, handler.ByToken, agentMW(http.HandlerFunc(handler.AgentEventHandler(auditSvc, tokenSvc)))))
	}

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler.RequestLogging(handler.CORS(mux)),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start HTTP server in background.
	errCh := make(chan error, 1)
	go func() {
		slog.Info("matrix starting", "port", cfg.Port)
		errCh <- srv.ListenAndServe()
	}()

	// Wait for shutdown signal or server error.
	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "error", err)
			os.Exit(1)
		}
	}

	// Graceful shutdown: drain in-flight requests.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()

	slog.Info("shutting down HTTP server", "timeout", cfg.ShutdownTimeout)
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP shutdown error", "error", err)
	}

	// Stop reaper.
	if reaperCancel != nil {
		reaperCancel()
	}

	// Close database pool.
	if pool != nil {
		pool.Close()
	}

	slog.Info("matrix stopped")
}

// config holds all runtime configuration from environment variables.
type config struct {
	Port            string
	DatabaseURL     string
	LogLevel        slog.Level
	LogFormat       string // "text" or "json"
	ReaperInterval  time.Duration
	ShutdownTimeout time.Duration
	SeatDefaultTTL  int // seconds, fallback when room seat_policy omits ttl
	SeatDefaultGrace int // seconds, fallback when room seat_policy omits grace_period
	DeployToken     string // shared secret for deploy endpoint auth
	AdminToken      string // D34: shared secret for /api/admin/* Bearer auth
	AdminTokenNext  string // D34: optional second valid token for zero-downtime rotation
	AdminAuthMode   string // D34: "warn" | "enforce" — defaults to "enforce"
}

func loadConfig() config {
	cfg := config{
		Port:             envOr("PORT", "8000"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		LogFormat:        envOr("LOG_FORMAT", "text"),
		ReaperInterval:   envDuration("REAPER_INTERVAL", 10*time.Second),
		ShutdownTimeout:  envDuration("SHUTDOWN_TIMEOUT", 15*time.Second),
		SeatDefaultTTL:   envInt("SEAT_DEFAULT_TTL", 300),
		SeatDefaultGrace: envInt("SEAT_DEFAULT_GRACE", 30),
		DeployToken:      os.Getenv("MATRIX_DEPLOY_TOKEN"),
		AdminToken:       os.Getenv("MATRIX_ADMIN_TOKEN"),
		AdminTokenNext:   os.Getenv("MATRIX_ADMIN_TOKEN_NEXT"),
		AdminAuthMode:    envOr("MATRIX_ADMIN_AUTH_MODE", "enforce"),
	}

	switch envOr("LOG_LEVEL", "info") {
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "warn":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		cfg.LogLevel = slog.LevelInfo
	}

	return cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	// Try as seconds first (e.g. "10").
	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(secs) * time.Second
	}
	// Try as duration string (e.g. "10s", "1m").
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	return fallback
}
