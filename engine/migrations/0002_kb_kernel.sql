-- 0002_kb_kernel.sql
-- Axiqra Dual-Kernel Baseline — Knowledge Base Kernel
-- Spaces, Documents, Versions, Relations, Proposals, Conflicts, Annotations,
-- Verification, Hybrid Search (BM25 + pgvector HNSW), Memories, E2EE & Ingestion.

CREATE TABLE spaces (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    workspace_id        UUID NOT NULL REFERENCES workspaces(id),
    parent_space_id     UUID REFERENCES spaces(id),
    slug                TEXT NOT NULL,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    depth               SMALLINT NOT NULL DEFAULT 0 CHECK (depth >= 0 AND depth <= 16),
    sort_key            TEXT NOT NULL DEFAULT 'a0',
    inherit_parent_acl  BOOLEAN NOT NULL DEFAULT TRUE,
    inherit_acl         BOOLEAN NOT NULL DEFAULT TRUE,
    write_policy        TEXT NOT NULL DEFAULT 'direct' CHECK (write_policy IN ('direct', 'ai_propose_only', 'all_propose')),
    authorization_epoch BIGINT NOT NULL DEFAULT 1,
    deleted_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_spaces_sibling_slug ON spaces(workspace_id, COALESCE(parent_space_id, '00000000-0000-0000-0000-000000000000'::uuid), slug) WHERE deleted_at IS NULL;
CREATE INDEX idx_spaces_workspace ON spaces(workspace_id, parent_space_id, sort_key) WHERE deleted_at IS NULL;

CREATE TABLE space_closure (
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    ancestor_id         UUID NOT NULL REFERENCES spaces(id),
    descendant_id       UUID NOT NULL REFERENCES spaces(id),
    depth               SMALLINT NOT NULL CHECK (depth >= 0),
    PRIMARY KEY (ancestor_id, descendant_id)
);
CREATE INDEX idx_space_closure_desc ON space_closure(descendant_id, depth);

CREATE TABLE categories (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    slug                TEXT NOT NULL,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    sort_order          INT NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, slug)
);

CREATE TABLE documents (
    id                      UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id),
    workspace_id            UUID NOT NULL REFERENCES workspaces(id),
    space_id                UUID NOT NULL REFERENCES spaces(id),
    slug                    TEXT NOT NULL,
    title                   TEXT NOT NULL,
    summary                 TEXT NOT NULL DEFAULT '',
    ownership_type          TEXT NOT NULL CHECK (ownership_type IN ('personal', 'shared', 'org')),
    owner_principal_id      UUID NOT NULL REFERENCES principals(id),
    co_owner_principal_ids  UUID[] NOT NULL DEFAULT '{}',
    head_version            INTEGER NOT NULL DEFAULT 1,
    head_version_id         UUID,
    content_markdown        TEXT NOT NULL DEFAULT '',
    content_sha256          TEXT NOT NULL,
    tags                    TEXT[] NOT NULL DEFAULT '{}',
    custom_properties       JSONB NOT NULL DEFAULT '{}'::jsonb,
    sort_key                TEXT NOT NULL DEFAULT 'a0',
    e2ee_enabled            BOOLEAN NOT NULL DEFAULT FALSE,
    e2ee_kid                TEXT NOT NULL DEFAULT '',
    e2ee_alg                TEXT NOT NULL DEFAULT '',
    lifecycle_status        TEXT NOT NULL DEFAULT 'active' CHECK (lifecycle_status IN ('active', 'archived', 'trashed', 'withdrawn', 'purging')),
    security_epoch          BIGINT NOT NULL DEFAULT 1,
    legacy_source_system    TEXT,
    legacy_source_id        TEXT,
    legacy_source_uri       TEXT,
    deleted_at              TIMESTAMPTZ,
    deleted_by              UUID REFERENCES principals(id),
    created_by              UUID NOT NULL REFERENCES principals(id),
    updated_by              UUID NOT NULL REFERENCES principals(id),
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_documents_space_slug ON documents(space_id, slug) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX uq_documents_legacy_source ON documents(tenant_id, legacy_source_system, legacy_source_id) WHERE legacy_source_id IS NOT NULL;
CREATE INDEX idx_documents_space_active ON documents(tenant_id, space_id, lifecycle_status, sort_key) WHERE deleted_at IS NULL;
CREATE INDEX idx_documents_updated ON documents(tenant_id, updated_at DESC) WHERE lifecycle_status = 'active';

