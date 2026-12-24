package repository

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

// 会话限制缓存常量定义
//
// 设计说明：
// 使用 Redis 有序集合（Sorted Set）跟踪每个账号的活跃会话：
// - Key: session_limit:account:{accountID}
// - Member: sessionUUID（从 metadata.user_id 中提取）
// - Score: Unix 时间戳（会话最后活跃时间）
//
// 通过 ZREMRANGEBYSCORE 自动清理过期会话，无需手动管理 TTL
const (
	// 会话限制键前缀
	// 格式: session_limit:account:{accountID}
	sessionLimitKeyPrefix = "session_limit:account:"

	// 窗口费用缓存键前缀
	// 格式: window_cost:account:{accountID}
	windowCostKeyPrefix = "window_cost:account:"

	// 窗口费用缓存 TTL（30秒）
	windowCostCacheTTL = 30 * time.Second
)

var (
	// registerSessionScript 注册会话活动
	// 使用 Redis TIME 命令获取服务器时间，避免多实例时钟不同步
	// KEYS[1] = session_limit:account:{accountID}
	// ARGV[1] = maxSessions
	// ARGV[2] = idleTimeout（秒）
	// ARGV[3] = sessionUUID
	// 返回: 1 = 允许, 0 = 拒绝
	registerSessionScript = redis.NewScript(`
		-- Redis 3.2-4.x compat: opt into effects replication so redis.call('TIME')
		-- replicates correctly. No-op on Redis 5.0+ (effects replication is default).
		redis.replicate_commands()
		local key = KEYS[1]
		local maxSessions = tonumber(ARGV[1])
		local idleTimeout = tonumber(ARGV[2])
		local sessionUUID = ARGV[3]

		-- 使用 Redis 服务器时间，确保多实例时钟一致
		local timeResult = redis.call('TIME')
		local now = tonumber(timeResult[1])
		local expireBefore = now - idleTimeout

		-- 清理过期会话
		redis.call('ZREMRANGEBYSCORE', key, '-inf', expireBefore)

		-- 检查会话是否已存在（支持刷新时间戳）
		local exists = redis.call('ZSCORE', key, sessionUUID)
		if exists ~= false then
			-- 会话已存在，刷新时间戳
			redis.call('ZADD', key, now, sessionUUID)
			redis.call('EXPIRE', key, idleTimeout + 60)
			return 1
		end

		-- 检查是否达到会话数量上限
		local count = redis.call('ZCARD', key)
		if count < maxSessions then
			-- 未达上限，添加新会话
			redis.call('ZADD', key, now, sessionUUID)
			redis.call('EXPIRE', key, idleTimeout + 60)
			return 1
		end

		-- 达到上限，拒绝新会话
		return 0
	`)

	// refreshSessionScript 刷新会话时间戳
	// KEYS[1] = session_limit:account:{accountID}
	// ARGV[1] = idleTimeout（秒）
	// ARGV[2] = sessionUUID
	refreshSessionScript = redis.NewScript(`
		-- Redis 3.2-4.x compat: opt into effects replication so redis.call('TIME')
		-- replicates correctly. No-op on Redis 5.0+ (effects replication is default).
		redis.replicate_commands()
		local key = KEYS[1]
		local idleTimeout = tonumber(ARGV[1])
		local sessionUUID = ARGV[2]

		local timeResult = redis.call('TIME')
		local now = tonumber(timeResult[1])

		-- 检查会话是否存在
		local exists = redis.call('ZSCORE', key, sessionUUID)
		if exists ~= false then
			redis.call('ZADD', key, now, sessionUUID)
			redis.call('EXPIRE', key, idleTimeout + 60)
		end
		return 1
	`)

	// getActiveSessionCountScript 获取活跃会话数
	// KEYS[1] = session_limit:account:{accountID}
	// ARGV[1] = idleTimeout（秒）
	getActiveSessionCountScript = redis.NewScript(`
		-- Redis 3.2-4.x compat: opt into effects replication so redis.call('TIME')
		-- replicates correctly. No-op on Redis 5.0+ (effects replication is default).
		redis.replicate_commands()
		local key = KEYS[1]
		local idleTimeout = tonumber(ARGV[1])

		local timeResult = redis.call('TIME')
		local now = tonumber(timeResult[1])
		local expireBefore = now - idleTimeout

		-- 清理过期会话
		redis.call('ZREMRANGEBYSCORE', key, '-inf', expireBefore)

		return redis.call('ZCARD', key)
	`)

	// isSessionActiveScript 检查会话是否活跃
	// KEYS[1] = session_limit:account:{accountID}
	// ARGV[1] = idleTimeout（秒）
	// ARGV[2] = sessionUUID
	isSessionActiveScript = redis.NewScript(`
		-- Redis 3.2-4.x compat: opt into effects replication so redis.call('TIME')
		-- replicates correctly. No-op on Redis 5.0+ (effects replication is default).
		redis.replicate_commands()
		local key = KEYS[1]
		local idleTimeout = tonumber(ARGV[1])
		local sessionUUID = ARGV[2]

		local timeResult = redis.call('TIME')
		local now = tonumber(timeResult[1])
		local expireBefore = now - idleTimeout

		-- 获取会话的时间戳
		local score = redis.call('ZSCORE', key, sessionUUID)
		if score == false then
			return 0
		end

		-- 检查是否过期
		if tonumber(score) <= expireBefore then
			return 0
		end

		return 1
	`)

	// getActiveSessionStatusScript 一次返回活跃会话数以及指定 sessionUUID 是否活跃
	// KEYS[1] = session_limit:account:{accountID}
	// ARGV[1] = idleTimeout（秒）
	// ARGV[2] = sessionUUID（空串表示不查成员）
	// 返回: {count, isActive(0|1)}
	getActiveSessionStatusScript = redis.NewScript(`
		redis.replicate_commands()
		local key = KEYS[1]
		local idleTimeout = tonumber(ARGV[1])
		local sessionUUID = ARGV[2]

		local timeResult = redis.call('TIME')
		local now = tonumber(timeResult[1])
		local expireBefore = now - idleTimeout

		redis.call('ZREMRANGEBYSCORE', key, '-inf', expireBefore)
		local count = redis.call('ZCARD', key)
		local active = 0
		if sessionUUID ~= '' then
			if redis.call('ZSCORE', key, sessionUUID) ~= false then
				active = 1
			end
		end
		return {count, active}
	`)

	// touchSessionScript 原子登记或续期会话活动（不拒绝，用于软隔离溢出时保持计数准确）
	// KEYS[1] = session_limit:account:{accountID}
	// ARGV[1] = idleTimeout（秒）
	// ARGV[2] = sessionUUID
	// 返回: 1 = 本次新登记, 0 = 原已活跃仅续期
	touchSessionScript = redis.NewScript(`
		redis.replicate_commands()
		local key = KEYS[1]
		local idleTimeout = tonumber(ARGV[1])
		local sessionUUID = ARGV[2]

		local timeResult = redis.call('TIME')
		local now = tonumber(timeResult[1])
		local expireBefore = now - idleTimeout

		redis.call('ZREMRANGEBYSCORE', key, '-inf', expireBefore)
		local existed = redis.call('ZSCORE', key, sessionUUID) ~= false
		redis.call('ZADD', key, now, sessionUUID)
		redis.call('EXPIRE', key, idleTimeout + 60)
		if existed then
			return 0
		end
		return 1
	`)
)

