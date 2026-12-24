CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    server TEXT NOT NULL DEFAULT '',
    memos_user TEXT NOT NULL,
    token_encrypted BLOB,
    token_name TEXT NOT NULL DEFAULT '',
    app_created_token INTEGER NOT NULL DEFAULT 0,
    space TEXT NOT NULL DEFAULT '',
    visibility TEXT NOT NULL DEFAULT 'SPACE',
    tz TEXT NOT NULL DEFAULT 'UTC',
    want_list_enabled INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(server, memos_user)
);

CREATE TABLE IF NOT EXISTS sessions (
    id_hash TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);

CREATE TABLE IF NOT EXISTS books (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    isbn TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    authors TEXT NOT NULL DEFAULT '',
    year INTEGER,
    cover_url TEXT NOT NULL DEFAULT '',
    owned INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'to-read',
    previous_status TEXT NOT NULL DEFAULT '',
    rating INTEGER,
    started_on TEXT NOT NULL DEFAULT '',
    finished_on TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    memo_id TEXT NOT NULL DEFAULT '',
    memo_name TEXT NOT NULL DEFAULT '',
    goodreads_id TEXT NOT NULL DEFAULT '',
    synced_content TEXT NOT NULL DEFAULT '',
    synced_at INTEGER NOT NULL DEFAULT 0,
    sync_state TEXT NOT NULL DEFAULT 'pending',
    added_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_books_user ON books(user_id);
CREATE INDEX IF NOT EXISTS idx_books_user_status ON books(user_id, status);

CREATE TABLE IF NOT EXISTS list_memos (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    list_name TEXT NOT NULL,
    memo_id TEXT NOT NULL DEFAULT '',
    memo_name TEXT NOT NULL DEFAULT '',
    synced_content TEXT NOT NULL DEFAULT '',
    synced_at INTEGER NOT NULL DEFAULT 0,
    sync_state TEXT NOT NULL DEFAULT 'pending',
    UNIQUE(user_id, list_name)
);

CREATE TABLE IF NOT EXISTS conflicts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    entity TEXT NOT NULL,
    entity_id INTEGER NOT NULL,
    field TEXT NOT NULL,
    local_value TEXT NOT NULL DEFAULT '',
    remote_value TEXT NOT NULL DEFAULT '',
    detected_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS imports (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    total INTEGER NOT NULL DEFAULT 0,
    done INTEGER NOT NULL DEFAULT 0,
    failed INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT 'pending',
    created_at INTEGER NOT NULL
);
-- Memos kept after their book was removed, so import does not bring them back.
CREATE TABLE IF NOT EXISTS ignored_memos (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    memo_name TEXT NOT NULL,
    PRIMARY KEY (user_id, memo_name)
);
