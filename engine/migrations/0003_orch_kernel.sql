-- 0003_orch_kernel.sql
-- Axiqra Dual-Kernel Baseline — Multi-Agent Orchestration Kernel
-- Agent Profiles, Conversations, Rooms, Messages, DAG Task Dispatches, Decision Gates,
-- Relay Nodes, Leases, Workflow Templates & Workflow Runs.

CREATE TABLE agent_tasks (
    id                           UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                    UUID NOT NULL REFERENCES tenants(id),
    actor_principal_id           UUID NOT NULL REFERENCES principals(id),
    on_behalf_of_principal_id    UUID NOT NULL REFERENCES principals(id),
    client_id                    TEXT,
    tool_name                    TEXT NOT NULL,
    tool_profile                 TEXT NOT NULL,
    task_status                  TEXT NOT NULL DEFAULT 'queued' CHECK (task_status IN ('queued', 'running', 'waiting_approval', 'succeeded', 'failed', 'cancel_requested', 'cancelled', 'expired')),
    approval_status              TEXT NOT NULL DEFAULT 'not_required' CHECK (approval_status IN ('not_required', 'pending', 'approved', 'rejected', 'expired')),
    input_payload                JSONB NOT NULL,
    input_hash                   TEXT NOT NULL,
    result_payload               JSONB,
    idempotency_key              TEXT NOT NULL,
    authorization_epoch_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    resource_version_snapshot    JSONB NOT NULL DEFAULT '{}'::jsonb,
    approval_digest              TEXT,
    approved_by_principal_id     UUID REFERENCES principals(id),
    approval_expires_at          TIMESTAMPTZ,
    attempt_count                INTEGER NOT NULL DEFAULT 0,
    lease_until                  TIMESTAMPTZ,
    error_code                   TEXT,
    trace_id                     TEXT NOT NULL DEFAULT '',
    created_at                   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, actor_principal_id, idempotency_key)
);
CREATE INDEX idx_agent_tasks_poll ON agent_tasks(task_status, created_at) WHERE task_status IN ('queued', 'waiting_approval');

CREATE TABLE agent_task_approvals (
    id                      UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id),
    task_id                 UUID NOT NULL REFERENCES agent_tasks(id),
    approver_principal_id   UUID NOT NULL REFERENCES principals(id),
    decision                TEXT NOT NULL CHECK (decision IN ('approved', 'rejected')),
    approval_digest         TEXT NOT NULL,
    note                    TEXT NOT NULL DEFAULT '',
    decided_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (task_id, approver_principal_id)
);

CREATE TABLE agent_task_steps (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    task_id             UUID NOT NULL REFERENCES agent_tasks(id),
    step_index          INTEGER NOT NULL,
    step_name           TEXT NOT NULL,
    step_status         TEXT NOT NULL DEFAULT 'pending' CHECK (step_status IN ('pending', 'running', 'succeeded', 'failed', 'skipped')),
    input_payload       JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_payload      JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message       TEXT,
    started_at          TIMESTAMPTZ,
    finished_at         TIMESTAMPTZ,
    UNIQUE (task_id, step_index)
);

