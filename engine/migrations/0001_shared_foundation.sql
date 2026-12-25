-- 0001_shared_foundation.sql
-- Axiqra Dual-Kernel Baseline — Shared Thin Foundation
-- Target: PostgreSQL 18+ (native uuidv7()) + pgcrypto + pgvector + pg_search + pg_trgm

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS pg_search;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- 1. Runtime roles (idempotent, non-superuser, NOBYPASSRLS)
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'axiqra_owner') THEN
    CREATE ROLE axiqra_owner NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'axiqra_app') THEN
    CREATE ROLE axiqra_app LOGIN PASSWORD 'axiqra_app_dev' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'axiqra_worker') THEN
    CREATE ROLE axiqra_worker LOGIN PASSWORD 'axiqra_worker_dev' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
END $$;

GRANT USAGE ON SCHEMA public TO axiqra_app, axiqra_worker;

-- 2. Tenants, Identity, Sessions, PAT & OAuth 2.1
CREATE TABLE tenants (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    slug                TEXT NOT NULL UNIQUE,
    name                TEXT NOT NULL,
    tenant_type         TEXT NOT NULL CHECK (tenant_type IN ('personal', 'organization')),
    isolation_tier      TEXT NOT NULL DEFAULT 'shared' CHECK (isolation_tier IN ('shared', 'dedicated_schema', 'dedicated_db')),
    authorization_epoch BIGINT NOT NULL DEFAULT 1,
    quota_config        JSONB NOT NULL DEFAULT '{"max_storage_bytes": 5368709120, "max_docs": 10000, "daily_embed_tokens": 500000}'::jsonb,
    status              TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'deleted')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE principals (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    principal_type      TEXT NOT NULL CHECK (principal_type IN ('user', 'agent', 'service', 'group')),
    handle              TEXT UNIQUE,
    display_name        TEXT NOT NULL,
    email               TEXT UNIQUE,
    avatar_url          TEXT,
    bio                 TEXT NOT NULL DEFAULT '',
    authorization_epoch BIGINT NOT NULL DEFAULT 1,
    status              TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled', 'deleted')),
    metadata            JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE principal_credentials (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    principal_id        UUID NOT NULL REFERENCES principals(id),
    tenant_id           UUID REFERENCES tenants(id),
    credential_type     TEXT NOT NULL CHECK (credential_type IN ('password', 'pat', 'external_oidc', 'api_key')),
    identifier          TEXT NOT NULL,
    secret_hash         TEXT NOT NULL,
    scopes              TEXT[] NOT NULL DEFAULT '{}',
    tool_profiles       TEXT[] NOT NULL DEFAULT '{reader}',
    allowed_space_ids   UUID[],
    label               TEXT NOT NULL DEFAULT '',
    last_used_at        TIMESTAMPTZ,
    expires_at          TIMESTAMPTZ,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (credential_type, identifier)
);
CREATE INDEX idx_credentials_principal ON principal_credentials(principal_id) WHERE revoked_at IS NULL;
CREATE INDEX idx_credentials_secret_hash ON principal_credentials(secret_hash) WHERE credential_type = 'pat' AND revoked_at IS NULL;

CREATE TABLE auth_sessions (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    principal_id        UUID NOT NULL REFERENCES principals(id),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    session_hash        TEXT NOT NULL UNIQUE,
    csrf_token_hash     TEXT NOT NULL,
    user_agent          TEXT NOT NULL DEFAULT '',
    ip_address          INET,
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    last_seen_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_sessions_principal ON auth_sessions(principal_id) WHERE revoked_at IS NULL;

CREATE TABLE password_reset_tokens (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    principal_id        UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    token_hash          TEXT NOT NULL UNIQUE,
    expires_at          TIMESTAMPTZ NOT NULL,
    used_at             TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tenant_members (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    principal_id        UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    role                TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'readonly')),
    status              TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    invited_by          UUID REFERENCES principals(id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, principal_id)
);
CREATE INDEX idx_tenant_members_tenant_role ON tenant_members(tenant_id, role, status);
CREATE INDEX idx_tenant_members_principal ON tenant_members(principal_id, status);

CREATE TABLE oauth_grants (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    principal_id        UUID NOT NULL REFERENCES principals(id),
    agent_principal_id  UUID REFERENCES principals(id),
    delegation_id       UUID,
    client_id           TEXT NOT NULL,
    client_reg_mode     TEXT NOT NULL CHECK (client_reg_mode IN ('cimd', 'pre_registered', 'dcr_compat')),
    client_metadata     JSONB NOT NULL DEFAULT '{}'::jsonb,
    grant_type          TEXT NOT NULL CHECK (grant_type IN ('auth_code', 'access_token', 'refresh_token')),
    token_family_id     UUID NOT NULL,
    token_hash          TEXT NOT NULL UNIQUE,
    code_challenge      TEXT,
    redirect_uri        TEXT,
    audience            TEXT NOT NULL,
    scopes              TEXT[] NOT NULL DEFAULT '{}',
    tool_profiles       TEXT[] NOT NULL DEFAULT '{reader}',
    used_at             TIMESTAMPTZ,
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_oauth_family ON oauth_grants(token_family_id);
CREATE INDEX idx_oauth_principal ON oauth_grants(principal_id, tenant_id) WHERE revoked_at IS NULL;

CREATE TABLE oauth_clients (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    client_id           TEXT NOT NULL UNIQUE,
    client_name         TEXT NOT NULL,
    redirect_uris       TEXT[] NOT NULL DEFAULT '{}',
    scopes              TEXT[] NOT NULL DEFAULT '{}',
    created_by          UUID REFERENCES principals(id),
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3. Workspaces, Organizations, Directory, Contacts, Invitations & ACL
CREATE TABLE workspaces (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    workspace_type      TEXT NOT NULL CHECK (workspace_type IN ('personal', 'organization')),
    slug                TEXT NOT NULL,
    name                TEXT NOT NULL,
    owner_principal_id  UUID NOT NULL REFERENCES principals(id),
    authorization_epoch BIGINT NOT NULL DEFAULT 1,
    settings            JSONB NOT NULL DEFAULT '{}'::jsonb,
    archived_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, slug)
);
CREATE INDEX idx_workspaces_tenant ON workspaces(tenant_id);

CREATE TABLE org_groups (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    parent_group_id     UUID REFERENCES org_groups(id),
    group_type          TEXT NOT NULL CHECK (group_type IN ('unit', 'team')),
    slug                TEXT NOT NULL,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, slug)
);

CREATE TABLE org_group_members (
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    group_id            UUID NOT NULL REFERENCES org_groups(id),
    principal_id        UUID NOT NULL REFERENCES principals(id),
    role                TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('lead', 'member')),
    joined_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (group_id, principal_id)
);

