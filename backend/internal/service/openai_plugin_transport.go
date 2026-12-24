package service

import "net/http"

func (s *OpenAIGatewayService) SetPluginManager(manager *PluginManager) {
	s.pluginManager = manager
}

// doOpenAIUpstream 只在 OpenAI OAuth 能力绑定已启用时把真实请求交给插件。
// 插件返回标准 http.Response，响应解析、错误映射、SSE 和计费仍由现有核心链处理。
// sub2api-z: 统一经由 doOpenAIUpstreamWith401Recovery 提供 OpenAI OAuth 请求内 401 单飞自愈。
func (s *OpenAIGatewayService) doOpenAIUpstream(request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	return s.doOpenAIUpstreamWith401Recovery(request, proxyURL, account)
}

func (s *OpenAIGatewayService) doOpenAIUpstreamOnce(request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	// sub2api-z: HTTP 发包前原子执行 OpenAI OAuth 严格 RPM 硬闸（若上层已预扣则消费预扣，不双扣）
	if err := s.TryAcquireOpenAIOAuthRPMForSend(request.Context(), account); err != nil {
		return nil, err
	}
	if s.pluginManager != nil && !account.IsOpenAISIWC() {
		response, handled, err := s.pluginManager.RoundTripOpenAIOAuth(request.Context(), request, proxyURL, account)
		if handled {
			return response, err
		}
	}
	// Compress only what goes over the wire, after every step that reads or
	// rewrites the body (including plugins) has run.
	if !account.IsOpenAISIWC() {
		if err := applyCodexRequestCompression(request, account); err != nil {
			return nil, err
		}
	}
	// sub2api-z: OpenAI Codex OAuth 请求经由 Codex CLI TLS/HTTP 线协议通道出站
	return s.doOpenAIHTTPTransport(request, proxyURL, account, account)
}

// doOpenAIAccountTestUpstream 让 OpenAI OAuth 账号测试与真实转发使用同一插件路径。
// API Key 和未命中插件的账号保持各自原有的 HTTPUpstream 行为。
func (s *AccountTestService) doOpenAIAccountTestUpstream(
	request *http.Request,
	proxyURL string,
	account *Account,
	useTLSFallback bool,
) (*http.Response, error) {
	if s.pluginManager != nil && !account.IsOpenAISIWC() {
		response, handled, err := s.pluginManager.RoundTripOpenAIOAuth(request.Context(), request, proxyURL, account)
		if handled {
			return response, err
		}
	}
	if useTLSFallback {
		return s.httpUpstream.DoWithTLS(
			request,
			proxyURL,
			account.ID,
			account.Concurrency,
			s.tlsFPProfileService.ResolveTLSProfile(account),
		)
	}
	return s.httpUpstream.Do(request, proxyURL, account.ID, account.Concurrency)
}
