-- One thread belongs to one recipient. Administrators share the other side.
CREATE TABLE IF NOT EXISTS user_message_threads (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title           VARCHAR(100) NOT NULL CHECK (char_length(title) > 0),
    last_message_id BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_user_message_threads_recent
    ON user_message_threads(last_message_id DESC);
CREATE INDEX IF NOT EXISTS idx_user_message_threads_user_recent
    ON user_message_threads(user_id, last_message_id DESC);

-- read_at belongs to the receiving side. Reading one page leaves gaps intact.
CREATE TABLE IF NOT EXISTS user_messages (
    id           BIGSERIAL PRIMARY KEY,
    thread_id    BIGINT NOT NULL REFERENCES user_message_threads(id) ON DELETE CASCADE,
    sender_id    BIGINT NOT NULL,
    from_admin   BOOLEAN NOT NULL,
    request_id   UUID NOT NULL,
    body         VARCHAR(4000) NOT NULL CHECK (char_length(body) > 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    read_at      TIMESTAMPTZ,
    UNIQUE (sender_id, request_id)
);

CREATE INDEX IF NOT EXISTS idx_user_messages_history ON user_messages(thread_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_user_messages_unread
    ON user_messages(from_admin, thread_id, id DESC) WHERE read_at IS NULL;