CREATE TABLE organizations (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    name                TEXT NOT NULL,
    slug                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    created_by          UUID REFERENCES principals(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, slug)
);

CREATE TABLE organization_units (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    organization_id     UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    parent_unit_id      UUID REFERENCES organization_units(id) ON DELETE SET NULL,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE organization_teams (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    organization_id     UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    unit_id             UUID REFERENCES organization_units(id) ON DELETE SET NULL,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE organization_members (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    organization_id     UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    unit_id             UUID REFERENCES organization_units(id) ON DELETE SET NULL,
    team_id             UUID REFERENCES organization_teams(id) ON DELETE SET NULL,
    email               TEXT NOT NULL,
    display_name        TEXT NOT NULL,
    role                TEXT NOT NULL DEFAULT 'member',
    status              TEXT NOT NULL DEFAULT 'active',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE user_contacts (
    id                   UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id            UUID NOT NULL REFERENCES tenants(id),
    owner_principal_id   UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    contact_principal_id UUID REFERENCES principals(id) ON DELETE CASCADE,
    peer_node_id         TEXT NOT NULL DEFAULT '',
    peer_address         TEXT NOT NULL DEFAULT '',
    kind                 TEXT NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'device')),
    status               TEXT NOT NULL DEFAULT 'accepted' CHECK (status IN ('pending_outgoing', 'pending_incoming', 'accepted', 'blocked')),
    alias                TEXT NOT NULL DEFAULT '',
    note                 TEXT NOT NULL DEFAULT '',
    starred              BOOLEAN NOT NULL DEFAULT FALSE,
    tags                 TEXT[] NOT NULL DEFAULT '{}'::text[],
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_user_contacts_human ON user_contacts(tenant_id, owner_principal_id, contact_principal_id) WHERE contact_principal_id IS NOT NULL;
CREATE UNIQUE INDEX uq_user_contacts_device ON user_contacts(tenant_id, owner_principal_id, LOWER(peer_node_id)) WHERE contact_principal_id IS NULL AND peer_node_id <> '';
CREATE INDEX idx_user_contacts_owner ON user_contacts(tenant_id, owner_principal_id, starred DESC, updated_at DESC);

CREATE TABLE workspace_invitations (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    resource_type       TEXT NOT NULL CHECK (resource_type IN ('workspace', 'space', 'org_group')),
    resource_id         UUID NOT NULL,
    role                TEXT NOT NULL,
    token_hash          TEXT NOT NULL UNIQUE,
    max_uses            INTEGER NOT NULL DEFAULT 1 CHECK (max_uses > 0),
    used_count          INTEGER NOT NULL DEFAULT 0,
    created_by          UUID NOT NULL REFERENCES principals(id),
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE acl_grants (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    subject_type        TEXT NOT NULL CHECK (subject_type IN ('user', 'agent', 'group', 'public', 'share_token')),
    subject_id          UUID,
    resource_type       TEXT NOT NULL CHECK (resource_type IN ('tenant', 'workspace', 'space', 'document')),
    resource_id         UUID NOT NULL,
    role                TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'editor', 'commenter', 'viewer', 'publisher', 'member')),
    effect              TEXT NOT NULL DEFAULT 'allow' CHECK (effect IN ('allow', 'deny')),
    grant_source        TEXT NOT NULL CHECK (grant_source IN ('direct', 'invitation', 'public_share', 'system')),
    grant_status        TEXT NOT NULL DEFAULT 'active' CHECK (grant_status IN ('pending', 'active', 'revoked')),
    policy_version      INTEGER NOT NULL DEFAULT 1,
    granted_by          UUID REFERENCES principals(id),
    expires_at          TIMESTAMPTZ,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_acl_lookup_subject ON acl_grants(tenant_id, subject_type, subject_id, resource_type) WHERE grant_status = 'active' AND revoked_at IS NULL;
CREATE INDEX idx_acl_lookup_resource ON acl_grants(tenant_id, resource_type, resource_id) WHERE grant_status = 'active' AND revoked_at IS NULL;

CREATE TABLE agent_delegations (
    id                      UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id),
    delegator_principal_id  UUID NOT NULL REFERENCES principals(id),
    agent_principal_id      UUID NOT NULL REFERENCES principals(id),
    tool_profiles           TEXT[] NOT NULL DEFAULT '{reader}',
    allowed_scopes          TEXT[] NOT NULL DEFAULT '{}',
    allowed_space_ids       UUID[],
    require_approval_for    TEXT[] NOT NULL DEFAULT '{access.grant,access.revoke}',
    authorization_epoch     BIGINT NOT NULL DEFAULT 1,
    expires_at              TIMESTAMPTZ,
    revoked_at              TIMESTAMPTZ,
    revoked_by              UUID REFERENCES principals(id),
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_delegations_active ON agent_delegations(tenant_id, agent_principal_id, delegator_principal_id) WHERE revoked_at IS NULL;

-- 4. Blobs, Outbox, Audit, Webhooks, Notifications, Web Push, Feature Flags & Telemetry
CREATE TABLE blobs (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    content_sha256      TEXT NOT NULL,
    object_key          TEXT NOT NULL UNIQUE,
    storage_provider    TEXT NOT NULL CHECK (storage_provider IN ('local', 's3')),
    mime_type           TEXT NOT NULL,
    size_bytes          BIGINT NOT NULL CHECK (size_bytes >= 0),
    original_filename   TEXT NOT NULL,
    lifecycle_state     TEXT NOT NULL DEFAULT 'pending' CHECK (lifecycle_state IN ('pending', 'finalized', 'orphan_marked', 'deleted')),
    uploaded_by         UUID NOT NULL REFERENCES principals(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finalized_at        TIMESTAMPTZ,
    deleted_at          TIMESTAMPTZ
);
CREATE INDEX idx_blobs_dedup ON blobs(tenant_id, content_sha256) WHERE lifecycle_state = 'finalized';
CREATE INDEX idx_blobs_gc ON blobs(lifecycle_state, created_at) WHERE lifecycle_state IN ('pending', 'orphan_marked');

CREATE TABLE outbox_events (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    aggregate_type      TEXT NOT NULL,
    aggregate_id        UUID NOT NULL,
    aggregate_version   BIGINT NOT NULL DEFAULT 1,
    event_type          TEXT NOT NULL,
    schema_version      SMALLINT NOT NULL DEFAULT 1,
    payload             JSONB NOT NULL,
    trace_id            TEXT NOT NULL DEFAULT '',
    occurred_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_outbox_events_agg ON outbox_events(aggregate_type, aggregate_id, aggregate_version DESC);

CREATE TABLE outbox_deliveries (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    event_id            UUID NOT NULL REFERENCES outbox_events(id),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    consumer_name       TEXT NOT NULL,
    dedup_key           TEXT,
    delivery_status     TEXT NOT NULL DEFAULT 'pending' CHECK (delivery_status IN ('pending', 'processing', 'succeeded', 'failed', 'dead_letter')),
    attempt_count       INTEGER NOT NULL DEFAULT 0,
    run_after           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_until         TIMESTAMPTZ,
    last_error          TEXT,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (event_id, consumer_name)
);
CREATE INDEX idx_deliveries_poll ON outbox_deliveries(consumer_name, run_after) WHERE delivery_status IN ('pending', 'failed');

CREATE TABLE audit_events (
    id                          UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   UUID NOT NULL REFERENCES tenants(id),
    actor_principal_id          UUID NOT NULL REFERENCES principals(id),
    on_behalf_of_principal_id   UUID REFERENCES principals(id),
    action                      TEXT NOT NULL,
    resource_type               TEXT NOT NULL,
    resource_id                 UUID,
    result                      TEXT NOT NULL CHECK (result IN ('allow', 'deny', 'error')),
    reason_code                 TEXT NOT NULL DEFAULT '',
    request_id                  TEXT NOT NULL DEFAULT '',
    ip_address                  INET,
    metadata                    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_audit_tenant_time ON audit_events(tenant_id, created_at DESC);
CREATE INDEX idx_audit_actor ON audit_events(actor_principal_id, created_at DESC);

CREATE TABLE webhooks (
    id                   UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id            UUID NOT NULL REFERENCES tenants(id),
    name                 TEXT NOT NULL,
    target_url           TEXT NOT NULL,
    secret_hash          TEXT NOT NULL,
    signing_secret       TEXT NOT NULL,
    subscribed_events    TEXT[] NOT NULL DEFAULT '{document.updated,conversation.message}',
    conversation_ids     UUID[] NOT NULL DEFAULT '{}',
    enabled              BOOLEAN NOT NULL DEFAULT TRUE,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    created_by           UUID NOT NULL REFERENCES principals(id),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE webhook_deliveries (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    webhook_id          UUID NOT NULL REFERENCES webhooks(id),
    event_id            UUID NOT NULL REFERENCES outbox_events(id),
    http_status         INTEGER,
    attempt_count       INTEGER NOT NULL DEFAULT 1,
    status              TEXT NOT NULL CHECK (status IN ('succeeded', 'failed', 'retrying')),
    response_excerpt    TEXT NOT NULL DEFAULT '',
    delivered_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_webhook_deliveries_webhook ON webhook_deliveries(tenant_id, webhook_id, delivered_at DESC, id DESC);

CREATE TABLE notifications (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    recipient_id        UUID NOT NULL REFERENCES principals(id),
    event_type          TEXT NOT NULL,
    title               TEXT NOT NULL,
    body                TEXT NOT NULL DEFAULT '',
    resource_type       TEXT NOT NULL DEFAULT '',
    resource_id         UUID,
    is_read             BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_notifications_user ON notifications(recipient_id, is_read, created_at DESC);

CREATE TABLE web_push_subscriptions (
    id           UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id),
    principal_id UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    endpoint     TEXT NOT NULL,
    p256dh       TEXT NOT NULL,
    auth         TEXT NOT NULL,
    user_agent   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX idx_web_push_tenant_endpoint ON web_push_subscriptions(tenant_id, endpoint);
CREATE INDEX idx_web_push_tenant_principal ON web_push_subscriptions(tenant_id, principal_id);

CREATE TABLE feature_flag_overrides (
    tenant_id    UUID NOT NULL,
    subject_type TEXT NOT NULL CHECK (subject_type IN ('tenant', 'user')),
    subject_id   UUID NOT NULL,
    feature      TEXT NOT NULL,
    enabled      BOOLEAN NOT NULL,
    updated_by   UUID,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, subject_type, subject_id, feature)
);
CREATE INDEX idx_feature_flag_overrides_lookup ON feature_flag_overrides(tenant_id, subject_id);

CREATE TABLE mcp_activity_logs (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    actor_id            UUID REFERENCES principals(id),
    client_label        TEXT NOT NULL DEFAULT 'mcp',
    method              TEXT NOT NULL,
    tool_name           TEXT NOT NULL DEFAULT '',
    status_code         INT NOT NULL DEFAULT 200,
    duration_ms         INT NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_mcp_activity_tenant_created ON mcp_activity_logs(tenant_id, created_at DESC);

-- 5. FORCE RLS + Grants on shared tenant-scoped tables
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO axiqra_app, axiqra_worker;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO axiqra_app, axiqra_worker;

DO $$
DECLARE
  tbl TEXT;
  shared_tables TEXT[] := ARRAY[
    'auth_sessions', 'password_reset_tokens', 'tenant_members', 'oauth_grants', 'oauth_clients',
    'workspaces', 'org_groups', 'org_group_members', 'organizations', 'organization_units',
    'organization_teams', 'organization_members', 'user_contacts', 'workspace_invitations',
    'acl_grants', 'agent_delegations', 'blobs', 'outbox_events', 'outbox_deliveries',
    'audit_events', 'webhooks', 'webhook_deliveries', 'notifications',
    'web_push_subscriptions', 'feature_flag_overrides', 'mcp_activity_logs'
  ];
BEGIN
  FOREACH tbl IN ARRAY shared_tables LOOP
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
