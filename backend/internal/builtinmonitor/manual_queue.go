package builtinmonitor

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"
)

type manualBatch struct {
	config    Config
	tests     []TestCase
	mode      string
	adminAuth string
}
type manualSubmission struct {
	fingerprint string
	job         *ManualJob
}

func manualTestKey(mode string, test TestCase) string {
	if mode == "connection" {
		return fmt.Sprintf("connection:%x", sha256.Sum256([]byte(test.Model+"\x00"+test.Prompt)))
	}
	return "intelligence:" + test.ID
}

// All ownership changes and queue transitions are atomic under s.mu. Automatic
// work waits on the current owner without occupying a manual concurrency slot.
func (s *Service) acquireAccount(ctx context.Context, id int64) bool {
	for {
		s.mu.Lock()
		if ctx.Err() != nil {
			s.mu.Unlock()
			return false
		}
		occupied := s.accountOwners[id]
		if occupied == nil {
			s.accountOwners[id] = make(chan struct{})
			s.mu.Unlock()
			return true
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-occupied:
		}
	}
}
func (s *Service) releaseAccount(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseAccountLocked(id)
	s.pumpManualLocked()
}
func (s *Service) releaseAccountLocked(id int64) {
	if ch := s.accountOwners[id]; ch != nil {
		delete(s.accountOwners, id)
		close(ch)
	}
}
func (s *Service) manualViewLocked(job *ManualJob) *ManualJob {
	view := *job
	view.Results = append([]ManualResult{}, job.Results...)
	view.batches, view.cancel = nil, nil
	view.Added = 0
	view.QueuePosition = 0
	if job.Status == "queued" {
		for _, queued := range s.manualQueue {
			if queued.Status != "queued" {
				continue
			}
			view.QueuePosition++
			if queued == job {
				break
			}
		}
		view.WaitingForAccount = s.accountOwners[job.AccountID] != nil
	}
	return &view
}
func (s *Service) pumpManualLocked() {
	limit := s.config.ManualTest.MaxConcurrency
	if limit < 1 {
		limit = defaultManualConcurrency
	}
	for index := 0; index < len(s.manualQueue); {
		job := s.manualQueue[index]
		if job.Status != "queued" {
			s.manualQueue = append(s.manualQueue[:index], s.manualQueue[index+1:]...)
			continue
		}
		if s.manualRunning >= limit {
			return
		}
		// An account waiting for automatic work does not hold up other accounts.
		// Eligible accounts retain FIFO order; blocked accounts keep their position.
		if s.accountOwners[job.AccountID] != nil {
			index++
			continue
		}
		s.manualQueue = append(s.manualQueue[:index], s.manualQueue[index+1:]...)
		root := s.manualRoot
		if root == nil {
			root = context.Background()
		}
		ctx, cancel := context.WithCancel(root)
		job.cancel = cancel
		job.Status, job.StartedAt = "running", time.Now().UTC()
		s.manualRunning++
		s.accountOwners[job.AccountID] = make(chan struct{})
		go func() { defer s.guard("手动检测", nil); s.runManual(ctx, job) }()
	}
}
func (s *Service) cancelManualLocked(job *ManualJob) {
	switch job.Status {
	case "queued":
		job.Status = "cancelled"
		job.batches = nil
		job.FinishedAt = time.Now().UTC()
		job.Error = "测试已取消，等待中的题目已移除"
	case "running":
		job.Status = "cancelling"
		job.cancel()
	}
}
func (s *Service) runManual(ctx context.Context, job *ManualJob) {
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if ctx.Err() != nil {
			job.Status, job.Error = "cancelled", "测试已取消，未完成的结果不计入历史"
		} else if job.Status == "running" {
			job.Status, job.Error = "failed", "检测意外中断，请查看插件日志"
		}
		job.FinishedAt = time.Now().UTC()
		job.batches = nil
		job.cancel()
		job.cancel = nil
		s.manualRunning--
		s.releaseAccountLocked(job.AccountID)
		s.pumpManualLocked()
	}()
	for {
		s.mu.Lock()
		if ctx.Err() != nil || job.Status != "running" {
			s.mu.Unlock()
			return
		}
		if len(job.batches) == 0 {
			job.Status = "completed"
			s.mu.Unlock()
			return
		}
		batch := job.batches[0]
		s.mu.Unlock()
		batchCtx := ctx
		if batch.adminAuth != "" {
			batchCtx = withManualAdminAuth(ctx, batch.adminAuth)
		}
		s.runManualBatch(batchCtx, job, batch.config, Account{ID: job.AccountID}, batch.tests, batch.mode)
		s.mu.Lock()
		job.batches = job.batches[1:]
		more := len(job.batches) > 0
		s.mu.Unlock()
		if more {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

// Retain retry receipts and the most recent result per account without growing
// an unbounded request-ID cache. Active submissions are never evicted.
func (s *Service) pruneManualLocked() {
	if len(s.manualRequests) < 2048 {
		return
	}
	cutoff := time.Now().Add(-time.Hour)
	for id, receipt := range s.manualRequests {
		if !receipt.job.FinishedAt.IsZero() && (receipt.job.FinishedAt.Before(cutoff) || receipt.job != s.manualJobs[receipt.job.AccountID]) {
			delete(s.manualRequests, id)
		}
	}
}