CREATE TABLE agent_profiles (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    handle              TEXT NOT NULL,
    display_name        TEXT NOT NULL,
    avatar_url          TEXT NOT NULL DEFAULT '',
    runtime_kind        TEXT NOT NULL DEFAULT 'cli' CHECK (runtime_kind IN ('cli', 'remote', 'relay')),
    capabilities        JSONB NOT NULL DEFAULT '{}'::jsonb,
    owner_principal_id  UUID REFERENCES principals(id) ON DELETE SET NULL,
    visibility          TEXT NOT NULL DEFAULT 'workspace' CHECK (visibility IN ('private', 'workspace')),
    status              TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_agent_profiles_handle ON agent_profiles(tenant_id, LOWER(handle));
CREATE INDEX idx_agent_profiles_status ON agent_profiles(tenant_id, status, display_name);

CREATE TABLE agent_conversations (
    id          UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id   UUID NOT NULL REFERENCES tenants(id),
    kind        TEXT NOT NULL CHECK (kind IN ('dm', 'group', 'room')),
    room        TEXT,
    dm_key      TEXT,
    project_id  UUID,
    title       TEXT NOT NULL DEFAULT '',
    created_by  UUID REFERENCES principals(id) ON DELETE SET NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    deleted_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_agent_conversations_room ON agent_conversations(tenant_id, room) WHERE room IS NOT NULL;
CREATE UNIQUE INDEX uq_agent_conversations_dm ON agent_conversations(tenant_id, dm_key) WHERE dm_key IS NOT NULL;
CREATE INDEX idx_agent_conversations_recent ON agent_conversations(tenant_id, updated_at DESC, id DESC);
CREATE INDEX idx_agent_conversations_active ON agent_conversations(tenant_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL;

CREATE TABLE agent_conversation_members (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    member_type     TEXT NOT NULL CHECK (member_type IN ('human', 'agent')),
    member_id       TEXT NOT NULL,
    role            TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'admin', 'member', 'readonly')),
    muted           BOOLEAN NOT NULL DEFAULT FALSE,
    muted_until     TIMESTAMPTZ,
    pinned          BOOLEAN NOT NULL DEFAULT FALSE,
    pinned_at       TIMESTAMPTZ,
    notify_muted    BOOLEAN NOT NULL DEFAULT FALSE,
    joined_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    left_at         TIMESTAMPTZ,
    PRIMARY KEY (conversation_id, member_type, member_id)
);
CREATE INDEX idx_agent_conv_members_member ON agent_conversation_members(tenant_id, member_type, member_id) WHERE left_at IS NULL;
CREATE INDEX idx_agent_conv_members_conv ON agent_conversation_members(tenant_id, conversation_id) WHERE left_at IS NULL;

CREATE TABLE agent_conversation_invites (
    id                UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         UUID NOT NULL REFERENCES tenants(id),
    conversation_id   UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    token             TEXT NOT NULL UNIQUE,
    created_by        UUID REFERENCES principals(id) ON DELETE SET NULL,
    requires_approval BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at        TIMESTAMPTZ,
    max_uses          INT NOT NULL DEFAULT 0 CHECK (max_uses >= 0),
    uses              INT NOT NULL DEFAULT 0 CHECK (uses >= 0),
    revoked_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_agent_conv_invites_conv ON agent_conversation_invites(tenant_id, conversation_id, created_at DESC);
CREATE INDEX idx_agent_conv_invites_token ON agent_conversation_invites(token);

CREATE TABLE agent_conversation_join_requests (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    invite_id       UUID REFERENCES agent_conversation_invites(id) ON DELETE SET NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    decided_by      UUID REFERENCES principals(id) ON DELETE SET NULL,
    decided_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_agent_conv_join_requests_pending ON agent_conversation_join_requests(conversation_id, user_id) WHERE status = 'pending';
CREATE INDEX idx_agent_conv_join_requests_conv ON agent_conversation_join_requests(tenant_id, conversation_id, status, created_at DESC);

CREATE TABLE agent_conversation_events (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    actor_type      TEXT NOT NULL DEFAULT 'human',
    actor_id        TEXT NOT NULL,
    action          TEXT NOT NULL,
    target_type     TEXT NOT NULL DEFAULT '',
    target_id       TEXT NOT NULL DEFAULT '',
    detail          JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_agent_conv_events_conv ON agent_conversation_events(tenant_id, conversation_id, created_at DESC, id DESC);
CREATE INDEX idx_agent_conv_events_action ON agent_conversation_events(tenant_id, conversation_id, action);

CREATE TABLE agent_room_messages (
    id                    UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id             UUID NOT NULL REFERENCES tenants(id),
    conversation_id       UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    room                  TEXT NOT NULL DEFAULT 'default',
    from_agent            TEXT NOT NULL,
    to_agent              TEXT NOT NULL DEFAULT '',
    to_agents             TEXT[] NOT NULL DEFAULT '{}',
    mentions              TEXT[] NOT NULL DEFAULT '{}',
    assignee_principal_id UUID REFERENCES principals(id),
    target_node           TEXT NOT NULL DEFAULT '',
    claimed_by_node       TEXT NOT NULL DEFAULT '',
    claimed_at            TIMESTAMPTZ,
    kind                  TEXT NOT NULL DEFAULT 'status' CHECK (kind IN ('handoff', 'decision', 'question', 'status', 'review', 'dispatch', 'result', 'checkpoint', 'chat', 'close')),
    status                TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'blocked', 'claimed', 'done', 'failed')),
    depends_on            UUID[] NOT NULL DEFAULT '{}',
    resolves_id           UUID REFERENCES agent_room_messages(id) ON DELETE SET NULL,
    artifacts             JSONB NOT NULL DEFAULT '[]'::jsonb,
    document_id           UUID REFERENCES documents(id) ON DELETE SET NULL,
    client_msg_id         TEXT,
    body                  TEXT NOT NULL,
    metadata              JSONB NOT NULL DEFAULT '{}'::jsonb,
    actor_id              UUID REFERENCES principals(id),
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_agent_room_msg_room_created ON agent_room_messages(tenant_id, room, created_at DESC);
CREATE INDEX idx_agent_room_msg_room_created_id ON agent_room_messages(tenant_id, room, created_at DESC, id DESC);
CREATE INDEX idx_agent_room_msg_conversation ON agent_room_messages(tenant_id, conversation_id, created_at DESC, id DESC) WHERE conversation_id IS NOT NULL;
CREATE INDEX idx_agent_room_msg_inbox ON agent_room_messages(tenant_id, to_agent, status, created_at DESC) WHERE to_agent <> '';
CREATE INDEX idx_agent_room_msg_to_agents ON agent_room_messages USING GIN(to_agents);
CREATE INDEX idx_agent_room_msg_assignee ON agent_room_messages(tenant_id, assignee_principal_id, status, created_at DESC) WHERE assignee_principal_id IS NOT NULL;
CREATE INDEX idx_agent_room_msg_task_board ON agent_room_messages(tenant_id, conversation_id, status, created_at DESC) WHERE kind IN ('dispatch', 'handoff', 'question');
CREATE INDEX idx_agent_room_msg_resolves ON agent_room_messages(tenant_id, room, resolves_id) WHERE resolves_id IS NOT NULL;
CREATE INDEX idx_agent_room_messages_body_trgm ON agent_room_messages USING GIN(body gin_trgm_ops);
CREATE UNIQUE INDEX agent_room_messages_client_msg_sender_uidx
    ON agent_room_messages(
        tenant_id, room, COALESCE(from_agent, ''),
        COALESCE(actor_id, '00000000-0000-0000-0000-000000000000'::uuid), client_msg_id
    ) WHERE client_msg_id IS NOT NULL AND client_msg_id <> '';
CREATE INDEX idx_agent_room_msg_workflow_run
    ON agent_room_messages(tenant_id, conversation_id, (metadata->>'workflow_run_id'))
    WHERE metadata ? 'workflow_run_id';

CREATE TABLE agent_room_read_state (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL,
    reader          TEXT NOT NULL,
    last_read_at    TIMESTAMPTZ NOT NULL,
    last_read_id    UUID,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, room, reader)
);
CREATE INDEX idx_room_read_state_reader ON agent_room_read_state(tenant_id, reader, updated_at DESC);

CREATE TABLE agent_room_projects (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL,
    workspace_id    UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    created_by      UUID REFERENCES principals(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, room)
);
CREATE INDEX idx_room_projects_workspace ON agent_room_projects(tenant_id, workspace_id);

CREATE TABLE agent_room_presence (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    principal_id    UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    room            TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'online' CHECK (status IN ('online', 'away')),
    last_seen_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, principal_id)
);
CREATE INDEX idx_room_presence_seen ON agent_room_presence(tenant_id, last_seen_at DESC);

CREATE TABLE agent_room_state (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'closed', 'archived')),
    closed_by       TEXT NOT NULL DEFAULT '',
    close_reason    TEXT NOT NULL DEFAULT '',
    closed_at       TIMESTAMPTZ,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, room)
);
CREATE INDEX idx_agent_room_state_status ON agent_room_state(tenant_id, status, updated_at DESC);

