-- sub2api-z: 分组级禁止 Codex 子代理并发爆发开关（保号防打爆）
ALTER TABLE groups ADD COLUMN IF NOT EXISTS block_subagents BOOLEAN NOT NULL DEFAULT FALSE;
