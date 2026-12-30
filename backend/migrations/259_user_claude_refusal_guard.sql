-- 敏感限制：开启后，该用户触发一次上游 Claude 拒答就关闭其 Claude 分组使用权限，
-- 由管理员解开。默认关闭，现有用户不受影响。
ALTER TABLE users ADD COLUMN IF NOT EXISTS claude_refusal_guard BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN IF NOT EXISTS claude_locked_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS claude_lock_reason TEXT NOT NULL DEFAULT '';