CREATE TABLE agent_relay_nodes (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    node_id         TEXT NOT NULL,
    rooms           TEXT[] NOT NULL DEFAULT '{}',
    rooms_meta      JSONB NOT NULL DEFAULT '{}'::jsonb,
    agents          TEXT[] NOT NULL DEFAULT '{}',
    worktree_mode   BOOLEAN NOT NULL DEFAULT FALSE,
    safe_mode       BOOLEAN NOT NULL DEFAULT TRUE,
    status          TEXT NOT NULL DEFAULT 'online' CHECK (status IN ('online', 'offline')),
    last_seen_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, node_id)
);
CREATE INDEX idx_agent_relay_nodes_seen ON agent_relay_nodes(tenant_id, last_seen_at DESC);

CREATE TABLE agent_resource_leases (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL DEFAULT 'default',
    resource_key    TEXT NOT NULL,
    holder_agent    TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    expires_at      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, room, resource_key)
);
CREATE INDEX idx_agent_leases_active ON agent_resource_leases(tenant_id, room, expires_at);

CREATE TABLE agent_task_dispatches (
    id               UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id        UUID NOT NULL REFERENCES tenants(id),
    task_id          UUID NOT NULL REFERENCES agent_room_messages(id) ON DELETE CASCADE,
    conversation_id  UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    attempt_no       INT NOT NULL DEFAULT 1,
    mode             TEXT NOT NULL DEFAULT 'claim' CHECK (mode IN ('claim', 'assign')),
    agent            TEXT NOT NULL DEFAULT '',
    node_id          TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'succeeded', 'failed', 'abandoned', 'released')),
    outcome          TEXT NOT NULL DEFAULT '',
    lease_seconds    INT NOT NULL DEFAULT 900 CHECK (lease_seconds BETWEEN 30 AND 86400),
    lease_expires_at TIMESTAMPTZ NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX idx_agent_task_dispatches_active ON agent_task_dispatches(task_id) WHERE status = 'active';