CREATE TABLE document_versions (
    id                          UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   UUID NOT NULL REFERENCES tenants(id),
    document_id                 UUID NOT NULL REFERENCES documents(id),
    version                     INTEGER NOT NULL,
    parent_version_id           UUID REFERENCES document_versions(id),
    content_format              TEXT NOT NULL DEFAULT 'markdown',
    parser_version              TEXT NOT NULL DEFAULT 'v1',
    is_snapshot                 BOOLEAN NOT NULL DEFAULT FALSE,
    snapshot_markdown           TEXT,
    reverse_patch               TEXT,
    title                       TEXT NOT NULL,
    content_sha256              TEXT NOT NULL,
    author_principal_id         UUID NOT NULL REFERENCES principals(id),
    on_behalf_of_principal_id   UUID REFERENCES principals(id),
    change_source               TEXT NOT NULL CHECK (change_source IN ('direct', 'three_way_merge', 'proposal_merge', 'conflict_resolve', 'restore', 'import')),
    change_summary              TEXT NOT NULL DEFAULT '',
    merge_metadata              JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (document_id, version)
);
CREATE INDEX idx_doc_versions_doc ON document_versions(document_id, version DESC);

CREATE TABLE content_relations (
    id                      UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id),
    source_document_id      UUID NOT NULL REFERENCES documents(id),
    target_document_id      UUID REFERENCES documents(id),
    target_uri              TEXT NOT NULL,
    target_version_id       UUID REFERENCES document_versions(id),
    relation_type           TEXT NOT NULL CHECK (relation_type IN ('reference', 'embed', 'snapshot', 'republish', 'derived')),
    relation_status         TEXT NOT NULL DEFAULT 'active' CHECK (relation_status IN ('active', 'revocation_pending', 'inaccessible', 'purging', 'purged', 'tombstone')),
    created_by_principal_id UUID NOT NULL REFERENCES principals(id),
    authorization_basis     TEXT NOT NULL CHECK (authorization_basis IN ('public', 'live_acl', 'explicit_license', 'owner_grant')),
    license_id              UUID,
    license_snapshot        JSONB,
    revocation_policy       TEXT NOT NULL DEFAULT 'access_bound' CHECK (revocation_policy IN ('access_bound', 'retain_under_license', 'tombstone_only')),
    anchor                  JSONB,
    attribution             JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_content_hash     TEXT,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at              TIMESTAMPTZ
);
CREATE INDEX idx_relations_source ON content_relations(source_document_id, relation_type);
CREATE INDEX idx_relations_target_doc ON content_relations(target_document_id, relation_status) WHERE target_document_id IS NOT NULL;

CREATE TABLE blob_refs (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    blob_id             UUID NOT NULL REFERENCES blobs(id),
    document_id         UUID NOT NULL REFERENCES documents(id),
    document_version_id UUID REFERENCES document_versions(id),
    block_id            TEXT NOT NULL DEFAULT '',
    purpose             TEXT NOT NULL DEFAULT 'attachment' CHECK (purpose IN ('image', 'attachment', 'dataset')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (blob_id, document_id, document_version_id, block_id, purpose)
);
CREATE INDEX idx_blob_refs_blob ON blob_refs(blob_id);

CREATE TABLE document_proposals (
    id                          UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   UUID NOT NULL REFERENCES tenants(id),
    document_id                 UUID NOT NULL REFERENCES documents(id),
    base_version                INTEGER NOT NULL,
    proposed_title              TEXT NOT NULL,
    proposed_markdown           TEXT NOT NULL,
    unified_diff                TEXT NOT NULL,
    rationale                   TEXT NOT NULL DEFAULT '',
    proposer_principal_id       UUID NOT NULL REFERENCES principals(id),
    on_behalf_of_principal_id   UUID REFERENCES principals(id),
    status                      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'merged', 'rejected', 'superseded')),
    reviewed_by                 UUID REFERENCES principals(id),
    review_note                 TEXT NOT NULL DEFAULT '',
    merged_version              INTEGER,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at                 TIMESTAMPTZ
);
CREATE INDEX idx_proposals_doc_open ON document_proposals(document_id, status) WHERE status = 'open';

