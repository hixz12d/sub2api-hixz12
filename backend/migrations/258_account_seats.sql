-- 固定分号：分组内每个用户长期使用固定的几个上游账号。
CREATE TABLE IF NOT EXISTS account_seat_groups (
    group_id   BIGINT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
    mode       VARCHAR(10) NOT NULL DEFAULT 'off' CHECK (mode IN ('off', 'preview', 'on')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 没有记录的账号为空闲。
CREATE TABLE IF NOT EXISTS account_seat_accounts (
    group_id        BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    account_id      BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    role            VARCHAR(10) NOT NULL DEFAULT '' CHECK (role IN ('', 'shared', 'dedicated')),
    locked          BOOLEAN NOT NULL DEFAULT FALSE,
    weekly_capacity DOUBLE PRECISION NOT NULL DEFAULT 0,
    dead_since      TIMESTAMPTZ,
    PRIMARY KEY (group_id, account_id)
);

CREATE TABLE IF NOT EXISTS account_seats (
    group_id   BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    position   INT NOT NULL DEFAULT 0,
    locked     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (group_id, user_id, account_id)
);

CREATE TABLE IF NOT EXISTS account_seat_events (
    id         BIGSERIAL PRIMARY KEY,
    group_id   BIGINT NOT NULL,
    user_id    BIGINT NOT NULL DEFAULT 0,
    account_id BIGINT NOT NULL DEFAULT 0,
    action     VARCHAR(20) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_seat_events_group_recent
    ON account_seat_events(group_id, id DESC);
