package builtinmonitor

import (
	"errors"
	"sort"
	"strconv"
)

// Includes enough room to migrate every valid legacy account/group suite.
const maxQuestions = (maxAccounts*2 + 1) * 8

func (c Config) questions(ids []string) []TestCase {
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	out := make([]TestCase, 0, len(ids))
	for _, t := range c.QuestionBank {
		if selected[t.ID] {
			out = append(out, t)
		}
	}
	return out
}
func (c Config) defaultTests() []TestCase {
	if c.QuestionBank != nil {
		return c.questions(c.DefaultQuestionIDs)
	}
	return c.Tests
}
func (c Config) groupTests(p GroupProfile) []TestCase {
	if c.QuestionBank != nil {
		tests := c.questions(p.QuestionIDs)
		if p.ScheduleOverride {
			for i := range tests {
				tests[i].ManualOnly = false
			}
		}
		return tests
	}
	return p.Tests
}
func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func validOwner(key string) bool {
	id, err := strconv.ParseInt(key, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == key
}

// normalizeBank consumes legacy embedded suites once. Deterministic ordering and
// IDs are mirrored in model.js because the host can return raw legacy JSON.
func (c *Config) normalizeBank() error {
	if c.QuestionBank != nil {
		if len(c.Tests) > 0 || len(c.AccountProfiles) > 0 {
			return errors.New("题库不能与旧版完整方案混用")
		}
		for _, p := range c.GroupProfiles {
			if len(p.Tests) > 0 {
				return errors.New("题库不能与旧版分组题目混用")
			}
		}
		return nil
	}
	if c.DefaultQuestionIDs != nil || c.AccountQuestions != nil {
		return errors.New("题目选择缺少题库")
	}
	if err := validateTests(c.Tests); err != nil {
		return err
	}
	if len(c.AccountProfiles) > maxAccounts || len(c.GroupProfiles) > maxAccounts {
		return errors.New("账号或分组方案超过 1000")
	}
	reserved := map[string]bool{}
	reserve := func(tests []TestCase) {
		for _, t := range tests {
			reserved[t.ID] = true
		}
	}
	reserve(c.Tests)
	for key, tests := range c.AccountProfiles {
		if !validOwner(key) {
			return errors.New("独立方案账号 ID 无效")
		}
		if err := validateTests(tests); err != nil {
			return err
		}
		reserve(tests)
	}
	for key, p := range c.GroupProfiles {
		if !validOwner(key) {
			return errors.New("方案分组 ID 无效")
		}
		if p.QuestionIDs != nil || p.ScheduleOverride {
			return errors.New("分组题目选择缺少题库")
		}
		if err := validateTests(p.Tests); err != nil {
			return err
		}
		reserve(p.Tests)
	}
	c.QuestionBank = []TestCase{}
	used := map[string]bool{}
	variants := map[TestCase]string{}
	next := 1
	add := func(tests []TestCase) []string {
		ids := make([]string, 0, len(tests))
		for _, t := range tests {
			key := t
			// Treat an omitted history ID and its explicit equivalent identically.
			if key.HistoryID == "" {
				key.HistoryID = key.ID
			}
			if id, ok := variants[key]; ok {
				ids = append(ids, id)
				continue
			}
			if used[t.ID] {
				t.HistoryID = key.HistoryID
				for {
					t.ID = "q_" + strconv.Itoa(next)
					next++
					if !reserved[t.ID] && !used[t.ID] {
						break
					}
				}
			}
			used[t.ID] = true
			variants[key] = t.ID
			c.QuestionBank = append(c.QuestionBank, t)
			ids = append(ids, t.ID)
		}
		return ids
	}
	c.DefaultQuestionIDs = add(c.Tests)
	for _, key := range sortedKeys(c.GroupProfiles) {
		p := c.GroupProfiles[key]
		p.QuestionIDs = add(p.Tests)
		p.Tests = nil
		c.GroupProfiles[key] = p
	}
	// omitempty drops empty maps on save. Keep the same representation on reload.
	if len(c.AccountProfiles) > 0 {
		c.AccountQuestions = map[string][]string{}
	}
	for _, key := range sortedKeys(c.AccountProfiles) {
		c.AccountQuestions[key] = add(c.AccountProfiles[key])
	}
	c.Tests = nil
	c.AccountProfiles = nil
	return nil
}

func (c Config) validateBank() error {
	if err := validateQuestionList(c.QuestionBank, maxQuestions); err != nil {
		return err
	}
	if c.Policies != nil {
		return nil
	}
	known := map[string]bool{}
	for _, t := range c.QuestionBank {
		known[t.ID] = true
	}
	validate := func(ids []string) error {
		if len(ids) < 1 || len(ids) > 8 {
			return errors.New("每个分组、账号或全局默认请勾选 1–8 道题目")
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if !known[id] || seen[id] {
				return errors.New("选择了不存在或重复的题目，请重新选择")
			}
			seen[id] = true
		}
		return nil
	}
	if err := validate(c.DefaultQuestionIDs); err != nil {
		return err
	}
	if len(c.AccountQuestions) > maxAccounts || len(c.GroupProfiles) > maxAccounts {
		return errors.New("账号或分组方案超过 1000")
	}
	for key, ids := range c.AccountQuestions {
		if !validOwner(key) {
			return errors.New("独立方案账号 ID 无效")
		}
		if err := validate(ids); err != nil {
			return err
		}
	}
	for key, p := range c.GroupProfiles {
		if !validOwner(key) {
			return errors.New("方案分组 ID 无效")
		}
		if p.Priority < 1 || p.Priority > 100000 {
			return errors.New("分组方案优先级须为 1–100000，数值小的优先")
		}
		if len(p.QuestionIDs) == 0 && p.ScheduleOverride {
			continue
		}
		if err := validate(p.QuestionIDs); err != nil {
			return err
		}
	}
	return nil
}