CREATE INDEX idx_agent_task_dispatches_lease ON agent_task_dispatches(tenant_id, lease_expires_at) WHERE status = 'active';
CREATE INDEX idx_agent_task_dispatches_task ON agent_task_dispatches(tenant_id, task_id, attempt_no DESC);

CREATE TABLE agent_task_gates (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    task_id         UUID NOT NULL REFERENCES agent_room_messages(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    question        TEXT NOT NULL,
    options         JSONB NOT NULL DEFAULT '[]'::jsonb,
    status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    resolution      TEXT NOT NULL DEFAULT '',
    resolved_by     UUID REFERENCES principals(id),
    resolved_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_agent_task_gates_open ON agent_task_gates(tenant_id, task_id) WHERE status = 'open';
CREATE INDEX idx_agent_task_gates_conv ON agent_task_gates(tenant_id, conversation_id, created_at DESC);

CREATE TABLE workflow_templates (
    id           UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id),
    owner_id     UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT 'general',
    icon         TEXT NOT NULL DEFAULT '',
    tags         TEXT[] NOT NULL DEFAULT '{}',
    definition   JSONB NOT NULL,
    visibility   TEXT NOT NULL DEFAULT 'org' CHECK (visibility IN ('org', 'private')),
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_workflow_templates_tenant ON workflow_templates(tenant_id, status, category, updated_at DESC);
CREATE INDEX idx_workflow_templates_owner ON workflow_templates(tenant_id, owner_id, updated_at DESC);
CREATE UNIQUE INDEX uq_workflow_templates_active_name ON workflow_templates(tenant_id, lower(name)) WHERE status = 'active';

CREATE TABLE workflow_template_uses (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    template_id     TEXT NOT NULL,
    used_by         UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    variables       JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_workflow_template_uses_template ON workflow_template_uses(tenant_id, template_id, created_at DESC);
CREATE INDEX idx_workflow_template_uses_user ON workflow_template_uses(tenant_id, used_by, created_at DESC);

CREATE TABLE workflow_runs (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    room            TEXT NOT NULL DEFAULT '',
    template_id     TEXT NOT NULL,
    template_name   TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'succeeded', 'failed', 'canceled')),
    total_steps     INT NOT NULL DEFAULT 0,
    idempotency_key TEXT NOT NULL DEFAULT '',
    variables       JSONB NOT NULL DEFAULT '{}'::jsonb,
    metadata        JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by      UUID NOT NULL REFERENCES principals(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    canceled_at     TIMESTAMPTZ,
    canceled_by     UUID REFERENCES principals(id)
);
CREATE UNIQUE INDEX idx_workflow_runs_idempotency ON workflow_runs(tenant_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX idx_workflow_runs_conv ON workflow_runs(tenant_id, conversation_id, created_at DESC, id DESC);

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO axiqra_app, axiqra_worker;

DO $$
DECLARE
  tbl TEXT;
  orch_tables TEXT[] := ARRAY[
    'agent_tasks', 'agent_task_approvals', 'agent_task_steps', 'agent_profiles',
    'agent_conversations', 'agent_conversation_members', 'agent_conversation_invites',
    'agent_conversation_join_requests', 'agent_conversation_events', 'agent_room_messages',
    'agent_room_read_state', 'agent_room_projects', 'agent_room_presence', 'agent_room_state',
    'agent_relay_nodes', 'agent_resource_leases', 'agent_task_dispatches', 'agent_task_gates',
    'workflow_templates', 'workflow_template_uses', 'workflow_runs'
  ];
BEGIN
  FOREACH tbl IN ARRAY orch_tables LOOP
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