type sessionLimitCache struct {
	rdb                *redis.Client
	defaultIdleTimeout time.Duration // 默认空闲超时（用于 GetActiveSessionCount）
}

// NewSessionLimitCache 创建会话限制缓存
// defaultIdleTimeoutMinutes: 默认空闲超时时间（分钟），用于无参数查询
func NewSessionLimitCache(rdb *redis.Client, defaultIdleTimeoutMinutes int) service.SessionLimitCache {
	if defaultIdleTimeoutMinutes <= 0 {
		defaultIdleTimeoutMinutes = 5 // 默认 5 分钟
	}

	// 预加载 Lua 脚本到 Redis，避免 Pipeline 中出现 NOSCRIPT 错误
	ctx := context.Background()
	scripts := []*redis.Script{
		registerSessionScript,
		refreshSessionScript,
		getActiveSessionCountScript,
		isSessionActiveScript,
		getActiveSessionStatusScript,
		touchSessionScript,
	}
	for _, script := range scripts {
		if err := script.Load(ctx, rdb).Err(); err != nil {
			log.Printf("[SessionLimitCache] Failed to preload Lua script: %v", err)
		}
	}

	return &sessionLimitCache{
		rdb:                rdb,
		defaultIdleTimeout: time.Duration(defaultIdleTimeoutMinutes) * time.Minute,
	}
}

