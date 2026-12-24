//go:build unit

package handler

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type stubWSConcurrencyCache struct {
	service.ConcurrencyCache
	mu           sync.Mutex
	accountSlots map[int64]int
	waitCounts   map[int64]int
}

func newStubWSConcurrencyCache() *stubWSConcurrencyCache {
	return &stubWSConcurrencyCache{
		accountSlots: make(map[int64]int),
		waitCounts:   make(map[int64]int),
	}
}

func (c *stubWSConcurrencyCache) AcquireAccountSlot(_ context.Context, accountID int64, maxConcurrency int, _ string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accountSlots[accountID] >= maxConcurrency {
		return false, nil
	}
	c.accountSlots[accountID]++
	return true, nil
}

func (c *stubWSConcurrencyCache) ReleaseAccountSlot(_ context.Context, accountID int64, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accountSlots[accountID] > 0 {
		c.accountSlots[accountID]--
	}
	return nil
}

func (c *stubWSConcurrencyCache) AcquireUserSlot(_ context.Context, _ int64, _ int, _ string) (bool, error) {
	return true, nil
}
func (c *stubWSConcurrencyCache) ReleaseUserSlot(_ context.Context, _ int64, _ string) error {
	return nil
}
func (c *stubWSConcurrencyCache) GetAccountConcurrency(_ context.Context, accountID int64) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.accountSlots[accountID], nil
}
func (c *stubWSConcurrencyCache) GetAccountConcurrencyBatch(_ context.Context, ids []int64) (map[int64]int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[int64]int, len(ids))
	for _, id := range ids {
		out[id] = c.accountSlots[id]
	}
	return out, nil
}
func (c *stubWSConcurrencyCache) GetAccountWaitingCount(_ context.Context, accountID int64) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waitCounts[accountID], nil
}
func (c *stubWSConcurrencyCache) GetAccountsLoadBatch(_ context.Context, _ []service.AccountWithConcurrency) (map[int64]*service.AccountLoadInfo, error) {
	return map[int64]*service.AccountLoadInfo{}, nil
}
func (c *stubWSConcurrencyCache) GetUserConcurrency(_ context.Context, _ int64) (int, error) {
	return 0, nil
}
func (c *stubWSConcurrencyCache) IncrementWaitCount(_ context.Context, _ int64, _ int) (bool, error) {
	return true, nil
}
func (c *stubWSConcurrencyCache) DecrementWaitCount(_ context.Context, _ int64) error { return nil }
func (c *stubWSConcurrencyCache) IncrementAccountWaitCount(_ context.Context, accountID int64, maxWait int) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waitCounts[accountID] >= maxWait {
		return false, nil
	}
	c.waitCounts[accountID]++
	return true, nil
}
func (c *stubWSConcurrencyCache) DecrementAccountWaitCount(_ context.Context, accountID int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waitCounts[accountID] > 0 {
		c.waitCounts[accountID]--
	}
	return nil
}
func (c *stubWSConcurrencyCache) CleanupExpiredAccountSlots(_ context.Context, _ int64) error {
	return nil
}
func (c *stubWSConcurrencyCache) CleanupStaleProcessSlots(_ context.Context, _ string) error {
	return nil
}
func (c *stubWSConcurrencyCache) AcquireAPIKeySlot(_ context.Context, _ int64, _ string) error {
	return nil
}
func (c *stubWSConcurrencyCache) ReleaseAPIKeySlot(_ context.Context, _ int64, _ string) error {
	return nil
}
func (c *stubWSConcurrencyCache) GetAPIKeyConcurrencyBatch(_ context.Context, _ []int64) (map[int64]int, error) {
	return map[int64]int{}, nil
}

func TestAcquireAccountSlotForWSWithWait_WaitsForReleaseAndTimesOut(t *testing.T) {
	cache := newStubWSConcurrencyCache()
	svc := service.NewConcurrencyService(cache)
	helper := NewConcurrencyHelper(svc, SSEPingFormatNone, 0)

	// Occupy the only slot on account 42
	firstRelease, acquired, err := helper.TryAcquireAccountSlot(context.Background(), 42, 1)
	require.NoError(t, err)
	require.True(t, acquired)

	// Release after 120ms: WS waiter should acquire cleanly instead of immediate 1013
	go func() {
		time.Sleep(120 * time.Millisecond)
		firstRelease()
	}()

	secondRelease, err := helper.AcquireAccountSlotForWSWithWait(context.Background(), 42, 1, 2, 2*time.Second)
	require.NoError(t, err)
	require.NotNil(t, secondRelease)

	// While still held, a third waiter with short timeout returns ConcurrencyError{IsTimeout: true}
	_, err = helper.AcquireAccountSlotForWSWithWait(context.Background(), 42, 1, 2, 200*time.Millisecond)
	var concErr *ConcurrencyError
	require.True(t, errors.As(err, &concErr))
	require.True(t, concErr.IsTimeout)

	secondRelease()
}
