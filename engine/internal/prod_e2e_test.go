package internal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/axiqra/engine/internal/agent"
	"github.com/axiqra/engine/internal/auth"
	"github.com/axiqra/engine/internal/config"
	"github.com/axiqra/engine/internal/db"
	"github.com/axiqra/engine/internal/doc"
	"github.com/axiqra/engine/internal/events"
	"github.com/axiqra/engine/internal/httpapi"
	"github.com/axiqra/engine/internal/ingest"
	"github.com/axiqra/engine/internal/mcp"
	"github.com/axiqra/engine/internal/memory"
	"github.com/axiqra/engine/internal/rag"
	"github.com/axiqra/engine/internal/space"
	"github.com/axiqra/engine/internal/storage"
)

func TestProductionReadinessAPIContract(t *testing.T) {
	if os.Getenv("AXIQRA_LIVE_DB_TEST") != "1" {
		t.Skip("set AXIQRA_LIVE_DB_TEST=1 to run live production contract tests")
	}
	ctx := context.Background()
	cfg := config.Load()

	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, _ = adminPool.Exec(ctx, `TRUNCATE tenants, principals CASCADE`)

	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app: %v", err)
	}
	defer appPool.Close()
	workerPool, err := db.Connect(ctx, cfg.DatabaseWorkerURL)
	if err != nil {
		t.Fatalf("connect worker: %v", err)
	}
	defer workerPool.Close()

	blobStore, _ := storage.NewLocalVolumeStore(t.TempDir())
	authSvc := auth.NewService(appPool, adminPool)
	oauthSvc := auth.NewOAuthService(appPool, adminPool, cfg.PublicBaseURL, cfg.MCPPublicURL, true)
	spaceSvc := space.NewService(appPool, authSvc, 12)
	docSvc := doc.NewService(appPool, authSvc)
	ragSvc := rag.NewService(appPool, workerPool, authSvc, rag.NewOpenAICompatEmbedder("", "", "bge-m3", "default:bge-m3:v1:1024:cosine", 1024))
	chatSvc := rag.NewChatService(ragSvc, "", "", "")
	memSvc := memory.NewService(appPool, authSvc)
	blobSvc := storage.NewService(appPool, blobStore, 10*1024*1024)
	taskRuntime := agent.NewTaskRuntime(appPool, authSvc)
	sseHub := events.NewSSEHub()
	webhookSvc := events.NewWebhookService(appPool, workerPool)
	ingestSvc := ingest.NewService(appPool, spaceSvc, docSvc, "")
	mcpSrv := mcp.NewServer(authSvc, spaceSvc, docSvc, ragSvc, memSvc, taskRuntime)
	mcpSrv.SetSSE(sseHub)

	router := httpapi.NewRouter(httpapi.Services{
		Mode:      "all",
		AppPool:   appPool,
		AdminPool: adminPool,
		Auth:      authSvc,
		OAuth:     oauthSvc,
		Space:     spaceSvc,
		Doc:       docSvc,
		RAG:       ragSvc,
		Chat:      chatSvc,
		Memory:    memSvc,
		Blob:      blobSvc,
		Tasks:     taskRuntime,
		MCP:       mcpSrv,
		SSE:       sseHub,
		Webhooks:  webhookSvc,
		Ingest:    ingestSvc,
		PublicBaseURL:      "http://127.0.0.1:8080",
		CORSAllowedOrigins: []string{"http://localhost:3000"},
		PublicRPM:          500,
		MCPRPM:             500,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	boot, err := authSvc.BootstrapAdmin(ctx, "admin@axiqra.local", "axiqra", "Axiqra主站", "SuperSecret!2026")
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	adminPC, _ := authSvc.AuthenticateBearer(ctx, boot.AdminPAT)

	// 1. CORS Preflight + Security Headers
	optReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/v1/spaces", nil)
	optReq.Header.Set("Origin", "http://localhost:3000")
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil || optResp.StatusCode != http.StatusNoContent || optResp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("CORS preflight failed: status=%v origin=%q err=%v", optResp.StatusCode, optResp.Header.Get("Access-Control-Allow-Origin"), err)
	}
	if optResp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security header X-Frame-Options")
	}
	_ = optResp.Body.Close()

	// 2. OpenAPI 3.1 & Prometheus /metrics
	oaResp, err := http.Get(ts.URL + "/openapi.json")
	if err != nil || oaResp.StatusCode != http.StatusOK {
		t.Fatalf("openapi.json failed: %v %v", oaResp, err)
	}
	var oaDoc map[string]any
	_ = json.NewDecoder(oaResp.Body).Decode(&oaDoc)
	_ = oaResp.Body.Close()
	if oaDoc["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %v", oaDoc["openapi"])
	}

	mResp, err := http.Get(ts.URL + "/metrics")
	if err != nil || mResp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics failed: %v %v", mResp, err)
	}
	mBody, _ := io.ReadAll(mResp.Body)
	_ = mResp.Body.Close()
	if !strings.Contains(string(mBody), "axiqra_http_requests_total") {
		t.Fatalf("/metrics missing axiqra_http_requests_total")
	}

	// 3. Human Email/Password Login -> HttpOnly Cookie -> /api/v1/me -> Logout -> 401
	loginResp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"email":"admin@axiqra.local","password":"SuperSecret!2026"}`))
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("human login failed: %v %v", loginResp, err)
	}
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == "axiqra_session" {
			sessCookie = c
		}
	}
	_ = loginResp.Body.Close()
	if sessCookie == nil || !sessCookie.HttpOnly {
		t.Fatalf("expected HttpOnly axiqra_session cookie")
	}

	meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meReq.AddCookie(sessCookie)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("/api/v1/me with session cookie failed: %v %v", meResp, err)
	}
	_ = meResp.Body.Close()

	outReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/logout", nil)
	outReq.AddCookie(sessCookie)
	outResp, err := http.DefaultClient.Do(outReq)
	if err != nil || outResp.StatusCode != http.StatusOK {
		t.Fatalf("logout failed: %v %v", outResp, err)
	}
	_ = outResp.Body.Close()

	meAfterReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meAfterReq.AddCookie(sessCookie)
	meAfterResp, _ := http.DefaultClient.Do(meAfterReq)
	if meAfterResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked session MUST return 401, got %d", meAfterResp.StatusCode)
	}
	_ = meAfterResp.Body.Close()

	// 4. Document Versions + Rollback + Streaming Grounded Chat SSE
	d, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID: boot.SpaceID, Slug: "prod-doc", Title: "生产基座验收文档",
		ContentMarkdown: "# 生产基座\n\n第一版正文包含 ParadeDB 索引与 SSE 流式问答。",
	})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}
	_, _ = docSvc.Update(ctx, adminPC, doc.UpdateInput{
		DocumentID: d.ID, BaseVersion: 1, ContentMarkdown: "# 生产基座\n\n第二版临时改动。", ChangeSummary: "v2",
	})
	rbReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/documents/"+d.ID.String()+"/rollback",
		bytes.NewBufferString(`{"target_version":1}`))
	rbReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	rbResp, err := http.DefaultClient.Do(rbReq)
	if err != nil || rbResp.StatusCode != http.StatusOK {
		t.Fatalf("rollback failed: %v %v", rbResp, err)
	}
	_ = rbResp.Body.Close()
	_ = ragSvc.IndexDocument(ctx, boot.TenantID, d.ID)

	cs, _ := chatSvc.CreateSession(ctx, adminPC, "all_readable", nil, "SSE Stream Test")
	stReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/chat/sessions/"+cs.ID.String()+"/stream",
		bytes.NewBufferString(`{"question":"ParadeDB"}`))
	stReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	stResp, err := http.DefaultClient.Do(stReq)
	if err != nil || stResp.StatusCode != http.StatusOK {
		t.Fatalf("chat stream failed: %v %v", stResp, err)
	}
	stBody, _ := io.ReadAll(stResp.Body)
	_ = stResp.Body.Close()
	if !strings.Contains(string(stBody), "event: citations") || !strings.Contains(string(stBody), "event: delta") || !strings.Contains(string(stBody), "event: done") {
		t.Fatalf("chat SSE stream missing expected events: %s", string(stBody))
	}
}
