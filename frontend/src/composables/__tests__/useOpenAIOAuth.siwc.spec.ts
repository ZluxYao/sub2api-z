import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useOpenAIOAuth } from '../useOpenAIOAuth'

const generateAuthUrlMock = vi.fn()
const exchangeCodeMock = vi.fn()
const showErrorMock = vi.fn()

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key
  })
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: showErrorMock
  })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      generateAuthUrl: (...args: unknown[]) => generateAuthUrlMock(...args),
      exchangeCode: (...args: unknown[]) => exchangeCodeMock(...args)
    }
  }
}))

describe('useOpenAIOAuth SIWC flow', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('sends flow=siwc and optional account_id when generating SIWC auth URL', async () => {
    generateAuthUrlMock.mockResolvedValue({
      auth_url: 'https://auth.openai.com/api/accounts/authorize?client_id=dynamic_agent_client&state=siwc-st',
      session_id: 'sid-siwc-1'
    })

    const oauth = useOpenAIOAuth()
    const ok = await oauth.generateAuthUrl(12, undefined, 'siwc', 99)

    expect(ok).toBe(true)
    expect(generateAuthUrlMock).toHaveBeenCalledWith('/admin/openai/generate-auth-url', {
      proxy_id: 12,
      flow: 'siwc',
      account_id: 99
    })
    expect(oauth.sessionId.value).toBe('sid-siwc-1')
    expect(oauth.oauthState.value).toBe('siwc-st')
  })

  it('exchanges full SIWC callback URL with client_id and builds SIWC credentials', async () => {
    exchangeCodeMock.mockResolvedValue({
      access_token: 'siwc-at',
      refresh_token: 'siwc-rt',
      id_token: 'siwc-id',
      expires_at: 1800000000,
      client_id: 'oaiapp_issued_1',
      auth_mode: 'siwc',
      scope: 'openid profile email offline_access resource.invoke chatgpt.tokens.use.direct',
      device_id: '11111111-2222-4333-8444-555555555555',
      siwc_subject: 'sub-1',
      earliest_refresh_at: 1799999000,
      email: 'siwc@example.com'
    })

    const oauth = useOpenAIOAuth()
    const callbackUrl = 'http://127.0.0.1:1455/auth/callback?code=c1&state=s1&client_id=oaiapp_issued_1'
    const tokenInfo = await oauth.exchangeAuthCode(callbackUrl, 'sid-siwc-1', 's1', 12, 'oaiapp_issued_1')

    expect(tokenInfo).not.toBeNull()
    expect(exchangeCodeMock).toHaveBeenCalledWith('/admin/openai/exchange-code', {
      session_id: 'sid-siwc-1',
      code: callbackUrl,
      state: 's1',
      client_id: 'oaiapp_issued_1',
      proxy_id: 12
    })

    const creds = oauth.buildCredentials(tokenInfo!)
    expect(creds).toMatchObject({
      access_token: 'siwc-at',
      refresh_token: 'siwc-rt',
      client_id: 'oaiapp_issued_1',
      auth_mode: 'siwc',
      device_id: '11111111-2222-4333-8444-555555555555',
      siwc_subject: 'sub-1',
      earliest_refresh_at: '1799999000'
    })
  })
})