// sessionLimitKey 生成会话限制的 Redis 键
func sessionLimitKey(accountID int64) string {
	return fmt.Sprintf("%s%d", sessionLimitKeyPrefix, accountID)
}

// windowCostKey 生成窗口费用缓存的 Redis 键
func windowCostKey(accountID int64) string {
	return fmt.Sprintf("%s%d", windowCostKeyPrefix, accountID)
}

// RegisterSession 注册会话活动
func (c *sessionLimitCache) RegisterSession(ctx context.Context, accountID int64, sessionUUID string, maxSessions int, idleTimeout time.Duration) (bool, error) {
	if sessionUUID == "" || maxSessions <= 0 {
		return true, nil // 无效参数，默认允许
	}

	key := sessionLimitKey(accountID)
	idleTimeoutSeconds := int(idleTimeout.Seconds())
	if idleTimeoutSeconds <= 0 {
		idleTimeoutSeconds = int(c.defaultIdleTimeout.Seconds())
	}

	result, err := registerSessionScript.Run(ctx, c.rdb, []string{key}, maxSessions, idleTimeoutSeconds, sessionUUID).Int()
	if err != nil {
		return true, err // 失败开放：缓存错误时允许请求通过
	}
	return result == 1, nil
}

// UnregisterSession 立即移除会话注册（不等待空闲超时）
// 请求最终失败时调用：上游从未服务该会话，继续占槽会卡住 max_sessions 受限的账号
func (c *sessionLimitCache) UnregisterSession(ctx context.Context, accountID int64, sessionUUID string) error {
	if sessionUUID == "" {
		return nil
	}
	return c.rdb.ZRem(ctx, sessionLimitKey(accountID), sessionUUID).Err()
}

// RefreshSession 刷新会话时间戳
func (c *sessionLimitCache) RefreshSession(ctx context.Context, accountID int64, sessionUUID string, idleTimeout time.Duration) error {
	if sessionUUID == "" {
		return nil
	}

	key := sessionLimitKey(accountID)
	idleTimeoutSeconds := int(idleTimeout.Seconds())
	if idleTimeoutSeconds <= 0 {
		idleTimeoutSeconds = int(c.defaultIdleTimeout.Seconds())
	}

	_, err := refreshSessionScript.Run(ctx, c.rdb, []string{key}, idleTimeoutSeconds, sessionUUID).Result()
	return err
}

// GetActiveSessionCount 获取活跃会话数
func (c *sessionLimitCache) GetActiveSessionCount(ctx context.Context, accountID int64) (int, error) {
	key := sessionLimitKey(accountID)
	idleTimeoutSeconds := int(c.defaultIdleTimeout.Seconds())

	result, err := getActiveSessionCountScript.Run(ctx, c.rdb, []string{key}, idleTimeoutSeconds).Int()
	if err != nil {
		return 0, err
	}
	return result, nil
}

func isRedisNoScriptErr(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "NOSCRIPT")
}