CREATE TABLE document_conflicts (
    id                      UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id),
    document_id             UUID NOT NULL REFERENCES documents(id),
    base_version            INTEGER NOT NULL,
    head_version            INTEGER NOT NULL,
    base_markdown           TEXT NOT NULL,
    head_markdown           TEXT NOT NULL,
    incoming_markdown       TEXT NOT NULL,
    conflict_hunks          JSONB NOT NULL,
    incoming_principal_id   UUID NOT NULL REFERENCES principals(id),
    status                  TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'discarded')),
    resolution_strategy     TEXT CHECK (resolution_strategy IN ('keep_head', 'keep_incoming', 'manual_merge')),
    resolved_by             UUID REFERENCES principals(id),
    resolved_version        INTEGER,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at             TIMESTAMPTZ
);
CREATE INDEX idx_conflicts_doc_open ON document_conflicts(document_id, status) WHERE status = 'open';

CREATE TABLE document_annotations (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    document_id         UUID NOT NULL REFERENCES documents(id),
    parent_id           UUID REFERENCES document_annotations(id),
    heading_path        TEXT NOT NULL DEFAULT '',
    quote_exact         TEXT NOT NULL DEFAULT '',
    quote_prefix        TEXT NOT NULL DEFAULT '',
    quote_suffix        TEXT NOT NULL DEFAULT '',
    line_hint           INTEGER NOT NULL DEFAULT 0,
    body_markdown       TEXT NOT NULL,
    mentions            UUID[] NOT NULL DEFAULT '{}',
    status              TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'orphaned')),
    author_principal_id UUID NOT NULL REFERENCES principals(id),
    resolved_by         UUID REFERENCES principals(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_annotations_doc ON document_annotations(document_id, status);

CREATE TABLE verification_records (
    id                   UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id            UUID NOT NULL REFERENCES tenants(id),
    document_id          UUID NOT NULL REFERENCES documents(id) UNIQUE,
    verify_interval_days INTEGER NOT NULL DEFAULT 90 CHECK (verify_interval_days > 0),
    verified_by          UUID NOT NULL REFERENCES principals(id),
    verified_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    verified_until       TIMESTAMPTZ NOT NULL,
    notes                TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_verification_due ON verification_records(tenant_id, verified_until);

CREATE TABLE preview_links (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    document_id         UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    token               TEXT NOT NULL UNIQUE,
    label               TEXT NOT NULL DEFAULT 'review-preview',
    created_by          UUID REFERENCES principals(id),
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE document_chunks (
    id                      UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id),
    workspace_id            UUID NOT NULL REFERENCES workspaces(id),
    space_id                UUID NOT NULL REFERENCES spaces(id),
    document_id             UUID NOT NULL REFERENCES documents(id),
    document_version        INTEGER NOT NULL,
    document_version_id     UUID NOT NULL REFERENCES document_versions(id),
    chunk_index             INTEGER NOT NULL,
    block_id                TEXT NOT NULL DEFAULT '',
    ast_path                TEXT NOT NULL DEFAULT '',
    start_line              INTEGER NOT NULL,
    end_line                INTEGER NOT NULL,
    raw_content             TEXT NOT NULL,
    contextual_text         TEXT NOT NULL,
    search_tokens           TEXT NOT NULL DEFAULT '',
    title_text              TEXT NOT NULL DEFAULT '',
    content_sha256          TEXT NOT NULL,
    analyzer_version        TEXT NOT NULL DEFAULT 'v1',
    dictionary_version      TEXT NOT NULL DEFAULT 'v1',
    extractor_version       TEXT NOT NULL DEFAULT 'v1',
    content_generation      BIGINT NOT NULL DEFAULT 1,
    is_public_snapshot      BOOLEAN NOT NULL DEFAULT FALSE,
    e2ee_enabled            BOOLEAN NOT NULL DEFAULT FALSE,
    e2ee_kid                TEXT NOT NULL DEFAULT '',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (document_id, is_public_snapshot, chunk_index)
);
CREATE INDEX idx_chunks_acl_scope ON document_chunks(tenant_id, space_id, is_public_snapshot);
CREATE INDEX idx_chunks_doc_hash ON document_chunks(document_id, content_sha256);
CREATE INDEX idx_chunks_e2ee_scope ON document_chunks(tenant_id, space_id, e2ee_enabled, e2ee_kid) WHERE is_public_snapshot = FALSE;

CREATE TABLE chunk_embeddings (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    chunk_id            UUID NOT NULL REFERENCES document_chunks(id) ON DELETE CASCADE,
    embedding_space     TEXT NOT NULL,
    model_id            TEXT NOT NULL,
    model_revision      TEXT NOT NULL DEFAULT 'v1',
    dimension           SMALLINT NOT NULL,
    storage_type        TEXT NOT NULL DEFAULT 'vector' CHECK (storage_type IN ('vector', 'halfvec')),
    index_generation    BIGINT NOT NULL DEFAULT 1,
    embedding           vector NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chunk_id, embedding_space)
);
CREATE INDEX idx_embeddings_tenant_space ON chunk_embeddings(tenant_id, embedding_space);
CREATE INDEX idx_chunk_embeddings_hnsw_1536
    ON chunk_embeddings USING hnsw ((embedding::vector(1536)) vector_cosine_ops)
    WHERE vector_dims(embedding) = 1536;

CREATE TABLE rag_query_logs (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    principal_id        UUID REFERENCES principals(id),
    query_text          TEXT NOT NULL,
    strategy_used       TEXT NOT NULL,
    hit_count           INTEGER NOT NULL DEFAULT 0,
    top_score           REAL NOT NULL DEFAULT 0,
    latency_ms          INTEGER NOT NULL DEFAULT 0,
    is_miss             BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_rag_misses ON rag_query_logs(tenant_id, is_miss, created_at DESC);

CREATE TABLE ingestion_jobs (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    space_id            UUID NOT NULL REFERENCES spaces(id),
    source_type         TEXT NOT NULL CHECK (source_type IN ('markdown_batch', 'obsidian_zip', 'url_clip', 'docling_file')),
    source_ref          TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'parsing', 'importing', 'indexing', 'completed', 'failed')),
    progress_pct        SMALLINT NOT NULL DEFAULT 0,
    imported_docs       INTEGER NOT NULL DEFAULT 0,
    warnings            JSONB NOT NULL DEFAULT '[]'::jsonb,
    error_message       TEXT,
    created_by          UUID NOT NULL REFERENCES principals(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE chat_sessions (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    owner_principal_id  UUID NOT NULL REFERENCES principals(id),
    scope_mode          TEXT NOT NULL CHECK (scope_mode IN ('document', 'space', 'all_readable')),
    scope_id            UUID,
    title               TEXT NOT NULL DEFAULT 'New Conversation',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE chat_messages (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    session_id          UUID NOT NULL REFERENCES chat_sessions(id),
    role                TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content             TEXT NOT NULL,
    citations           JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_chat_messages_session ON chat_messages(session_id, created_at ASC);

CREATE TABLE ai_runtime_configs (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id) UNIQUE,
    provider            TEXT NOT NULL DEFAULT 'local',
    base_url            TEXT NOT NULL DEFAULT '',
    model               TEXT NOT NULL DEFAULT 'gpt-4o-mini',
    api_key_masked      TEXT NOT NULL DEFAULT '',
    api_key_raw         TEXT NOT NULL DEFAULT '',
    daily_quota         INT NOT NULL DEFAULT 200,
    enabled             BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE agent_memories (
    id                          UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   UUID NOT NULL REFERENCES tenants(id),
    owner_principal_id          UUID NOT NULL REFERENCES principals(id),
    agent_principal_id          UUID NOT NULL REFERENCES principals(id),
    memory_type                 TEXT NOT NULL CHECK (memory_type IN ('episodic', 'semantic', 'procedural', 'contextual')),
    epistemic_status            TEXT NOT NULL DEFAULT 'inferred' CHECK (epistemic_status IN ('inferred', 'confirmed')),
    lifecycle_status            TEXT NOT NULL DEFAULT 'active' CHECK (lifecycle_status IN ('active', 'contested', 'superseded', 'expired', 'retracted')),
    scope_type                  TEXT NOT NULL CHECK (scope_type IN ('user', 'workspace', 'space', 'task')),
    scope_id                    UUID,
    canonical_key               TEXT NOT NULL,
    content                     JSONB NOT NULL,
    content_hash                TEXT NOT NULL,
    confidence                  REAL NOT NULL DEFAULT 0.5 CHECK (confidence >= 0.0 AND confidence <= 1.0),
    source_type                 TEXT NOT NULL CHECK (source_type IN ('user_explicit', 'agent_inferred', 'document_extract', 'task_event')),
    source_ref                  TEXT,
    source_hash                 TEXT,
    source_event_id             UUID,
    extractor_version           TEXT NOT NULL DEFAULT 'v1',
    valid_from                  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    valid_until                 TIMESTAMPTZ,
    review_after                TIMESTAMPTZ,
    supersedes_memory_id        UUID REFERENCES agent_memories(id),
    confirmed_by_principal_id   UUID REFERENCES principals(id),
    confirmed_at                TIMESTAMPTZ,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_memory_dedup ON agent_memories(tenant_id, owner_principal_id, scope_type, COALESCE(scope_id, '00000000-0000-0000-0000-000000000000'::uuid), canonical_key, content_hash) WHERE lifecycle_status = 'active';
CREATE UNIQUE INDEX uq_agent_memories_owner_idem_hash ON agent_memories(tenant_id, owner_principal_id, source_hash) WHERE source_hash LIKE 'idem:%';
CREATE INDEX idx_memory_recall ON agent_memories(tenant_id, owner_principal_id, scope_type, scope_id, lifecycle_status) WHERE lifecycle_status IN ('active', 'contested');

CREATE TABLE user_e2ee_keys (
    id                UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         UUID NOT NULL REFERENCES tenants(id),
    principal_id      UUID NOT NULL REFERENCES principals(id),
    kid               TEXT NOT NULL,
    label             TEXT NOT NULL DEFAULT 'primary',
    algorithm         TEXT NOT NULL DEFAULT 'SM2-SM4-CTR-SM3',
    public_key        TEXT NOT NULL,
    fingerprint       TEXT NOT NULL,
    encrypted_backup  TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'rotated', 'revoked')),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    rotated_at        TIMESTAMPTZ,
    revoked_at        TIMESTAMPTZ,
    UNIQUE (tenant_id, principal_id, kid)
);
CREATE INDEX idx_e2ee_keys_tenant_principal ON user_e2ee_keys(tenant_id, principal_id, status);

-- Slimmed ParadeDB BM25 index (filter-pushdown columns + pre-tokenized search_tokens)
CREATE INDEX idx_chunks_bm25 ON document_chunks
USING bm25 (id, search_tokens, tenant_id, space_id, is_public_snapshot)
WITH (
  key_field = 'id',
  text_fields = '{
    "search_tokens": {"tokenizer": {"type": "whitespace"}}
  }'
);

-- Tenant-scoped BM25 search function with predicate pushdown & fail-closed RLS check
CREATE OR REPLACE FUNCTION search_chunks_bm25(
    p_tenant_id    UUID,
    p_space_ids    UUID[],
    p_query_tokens TEXT,
    p_limit        INTEGER DEFAULT 40
)
RETURNS TABLE (
    chunk_id    UUID,
    document_id UUID,
    space_id    UUID,
    block_id    TEXT,
    title       TEXT,
    ast_path    TEXT,
    start_line  INTEGER,
    end_line    INTEGER,
    raw_content TEXT,
    score       REAL
)
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public, paradedb
AS $$
DECLARE
    v_ctx_tenant UUID;
    v_limit      INTEGER;
BEGIN
    v_ctx_tenant := NULLIF(current_setting('app.current_tenant_id', true), '')::uuid;
    IF v_ctx_tenant IS NULL OR v_ctx_tenant != p_tenant_id THEN
        RETURN;
    END IF;
    IF p_space_ids IS NULL OR array_length(p_space_ids, 1) IS NULL THEN
        RETURN;
    END IF;

    v_limit := LEAST(GREATEST(COALESCE(p_limit, 40), 1), 100);

    RETURN QUERY
    WITH bm25_hits AS (
        SELECT c.id, paradedb.score(c.id) AS bm25_score
        FROM public.document_chunks c
        WHERE c.search_tokens @@@ p_query_tokens
          AND c.tenant_id = p_tenant_id
          AND c.space_id = ANY(p_space_ids)
          AND c.is_public_snapshot = FALSE
        ORDER BY bm25_score DESC
        LIMIT LEAST(GREATEST(v_limit * 5, 200), 500)
    )
    SELECT c.id, c.document_id, c.space_id, c.block_id, d.title, c.ast_path,
           c.start_line, c.end_line, c.raw_content, b.bm25_score::real
    FROM bm25_hits b
    JOIN public.document_chunks c ON c.id = b.id
    JOIN public.documents d ON d.id = c.document_id
    WHERE c.tenant_id = p_tenant_id
      AND d.tenant_id = p_tenant_id
      AND c.is_public_snapshot = FALSE
      AND c.e2ee_enabled = FALSE
      AND d.e2ee_enabled = FALSE
      AND c.space_id = ANY(p_space_ids)
      AND d.lifecycle_status = 'active'
      AND d.deleted_at IS NULL
    ORDER BY b.bm25_score DESC
    LIMIT v_limit;
END;
$$;

GRANT EXECUTE ON FUNCTION search_chunks_bm25(UUID, UUID[], TEXT, INTEGER) TO axiqra_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO axiqra_app, axiqra_worker;

DO $$
DECLARE
  tbl TEXT;
  kb_tables TEXT[] := ARRAY[
    'spaces', 'space_closure', 'categories', 'documents', 'document_versions',
    'content_relations', 'blob_refs', 'document_proposals', 'document_conflicts',
    'document_annotations', 'verification_records', 'preview_links',
    'document_chunks', 'chunk_embeddings', 'rag_query_logs', 'ingestion_jobs',
    'chat_sessions', 'chat_messages', 'ai_runtime_configs', 'agent_memories', 'user_e2ee_keys'
  ];
BEGIN
  FOREACH tbl IN ARRAY kb_tables LOOP
    EXECUTE format('ALTER TABLE %I OWNER TO axiqra_owner', tbl);
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format('DROP POLICY IF EXISTS tenant_isolation_%I ON %I', tbl, tbl);
    EXECUTE format(
      'CREATE POLICY tenant_isolation_%I ON %I TO axiqra_app, axiqra_worker ' ||
      'USING (tenant_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid) ' ||
      'WITH CHECK (tenant_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)',
      tbl, tbl
    );
  END LOOP;
END $$;

CREATE POLICY public_read_preview_links ON preview_links
  FOR SELECT TO axiqra_app
  USING (current_setting('app.public_read', true) = 'true' AND revoked_at IS NULL AND expires_at > NOW());
