package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/axiqra/engine/internal/agent"
	"github.com/axiqra/engine/internal/auth"
	"github.com/axiqra/engine/internal/config"
	"github.com/axiqra/engine/internal/db"
	"github.com/axiqra/engine/internal/doc"
	"github.com/axiqra/engine/internal/domain"
	"github.com/axiqra/engine/internal/events"
	"github.com/axiqra/engine/internal/httpapi"
	"github.com/axiqra/engine/internal/ingest"
	"github.com/axiqra/engine/internal/mcp"
	"github.com/axiqra/engine/internal/memory"
	"github.com/axiqra/engine/internal/rag"
	"github.com/axiqra/engine/internal/space"
	"github.com/axiqra/engine/internal/storage"
)

func normalizeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "kb":
		return "kb"
	case "orch":
		return "orch"
	default:
		return "all"
	}
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: axiqra-engine <serve|migrate|bootstrap-admin|doctor|mcp-stdio|pat|task|memory|reindex>")
		os.Exit(1)
	}
	cfg := config.Load()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	switch os.Args[1] {
	case "migrate":
		pool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
		if err != nil {
			slog.Error("connect migrator db failed", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		if err := pool.Migrate(ctx); err != nil {
			slog.Error("migration failed", "err", err)
			os.Exit(1)
		}
		slog.Info("migrations completed successfully")

	case "doctor":
		fs := flag.NewFlagSet("doctor", flag.ExitOnError)
		quiet := fs.Bool("quiet", false, "suppress JSON output")
		_ = fs.Parse(os.Args[2:])
		pool, err := db.Connect(ctx, cfg.DatabaseAppURL)
		if err != nil {
			slog.Error("doctor db connect failed", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		rep, err := pool.Doctor(ctx)
		if err != nil {
			slog.Error("doctor query failed", "err", err)
			os.Exit(1)
		}
		if !*quiet {
			b, _ := json.MarshalIndent(rep, "", "  ")
			fmt.Println(string(b))
		}
		if !rep.Healthy || rep.RoleBypassRLS {
			os.Exit(1)
		}

	case "bootstrap-admin":
		fs := flag.NewFlagSet("bootstrap-admin", flag.ExitOnError)
		email := fs.String("email", "", "admin email")
		handle := fs.String("handle", "", "admin handle")
		name := fs.String("name", "", "display name")
		pass := fs.String("password", "", "admin password (>=8 chars)")
		_ = fs.Parse(os.Args[2:])

		adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
		if err != nil {
			slog.Error("connect db failed", "err", err)
			os.Exit(1)
		}
		defer adminPool.Close()
		appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
		if err != nil {
			slog.Error("connect app db failed", "err", err)
			os.Exit(1)
		}
		defer appPool.Close()

		authSvc := auth.NewService(appPool, adminPool)
		res, err := authSvc.BootstrapAdmin(ctx, *email, *handle, *name, *pass)
		if err != nil {
			slog.Error("bootstrap-admin failed", "err", err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))

	case "mcp-stdio":
		fs := flag.NewFlagSet("mcp-stdio", flag.ExitOnError)
		pat := fs.String("pat", os.Getenv("AXIQRA_PAT"), "Personal Access Token")
		e2eeKey := fs.String("e2ee-key", os.Getenv("AXIQRA_E2EE_PRIVATE_KEY"), "SM2 E2EE Private Key (64-hex)")
		mode := fs.String("mode", os.Getenv("AXIQRA_MODE"), "Kernel mode: all (default) | kb | orch")
		toolset := fs.String("toolset", os.Getenv("AXIQRA_MCP_TOOLSET"), "MCP toolset filter: core (default), core,knowledge, all, war-room")
		_ = fs.Parse(os.Args[2:])

		k := normalizeMode(*mode)
		app, cleanup, err := buildApp(ctx, cfg, k)
		if err != nil {
			slog.Error("init app failed", "err", err)
			os.Exit(1)
		}
		defer cleanup()
		pc, err := app.authSvc.AuthenticateBearer(ctx, *pat)
		if err != nil {
			slog.Error("authenticate PAT failed", "err", err)
			os.Exit(1)
		}
		ts := *toolset
		if ts == "" && (k == "kb" || k == "orch") {
			ts = "all"
		}
		mcpCtx := mcp.WithKernel(mcp.WithToolset(mcp.WithE2EEPrivateKey(ctx, *e2eeKey), ts), k)
		if err := app.mcpServer.ServeStdio(mcpCtx, pc, os.Stdin, os.Stdout); err != nil {
			slog.Error("mcp stdio error", "err", err)
			os.Exit(1)
		}

	case "pat":
		fs := flag.NewFlagSet("pat", flag.ExitOnError)
		token := fs.String("pat", os.Getenv("AXIQRA_PAT"), "Existing admin PAT")
		label := fs.String("label", "cli-pat", "PAT label")
		profile := fs.String("profile", "writer", "MCP profile: reader|writer|publisher|admin")
		_ = fs.Parse(os.Args[2:])
		app, cleanup, err := buildApp(ctx, cfg, "all")
		if err != nil {
			slog.Error("init app failed", "err", err)
			os.Exit(1)
		}
		defer cleanup()
		pc, err := app.authSvc.AuthenticateBearer(ctx, *token)
		if err != nil {
			slog.Error("auth failed", "err", err)
			os.Exit(1)
		}
		_, plain, err := app.authSvc.CreatePAT(ctx, pc, *label, []string{"mcp:" + *profile}, []string{*profile}, nil, 90)
		if err != nil {
			slog.Error("create pat failed", "err", err)
			os.Exit(1)
		}
		fmt.Println(plain)

	case "task":
		fs := flag.NewFlagSet("task", flag.ExitOnError)
		token := fs.String("pat", os.Getenv("AXIQRA_PAT"), "Human approver PAT")
		approveID := fs.String("approve", "", "Agent task UUID to approve")
		_ = fs.Parse(os.Args[2:])
		app, cleanup, err := buildApp(ctx, cfg, "orch")
		if err != nil {
			slog.Error("init app failed", "err", err)
			os.Exit(1)
		}
		defer cleanup()
		pc, err := app.authSvc.AuthenticateBearer(ctx, *token)
		if err != nil {
			slog.Error("auth failed", "err", err)
			os.Exit(1)
		}
		tid, err := uuid.Parse(*approveID)
		if err != nil {
			slog.Error("invalid task UUID", "err", err)
			os.Exit(1)
		}
		if _, err := app.taskRuntime.ApproveAndExecute(ctx, pc, tid, "", func(ctx context.Context, t *agent.Task) (map[string]any, error) {
			return map[string]any{"approved_via": "cli"}, nil
		}); err != nil {
			slog.Error("approve task failed", "err", err)
			os.Exit(1)
		}
		fmt.Printf("task %s approved\n", tid)

	case "memory":
		fs := flag.NewFlagSet("memory", flag.ExitOnError)
		token := fs.String("pat", os.Getenv("AXIQRA_PAT"), "User PAT")
		query := fs.String("query", "", "Search memories")
		_ = fs.Parse(os.Args[2:])
		app, cleanup, err := buildApp(ctx, cfg, "kb")
		if err != nil {
			slog.Error("init app failed", "err", err)
			os.Exit(1)
		}
		defer cleanup()
		pc, err := app.authSvc.AuthenticateBearer(ctx, *token)
		if err != nil {
			slog.Error("auth failed", "err", err)
			os.Exit(1)
		}
		mems, err := app.memSvc.Recall(ctx, pc, memory.RecallInput{Query: *query, Limit: 20})
		if err != nil {
			slog.Error("memory recall failed", "err", err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(mems, "", "  ")
		fmt.Println(string(b))

	case "reindex":
		fs := flag.NewFlagSet("reindex", flag.ExitOnError)
		tenantStr := fs.String("tenant", "", "Tenant UUID to reindex")
		_ = fs.Parse(os.Args[2:])
		tid, err := uuid.Parse(*tenantStr)
		if err != nil {
			slog.Error("valid --tenant UUID required", "err", err)
			os.Exit(1)
		}
		app, cleanup, err := buildApp(ctx, cfg, "kb")
		if err != nil {
			slog.Error("init app failed", "err", err)
			os.Exit(1)
		}
		defer cleanup()
		var docIDs []uuid.UUID
		err = app.workerPool.WithTenantTx(ctx, tid, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id FROM documents WHERE deleted_at IS NULL AND lifecycle_status = 'active'`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				if rows.Scan(&id) == nil {
					docIDs = append(docIDs, id)
				}
			}
			return rows.Err()
		})
		if err != nil {
			slog.Error("query docs failed", "err", err)
			os.Exit(1)
		}
		for _, id := range docIDs {
			if err := app.ragSvc.IndexDocument(ctx, tid, id); err != nil {
				slog.Error("reindex doc failed", "doc_id", id, "err", err)
			}
		}
		slog.Info("reindex completed", "tenant_id", tid, "docs", len(docIDs))

	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		mode := fs.String("mode", os.Getenv("AXIQRA_MODE"), "Kernel mode: all (default) | kb | orch")
		_ = fs.Parse(os.Args[2:])
		k := normalizeMode(*mode)

		app, cleanup, err := buildApp(ctx, cfg, k)
		if err != nil {
			slog.Error("init app failed", "err", err)
			os.Exit(1)
		}
		defer cleanup()

		// Shared workers: Webhook & SSE
		whWorker := events.NewWorker(app.adminPool, events.ConsumerWebhookDispatcher, func(wctx context.Context, env domain.EventEnvelope) error {
			return app.webhookSvc.DeliverEvent(wctx, env)
		})
		go whWorker.Run(ctx)

		sseWorker := events.NewWorker(app.adminPool, events.ConsumerSSEHub, func(wctx context.Context, env domain.EventEnvelope) error {
			app.sseHub.Broadcast(env.TenantID, env.EventType, env)
			return nil
		})
		go sseWorker.Run(ctx)

		// KB Kernel workers
		if k == "all" || k == "kb" {
			idxWorker := events.NewWorker(app.adminPool, events.ConsumerSearchIndexer, func(wctx context.Context, env domain.EventEnvelope) error {
				if env.AggregateType == "document" {
					return app.ragSvc.IndexDocument(wctx, env.TenantID, env.AggregateID)
				}
				return nil
			})
			go idxWorker.Run(ctx)

			go func() {
				t := time.NewTicker(1 * time.Hour)
				defer t.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-t.C:
						_, _ = app.blobSvc.CleanupOrphans(ctx, app.adminPool)
					}
				}
			}()
		}

		// Orch Kernel workers
		if k == "all" || k == "orch" {
			go func() {
				t := time.NewTicker(mcp.RelaySweepInterval)
				defer t.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-t.C:
						app.mcpServer.SweepStaleRelays(ctx)
					}
				}
			}()

			go func() {
				t := time.NewTicker(mcp.TaskLeaseSweepInterval)
				defer t.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-t.C:
						app.mcpServer.SweepTaskLeases(ctx)
					}
				}
			}()
		}

		srv := &http.Server{
			Addr:              cfg.HTTPAddr,
			Handler:           app.router,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			<-ctx.Done()
			shutCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
			defer c()
			_ = srv.Shutdown(shutCtx)
		}()
		slog.Info("axiqra-engine listening", "addr", cfg.HTTPAddr, "mode", k)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server error", "err", err)
			os.Exit(1)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		os.Exit(1)
	}
}

type application struct {
	appPool     *db.Pool
	workerPool  *db.Pool
	adminPool   *db.Pool
	authSvc     *auth.Service
	ragSvc      *rag.Service
	memSvc      *memory.Service
	taskRuntime *agent.TaskRuntime
	webhookSvc  *events.WebhookService
	sseHub      *events.SSEHub
	blobSvc     *storage.Service
	mcpServer   *mcp.Server
	router      *httpapi.Router
}

func buildApp(ctx context.Context, cfg config.Config, mode string) (*application, func(), error) {
	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		return nil, nil, err
	}
	workerPool, err := db.Connect(ctx, cfg.DatabaseWorkerURL)
	if err != nil {
		appPool.Close()
		return nil, nil, err
	}
	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		appPool.Close()
		workerPool.Close()
		return nil, nil, err
	}
	blobStore, err := storage.NewLocalVolumeStore(cfg.BlobStorageDir)
	if err != nil {
		return nil, nil, err
	}

	authSvc := auth.NewService(appPool, adminPool)
	oauthSvc := auth.NewOAuthService(appPool, adminPool, cfg.PublicBaseURL, cfg.MCPPublicURL, cfg.EnableDCRCompat)
	spaceSvc := space.NewService(appPool, authSvc, cfg.MaxSpaceDepth)
	docSvc := doc.NewService(appPool, authSvc)
	embedder := rag.NewOpenAICompatEmbedder(cfg.EmbeddingBaseURL, cfg.EmbeddingAPIKey, cfg.EmbeddingModel, cfg.EmbeddingSpace, cfg.EmbeddingDim)
	ragSvc := rag.NewService(appPool, workerPool, authSvc, embedder)
	ragSvc.SetReranker(rag.NewOpenAICompatReranker(cfg.RerankBaseURL, cfg.RerankAPIKey, cfg.RerankModel))
	chatSvc := rag.NewChatService(ragSvc, cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)
	memSvc := memory.NewService(appPool, authSvc)
	blobSvc := storage.NewService(appPool, blobStore, cfg.MaxUploadBytes)
	taskRuntime := agent.NewTaskRuntime(appPool, authSvc)
	sseHub := events.NewSSEHub()
	webhookSvc := events.NewWebhookService(appPool, workerPool)
	webPushSvc := events.NewWebPushService(appPool, cfg.WebPushVAPIDPublicKey, cfg.WebPushVAPIDPrivateKey, cfg.WebPushVAPIDSubject)
	sseHub.SetBroadcastHook(webPushSvc.HandleSSEEvent)
	ingestSvc := ingest.NewService(appPool, spaceSvc, docSvc, cfg.DoclingURL)
	features := make(map[string]bool, len(cfg.FeatureFlags))
	for _, name := range cfg.FeatureFlags {
		features[name] = true
	}

	mcpSrv := mcp.NewServer(authSvc, spaceSvc, docSvc, ragSvc, memSvc, taskRuntime)
	mcpSrv.SetDB(appPool)
	mcpSrv.SetAdminPool(adminPool)
	mcpSrv.SetFeatures(features)
	mcpSrv.SetSSE(sseHub)
	mcpSrv.SetIngest(ingestSvc)
	mcpSrv.SetPublicBaseURL(cfg.PublicBaseURL)
	mcpSrv.SetLLM(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)

	router := httpapi.NewRouter(httpapi.Services{
		Mode:               mode,
		AppPool:            appPool,
		AdminPool:          adminPool,
		Auth:               authSvc,
		OAuth:              oauthSvc,
		Space:              spaceSvc,
		Doc:                docSvc,
		RAG:                ragSvc,
		Chat:               chatSvc,
		Memory:             memSvc,
		Blob:               blobSvc,
		Tasks:              taskRuntime,
		MCP:                mcpSrv,
		SSE:                sseHub,
		Webhooks:           webhookSvc,
		WebPush:            webPushSvc,
		Ingest:             ingestSvc,
		PublicBaseURL:      cfg.PublicBaseURL,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		PublicRPM:          cfg.RateLimitPublicRPM,
		MCPRPM:             cfg.RateLimitMCPReadRPM,
		Features:           features,
	})

	cleanup := func() {
		appPool.Close()
		workerPool.Close()
		adminPool.Close()
	}
	return &application{
		appPool:     appPool,
		workerPool:  workerPool,
		adminPool:   adminPool,
		authSvc:     authSvc,
		ragSvc:      ragSvc,
		memSvc:      memSvc,
		taskRuntime: taskRuntime,
		webhookSvc:  webhookSvc,
		sseHub:      sseHub,
		blobSvc:     blobSvc,
		mcpServer:   mcpSrv,
		router:      router,
	}, cleanup, nil
}