// GetActiveSessionCountBatch 批量获取多个账号的活跃会话数
func (c *sessionLimitCache) GetActiveSessionCountBatch(ctx context.Context, accountIDs []int64, idleTimeouts map[int64]time.Duration) (map[int64]int, error) {
	if len(accountIDs) == 0 {
		return make(map[int64]int), nil
	}

	runBatch := func() (map[int64]int, bool, error) {
		pipe := c.rdb.Pipeline()
		cmds := make(map[int64]*redis.Cmd, len(accountIDs))
		for _, accountID := range accountIDs {
			key := sessionLimitKey(accountID)
			idleTimeout := c.defaultIdleTimeout
			if idleTimeouts != nil {
				if t, ok := idleTimeouts[accountID]; ok && t > 0 {
					idleTimeout = t
				}
			}
			idleTimeoutSeconds := int(idleTimeout.Seconds())
			if idleTimeoutSeconds <= 0 {
				idleTimeoutSeconds = int(c.defaultIdleTimeout.Seconds())
			}
			cmds[accountID] = getActiveSessionCountScript.Run(ctx, pipe, []string{key}, idleTimeoutSeconds)
		}

		_, pipeErr := pipe.Exec(ctx)
		noScript := isRedisNoScriptErr(pipeErr)
		results := make(map[int64]int, len(accountIDs))
		for accountID, cmd := range cmds {
			if result, err := cmd.Int(); err == nil {
				results[accountID] = result
			} else if isRedisNoScriptErr(err) {
				noScript = true
			}
		}
		if len(results) == 0 && pipeErr != nil {
			return results, noScript, pipeErr
		}
		return results, noScript, nil
	}

	results, noScript, err := runBatch()
	if noScript {
		if loadErr := getActiveSessionCountScript.Load(ctx, c.rdb).Err(); loadErr == nil {
			results, _, err = runBatch()
		}
	}
	return results, err
}

// IsSessionActive 检查会话是否活跃
func (c *sessionLimitCache) IsSessionActive(ctx context.Context, accountID int64, sessionUUID string) (bool, error) {
	return c.IsSessionActiveWithTimeout(ctx, accountID, sessionUUID, c.defaultIdleTimeout)
}

// IsSessionActiveWithTimeout 按指定 idleTimeout 检查特定会话是否活跃。
// sub2api-z: 避免账号自定义空闲窗口与默认 5m 不一致导致的误判自锁。
func (c *sessionLimitCache) IsSessionActiveWithTimeout(ctx context.Context, accountID int64, sessionUUID string, idleTimeout time.Duration) (bool, error) {
	if sessionUUID == "" {
		return false, nil
	}

	key := sessionLimitKey(accountID)
	idleTimeoutSeconds := int(idleTimeout.Seconds())
	if idleTimeoutSeconds <= 0 {
		idleTimeoutSeconds = int(c.defaultIdleTimeout.Seconds())
	}

	result, err := isSessionActiveScript.Run(ctx, c.rdb, []string{key}, idleTimeoutSeconds, sessionUUID).Int()
	if err != nil {
		return false, err
	}
	return result == 1, nil
}

