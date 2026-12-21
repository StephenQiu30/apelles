-- Canonical PostgreSQL schema for a new apelles database.
BEGIN;

-- identity
CREATE TABLE accounts (
    id VARCHAR(64) PRIMARY KEY,
    email VARCHAR(255) UNIQUE NOT NULL,
    nickname VARCHAR(64) NOT NULL DEFAULT '',
    password_hash VARCHAR(255) NOT NULL,
    email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(32) NOT NULL DEFAULT 'active',
    roles TEXT[] NOT NULL DEFAULT '{"student"}',
    version INT NOT NULL DEFAULT 1,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_accounts_email ON accounts(email);
CREATE INDEX idx_accounts_created_at ON accounts(created_at DESC);

CREATE TABLE sessions (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    version INT NOT NULL DEFAULT 1,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_sessions_user_id ON sessions(user_id);

CREATE TABLE one_time_tokens (
    token_hash VARCHAR(64) PRIMARY KEY,
    purpose VARCHAR(64) NOT NULL,
    target VARCHAR(255) NOT NULL,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    consumed BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_one_time_tokens_target ON one_time_tokens(target);

CREATE TABLE instructor_invitations (
    id VARCHAR(64) PRIMARY KEY,
    email VARCHAR(255) NOT NULL,
    invited_by VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    token_hash VARCHAR(64) NOT NULL DEFAULT '',
    version INT NOT NULL DEFAULT 1,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT (NOW() + INTERVAL '7 days'),
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_instructor_invitations_email ON instructor_invitations(email);
CREATE UNIQUE INDEX idx_instructor_invitations_token_hash ON instructor_invitations(token_hash) WHERE token_hash <> '';
CREATE INDEX idx_instructor_invitations_created_at ON instructor_invitations(created_at DESC);

CREATE TABLE mail_tasks (
    id VARCHAR(64) PRIMARY KEY,
    recipient VARCHAR(255) NOT NULL,
    subject VARCHAR(255) NOT NULL,
    purpose VARCHAR(64) NOT NULL,
    token VARCHAR(255),
    status VARCHAR(32) NOT NULL DEFAULT 'sent',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_mail_tasks_recipient ON mail_tasks(recipient, created_at DESC);

CREATE TABLE audit_logs (
    id VARCHAR(64) PRIMARY KEY,
    actor_id VARCHAR(64) NOT NULL,
    target_id VARCHAR(64) NOT NULL,
    action VARCHAR(64) NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_target_id ON audit_logs(target_id, created_at DESC);
CREATE INDEX idx_audit_logs_actor_id ON audit_logs(actor_id, created_at DESC);

-- learning
CREATE TABLE courses (
    id VARCHAR(64) PRIMARY KEY,
    owner_id VARCHAR(64) NOT NULL,
    author_nickname VARCHAR(128) NOT NULL DEFAULT '',
    title VARCHAR(255) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    cover_url VARCHAR(512) NOT NULL DEFAULT '',
    category VARCHAR(64) NOT NULL DEFAULT 'general',
    is_free BOOLEAN NOT NULL DEFAULT FALSE,
    production_state VARCHAR(32) NOT NULL DEFAULT 'draft',
    sale_state VARCHAR(32) NOT NULL DEFAULT 'for_sale',
    delivery_state VARCHAR(32) NOT NULL DEFAULT 'available',
    review_reason TEXT NOT NULL DEFAULT '',
    published_version INT NOT NULL DEFAULT 0,
    version INT NOT NULL DEFAULT 1,
    first_deliverable_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);


CREATE INDEX idx_courses_owner_id ON courses(owner_id);
CREATE INDEX idx_courses_production_state ON courses(production_state);
CREATE INDEX idx_courses_category ON courses(category);
CREATE INDEX idx_courses_updated_at ON courses(updated_at DESC);

CREATE TABLE sections (
    id VARCHAR(64) PRIMARY KEY,
    course_id VARCHAR(64) NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title VARCHAR(255) NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_sections_course_id ON sections(course_id);

CREATE TABLE lessons (
    id VARCHAR(64) PRIMARY KEY,
    section_id VARCHAR(64) NOT NULL REFERENCES sections(id) ON DELETE CASCADE,
    course_id VARCHAR(64) NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title VARCHAR(255) NOT NULL,
    type VARCHAR(32) NOT NULL DEFAULT 'video',
    is_trial BOOLEAN NOT NULL DEFAULT FALSE,
    content TEXT NOT NULL DEFAULT '',
    media_version_id VARCHAR(64) NOT NULL DEFAULT '',
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_lessons_course_id ON lessons(course_id);
CREATE INDEX idx_lessons_section_id ON lessons(section_id);

CREATE TABLE enrollments (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    course_id VARCHAR(64) NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    type VARCHAR(32) NOT NULL DEFAULT 'free',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, course_id)
);

CREATE INDEX idx_enrollments_user_id ON enrollments(user_id);

CREATE TABLE uploads (
    id VARCHAR(64) PRIMARY KEY,
    instructor_id VARCHAR(64) NOT NULL,
    course_id VARCHAR(64) NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    lesson_id VARCHAR(64) NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
    file_name VARCHAR(255) NOT NULL,
    declared_bytes BIGINT NOT NULL,
    actual_bytes BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'uploading',
    source_version INT NOT NULL DEFAULT 1,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    upload_instructions JSONB NOT NULL DEFAULT '{}'::jsonb,
    media_version_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);


CREATE INDEX idx_uploads_instructor_id ON uploads(instructor_id);
CREATE INDEX idx_uploads_lesson_id ON uploads(lesson_id);

CREATE TABLE media_versions (
    id VARCHAR(64) PRIMARY KEY,
    upload_id VARCHAR(64) REFERENCES uploads(id) ON DELETE SET NULL,
    lesson_id VARCHAR(64) NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
    status VARCHAR(32) NOT NULL DEFAULT 'processing',
    duration_seconds INT NOT NULL DEFAULT 0,
    width INT NOT NULL DEFAULT 0,
    height INT NOT NULL DEFAULT 0,
    fps INT NOT NULL DEFAULT 0,
    format VARCHAR(32) NOT NULL DEFAULT 'hls',
    playback_url VARCHAR(512) NOT NULL DEFAULT '',
    hls_qualities TEXT[] NOT NULL DEFAULT '{}',
    failure_reason VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);


CREATE INDEX idx_media_versions_lesson_id ON media_versions(lesson_id);

CREATE TABLE upload_idempotency (
    upload_id VARCHAR(64) NOT NULL REFERENCES uploads(id) ON DELETE CASCADE,
    idempotency_key VARCHAR(128) NOT NULL,
    payload_hash VARCHAR(64) NOT NULL,
    media_version_id VARCHAR(64) NOT NULL REFERENCES media_versions(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (upload_id, idempotency_key)
);

CREATE TABLE lesson_media (
    lesson_id VARCHAR(64) PRIMARY KEY REFERENCES lessons(id) ON DELETE CASCADE,
    media_version_id VARCHAR(64) NOT NULL REFERENCES media_versions(id) ON DELETE CASCADE,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE TABLE media_jobs (
    id VARCHAR(64) PRIMARY KEY,
    upload_id VARCHAR(64) NOT NULL REFERENCES uploads(id) ON DELETE CASCADE,
    media_version_id VARCHAR(64) NOT NULL REFERENCES media_versions(id) ON DELETE CASCADE,
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    retry_count INT NOT NULL DEFAULT 0,
    error_message VARCHAR(512) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE TABLE learning_progress (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    lesson_id VARCHAR(64) NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
    course_id VARCHAR(64) NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    content_version INT NOT NULL DEFAULT 1,
    position_seconds INT NOT NULL DEFAULT 0,
    version INT NOT NULL DEFAULT 1,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, lesson_id)
);

CREATE INDEX idx_progress_user_id ON learning_progress(user_id);
CREATE INDEX idx_progress_user_course ON learning_progress(user_id, course_id);

-- commerce
CREATE TABLE prices (
    course_id VARCHAR(64) PRIMARY KEY,
    amount_minor BIGINT NOT NULL CHECK (amount_minor >= 0),
    currency VARCHAR(16) NOT NULL DEFAULT 'CNY',
    version INT NOT NULL DEFAULT 1,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE TABLE orders (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    course_id VARCHAR(64) NOT NULL,
    course_title VARCHAR(255) NOT NULL DEFAULT '',
    amount_minor BIGINT NOT NULL CHECK (amount_minor >= 0),
    currency VARCHAR(16) NOT NULL DEFAULT 'CNY',
    status VARCHAR(32) NOT NULL DEFAULT 'pending_payment',
    idempotency_key VARCHAR(128) NOT NULL,
    policy_version VARCHAR(32) NOT NULL DEFAULT 'v1',
    paid_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, idempotency_key)
);

CREATE INDEX idx_orders_user_created ON orders(user_id, created_at DESC, id DESC);
CREATE INDEX idx_orders_course_id ON orders(course_id);

CREATE TABLE payment_attempts (
    id VARCHAR(64) PRIMARY KEY,
    order_id VARCHAR(64) NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    channel VARCHAR(32) NOT NULL DEFAULT 'mock',
    channel_order_id VARCHAR(128) NOT NULL DEFAULT '',
    amount_minor BIGINT NOT NULL CHECK (amount_minor >= 0),
    currency VARCHAR(16) NOT NULL DEFAULT 'CNY',
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payments_order_id ON payment_attempts(order_id, created_at DESC);

CREATE TABLE payment_anomalies (
    id VARCHAR(64) PRIMARY KEY,
    order_id VARCHAR(64) NOT NULL,
    channel VARCHAR(32) NOT NULL,
    channel_order_id VARCHAR(128) NOT NULL,
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(16) NOT NULL,
    order_status VARCHAR(32) NOT NULL,
    reason VARCHAR(128) NOT NULL,
    recorded_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payment_anomalies_order_id ON payment_anomalies(order_id);

CREATE TABLE entitlements (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    course_id VARCHAR(64) NOT NULL,
    order_id VARCHAR(64) NOT NULL UNIQUE REFERENCES orders(id) ON DELETE CASCADE,
    status VARCHAR(32) NOT NULL DEFAULT 'active',
    grant_version INT NOT NULL DEFAULT 1,
    activated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_entitlements_user_course ON entitlements(user_id, course_id, status);
CREATE INDEX idx_entitlements_user_activated ON entitlements(user_id, activated_at DESC, id DESC);

CREATE TABLE refund_applications (
    id VARCHAR(64) PRIMARY KEY,
    order_id VARCHAR(64) NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    user_id VARCHAR(64) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    exception_type VARCHAR(64) NOT NULL DEFAULT '',
    is_out_of_window BOOLEAN NOT NULL DEFAULT FALSE,
    amount_minor BIGINT NOT NULL CHECK (amount_minor >= 0),
    application_state VARCHAR(32) NOT NULL DEFAULT 'pending_review',
    channel_state VARCHAR(32) NOT NULL DEFAULT 'none',
    channel_refund_id VARCHAR(128) NOT NULL DEFAULT '',
    channel_failure_reason VARCHAR(255) NOT NULL DEFAULT '',
    reviewer_id VARCHAR(64) NOT NULL DEFAULT '',
    reviewed_at TIMESTAMP WITH TIME ZONE,
    rejection_reason VARCHAR(500) NOT NULL DEFAULT '',
    version INT NOT NULL DEFAULT 1,
    first_available_at TIMESTAMP WITH TIME ZONE,
    deadline TIMESTAMP WITH TIME ZONE NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_refunds_order_id ON refund_applications(order_id, created_at DESC);
CREATE INDEX idx_refunds_user_id ON refund_applications(user_id, created_at DESC);
CREATE INDEX idx_refunds_created_at ON refund_applications(created_at DESC, id DESC);

-- community
CREATE TABLE posts (
    id VARCHAR(64) PRIMARY KEY,
    scope VARCHAR(32) NOT NULL DEFAULT 'global',
    course_id VARCHAR(64) NOT NULL DEFAULT '',
    work_id text NOT NULL DEFAULT '' CHECK ((scope = 'work') = (work_id <> '')),
    topic VARCHAR(64) NOT NULL DEFAULT 'general',
    author_id VARCHAR(64) NOT NULL,
    author_nickname VARCHAR(128) NOT NULL DEFAULT '',
    title VARCHAR(255) NOT NULL,
    public_summary TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'published',
    version INT NOT NULL DEFAULT 1,
    request_id VARCHAR(128),
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_posts_author ON posts(author_id);
CREATE INDEX idx_posts_published_work ON posts(work_id, created_at DESC, id DESC)
    WHERE scope = 'work' AND status = 'published';
CREATE INDEX idx_posts_scope_course_created ON posts(scope, course_id, created_at DESC, id DESC);
CREATE INDEX idx_posts_topic_status_created ON posts(topic, status, created_at DESC, id DESC);
CREATE UNIQUE INDEX idx_posts_author_request_id ON posts(author_id, request_id) WHERE request_id IS NOT NULL AND request_id <> '';

CREATE TABLE comments (
    id VARCHAR(64) PRIMARY KEY,
    post_id VARCHAR(64) NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    author_id VARCHAR(64) NOT NULL,
    author_nickname VARCHAR(128) NOT NULL DEFAULT '',
    parent_comment_id VARCHAR(64) REFERENCES comments(id) ON DELETE CASCADE,
    body TEXT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'published',
    version INT NOT NULL DEFAULT 1,
    request_id VARCHAR(128),
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_comments_post_created ON comments(post_id, created_at ASC, id ASC);
CREATE UNIQUE INDEX idx_comments_author_request_id ON comments(author_id, request_id) WHERE request_id IS NOT NULL AND request_id <> '';

CREATE TABLE reactions (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    target_type VARCHAR(32) NOT NULL,
    target_id VARCHAR(64) NOT NULL,
    value VARCHAR(16) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, target_type, target_id)
);

CREATE INDEX idx_reactions_target ON reactions(target_type, target_id);

CREATE TABLE favorites (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    post_id VARCHAR(64) NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, post_id)
);

CREATE INDEX idx_favorites_user_created ON favorites(user_id, created_at DESC, post_id DESC);

CREATE TABLE reports (
    id VARCHAR(64) PRIMARY KEY,
    reporter_id VARCHAR(64) NOT NULL,
    target_type VARCHAR(32) NOT NULL,
    target_id VARCHAR(64) NOT NULL,
    reason VARCHAR(255) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    review_reason VARCHAR(255) NOT NULL DEFAULT '',
    reviewer_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_reports_status_created ON reports(status, created_at DESC, id DESC);
CREATE INDEX idx_reports_pending_dedup ON reports(reporter_id, target_type, target_id) WHERE status = 'pending';

CREATE TABLE notifications (
    id VARCHAR(64) PRIMARY KEY,
    event_id VARCHAR(128) NOT NULL,
    recipient_id VARCHAR(64) NOT NULL,
    type VARCHAR(32) NOT NULL,
    title VARCHAR(255) NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    target_type VARCHAR(32) NOT NULL DEFAULT '',
    target_id VARCHAR(64) NOT NULL DEFAULT '',
    read BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE(event_id, recipient_id)
);

CREATE INDEX idx_notifications_recipient_created ON notifications(recipient_id, created_at DESC, id DESC);

-- ai governance & billing
CREATE TABLE ai_model_catalog (
    provider_id VARCHAR(64) NOT NULL,
    model_id VARCHAR(128) NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    endpoint_ref VARCHAR(256) NOT NULL DEFAULT '',
    price_version VARCHAR(64) NOT NULL DEFAULT 'v1',
    currency VARCHAR(16) NOT NULL DEFAULT 'CNY',
    prompt_price_per_k INT NOT NULL,
    completion_price_per_k INT NOT NULL,
    max_input_tokens INT NOT NULL DEFAULT 8000,
    max_output_tokens INT NOT NULL DEFAULT 2000,
    effective_from TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (provider_id, model_id)
);

CREATE TABLE ai_budget_configs (
    id INT PRIMARY KEY DEFAULT 1,
    version INT NOT NULL DEFAULT 1,
    user_daily_questions INT NOT NULL DEFAULT 20,
    user_per_minute INT NOT NULL DEFAULT 3,
    user_concurrency INT NOT NULL DEFAULT 1,
    platform_concurrency INT NOT NULL DEFAULT 10,
    max_input_tokens INT NOT NULL DEFAULT 8000,
    max_output_tokens INT NOT NULL DEFAULT 2000,
    max_single_reserve_cents INT NOT NULL DEFAULT 50,
    user_daily_cents INT NOT NULL DEFAULT 200,
    platform_daily_cents INT NOT NULL DEFAULT 10000,
    platform_monthly_cents INT NOT NULL DEFAULT 200000,
    bg_daily_cents INT NOT NULL DEFAULT 2000,
    alert_threshold_pct INT NOT NULL DEFAULT 80,
    paused BOOLEAN NOT NULL DEFAULT FALSE,
    pause_reason TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE ai_budget_periods (
    scope VARCHAR(32) NOT NULL,
    scope_key VARCHAR(128) NOT NULL,
    period_key VARCHAR(32) NOT NULL,
    confirmed_cents INT NOT NULL DEFAULT 0,
    reserved_cents INT NOT NULL DEFAULT 0,
    success_count INT NOT NULL DEFAULT 0,
    pending_count INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (scope, scope_key, period_key)
);

CREATE TABLE ai_budget_reservations (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    purpose VARCHAR(32) NOT NULL,
    period_day VARCHAR(16) NOT NULL,
    period_month VARCHAR(16) NOT NULL,
    reserved_cents INT NOT NULL,
    actual_cents INT NOT NULL DEFAULT 0,
    unknown_cents INT NOT NULL DEFAULT 0,
    state VARCHAR(32) NOT NULL,
    reconcile_due_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE ai_budget_ledgers (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    reservation_id VARCHAR(64) NOT NULL,
    step VARCHAR(32) NOT NULL,
    provider VARCHAR(64) NOT NULL,
    model_id VARCHAR(128) NOT NULL,
    prompt_tokens INT NOT NULL DEFAULT 0,
    completion_tokens INT NOT NULL DEFAULT 0,
    cost_cents INT NOT NULL DEFAULT 0,
    price_version VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE ai_budget_reconciliations (
    id VARCHAR(64) PRIMARY KEY,
    reservation_id VARCHAR(64) NOT NULL REFERENCES ai_budget_reservations(id) ON DELETE CASCADE,
    user_id VARCHAR(64) NOT NULL,
    purpose VARCHAR(32) NOT NULL,
    period_day VARCHAR(16) NOT NULL,
    period_month VARCHAR(16) NOT NULL,
    unknown_cents INT NOT NULL,
    resolved_cents INT NOT NULL DEFAULT 0,
    state VARCHAR(32) NOT NULL DEFAULT 'pending',
    reason TEXT NOT NULL DEFAULT '',
    resolution_note TEXT NOT NULL DEFAULT '',
    due_at TIMESTAMPTZ NOT NULL,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- studio
CREATE TABLE workspaces (
    id text PRIMARY KEY
);

CREATE TABLE workspace_members (
    workspace_id text NOT NULL REFERENCES workspaces (id),
    user_id varchar(64) NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('owner', 'member')),
    revoked_at timestamptz,
    PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE studio_ips (
    public_id text NOT NULL UNIQUE DEFAULT gen_random_uuid()::text,
    workspace_id text NOT NULL,
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 120),
    owner_id varchar(64) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT
);

CREATE TABLE studio_canons (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('character', 'world', 'timeline')),
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 120),
    current_version_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, ip_id) REFERENCES studio_ips (workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX studio_canons_ip_idx ON studio_canons (workspace_id, ip_id, created_at DESC);

CREATE TABLE studio_canon_versions (
    canon_id text NOT NULL REFERENCES studio_canons (id) ON DELETE CASCADE,
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    number integer NOT NULL CHECK (number > 0),
    content text NOT NULL CHECK (length(btrim(content)) > 0),
    created_by varchar(64) NOT NULL REFERENCES accounts (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (canon_id, id),
    UNIQUE (canon_id, number)
);

CREATE TABLE studio_canon_approvals (
    canon_id text NOT NULL,
    version_id text NOT NULL,
    approved_by varchar(64) NOT NULL REFERENCES accounts (id),
    approved_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (canon_id, version_id),
    FOREIGN KEY (canon_id, version_id) REFERENCES studio_canon_versions (canon_id, id) ON DELETE CASCADE
);

ALTER TABLE studio_canons ADD FOREIGN KEY (id, current_version_id)
    REFERENCES studio_canon_approvals (canon_id, version_id);

CREATE TABLE studio_ip_members (
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    user_id varchar(64) NOT NULL,
    can_approve_canon boolean NOT NULL DEFAULT false,
    PRIMARY KEY (workspace_id, ip_id, user_id),
    FOREIGN KEY (workspace_id, ip_id) REFERENCES studio_ips (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE CASCADE
);

CREATE TABLE studio_asset_uploads (
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    id text NOT NULL,
    user_id varchar(64) NOT NULL,
    object_key text NOT NULL UNIQUE,
    title text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    sha256 text NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, ip_id, id),
    FOREIGN KEY (workspace_id, ip_id) REFERENCES studio_ips ON DELETE CASCADE
);

CREATE TABLE studio_asset_versions (
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    id text NOT NULL,
    object_version text NOT NULL CHECK (object_version NOT IN ('', 'null')),
    title text NOT NULL,
    source text NOT NULL,
    credit text NOT NULL,
    scope text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, ip_id, id),
    FOREIGN KEY (workspace_id, ip_id, id) REFERENCES studio_asset_uploads ON DELETE CASCADE
);

CREATE TABLE studio_asset_policies (
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    asset_version_id text NOT NULL,
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    allowed_purposes text[] NOT NULL DEFAULT ARRAY['browse', 'production']
        CHECK (allowed_purposes <@ ARRAY['browse', 'production', 'public_browse', 'download', 'remix', 'publish']
            AND array_position(allowed_purposes, NULL) IS NULL),
    PRIMARY KEY (workspace_id, ip_id, asset_version_id),
    FOREIGN KEY (workspace_id, ip_id, asset_version_id) REFERENCES studio_asset_versions ON DELETE CASCADE
);

CREATE TABLE studio_asset_policy_audit (
    workspace_id text NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    ip_id text NOT NULL,
    asset_version_id text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    purpose text NOT NULL CHECK (purpose IN ('browse', 'production', 'public_browse', 'download', 'remix', 'publish')),
    decision text NOT NULL CHECK (decision IN ('approve', 'open', 'withdraw')),
    actor_id varchar(64) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    withdrawal_cursor bigint CHECK (withdrawal_cursor > 0),
    CHECK ((decision = 'withdraw') = (withdrawal_cursor IS NOT NULL)),
    PRIMARY KEY (workspace_id, ip_id, asset_version_id, revision)
);

CREATE UNIQUE INDEX studio_asset_withdrawal_cursor ON studio_asset_policy_audit (workspace_id, withdrawal_cursor)
    WHERE withdrawal_cursor IS NOT NULL;

-- Single-episode works and their immutable, ordered production snapshots.
CREATE TABLE studio_works (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    episode_id text NOT NULL UNIQUE DEFAULT gen_random_uuid()::text,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 120),
    brief text NOT NULL DEFAULT '',
    current_script_id text,
    current_board_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, ip_id) REFERENCES studio_ips ON DELETE CASCADE
);
CREATE INDEX studio_works_project ON studio_works (workspace_id, ip_id, created_at DESC);
CREATE TABLE studio_script_versions (
    work_id text NOT NULL REFERENCES studio_works ON DELETE CASCADE,
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    number integer NOT NULL CHECK (number > 0),
    scenes jsonb NOT NULL CHECK (jsonb_typeof(scenes) = 'array'),
    created_by varchar(64) NOT NULL REFERENCES accounts (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (work_id, id),
    UNIQUE (work_id, number)
);
CREATE TABLE studio_storyboard_versions (
    work_id text NOT NULL REFERENCES studio_works ON DELETE CASCADE,
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    number integer NOT NULL CHECK (number > 0),
    script_version_id text NOT NULL,
    shots jsonb NOT NULL CHECK (jsonb_typeof(shots) = 'array'),
    created_by varchar(64) NOT NULL REFERENCES accounts (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (work_id, id),
    UNIQUE (work_id, number),
    FOREIGN KEY (work_id, script_version_id) REFERENCES studio_script_versions
);
ALTER TABLE studio_works ADD FOREIGN KEY (id, current_script_id) REFERENCES studio_script_versions;
ALTER TABLE studio_works ADD FOREIGN KEY (id, current_board_id) REFERENCES studio_storyboard_versions;
CREATE TABLE studio_shot_candidates (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    work_id text NOT NULL REFERENCES studio_works ON DELETE CASCADE,
    shot_id text NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    slot text NOT NULL CHECK (slot IN ('visual','audio')),
    asset_version_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (work_id, shot_id, revision, slot, asset_version_id)
);


-- Knowledge rights apply to an exact, immutable production text. An approved
-- canon starts with internal production rights. Script indexing is opt-in.
CREATE TABLE studio_text_permissions (
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    source_id text NOT NULL,
    source_version_id text NOT NULL,
    purposes text[] NOT NULL CHECK (purposes <@ ARRAY['production','remix','public_browse']),
    PRIMARY KEY (workspace_id,ip_id,source_id,source_version_id),
    FOREIGN KEY (workspace_id,ip_id) REFERENCES studio_ips ON DELETE CASCADE
);

CREATE VIEW studio_evidence_sources AS
SELECT s.*,coalesce(r.purposes,s.initial_purposes) AS purposes FROM (
    SELECT c.workspace_id,c.ip_id,''::text AS work_id,c.id AS source_id,v.id AS version_id,c.kind,c.title,
        (v.id=c.current_version_id) AS current,ARRAY['production'] AS initial_purposes,v.content
    FROM studio_canons c JOIN studio_canon_versions v ON v.canon_id=c.id
    JOIN studio_canon_approvals a ON (a.canon_id,a.version_id)=(c.id,v.id)
    UNION ALL
    SELECT w.workspace_id,w.ip_id,w.id,w.id,v.id,'script',w.title,(v.id=w.current_script_id),ARRAY[]::text[],
        (SELECT string_agg(concat_ws(E'\n',scene->>'title',scene->>'action',scene->>'dialogue'),E'\n' ORDER BY n)
         FROM jsonb_array_elements(v.scenes) WITH ORDINALITY AS scenes(scene,n))
    FROM studio_works w JOIN studio_script_versions v ON v.work_id=w.id
) s LEFT JOIN studio_text_permissions r ON
    (r.workspace_id,r.ip_id,r.source_id,r.source_version_id)=(s.workspace_id,s.ip_id,s.source_id,s.version_id)
UNION ALL
SELECT v.workspace_id,v.ip_id,'',v.id,v.id,'asset',v.title,true,p.allowed_purposes,v.title,
    ARRAY(SELECT unnest(p.allowed_purposes) INTERSECT SELECT unnest(ARRAY['production']))
FROM studio_asset_versions v JOIN studio_asset_policies p ON
    (p.workspace_id,p.ip_id,p.asset_version_id)=(v.workspace_id,v.ip_id,v.id);

-- Derived index state contains no source text. A worker retries the same stable keys.
CREATE TABLE production_evidence_indexes (
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    source_id text NOT NULL,
    version_id text NOT NULL,
    config text NOT NULL,
    state text NOT NULL CHECK (state IN ('processing','ready','failed','removing')),
    attempts integer NOT NULL DEFAULT 0,
    retry_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id,ip_id,source_id,version_id,config)
);
CREATE INDEX production_evidence_jobs ON production_evidence_indexes (state,retry_at);


-- A review freezes exactly one storyboard. Retrying advances the attempt on the same job.
CREATE TABLE studio_renders (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    work_id text NOT NULL REFERENCES studio_works(id) ON DELETE CASCADE,
    board_id text NOT NULL,
    reviewer_id text NOT NULL,
    notes jsonb NOT NULL DEFAULT '{}',
    asset_ids text[] NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','failed','ready')),
    attempt text NOT NULL DEFAULT '',
    queued_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    object_key text,
    object_version text,
    size_bytes bigint,
    UNIQUE (work_id,board_id),
    UNIQUE (work_id,id),
    FOREIGN KEY (work_id,board_id) REFERENCES studio_storyboard_versions(work_id,id) ON DELETE CASCADE
);
CREATE INDEX studio_renders_queue ON studio_renders(queued_at) WHERE status IN ('queued','running');
CREATE TABLE studio_releases (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    work_id text NOT NULL,
    render_id text NOT NULL,
    title text NOT NULL,
    intro text NOT NULL,
    breakdown text NOT NULL,
    remix_rules text NOT NULL DEFAULT '',
    public_ip_name text NOT NULL DEFAULT '',
    public_characters text NOT NULL DEFAULT '',
    public_world text NOT NULL DEFAULT '',
    publisher_id text NOT NULL,
    withdrawal_cursor bigint NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now(),
    active boolean NOT NULL DEFAULT true,
    FOREIGN KEY (work_id,render_id) REFERENCES studio_renders(work_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX studio_release_current ON studio_releases(work_id) WHERE active;

-- The event ID also serves as the publisher's compare-and-swap token after withdrawal.
CREATE TABLE studio_release_events (
    sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    id text NOT NULL UNIQUE DEFAULT gen_random_uuid()::text,
    work_id text NOT NULL REFERENCES studio_works(id) ON DELETE CASCADE,
    previous_id text NOT NULL,
    release_id text NOT NULL REFERENCES studio_releases(id) ON DELETE CASCADE,
    action text NOT NULL CHECK (action IN ('publish','update','withdraw')),
    reason text NOT NULL DEFAULT '',
    actor_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((action = 'withdraw') = (length(btrim(reason)) > 0)),
    UNIQUE(work_id,previous_id)
);
CREATE INDEX studio_release_history ON studio_release_events(work_id,sequence DESC);
-- One durable, owner-scoped request per knowledge question. All snippets remain
-- in the authoritative knowledge store; only pins and adopted claims are retained.
CREATE TABLE knowledge_question_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id text NOT NULL,
    ip_id text NOT NULL,
    user_id varchar(64) NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    work_id text NOT NULL DEFAULT '',
    request_key text NOT NULL,
    question text NOT NULL,
    previous_id text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT 'running',
    stage text NOT NULL DEFAULT 'registered',
    claims jsonb NOT NULL DEFAULT '[]',
    evidence_pins jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    cancel_requested boolean NOT NULL DEFAULT false,
    UNIQUE(workspace_id, user_id, request_key),
    FOREIGN KEY(workspace_id, ip_id) REFERENCES studio_ips(workspace_id,id) ON DELETE CASCADE
);
CREATE INDEX knowledge_questions_history ON knowledge_question_runs(workspace_id,ip_id,user_id,created_at DESC);
CREATE TABLE knowledge_model_attempts (
    run_id uuid NOT NULL REFERENCES knowledge_question_runs(id) ON DELETE CASCADE,
    ordinal integer NOT NULL CHECK (ordinal > 0),
    provider text NOT NULL,
    model text NOT NULL,
    price_version text NOT NULL,
    estimate_cents integer NOT NULL,
    state text NOT NULL CHECK (state IN ('sent','known','unknown','unsent','simulated')),
    provider_request_id text NOT NULL DEFAULT '',
    prompt_tokens integer NOT NULL DEFAULT 0,
    completion_tokens integer NOT NULL DEFAULT 0,
    cost_cents integer NOT NULL DEFAULT 0,
    PRIMARY KEY(run_id,ordinal)
);


CREATE TABLE studio_remix_drafts (
    work_id text NOT NULL REFERENCES studio_works(id) ON DELETE CASCADE,
    author_id varchar(64) NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    revision integer NOT NULL CHECK (revision > 0),
    release_id text NOT NULL REFERENCES studio_releases(id) ON DELETE CASCADE,
    asset_id text NOT NULL,
    title text NOT NULL,
    body text NOT NULL,
    credit text NOT NULL,
    PRIMARY KEY (work_id,author_id)
);
CREATE TABLE studio_remix_submissions (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    work_id text NOT NULL REFERENCES studio_works(id) ON DELETE CASCADE,
    author_id varchar(64) NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    revision integer NOT NULL,
    release_id text NOT NULL REFERENCES studio_releases(id) ON DELETE CASCADE,
    asset_id text NOT NULL,
    title text NOT NULL,
    body text NOT NULL,
    credit text NOT NULL,
    policy_revision bigint NOT NULL,
    status text NOT NULL DEFAULT 'submitted' CHECK(status IN ('submitted','returned','approved','published')),
    feedback text NOT NULL DEFAULT '',
    reviewer_id varchar(64),
    submitted_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(work_id,author_id,revision)
);
CREATE INDEX studio_remixes_work ON studio_remix_submissions(work_id,submitted_at DESC);
CREATE TABLE IF NOT EXISTS agent_tasks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id text NOT NULL UNIQUE,
    prompt text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS agent_task_steps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id uuid NOT NULL UNIQUE REFERENCES agent_tasks(id) ON DELETE CASCADE,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','succeeded','failed')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 1),
    claim_token uuid,
    lease_until timestamptz,
    result text NOT NULL DEFAULT '',
    failure text NOT NULL DEFAULT '',
    finished_at timestamptz
);

CREATE TABLE IF NOT EXISTS agent_task_outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    step_id uuid NOT NULL UNIQUE REFERENCES agent_task_steps(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX IF NOT EXISTS agent_task_outbox_pending ON agent_task_outbox(created_at,id) WHERE published_at IS NULL;

-- Agent short-term episodic turns, rolling compaction checkpoints, and scoped long-term semantic memories.
CREATE TABLE IF NOT EXISTS agent_memories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id text NOT NULL CHECK (length(btrim(workspace_id)) BETWEEN 1 AND 128),
    user_id varchar(64) NOT NULL CHECK (length(btrim(user_id)) BETWEEN 1 AND 64),
    scope text NOT NULL CHECK (scope IN ('user','workspace')),
    kind text NOT NULL CHECK (kind IN ('preference','fact','decision','constraint')),
    summary text NOT NULL CHECK (length(btrim(summary)) BETWEEN 1 AND 2000),
    tags text[] NOT NULL DEFAULT ARRAY[]::text[],
    source_run_id text NOT NULL DEFAULT '',
    source_refs jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(source_refs) = 'array'),
    importance smallint NOT NULL DEFAULT 3 CHECK (importance BETWEEN 1 AND 5),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','superseded','revoked','deleted')),
    expires_at timestamptz,
    last_recalled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS agent_memories_workspace_user_idx
    ON agent_memories(workspace_id, user_id, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS agent_memories_workspace_scope_idx
    ON agent_memories(workspace_id, scope, status, importance DESC, updated_at DESC);

CREATE TABLE IF NOT EXISTS agent_session_checkpoints (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id text NOT NULL CHECK (length(btrim(session_id)) BETWEEN 1 AND 128),
    workspace_id text NOT NULL CHECK (length(btrim(workspace_id)) BETWEEN 1 AND 128),
    user_id varchar(64) NOT NULL CHECK (length(btrim(user_id)) BETWEEN 1 AND 64),
    sequence integer NOT NULL CHECK (sequence > 0),
    summary text NOT NULL CHECK (length(btrim(summary)) BETWEEN 1 AND 8000),
    active_skills text[] NOT NULL DEFAULT ARRAY[]::text[],
    evidence_refs jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(evidence_refs) = 'array'),
    covered_messages integer NOT NULL DEFAULT 0 CHECK (covered_messages >= 0),
    token_estimate integer NOT NULL DEFAULT 0 CHECK (token_estimate >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, sequence)
);
CREATE INDEX IF NOT EXISTS agent_session_checkpoints_lookup_idx
    ON agent_session_checkpoints(workspace_id, user_id, session_id, sequence DESC);

CREATE TABLE IF NOT EXISTS agent_short_term_turns (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id text NOT NULL CHECK (length(btrim(session_id)) BETWEEN 1 AND 128),
    workspace_id text NOT NULL CHECK (length(btrim(workspace_id)) BETWEEN 1 AND 128),
    user_id varchar(64) NOT NULL CHECK (length(btrim(user_id)) BETWEEN 1 AND 64),
    turn_index integer NOT NULL CHECK (turn_index > 0),
    role text NOT NULL CHECK (role IN ('user','assistant')),
    content text NOT NULL CHECK (length(content) <= 16384),
    source_refs jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(source_refs) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, turn_index)
);
CREATE INDEX IF NOT EXISTS agent_short_term_turns_lookup_idx
    ON agent_short_term_turns(workspace_id, user_id, session_id, turn_index DESC);

-- Audited runtime Skill version snapshots synchronized from .agents/skills/ (D-11).
CREATE TABLE IF NOT EXISTS agent_skills (
    id text PRIMARY KEY CHECK (id ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 128),
    description text NOT NULL CHECK (length(btrim(description)) BETWEEN 1 AND 512),
    enabled boolean NOT NULL DEFAULT false,
    current_version_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS agent_skill_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    skill_id text NOT NULL REFERENCES agent_skills(id) ON DELETE CASCADE,
    content_hash text NOT NULL CHECK (length(btrim(content_hash)) = 64),
    runtime_tag text NOT NULL CHECK (runtime_tag = 'apelles-agent'),
    body text NOT NULL CHECK (length(body) <= 65536),
    tags text[] NOT NULL DEFAULT ARRAY[]::text[],
    recommended_tools text[] NOT NULL DEFAULT ARRAY[]::text[],
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (skill_id, content_hash)
);

CREATE TABLE IF NOT EXISTS agent_skill_files (
    version_id uuid NOT NULL REFERENCES agent_skill_versions(id) ON DELETE CASCADE,
    relative_path text NOT NULL CHECK (
        length(btrim(relative_path)) BETWEEN 1 AND 256
        AND relative_path NOT LIKE '/%'
        AND relative_path NOT LIKE '%..%'
    ),
    content_hash text NOT NULL CHECK (length(btrim(content_hash)) = 64),
    content text NOT NULL CHECK (length(content) <= 131072),
    PRIMARY KEY (version_id, relative_path)
);

CREATE TABLE IF NOT EXISTS agent_run_skill_pins (
    run_id text NOT NULL CHECK (length(btrim(run_id)) BETWEEN 1 AND 128),
    skill_id text NOT NULL REFERENCES agent_skills(id) ON DELETE CASCADE,
    version_id uuid NOT NULL REFERENCES agent_skill_versions(id) ON DELETE RESTRICT,
    content_hash text NOT NULL CHECK (length(btrim(content_hash)) = 64),
    pinned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, skill_id)
);

-- Multi-agent DAG orchestration tables supporting fan-out, join, retries, and HITL pauses (026).
CREATE TABLE IF NOT EXISTS agent_workflow_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id text NOT NULL CHECK (length(btrim(workspace_id)) BETWEEN 1 AND 128),
    user_id varchar(64) NOT NULL CHECK (length(btrim(user_id)) BETWEEN 1 AND 64),
    request_key text NOT NULL CHECK (length(btrim(request_key)) BETWEEN 1 AND 128),
    mode text NOT NULL CHECK (mode IN ('single','delegated','research_verify')),
    prompt text NOT NULL CHECK (length(btrim(prompt)) BETWEEN 1 AND 8192),
    max_depth smallint NOT NULL DEFAULT 1 CHECK (max_depth BETWEEN 0 AND 3),
    max_total_turns integer NOT NULL DEFAULT 16 CHECK (max_total_turns BETWEEN 1 AND 100),
    budget_cents integer NOT NULL DEFAULT 0 CHECK (budget_cents >= 0),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','waiting_approval','succeeded','failed','cancelled')),
    cancel_requested boolean NOT NULL DEFAULT false,
    result_summary text NOT NULL DEFAULT '',
    failure_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    UNIQUE (workspace_id, user_id, request_key)
);

CREATE TABLE IF NOT EXISTS agent_workflow_steps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES agent_workflow_runs(id) ON DELETE CASCADE,
    parent_step_id uuid REFERENCES agent_workflow_steps(id) ON DELETE CASCADE,
    depends_on uuid[] NOT NULL DEFAULT ARRAY[]::uuid[],
    role_id text NOT NULL CHECK (role_id IN ('coordinator','researcher','verifier','approval')),
    depth smallint NOT NULL DEFAULT 0 CHECK (depth >= 0),
    task text NOT NULL CHECK (length(btrim(task)) BETWEEN 1 AND 4096),
    required boolean NOT NULL DEFAULT true,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','waiting_approval','succeeded','failed','cancelled')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    result jsonb NOT NULL DEFAULT '{}',
    failure_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS agent_workflow_steps_run_idx
    ON agent_workflow_steps(run_id, status, created_at);

CREATE TABLE IF NOT EXISTS agent_workflow_step_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    step_id uuid NOT NULL REFERENCES agent_workflow_steps(id) ON DELETE CASCADE,
    ordinal integer NOT NULL CHECK (ordinal > 0),
    claim_token uuid NOT NULL DEFAULT gen_random_uuid(),
    lease_until timestamptz NOT NULL,
    status text NOT NULL DEFAULT 'running' CHECK (status IN ('running','succeeded','failed','execution_unknown','cancelled')),
    used_turns integer NOT NULL DEFAULT 0 CHECK (used_turns >= 0),
    tool_calls integer NOT NULL DEFAULT 0 CHECK (tool_calls >= 0),
    cost_cents integer NOT NULL DEFAULT 0 CHECK (cost_cents >= 0),
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    UNIQUE (step_id, ordinal)
);
COMMIT;
