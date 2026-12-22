package builtinmonitor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Status mode: the plugin keeps the three channel codes (0 normal, 1 mild,
// 2 degraded) per account instead of reading them from the official groups.
// A change of status renames the account and turns its scheduling switch on or
// off; the groups, which here are the packages being sold, are never touched.
const (
	modeGroup  = "group"
	modeStatus = "status"
)

// statusMode: automatic dispatch is on and keeps statuses itself.
func (c Config) statusMode() bool {
	return c.Dispatch != nil && c.Dispatch.Enabled && c.Dispatch.Mode == modeStatus
}

// say picks the wording of a message: accounts move between channels in group
// mode and change status in status mode.
func (d *DispatchConfig) say(group, status string) string {
	if d != nil && d.Mode == modeStatus {
		return status
	}
	return group
}

// noun names what an account moves between in messages.
func (d *DispatchConfig) noun() string {
	if d.Mode == modeStatus {
		return "状态"
	}
	return "通道"
}

// serving: whether an account in this status takes business traffic.
func (r *DispatchRule) serving(code string) bool {
	return code == channelNormal || code == channelReview && r.ReviewServing
}

// channelLocked is the one place that answers "which channel is this account
// in": the naming channel among its groups, or its kept status.
func (s *Service) channelLocked(a Account) (string, bool) {
	if a.Supplier != nil || a.isAPIKey() {
		// Supplier channels and standalone API key accounts never join OAuth dispatch channels.
		return "", false
	}
	if s.config.statusMode() {
		code, ok := s.dispatch.status[a.ID]
		return code, ok
	}
	return s.config.Naming.channelCodeForAccount(a.GroupIDs, s.config.healthyGroupsFor(a.ID))
}

// stampChannelsLocked copies the kept statuses onto the account list, which
// policy lookups and the page read. It reports whether anything changed; the
// caller then re-syncs the timers.
func (s *Service) stampChannelsLocked() bool {
	active := s.config.statusMode() && s.dispatch.loaded
	changed := false
	for i := range s.accounts {
		code := ""
		if active {
			code = s.dispatch.status[s.accounts[i].ID]
		}
		if s.accounts[i].Channel != code {
			s.accounts[i].Channel, changed = code, true
		}
	}
	return changed
}

// adoptStatusLocked gives every visible account a status. A new account takes
// the channel of its running review or cooldown (kept when the mode changes),
// else the code its name carries under the naming rule — names double as a
// backup of the state — else normal.
func (s *Service) adoptStatusLocked(now time.Time) {
	d, rule := s.dispatch, s.config.Naming
	visible := map[int64]bool{}
	for _, a := range s.accounts {
		visible[a.ID] = true
		delete(d.statusGone, a.ID)
		if _, known := d.status[a.ID]; known {
			continue
		}
		code := channelNormal
		if e := d.entries[a.ID]; e != nil && channelNames[e.Channel] != "" {
			code = e.Channel
		} else if rule != nil {
			if !d.plansLoaded {
				continue // the name depends on the plan; wait until it is read
			}
			for _, candidate := range []string{channelReview, channelDown} {
				if name, err := rule.generate(candidate, d.plans[a.ID], d.emails[a.ID], a.Name); err == nil && name == a.Name {
					code = candidate
				}
			}
		}
		d.status[a.ID] = code
		d.dirty = true
	}
	// Accounts leave the directory while paused or in error; keep their status
	// as long as a cooldown entry would be kept.
	grace := time.Duration(s.config.Dispatch.maxCooldownDays()+1) * 24 * time.Hour
	for id := range d.status {
		if visible[id] {
			continue
		}
		if gone, ok := d.statusGone[id]; !ok {
			d.statusGone[id] = now
		} else if now.Sub(gone) > grace {
			delete(d.status, id)
			delete(d.statusGone, id)
			d.dirty = true
		}
	}
}

// applyStatus writes a status to the official account: the scheduling switch
// first, because that is what stops traffic, then the name. A failed rename
// does not undo the switch; it is reported in the returned note.
func (s *Service) applyStatus(ctx context.Context, key string, rule *NamingRule, current adminAccount, to string, serving bool) (name, note string, err error) {
	name = current.Name
	path := "/admin/accounts/" + strconv.FormatInt(current.ID, 10)
	if current.Schedulable == nil || *current.Schedulable != serving {
		var updated adminAccount
		err = s.adminCall(ctx, key, http.MethodPost, path+"/schedulable", map[string]any{"schedulable": serving}, &updated)
		if err == nil && (updated.Schedulable == nil || *updated.Schedulable != serving) {
			err = errors.New("原版后台未确认调度开关")
		}
		if err != nil {
			return name, "", err
		}
	}
	if rule == nil {
		return name, "", nil
	}
	want, nameErr := rule.generate(to, current.plan(), current.email(), current.Name)
	if nameErr != nil {
		return name, "；" + nameErr.Error(), nil
	}
	if want != current.Name {
		var updated adminAccount
		if renameErr := s.adminCall(ctx, key, http.MethodPut, path, map[string]any{"name": want}, &updated); renameErr != nil {
			return name, "；改名失败：" + renameErr.Error(), nil
		}
		name = updated.Name
	}
	return name, "", nil
}

// commitStatusLocked records a status that applyStatus has written.
func (s *Service) commitStatusLocked(id int64, to, name string, serving bool) {
	for i := range s.accounts {
		a := &s.accounts[i]
		if a.ID != id {
			continue
		}
		a.Name = clip(name, 120)
		a.ScheduleEnabled = &serving
		// Until the next directory read: the switch is the only thing that changed.
		if serving {
			a.Schedulable, a.manualPauseOnly = a.Schedulable || a.manualPauseOnly, false
		} else {
			a.Schedulable, a.manualPauseOnly = false, a.Schedulable || a.manualPauseOnly
		}
	}
	s.dispatch.status[id] = to
	s.dispatch.dirty = true
	s.stampChannelsLocked()
	s.syncAccountTimersLocked(time.Now())
}

func switchText(on bool) string {
	if on {
		return "开启"
	}
	return "关闭"
}

// StatusChange reports what an administrator's change of status did, so the
// page can say it plainly: the switch, the name, and anything left undone.
type StatusChange struct {
	Dispatch *DispatchView `json:"dispatch"`
	Changed  bool          `json:"changed"`
	Name     string        `json:"name,omitempty"`
	Serving  bool          `json:"serving"`
	Note     string        `json:"note,omitempty"`
	// GroupIDs (group mode): the account's groups after the move.
	GroupIDs []int64 `json:"group_ids,omitempty"`
}

// setDispatchStatus is the administrator's own change of status: what moving an
// account between the three groups is in group mode. It applies to manual
// accounts too; automatic ones continue from the new status.
func (s *Service) setDispatchStatus(id int64, to string) (*StatusChange, error) {
	if channelNames[to] == "" {
		return nil, errors.New("账号状态无效")
	}
	s.mu.Lock()
	c, d, host := s.config, s.dispatch, s.host
	cfg := c.Dispatch
	if !c.statusMode() {
		s.mu.Unlock()
		return s.setGroupChannel(id, to)
	}
	_, found := s.currentAccountLocked(id)
	from, known := d.status[id]
	var err error
	switch {
	case !d.loaded || host == nil:
		err = errors.New("自动调度状态尚未读取，请稍后重试")
	case !found:
		err = errors.New("账号不在检测目录中")
	case s.stops.held[id] != nil:
		err = errors.New("该账号已按状态码停调，请处理后先恢复调度")
	case !known:
		err = errors.New("账号状态尚未读取，请稍后重试")
	case d.moving[id] != "":
		err = errors.New("该账号正在自动改状态，请稍后再试")
	}
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if from == to {
		a, _ := s.currentAccountLocked(id)
		view := s.dispatchViewLocked(a, time.Now())
		s.mu.Unlock()
		return &StatusChange{Dispatch: view, Name: a.Name, Serving: a.ScheduleEnabled != nil && *a.ScheduleEnabled}, nil
	}
	d.moving[id] = from // keeps the planner off this account meanwhile
	dr := *d.rule(id, cfg)
	s.mu.Unlock()
	serving := dr.serving(to)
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
		// Hold the directory gate so an in-flight refresh cannot republish the old name.
		s.refreshGate <- struct{}{}
		defer func() { <-s.refreshGate }()
		if s.isStopped(id) {
			return "", "", errors.New("该账号已按状态码停调")
		}
		name, note, err := s.applyStatus(ctx, cfg.AdminKey, c.Naming, current, to, serving)
		if err == nil {
			s.mu.Lock()
			s.commitStatusLocked(id, to, name, serving)
			s.mu.Unlock()
		}
		return name, note, err
	}()
	now := time.Now()
	s.mu.Lock()
	delete(d.moving, id)
	if err != nil {
		s.mu.Unlock()
		return nil, errors.New("改状态失败：" + err.Error())
	}
	delete(d.demote, id)
	delete(d.promote, id)
	delete(d.retryAt, id)
	d.clearHits(id)
	delete(d.entries, id)
	reason := "手动改为" + channelNames[to]
	if !d.manual[id] {
		// The administrator's decision starts the review or cooldown now.
		switch to {
		case channelReview:
			d.entries[id] = &dispatchEntry{Phase: "review", Channel: to, Since: now, NextCheck: now.Add(time.Duration(dr.ReviewMinutes) * time.Minute), Reason: reason + "，开始复查"}
		case channelDown:
			until := now.Add(time.Duration(dr.cooldownDays(1)) * 24 * time.Hour)
			d.entries[id] = &dispatchEntry{Phase: "cooldown", Channel: to, Since: now, Until: until, NextCheck: until, Reason: reason + "，开始冷却", Round: 1, CoolFrom: now}
		}
	}
	d.dirty = true
	s.recordLocked(id, "human", from, to, reason+"，调度开关"+switchText(serving)+note)
	s.mu.Unlock()
	entry := logEntry{Result{At: now.UTC(), Status: "moved", Message: reason + note,
		Answer: fmt.Sprintf("%s → %s\n名称：%s\n调度开关：%s", channelNames[from], channelNames[to], name, switchText(serving))}, "手动改状态", "dispatch"}
	logErr := s.appendLog(context.Background(), host, id, entry)
	if err := s.dispatchSave(host); err != nil {
		return nil, errors.New("状态已修改，但保存失败，将自动重试")
	}
	s.saveDispatchEvents(host)
	go s.refresh(context.Background())
	s.mu.Lock()
	defer s.mu.Unlock()
	if logErr != nil {
		d.moveError = fmt.Sprintf("账号 #%d 已改状态，但写入调度日志失败", id)
	}
	a, _ := s.currentAccountLocked(id)
	return &StatusChange{Dispatch: s.dispatchViewLocked(a, time.Now()), Changed: true, Name: name, Serving: serving, Note: strings.TrimPrefix(note, "；")}, nil
}
