package internal_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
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

func TestFullEndToEndAndAdversarialMatrix(t *testing.T) {
	if os.Getenv("AXIQRA_LIVE_DB_TEST") != "1" {
		t.Skip("set AXIQRA_LIVE_DB_TEST=1 to run live ParadeDB PG18 integration & adversarial tests")
	}
	ctx := context.Background()
	cfg := config.Load()

	// 1. Connect migrator and run idempotent advisory-locked baseline migrations (0001..0003)
	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect migrator db: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Clean slate for repeatable test runs (CASCADE covers shared + KB + Orch tenant-scoped tables)
	_, err = adminPool.Exec(ctx, `TRUNCATE tenants, principals CASCADE`)
	if err != nil {
		t.Fatalf("truncate test state: %v", err)
	}

	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	defer appPool.Close()

	workerPool, err := db.Connect(ctx, cfg.DatabaseWorkerURL)
	if err != nil {
		t.Fatalf("connect worker db: %v", err)
	}
	defer workerPool.Close()

	// 2. Doctor & FORCE RLS verification across shared + KB + Orch baseline tables (26+21+21 = 68)
	docRep, err := appPool.Doctor(ctx)
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	t.Logf("DOCTOR: pg=%s role=%s bypass_rls=%v exts=%v rls_forced=%d bm25=%v",
		docRep.PGVersion, docRep.CurrentRole, docRep.RoleBypassRLS, docRep.Extensions, docRep.RLSForcedTables, docRep.HasBM25Index)
	if !docRep.Healthy || docRep.RoleBypassRLS || docRep.RLSForcedTables < 68 {
		t.Fatalf("doctor security check failed (expect >=68 FORCE RLS tables): %+v", docRep)
	}

	blobDir := t.TempDir()
	blobStore, err := storage.NewLocalVolumeStore(blobDir)
	if err != nil {
		t.Fatalf("blob store: %v", err)
	}

	authSvc := auth.NewService(appPool, adminPool)
	oauthSvc := auth.NewOAuthService(appPool, adminPool, cfg.PublicBaseURL, cfg.MCPPublicURL, true)
	spaceSvc := space.NewService(appPool, authSvc, 12)
	docSvc := doc.NewService(appPool, authSvc)
	embedder := rag.NewOpenAICompatEmbedder("", "", "bge-m3", "default:bge-m3:v1:1024:cosine", 1024)
	ragSvc := rag.NewService(appPool, workerPool, authSvc, embedder)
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
		PublicRPM: 500,
		MCPRPM:    500,
	})

	// 3. BootstrapAdmin one-time lock test
	boot, err := authSvc.BootstrapAdmin(ctx, "admin@axiqra.local", "axiqra", "Axiqra主站", "SuperSecret!2026")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	if _, err := authSvc.BootstrapAdmin(ctx, "evil@axiqra.local", "evil", "Evil", "SuperSecret!2026"); err == nil {
		t.Fatalf("second bootstrap-admin MUST fail closed!")
	}
	adminPC, err := authSvc.AuthenticateBearer(ctx, boot.AdminPAT)
	if err != nil {
		t.Fatalf("auth admin PAT: %v", err)
	}

	// 4. ADVERSARIAL RLS TEST: raw query as axiqra_app WITHOUT SET LOCAL app.current_tenant_id MUST return 0 rows!
	var leakedSpaces int
	if err := appPool.QueryRow(ctx, `SELECT COUNT(*) FROM spaces`).Scan(&leakedSpaces); err != nil {
		t.Fatalf("raw rls query: %v", err)
	}
	if leakedSpaces != 0 {
		t.Fatalf("RLS LEAK! expected 0 rows without tenant context, got %d", leakedSpaces)
	}

	// 5. Space inheritance truncation (inherit_parent_acl = false) + ACL Leakage = 0
	inheritFalse := false
	secretSpace, err := spaceSvc.CreateSpace(ctx, adminPC, space.CreateSpaceInput{
		WorkspaceID:      boot.WorkspaceID,
		ParentSpaceID:    &boot.SpaceID,
		Slug:             "secret-vault",
		Name:             "机密研发库",
		InheritParentACL: &inheritFalse,
		WritePolicy:      "direct",
	})
	if err != nil {
		t.Fatalf("create secret space: %v", err)
	}

	guestID := domain.NewID()
	_, err = adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', 'guest', 'Guest', 'guest@axiqra.local')`, guestID)
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	_, _, err = authSvc.GrantACL(ctx, adminPC, "user", &guestID, "space", boot.SpaceID, "viewer", "allow")
	if err != nil {
		t.Fatalf("grant guest root viewer: %v", err)
	}
	guestPC := &domain.PrincipalContext{
		TenantID:     boot.TenantID,
		ActorID:      guestID,
		ActorType:    "user",
		ToolProfiles: []string{"reader"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}

	pubDoc, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID:         boot.SpaceID,
		Slug:            "go-concurrency-guide",
		Title:           "Go 1.27 高并发与 ParadeDB 架构实践",
		Summary:         "介绍 PostgreSQL 18 与 ParadeDB 中文混合检索。",
		ContentMarkdown: "# Go 1.27 高并发\n\n介绍 PostgreSQL权限隔离 与 ThreeWayMerge 以及 authorization_epoch。\n",
		OwnershipType:   "personal",
	})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}
	secretDoc, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID:         secretSpace.ID,
		Slug:            "secret-roadmap",
		Title:           "绝密未公开路线图",
		ContentMarkdown: "# 绝密计划\n\n包含机密口令 SECRET_ALPHA_9988 与 PostgreSQL权限隔离 内部细节。",
		OwnershipType:   "org",
	})
	if err != nil {
		t.Fatalf("create secret doc: %v", err)
	}

	// Preserve current-level counts without leaking unauthorized subtrees.
	for _, check := range []struct {
		pc       *domain.PrincipalContext
		children int
	}{{adminPC, 1}, {guestPC, 0}} {
		spaces, err := spaceSvc.ListReadableSpaces(ctx, check.pc, &boot.WorkspaceID, 50)
		if err != nil || len(spaces) != 1+check.children {
			t.Fatalf("directory size=%d, want %d: %v", len(spaces), 1+check.children, err)
		}
		for _, sp := range spaces {
			want := 0
			if sp.ID == boot.SpaceID {
				want = check.children
			}
			if sp.ChildCount != want || sp.DocumentCount != 1 || sp.DescendantCount != want || sp.TotalDocumentCount != 1+want {
				t.Fatalf("space %s: children=%d want %d, docs=%d want 1", sp.ID, sp.ChildCount, want, sp.DocumentCount)
			}
		}
	}

	nested, err := spaceSvc.CreateSpace(ctx, adminPC, space.CreateSpaceInput{
		ParentSpaceID: &secretSpace.ID, Slug: "nested", Name: "三级空间",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID: nested.ID, Slug: "nested-note", Title: "三级笔记", ContentMarkdown: "三级测试", OwnershipType: "personal",
	}); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		pc    *domain.PrincipalContext
		total int
	}{{adminPC, 3}, {guestPC, 1}} {
		rows, err := spaceSvc.ListReadableSpaces(ctx, check.pc, &boot.WorkspaceID, 1)
		if err != nil || len(rows) != 1 || rows[0].ID != boot.SpaceID ||
			rows[0].DescendantCount != check.total-1 || rows[0].TotalDocumentCount != check.total {
			t.Fatalf("subtree count mismatch: %+v, err=%v", rows, err)
		}
	}

	if err := ragSvc.IndexDocument(ctx, boot.TenantID, pubDoc.ID); err != nil {
		t.Fatalf("index pubDoc: %v", err)
	}
	if err := ragSvc.IndexDocument(ctx, boot.TenantID, secretDoc.ID); err != nil {
		t.Fatalf("index secretDoc: %v", err)
	}

	// 6. Automated Chinese / English / Code RAG Evaluation Harness (Recall@10, MRR, ACL Leakage = 0)
	evalRep, err := ragSvc.Evaluate(ctx, guestPC, []rag.EvalCase{
		{Query: "PostgreSQL权限隔离", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "zh_mixed"},
		{Query: "ThreeWayMerge", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "code_ident"},
		{Query: "authorization_epoch", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "code_ident"},
		{Query: "高并发 ParadeDB", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "zh_exact"},
	})
	if err != nil {
		t.Fatalf("rag evaluate: %v", err)
	}
	t.Logf("RAG_EVAL: cases=%d Recall@10=%.2f MRR=%.2f ACLLeakages=%d AvgLatency=%.2fms",
		evalRep.TotalCases, evalRep.RecallAt10, evalRep.MRR, evalRep.ACLLeakages, evalRep.AvgLatencyMs)
	if evalRep.ACLLeakages != 0 || evalRep.RecallAt10 < 0.80 {
		t.Fatalf("RAG eval gate failed: %+v", evalRep)
	}
	guestSearchSecret, err := ragSvc.Search(ctx, guestPC, rag.SearchRequest{Query: "SECRET_ALPHA_9988", TopK: 10})
	if err != nil || len(guestSearchSecret.Hits) != 0 {
		t.Fatalf("ACL LEAKAGE! guest retrieved secret doc: %+v err=%v", guestSearchSecret, err)
	}

	// 7. EXPLAIN (ANALYZE, BUFFERS) on ParadeDB BM25 search
	var planLines []string
	rows, err := adminPool.Query(ctx, `
		EXPLAIN (ANALYZE, BUFFERS)
		WITH bm25_hits AS (
			SELECT c.id, paradedb.score(c.id) AS bm25_score
			FROM document_chunks c
			WHERE c.search_tokens @@@ $2
			ORDER BY bm25_score DESC
			LIMIT 200
		)
		SELECT c.id, b.bm25_score
		FROM bm25_hits b
		JOIN document_chunks c ON c.id = b.id
		JOIN documents d ON d.id = c.document_id
		WHERE c.tenant_id = $1
		  AND c.is_public_snapshot = FALSE
		  AND c.space_id = ANY($3::uuid[])
		  AND d.lifecycle_status = 'active'
		ORDER BY b.bm25_score DESC
		LIMIT 10
	`, boot.TenantID, rag.TokenizeForSearch("PostgreSQL权限隔离"), []uuid.UUID{boot.SpaceID})
	if err != nil {
		t.Fatalf("explain analyze: %v", err)
	}
	for rows.Next() {
		var line string
		if rows.Scan(&line) == nil {
			planLines = append(planLines, line)
		}
	}
	rows.Close()
	t.Logf("EXPLAIN (ANALYZE, BUFFERS):\n%s", strings.Join(planLines, "\n"))

	// 8. ContentRelation + Memory Trust Boundary
	if _, _, err := docSvc.CreateRelation(ctx, adminPC, doc.CreateRelationInput{
		SourceDocumentID: pubDoc.ID,
		TargetDocumentID: &secretDoc.ID,
		TargetURI:        "axiqra://doc/" + secretDoc.ID.String(),
		RelationType:     "republish",
	}); err == nil {
		t.Fatalf("expected republish without license to fail closed")
	}
	m1, err := memSvc.Remember(ctx, adminPC, memory.RememberInput{
		MemoryType: "semantic", ScopeType: "user", CanonicalKey: "preferred_backend_lang",
		Content: map[string]any{"value": "Go 1.27"},
	})
	if err != nil || m1.EpistemicStatus != "inferred" {
		t.Fatalf("remember m1: %+v %v", m1, err)
	}
	if err := memSvc.Confirm(ctx, adminPC, m1.MemoryID); err != nil {
		t.Fatalf("confirm m1: %v", err)
	}
	m2, err := memSvc.Remember(ctx, adminPC, memory.RememberInput{
		MemoryType: "semantic", ScopeType: "user", CanonicalKey: "preferred_backend_lang",
		Content: map[string]any{"value": "Rust"},
	})
	if err != nil || m2.LifecycleStatus != "contested" {
		t.Fatalf("expected inferred conflict with confirmed fact to become contested: %+v %v", m2, err)
	}

	// 9. KB annotations + reanchor + freshness + shared org group & invitation
	ann, err := docSvc.AddAnnotation(ctx, adminPC, doc.Annotation{
		DocumentID:   pubDoc.ID,
		QuoteExact:   "ThreeWayMerge",
		BodyMarkdown: "请补充三路合并冲突样例",
	})
	if err != nil || ann.Status != "open" {
		t.Fatalf("add annotation: %v", err)
	}
	anchored, orphaned, err := docSvc.ReanchorAnnotations(ctx, adminPC, pubDoc.ID)
	if err != nil || anchored != 1 || orphaned != 0 {
		t.Fatalf("reanchor: anchored=%d orphaned=%d err=%v", anchored, orphaned, err)
	}
	if _, err := docSvc.VerifyDocument(ctx, adminPC, pubDoc.ID, 90, "verified v2"); err != nil {
		t.Fatalf("verify document: %v", err)
	}
	if _, err := authSvc.CreateOrgGroup(ctx, adminPC, "team", "platform-eng", "Platform Engineering", "Core infra", nil); err != nil {
		t.Fatalf("create org group: %v", err)
	}
	_, invToken, err := authSvc.CreateInvitation(ctx, adminPC, "space", secretSpace.ID, "viewer", 1, 24)
	if err != nil {
		t.Fatalf("create invitation: %v", err)
	}
	inviteeID := domain.NewID()
	_, _ = adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', 'invitee', 'Invitee', 'invitee@axiqra.local')`, inviteeID)
	if _, err := authSvc.AcceptInvitation(ctx, inviteeID, invToken); err != nil {
		t.Fatalf("accept invitation: %v", err)
	}
	if _, err := authSvc.AcceptInvitation(ctx, inviteeID, invToken); err == nil {
		t.Fatalf("exhausted invitation MUST fail closed!")
	}

	// 10. Webhooks (SSRF block), Notifications, Obsidian ZIP Ingestion, Grounded Chat
	if _, _, err := webhookSvc.CreateWebhook(ctx, adminPC, "evil-ssrf", "http://127.0.0.1:8080/internal", nil, nil); err == nil {
		t.Fatalf("webhook SSRF to 127.0.0.1 MUST be blocked!")
	}
	if err := webhookSvc.Notify(ctx, boot.TenantID, adminPC.ActorID, "mention", "你被提及了", "在文档中被 @", "document", &pubDoc.ID); err != nil {
		t.Fatalf("notify: %v", err)
	}
	notifs, err := webhookSvc.ListNotifications(ctx, adminPC, true)
	if err != nil || len(notifs) != 1 {
		t.Fatalf("list notifications: %+v %v", notifs, err)
	}
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("notes/alpha.md")
	_, _ = f1.Write([]byte("# Alpha Note\n\nLinked to [[beta]]."))
	f2, _ := zw.Create("notes/beta.md")
	_, _ = f2.Write([]byte("# Beta Note\n\nTarget content."))
	_ = zw.Close()
	obsJob, err := ingestSvc.IngestObsidianZIP(ctx, adminPC, boot.SpaceID, zipBuf.Bytes())
	if err != nil || obsJob.ImportedDocs != 2 {
		t.Fatalf("obsidian zip ingest: %+v %v", obsJob, err)
	}
	chatSess, err := chatSvc.CreateSession(ctx, guestPC, "all_readable", nil, "架构问答")
	if err != nil {
		t.Fatalf("create chat session: %v", err)
	}
	chatReply, err := chatSvc.Ask(ctx, guestPC, chatSess.ID, "PostgreSQL权限隔离")
	if err != nil || len(chatReply.Citations) == 0 || !strings.Contains(chatReply.Content, "[1]") {
		t.Fatalf("grounded chat ask failed: %+v %v", chatReply, err)
	}
	_, _ = chatSvc.Ask(ctx, guestPC, chatSess.ID, "不存在的火星量子词条_ZZZ999")
	misses, err := ragSvc.ListSearchMisses(ctx, guestPC, 10)
	if err != nil || len(misses) == 0 {
		t.Fatalf("expected search miss to be logged: %+v %v", misses, err)
	}

	// 11. HTTP Server E2E: dual-kernel MCP (/mcp, /mcp/kb, /mcp/orch) + Blob Magic Bytes & private access
	ts := httptest.NewServer(router)
	defer ts.Close()

	badHdrReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`))
	badHdrReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	badHdrReq.Header.Set("Mcp-Method", "tools/list")
	resp, err := http.DefaultClient.Do(badHdrReq)
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on Mcp-Method mismatch, got %v %v", resp, err)
	}
	_ = resp.Body.Close()

	for _, ep := range []struct {
		path      string
		wantTool  string
		forbidKey string
	}{
		{"/mcp/kb", "knowledge_search", "room_send"},
		{"/mcp/orch", "room_send", "knowledge_search"},
	} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+ep.path, bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
		r, err := http.DefaultClient.Do(req)
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("%s tools/list failed: %v %v", ep.path, r, err)
		}
		var out struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		_ = r.Body.Close()
		foundWant, foundForbid := false, false
		for _, td := range out.Result.Tools {
			if td.Name == ep.wantTool {
				foundWant = true
			}
			if td.Name == ep.forbidKey {
				foundForbid = true
			}
		}
		if !foundWant || foundForbid {
			t.Fatalf("%s kernel filter broken: want %s (%v), forbid %s (%v)", ep.path, ep.wantTool, foundWant, ep.forbidKey, foundForbid)
		}
	}

	// Blob Magic Bytes guard + anonymous read MUST fail closed (401)
	sess, err := blobSvc.CreateUploadSession(ctx, adminPC, "malicious.html")
	if err != nil {
		t.Fatalf("blob session: %v", err)
	}
	if _, err := blobSvc.WriteAndFinalize(ctx, adminPC, sess.ID, strings.NewReader("<html><script>alert(1)</script></html>"), false); err == nil {
		t.Fatalf("expected Magic Bytes guard to reject HTML upload")
	}
	png1x1 := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	privBlobSess, err := blobSvc.CreateUploadSession(ctx, adminPC, "private-draft.png")
	if err != nil {
		t.Fatalf("private blob session: %v", err)
	}
	privBlob, err := blobSvc.WriteAndFinalize(ctx, adminPC, privBlobSess.ID, bytes.NewReader(png1x1), false)
	if err != nil {
		t.Fatalf("finalize private blob: %v", err)
	}
	privResp, err := http.Get(ts.URL + "/api/v1/blobs/" + privBlob.ID.String())
	if err != nil || privResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous blob read, got %v %v", privResp, err)
	}
	_ = privResp.Body.Close()

	// 12. Reproducible Concurrency Benchmark (50 goroutines × 4 requests = 200 ops each)
	benchSearch := runConcurrentBench(50, 4, func() error {
		_, err := ragSvc.Search(ctx, adminPC, rag.SearchRequest{Query: "PostgreSQL权限隔离", TopK: 10})
		return err
	})
	benchMCP := runConcurrentBench(50, 4, func() error {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	})
	t.Logf("BENCH_LOCAL_DOCKER (50 conc, 200 ops each):")
	t.Logf("  Hybrid/BM25 ACL Search : P50=%v P95=%v P99=%v errors=%d", benchSearch.P50, benchSearch.P95, benchSearch.P99, benchSearch.Errors)
	t.Logf("  MCP 2026-07-28 HTTP    : P50=%v P95=%v P99=%v errors=%d", benchMCP.P50, benchMCP.P95, benchMCP.P99, benchMCP.Errors)
	if benchSearch.Errors > 0 || benchMCP.Errors > 0 {
		t.Fatalf("benchmark encountered errors: search=%d mcp=%d", benchSearch.Errors, benchMCP.Errors)
	}
}

type benchStats struct {
	P50    time.Duration
	P95    time.Duration
	P99    time.Duration
	Errors int
}

func runConcurrentBench(concurrency, itersPerWorker int, fn func() error) benchStats {
	total := concurrency * itersPerWorker
	latencies := make([]time.Duration, 0, total)
	var mu sync.Mutex
	var errs int
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for w := 0; w < concurrency; w++ {
		go func() {
			defer wg.Done()
			for i := 0; i < itersPerWorker; i++ {
				st := time.Now()
				err := fn()
				d := time.Since(st)
				mu.Lock()
				if err != nil {
					errs++
				} else {
					latencies = append(latencies, d)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(p float64) time.Duration {
		if len(latencies) == 0 {
			return 0
		}
		idx := int(float64(len(latencies)-1) * p)
		return latencies[idx]
	}
	return benchStats{P50: pct(0.50), P95: pct(0.95), P99: pct(0.99), Errors: errs}
}
