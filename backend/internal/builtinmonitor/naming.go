package builtinmonitor

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type NamingRule struct {
	Channels map[string]int64 `json:"channels,omitempty"`
	// Carry (v0.5.81): the groups that come with a channel. An account in a
	// channel is in the channel's own group and in these; moving it to another
	// channel swaps the whole set.
	Carry  map[string][]int64    `json:"carry,omitempty"`
	Format string                `json:"format"`
	Tiers  map[string]NamingTier `json:"tiers"`
}
type NamingTier struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

var namingToken = regexp.MustCompile(`\{(通道码|状态码|档位码|套餐|邮箱)\}`)
var tierCode = regexp.MustCompile(`^[0-9]{1,4}$`)

// namingTierKeys lists the plans a naming rule maps, in display order.
var namingTierKeys = []string{"pro500", "pro200", "pro100", "plus", "team", "go", "free"}

// addGoTier upgrades rules saved before v0.5.38 (six plans, no Go). Go takes
// code 5 when free, otherwise the smallest unused code, so names stay unique.
func (r *NamingRule) addGoTier() {
	if r == nil || r.Tiers == nil {
		return
	}
	if _, ok := r.Tiers["go"]; ok {
		return
	}
	used := map[string]bool{}
	for _, t := range r.Tiers {
		used[t.Code] = true
	}
	code := "5"
	for n := 0; used[code] && n < 10000; n++ {
		code = strconv.Itoa(n)
	}
	r.Tiers["go"] = NamingTier{Code: code, Label: "go"}
}

const maxCarryGroups = 200

// channelGroups is the group list of an account placed in channel to: the
// channel's own group and the groups it carries replace every group that
// belongs to any channel; groups outside the rule stay as they are.
func (r *NamingRule) channelGroups(current []int64, to string) []int64 {
	return r.channelGroupsForAccount(current, to, nil)
}

// channelGroupsForAccount computes target groups for an account moving to channel `to`.
// When customHealthy is non-empty:
//   - Moving to normal ("0") restores customHealthy instead of default channels["0"] + carry["0"].
//   - Moving to mild ("1") or degraded ("2") removes customHealthy along with default channel/carry groups.
//   - Any unrelated group outside owned channel/carry/customHealthy sets is preserved untouched.
func (r *NamingRule) channelGroupsForAccount(current []int64, to string, customHealthy []int64) []int64 {
	owned := map[int64]bool{}
	if r != nil {
		for _, id := range r.Channels {
			owned[id] = true
		}
		for _, ids := range r.Carry {
			for _, id := range ids {
				owned[id] = true
			}
		}
	}
	for _, id := range customHealthy {
		if id > 0 {
			owned[id] = true
		}
	}
	out, seen := []int64{}, map[int64]bool{}
	add := func(id int64) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if to == channelNormal && len(customHealthy) > 0 {
		for _, id := range customHealthy {
			add(id)
		}
	} else if r != nil {
		add(r.Channels[to])
		for _, id := range r.Carry[to] {
			add(id)
		}
	}
	for _, id := range current {
		if !owned[id] {
			add(id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (r NamingRule) validate() error {
	groups := map[int64]bool{}
	for code, id := range r.Channels {
		if (code != "0" && code != "1" && code != "2") || id <= 0 || id > 1<<53-1 || groups[id] {
			return errors.New("通道码只能为 0、1、2，每个通道只能绑定一次")
		}
		groups[id] = true
	}
	for code, ids := range r.Carry {
		if code != "0" && code != "1" && code != "2" || len(ids) > maxCarryGroups {
			return fmt.Errorf("携带分组只能配在 0、1、2 三个通道下，每个通道最多 %d 个", maxCarryGroups)
		}
		seen := map[int64]bool{}
		for _, id := range ids {
			if id <= 0 || id > 1<<53-1 || seen[id] {
				return errors.New("携带分组无效或重复")
			}
			if groups[id] {
				return errors.New("通道的主分组不能同时作为携带分组")
			}
			seen[id] = true
		}
	}
	f := r.Format
	if utf8.RuneCountInString(f) > 100 || strings.ContainsAny(namingToken.ReplaceAllString(f, ""), "{}\r\n\t") || !strings.HasSuffix(f, "{邮箱}") || strings.Count(f, "{邮箱}") != 1 || (!strings.Contains(f, "{状态码}") && !strings.Contains(f, "{通道码}")) || !(strings.Contains(f, "{档位码}") || strings.Contains(f, "{套餐}")) {
		return errors.New("名称格式须包含通道码、档位码或套餐，并以唯一的邮箱结尾")
	}
	if len(r.Tiers) != len(namingTierKeys) {
		return errors.New("请填写七种套餐映射")
	}
	seen := map[string]bool{}
	for _, k := range namingTierKeys {
		t := r.Tiers[k]
		if !tierCode.MatchString(t.Code) || seen[t.Code] || strings.TrimSpace(t.Label) == "" || utf8.RuneCountInString(t.Label) > 30 || strings.ContainsAny(t.Label, "{}\r\n\t") {
			return errors.New("档位码须为互不重复的 1–4 位数字，套餐名称须为 1–30 个字符")
		}
		seen[t.Code] = true
	}
	return nil
}
