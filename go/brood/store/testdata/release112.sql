-- Схема пустой базы, созданной store.Open из релиза 2f29486e.
CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    display_name  TEXT,
    password_hash TEXT NOT NULL,
    is_admin      INTEGER NOT NULL DEFAULT 0,
    disabled      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE TABLE projects (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    created_at  TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT ''
);
CREATE TABLE project_members (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (project_id, user_id)
);
CREATE TABLE swarms (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    owner_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    state      TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'deleted')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE swarm_ssh_keys (
    swarm_id    TEXT NOT NULL PRIMARY KEY REFERENCES swarms(id) ON DELETE CASCADE,
    public_key  TEXT NOT NULL UNIQUE,
    private_key TEXT NOT NULL
);
CREATE TABLE swarm_artifact_versions (
    id         TEXT NOT NULL PRIMARY KEY,
    swarm_id   TEXT NOT NULL REFERENCES swarms(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    version    INTEGER NOT NULL CHECK (version > 0),
    media_type TEXT NOT NULL CHECK (media_type IN (
        'text/plain', 'text/html', 'image/png', 'image/jpeg', 'image/gif', 'image/webp'
    )),
    content    BLOB NOT NULL CHECK (typeof(content) = 'blob' AND length(content) > 0),
    UNIQUE (swarm_id, name, version)
);
CREATE TABLE telegram_artifact_replies (
    session_id TEXT NOT NULL REFERENCES sessions(token_hash) ON DELETE CASCADE,
    message_id INTEGER NOT NULL,
    swarm_id   TEXT NOT NULL REFERENCES swarms(id) ON DELETE CASCADE,
    actor      TEXT NOT NULL,
    version_id TEXT NOT NULL REFERENCES swarm_artifact_versions(id) ON DELETE CASCADE,
    PRIMARY KEY (session_id, message_id)
);
CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    expires_at TEXT,
    data       BLOB,
    kind       TEXT NOT NULL DEFAULT 'web' CHECK (kind IN ('web', 'telegram'))
);
CREATE UNIQUE INDEX swarms_live_name ON swarms(project_id, name) WHERE state <> 'deleted';
CREATE TABLE project_capacity (
    project_id TEXT PRIMARY KEY NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    max_swarms INTEGER CHECK (max_swarms >= 0),
    max_actors INTEGER CHECK (max_actors >= 0),
    max_cpu_millicores INTEGER CHECK (max_cpu_millicores >= 0),
    max_memory_bytes INTEGER CHECK (max_memory_bytes >= 0)
);
CREATE TABLE agent_roles (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL UNIQUE,
    prompt TEXT NOT NULL,
    model TEXT NOT NULL DEFAULT '',
    permissions TEXT NOT NULL,
    is_default INTEGER NOT NULL CHECK (is_default IN (0, 1)),
    is_builtin_master INTEGER NOT NULL DEFAULT 0 CHECK (is_builtin_master IN (0, 1))
);
CREATE UNIQUE INDEX agent_roles_default ON agent_roles(is_default) WHERE is_default = 1;
CREATE TABLE managed_pools (
    uid TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    connection TEXT NOT NULL,
    source TEXT NOT NULL,
    source_fingerprint TEXT NOT NULL,
    labels TEXT NOT NULL,
    max_actors INTEGER NOT NULL CHECK (max_actors >= 0),
    cpu_millicores INTEGER NOT NULL CHECK (cpu_millicores >= 0),
    memory_bytes INTEGER NOT NULL CHECK (memory_bytes >= 0),
    disk_bytes INTEGER NOT NULL CHECK (disk_bytes >= 0),
    template TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('enabled', 'draining', 'deleted')),
    revision INTEGER NOT NULL CHECK (revision > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE agents (
    uid TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    swarm_id TEXT NOT NULL,
    pool_uid TEXT NOT NULL REFERENCES managed_pools(uid),
    cluster_identity TEXT NOT NULL,
    template TEXT NOT NULL,
    incarnation INTEGER NOT NULL CHECK (incarnation > 0),
    phase TEXT NOT NULL CHECK (phase IN ('provisioning', 'running', 'stopping', 'stopped', 'error', 'deleting', 'deleted')),
    desired TEXT NOT NULL CHECK (desired IN ('running', 'stopped', 'deleted')),
    cpu_millicores INTEGER NOT NULL CHECK (cpu_millicores > 0),
    memory_bytes INTEGER NOT NULL CHECK (memory_bytes > 0),
    disk_bytes INTEGER NOT NULL CHECK (disk_bytes > 0),
    ctid INTEGER NOT NULL CHECK (ctid > 0),
    owner_nonce TEXT NOT NULL,
    operation_id TEXT NOT NULL,
    operation TEXT NOT NULL CHECK (operation IN ('create', 'start', 'stop', 'delete', 'reset')),
    upid TEXT NOT NULL,
    error TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    stage TEXT NOT NULL CHECK (stage IN ('create', 'start', 'stop', 'delete', 'done')),
    role TEXT NOT NULL CHECK (role <> ''),
    delegator_id TEXT NOT NULL,
    parent_uid TEXT NOT NULL,
    origin TEXT NOT NULL,
    live_role_id TEXT GENERATED ALWAYS AS (CASE WHEN phase <> 'deleted' THEN role END) VIRTUAL REFERENCES agent_roles(id),
    CHECK (parent_uid = '' OR delegator_id = '')
);
CREATE TABLE managed_connections (
    uid TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    endpoint TEXT NOT NULL,
    token_id TEXT NOT NULL,
    token_secret TEXT NOT NULL,
    ca_pem TEXT NOT NULL,
    node TEXT NOT NULL,
    resource_pool TEXT NOT NULL,
    storage TEXT NOT NULL,
    network TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    runtime_config TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX managed_pools_live_name ON managed_pools(name) WHERE state <> 'deleted';
CREATE UNIQUE INDEX agents_live_name ON agents(swarm_id, name) WHERE phase <> 'deleted';
CREATE UNIQUE INDEX agents_live_ctid ON agents(cluster_identity, ctid) WHERE phase <> 'deleted';
CREATE INDEX agents_live_role ON agents(live_role_id, name, uid) WHERE live_role_id IS NOT NULL;
CREATE TRIGGER swarm_delete_guard BEFORE DELETE ON swarms WHEN EXISTS (SELECT 1 FROM agents WHERE swarm_id = OLD.id AND phase <> 'deleted') BEGIN SELECT RAISE(ABORT, 'swarm has agents'); END;
CREATE TABLE actor_operations (
    actor_uid TEXT PRIMARY KEY NOT NULL REFERENCES agents(uid) ON DELETE CASCADE,
    operation_id TEXT NOT NULL CHECK (operation_id <> ''),
    generation INTEGER NOT NULL CHECK (generation > 0),
    caller TEXT NOT NULL CHECK (caller <> ''),
    operation TEXT NOT NULL CHECK (operation IN ('restart', 'slash')),
    owner INTEGER NOT NULL CHECK (owner IN (0, 1)),
    state TEXT NOT NULL CHECK (state IN ('inflight', 'unconfirmed'))
);
CREATE TABLE project_secret_revisions (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision >= 0)
);
CREATE TABLE project_secret_files (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    data BLOB NOT NULL CHECK (length(data) <= 524288),
    PRIMARY KEY (project_id, name)
);
CREATE TABLE project_secret_vars (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    value TEXT NOT NULL CHECK (length(CAST(value AS BLOB)) <= 16384),
    PRIMARY KEY (project_id, name)
);
CREATE TABLE project_repositories (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    origin TEXT NOT NULL CHECK (origin <> '' AND length(CAST(origin AS BLOB)) <= 1024)
);
CREATE TABLE user_telegram_links (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    bot_token TEXT CHECK (length(bot_token) > 0),
    bot_username TEXT UNIQUE COLLATE NOCASE CHECK (length(bot_username) > 0),
    chat_id INTEGER UNIQUE CHECK (chat_id > 0),
    telegram_user_id INTEGER,
    link_code_hash TEXT UNIQUE,
    link_code_expires_at TEXT,
    session_hash TEXT UNIQUE REFERENCES sessions(token_hash),
    state TEXT NOT NULL CHECK (state IN ('unlinked', 'linked', 'error')),
    reason TEXT CHECK (length(reason) > 0),
    updated_at TEXT NOT NULL,
    default_actor_uid TEXT CHECK (default_actor_uid IS NULL OR (state = 'linked' AND length(default_actor_uid) > 0)),
    telegram_username TEXT CHECK (telegram_username IS NULL OR (state = 'linked' AND length(telegram_username) BETWEEN 1 AND 32 AND telegram_username NOT GLOB '*[^A-Za-z0-9_]*')),
    CHECK ((bot_token IS NULL) = (bot_username IS NULL)),
    CHECK ((link_code_hash IS NULL) = (link_code_expires_at IS NULL)),
    CHECK ((state = 'linked') = (session_hash IS NOT NULL)),
    CHECK ((state = 'linked') = (chat_id IS NOT NULL)),
    CHECK ((state = 'linked') = (telegram_user_id IS NOT NULL)),
    CHECK (chat_id = telegram_user_id),
    CHECK (state <> 'linked' OR link_code_hash IS NULL),
    CHECK ((state = 'error') = (reason IS NOT NULL))
);
CREATE TRIGGER sessions_telegram_revoke BEFORE DELETE ON sessions BEGIN UPDATE user_telegram_links SET state = 'error', reason = 'telegram session was revoked: link the chat again', chat_id = NULL, telegram_user_id = NULL, telegram_username = NULL, default_actor_uid = NULL, session_hash = NULL, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE session_hash = OLD.token_hash; END;
CREATE TABLE telegram_session_errors (
    actor_uid TEXT NOT NULL REFERENCES agents(uid) ON DELETE CASCADE,
    generation INTEGER NOT NULL,
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    PRIMARY KEY (actor_uid, generation, session_id, turn_id)
);
CREATE TABLE project_ownership (
 project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL CHECK(typeof(revision)='integer' AND revision>0),
 owner_id TEXT REFERENCES users(id) ON DELETE SET NULL,
 updated_by TEXT NOT NULL CHECK(length(updated_by)>0),
 updated_at TEXT NOT NULL CHECK(length(updated_at)>0),
 CHECK(owner_id IS NULL OR length(owner_id)>0)
);
CREATE TABLE project_images (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    pool_uid TEXT NOT NULL,
    ctid INTEGER NOT NULL CHECK (ctid > 0),
    owner_nonce TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('building', 'ready', 'failed', 'retired')),
    snapshot TEXT NOT NULL,
    playbook TEXT NOT NULL,
    error TEXT NOT NULL DEFAULT '',
    log TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
PRAGMA user_version=112;