// GetActiveSessionStatusBatch 使用单次 Redis Pipeline 批量获取各账号活跃会话数及指定 sessionUUID 活跃状态。
// sub2api-z: 消除选号循环中按账号串行调用 IsSessionActive 的 N+1 Redis RTT；
// 遇 Redis 重启/SCRIPT FLUSH 返回 NOSCRIPT 时自动重载脚本重试一次。
func (c *sessionLimitCache) GetActiveSessionStatusBatch(
	ctx context.Context,
	accountIDs []int64,
	idleTimeouts map[int64]time.Duration,
	sessionUUID string,
) (map[int64]int, map[int64]bool, error) {
	if len(accountIDs) == 0 {
		return map[int64]int{}, map[int64]bool{}, nil
	}

	runBatch := func() (map[int64]int, map[int64]bool, bool, error) {
		pipe := c.rdb.Pipeline()
		cmds := make(map[int64]*redis.Cmd, len(accountIDs))
		for _, accountID := range accountIDs {
			key := sessionLimitKey(accountID)
			idleTimeout := c.defaultIdleTimeout
			if idleTimeouts != nil {
				if t, ok := idleTimeouts[accountID]; ok && t > 0 {
					idleTimeout = t
				}
			}
			idleTimeoutSeconds := int(idleTimeout.Seconds())
			if idleTimeoutSeconds <= 0 {
				idleTimeoutSeconds = int(c.defaultIdleTimeout.Seconds())
			}
			cmds[accountID] = getActiveSessionStatusScript.Run(ctx, pipe, []string{key}, idleTimeoutSeconds, sessionUUID)
		}

		_, pipeErr := pipe.Exec(ctx)
		noScript := isRedisNoScriptErr(pipeErr)
		counts := make(map[int64]int, len(accountIDs))
		active := make(map[int64]bool, len(accountIDs))
		for accountID, cmd := range cmds {
			if vals, err := cmd.Int64Slice(); err == nil && len(vals) >= 2 {
				counts[accountID] = int(vals[0])
				if vals[1] == 1 {
					active[accountID] = true
				}
			} else if isRedisNoScriptErr(err) {
				noScript = true
			}
		}
		if len(counts) == 0 && pipeErr != nil {
			return counts, active, noScript, pipeErr
		}
		return counts, active, noScript, nil
	}

	counts, active, noScript, err := runBatch()
	if noScript {
		if loadErr := getActiveSessionStatusScript.Load(ctx, c.rdb).Err(); loadErr == nil {
			counts, active, _, err = runBatch()
		}
	}
	return counts, active, err
}

// TouchSession 原子登记或续期会话活动，不因上限拒绝（供软隔离溢出时准确统计各号活跃会话数）。
func (c *sessionLimitCache) TouchSession(ctx context.Context, accountID int64, sessionUUID string, idleTimeout time.Duration) (bool, error) {
	if sessionUUID == "" {
		return false, nil
	}
	key := sessionLimitKey(accountID)
	idleTimeoutSeconds := int(idleTimeout.Seconds())
	if idleTimeoutSeconds <= 0 {
		idleTimeoutSeconds = int(c.defaultIdleTimeout.Seconds())
	}
	res, err := touchSessionScript.Run(ctx, c.rdb, []string{key}, idleTimeoutSeconds, sessionUUID).Int()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

// ========== 5h窗口费用缓存实现 ==========

// GetWindowCost 获取缓存的窗口费用
func (c *sessionLimitCache) GetWindowCost(ctx context.Context, accountID int64) (float64, bool, error) {
	key := windowCostKey(accountID)
	val, err := c.rdb.Get(ctx, key).Float64()
	if err == redis.Nil {
		return 0, false, nil // 缓存未命中
	}
	if err != nil {
		return 0, false, err
	}
	return val, true, nil
}

// SetWindowCost 设置窗口费用缓存
func (c *sessionLimitCache) SetWindowCost(ctx context.Context, accountID int64, cost float64) error {
	key := windowCostKey(accountID)
	return c.rdb.Set(ctx, key, cost, windowCostCacheTTL).Err()
}

// GetWindowCostBatch 批量获取窗口费用缓存
func (c *sessionLimitCache) GetWindowCostBatch(ctx context.Context, accountIDs []int64) (map[int64]float64, error) {
	if len(accountIDs) == 0 {
		return make(map[int64]float64), nil
	}

	// 构建批量查询的 keys
	keys := make([]string, len(accountIDs))
	for i, accountID := range accountIDs {
		keys[i] = windowCostKey(accountID)
	}

	// 使用 MGET 批量获取
	vals, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}

	results := make(map[int64]float64, len(accountIDs))
	for i, val := range vals {
		if val == nil {
			continue // 缓存未命中
		}
		// 尝试解析为 float64
		switch v := val.(type) {
		case string:
			if cost, err := strconv.ParseFloat(v, 64); err == nil {
				results[accountIDs[i]] = cost
			}
		case float64:
			results[accountIDs[i]] = v
		}
	}

	return results, nil
}
