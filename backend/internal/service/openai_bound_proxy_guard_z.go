package service

import (
	"context"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// sub2api-z: 绑定代理 OpenAI OAuth 账号全链路 Fail-Closed 保护。
// 当 OpenAI OAuth / SetupToken 账号绑定了代理（ProxyID != nil）时，若代理缺失、被禁用、
// 已过期或配置为回退直连，拒绝静默回退到宿主机 VPS IP 直连，避免多号瞬间撞同一机房 IP。

// blockedOpenAIBoundProxyURL 是故意畸形的非空代理地址，会被 proxyurl.Parse
// 在建立任何网络连接前直接拒绝（绝不使用空字符串，因为空字符串语义为直连）。
const blockedOpenAIBoundProxyURL = "http://[openai-bound-proxy-unavailable"

// ErrOpenAIBoundProxyUnavailable 表示绑定代理不可用且禁止回退直连。
var ErrOpenAIBoundProxyUnavailable = infraerrors.ServiceUnavailable(
	"OPENAI_BOUND_PROXY_UNAVAILABLE",
	"The required bound proxy is unavailable; direct fallback is disabled",
)

// IsValidBoundOpenAIProxy 检查绑定代理是否可用于 OpenAI OAuth 账号：
//   - 非空且具备合法主机名与端口；
//   - 未显式禁用（兼容仅填 Host/Port 的单测夹具：Status == "" 视作活跃）；
//   - 未过期；
//   - FallbackMode 未设为直接回退宿主机（FallbackModeDirect）。
func IsValidBoundOpenAIProxy(p *Proxy, now time.Time) bool {
	if p == nil {
		return false
	}
	if strings.TrimSpace(p.Host) == "" || p.Port < 1 || p.Port > 65535 {
		return false
	}
	if p.Status != "" && !p.IsActive() {
		return false
	}
	if p.IsExpired(now) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(p.FallbackMode), FallbackModeDirect) {
		return false
	}
	return true
}

// RequiresBoundOpenAIProxy 报告该账号是否需要绑定代理 Fail-Closed 保护。
func (a *Account) RequiresBoundOpenAIProxy() bool {
	return a != nil && a.IsOpenAIOAuthLike() && a.ProxyID != nil
}

// BoundOpenAIProxyURL 返回该账号用于上游 HTTP / WS 传输层的代理 URL。
// 对已绑定代理的 OpenAI OAuth 账号，若代理未加载或不可用，返回 blockedOpenAIBoundProxyURL，
// 由底层 proxyurl.Parse 强制拦截而不静默退回直连。
func (a *Account) BoundOpenAIProxyURL() string {
	if a == nil {
		return ""
	}
	if a.RequiresBoundOpenAIProxy() {
		if !IsValidBoundOpenAIProxy(a.Proxy, time.Now()) {
			return blockedOpenAIBoundProxyURL
		}
		return a.Proxy.URL()
	}
	if a.ProxyID != nil && a.Proxy != nil {
		return a.Proxy.URL()
	}
	return ""
}

// resolveOpenAIBoundProxyURL 为后台服务（OAuth 刷新、Quota 查询、内置监控探针）
// 解析账号代理 URL。对已绑定代理的 OpenAI OAuth 账号严格 Fail-Closed。
func resolveOpenAIBoundProxyURL(ctx context.Context, a *Account, repo ProxyRepository) (string, error) {
	if a == nil {
		return "", nil
	}
	if !a.RequiresBoundOpenAIProxy() {
		if a.ProxyID == nil {
			return "", nil
		}
		if a.Proxy != nil {
			return a.Proxy.URL(), nil
		}
		if repo != nil {
			if p, err := repo.GetByID(ctx, *a.ProxyID); err == nil && p != nil {
				return p.URL(), nil
			}
		}
		return "", nil
	}

	now := time.Now()
	if repo != nil {
		p, err := repo.GetByID(ctx, *a.ProxyID)
		if err == nil && p != nil {
			if IsValidBoundOpenAIProxy(p, now) {
				return p.URL(), nil
			}
			// 若主代理已失效但账号已被仓储层水合为有效的备用代理（BackupProxyID），仍允许走备用代理。
			if a.Proxy != nil && a.Proxy.ID != p.ID && IsValidBoundOpenAIProxy(a.Proxy, now) {
				return a.Proxy.URL(), nil
			}
			return "", ErrOpenAIBoundProxyUnavailable
		}
		// 仓储查询失败时，若内存已有已校验的有效代理快照（非主代理失效）也不盲目放行直连。
		if a.Proxy != nil && IsValidBoundOpenAIProxy(a.Proxy, now) {
			return a.Proxy.URL(), nil
		}
		return "", ErrOpenAIBoundProxyUnavailable
	}

	if IsValidBoundOpenAIProxy(a.Proxy, now) {
		return a.Proxy.URL(), nil
	}
	return "", ErrOpenAIBoundProxyUnavailable
}
