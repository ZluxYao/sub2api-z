package builtinmonitor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// setGroupChannel (group mode) is the administrator choosing a channel for an
// account: its groups become that channel's group plus the groups the channel
// carries, in one update. Choosing the channel it is already in re-applies the
// set, which brings in groups added to the channel since. Accounts outside the
// three channels can be placed this way too.
func (s *Service) setGroupChannel(id int64, to string) (*StatusChange, error) {
	s.mu.Lock()
	c, d, host := s.config, s.dispatch, s.host
	cfg, rule := c.Dispatch, c.Naming
	a, found := s.currentAccountLocked(id)
	customHealthy := c.healthyGroupsFor(id)
	var err error
	switch {
	case cfg == nil || !cfg.Enabled:
		err = errors.New("自动调度未开启")
	case rule == nil || (rule.Channels[to] == 0 && !(to == channelNormal && len(customHealthy) > 0)):
		err = errors.New("请先在统一命名中绑定 0、1、2 三个通道")
	case !d.loaded || host == nil:
		err = errors.New("自动调度状态尚未读取，请稍后重试")
	case !found:
		err = errors.New("账号不在检测目录中")
	case d.moving[id] != "":
		err = errors.New("该账号正在自动换组，请稍后再试")
	}
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	serving := a.ScheduleEnabled != nil && *a.ScheduleEnabled
	from, _ := rule.channelCodeForAccount(a.GroupIDs, customHealthy) // empty: outside the channels
	if from == to && sameIDs(a.GroupIDs, rule.channelGroupsForAccount(a.GroupIDs, to, customHealthy)) {
		view := s.dispatchViewLocked(a, time.Now())
		s.mu.Unlock()
		return &StatusChange{Dispatch: view, Name: a.Name, Serving: serving, GroupIDs: a.GroupIDs}, nil
	}
	d.moving[id] = to // keeps the planner off this account meanwhile
	s.mu.Unlock()
	name, note, err := func() (string, string, error) {
		d.moveGate <- struct{}{}
		defer func() { <-d.moveGate }()
		ctx := context.Background()
		current, err := s.adminAccount(ctx, cfg.AdminKey, id)
		if err != nil {
			return "", "", err
		}
		if current.Status != "active" {
			return "", "", errors.New("账号在原版后台不是启用状态")
		}
		// Hold the directory gate so an in-flight refresh cannot republish old groups.
		s.refreshGate <- struct{}{}
		defer func() { <-s.refreshGate }()
		return s.applyGroupMove(ctx, cfg.AdminKey, rule, current, to, customHealthy)
	}()
	now := time.Now()
	s.mu.Lock()
	delete(d.moving, id)
	if err != nil {
		s.mu.Unlock()
		return nil, errors.New("换组失败：" + err.Error())
	}
	reason := "同步" + channelNames[to] + "通道的携带分组"
	if to == channelNormal && len(customHealthy) > 0 {
		reason = "同步账号绑定的健康分组"
	}
	if from != to {
		reason = "手动移入" + channelNames[to] + "通道"
		delete(d.demote, id)
		delete(d.promote, id)
		delete(d.retryAt, id)
		d.clearHits(id)
		delete(d.entries, id)
		if !d.manual[id] {
			// The administrator's decision starts the review or cooldown now.
			dr := d.rule(id, cfg)
			switch to {
			case channelReview:
				d.entries[id] = &dispatchEntry{Phase: "review", Channel: to, Since: now, NextCheck: now.Add(time.Duration(dr.ReviewMinutes) * time.Minute), Reason: reason + "，开始复查"}
			case channelDown:
				until := now.Add(time.Duration(dr.cooldownDays(1)) * 24 * time.Hour)
				d.entries[id] = &dispatchEntry{Phase: "cooldown", Channel: to, Since: now, Until: until, NextCheck: until, Reason: reason + "，开始冷却", Round: 1, CoolFrom: now}
			}
		}
		d.recent[id] = recentMove{to: to, at: now}
		d.dirty = true
	}
	a, _ = s.currentAccountLocked(id)
	groups := append([]int64{}, a.GroupIDs...)
	if to == channelNormal && len(customHealthy) > 0 && from != to {
		reason += fmt.Sprintf("（恢复绑定的 %d 个健康分组）", len(customHealthy))
	} else if carried := len(rule.Carry[to]); carried > 0 && from != to {
		reason += fmt.Sprintf("，带上 %d 个携带分组", carried)
	}
	s.recordLocked(id, "human", from, to, reason+note)
	s.mu.Unlock()
	entry := logEntry{Result{At: now.UTC(), Status: "moved", Message: reason + note,
		Answer: fmt.Sprintf("%s → %s\n名称：%s", channelLabel(from), channelNames[to], name)}, "手动换通道", "dispatch"}
	logErr := s.appendLog(context.Background(), host, id, entry)
	if err := s.dispatchSave(host); err != nil {
		return nil, errors.New("分组已更换，但保存调度状态失败，将自动重试")
	}
	s.saveDispatchEvents(host)
	go s.refresh(context.Background())
	s.mu.Lock()
	defer s.mu.Unlock()
	if logErr != nil {
		d.moveError = fmt.Sprintf("账号 #%d 已换组，但写入调度日志失败", id)
	}
	a, _ = s.currentAccountLocked(id)
	return &StatusChange{Dispatch: s.dispatchViewLocked(a, time.Now()), Changed: true, Name: name, Serving: serving, Note: strings.TrimPrefix(note, "；"), GroupIDs: groups}, nil
}

// channelLabel names a channel code, or says the account was in none.
func channelLabel(code string) string {
	if name := channelNames[code]; name != "" {
		return name
	}
	return "未归入通道"
}
