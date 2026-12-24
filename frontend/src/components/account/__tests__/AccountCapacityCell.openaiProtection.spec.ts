import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountCapacityCell from '../AccountCapacityCell.vue'
import zh from '@/i18n/locales/zh'
import type { Account } from '@/types'

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh
  }
})

function makeAccount(overrides: Partial<Account> = {}): Account {
  return {
    id: 1,
    name: 'pro-oauth-1',
    notes: null,
    platform: 'openai',
    type: 'oauth',
    credentials: {},
    extra: {},
    proxy_id: null,
    concurrency: 3,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    error_message: null,
    last_used_at: null,
    expires_at: null,
    auto_pause_on_expired: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    schedulable: true,
    rate_limited_at: null,
    rate_limit_reset_at: null,
    overload_until: null,
    temp_unschedulable_until: null,
    temp_unschedulable_reason: null,
    session_window_start: null,
    session_window_end: null,
    session_window_status: null,
    current_concurrency: 1,
    max_sessions: 2,
    session_idle_timeout_minutes: 5,
    active_sessions: 1,
    base_rpm: 35,
    current_rpm: 12,
    protection_plan_tier: 'pro',
    recommended_concurrency: 3,
    max_sessions_source: 'preset',
    base_rpm_source: 'preset',
    rpm_soft_limit: 28,
    ...overrides
  }
}

describe('AccountCapacityCell OpenAI OAuth protection visibility', () => {
  it('renders concurrency, active sessions, and strict RPM badges with preset markers for OpenAI OAuth', () => {
    const wrapper = mount(AccountCapacityCell, {
      props: { account: makeAccount() },
      global: { plugins: [i18n] }
    })

    const text = wrapper.text()
    expect(text).toContain('1/3')
    expect(text).toContain('1/2')
    expect(text).toContain('12/35')
    expect(text).toContain('[A]')
  })

  it('highlights concurrency exceeding recommended tier threshold and manual source', () => {
    const wrapper = mount(AccountCapacityCell, {
      props: {
        account: makeAccount({
          concurrency: 5,
          recommended_concurrency: 1,
          protection_plan_tier: 'plus',
          max_sessions: 1,
          base_rpm: 20,
          current_rpm: 18,
          rpm_soft_limit: 16,
          max_sessions_source: 'manual',
          base_rpm_source: 'manual'
        })
      },
      global: { plugins: [i18n] }
    })

    const text = wrapper.text()
    expect(text).toContain('1/5')
    expect(text).toContain('>1')
    expect(text).toContain('18/20')
    expect(text).toContain('[M]')
  })

  it('hides OpenAI protection badges and shows burst badge when explicitly disabled or burst bypass', () => {
    const wrapper = mount(AccountCapacityCell, {
      props: {
        account: makeAccount({
          concurrency: 50,
          recommended_concurrency: 2,
          protection_plan_tier: 'team',
          max_sessions: null,
          base_rpm: null,
          max_sessions_source: 'burst',
          base_rpm_source: 'burst'
        })
      },
      global: { plugins: [i18n] }
    })

    const text = wrapper.text()
    expect(text).toContain('1/50')
    expect(text).not.toContain('>2')
    expect(text).toContain('速刷·不限')
    expect(text).not.toContain('12/35')
    expect(text).not.toContain('[A]')
  })

  it('shows global-off badge and suppresses over-recommended warning when global protection is disabled', () => {
    const wrapper = mount(AccountCapacityCell, {
      props: {
        account: makeAccount({
          concurrency: 8,
          recommended_concurrency: 6,
          protection_plan_tier: 'pro500',
          protection_global_enabled: false,
          max_sessions: null,
          base_rpm: null,
          max_sessions_source: 'global_disabled',
          base_rpm_source: 'global_disabled'
        })
      },
      global: { plugins: [i18n] }
    })

    const text = wrapper.text()
    expect(text).toContain('1/8')
    expect(text).not.toContain('>6')
    expect(text).toContain('护栏·全局关')
    expect(text).not.toContain('速刷·不限')
    expect(text).toContain('1/∞')
    expect(text).toContain('12/∞')
  })

  it('renders live active sessions and RPM observation badges for API Key accounts without caps', () => {
    const wrapper = mount(AccountCapacityCell, {
      props: {
        account: makeAccount({
          type: 'apikey',
          concurrency: 20,
          current_concurrency: 3,
          max_sessions: null,
          base_rpm: null,
          active_sessions: 4,
          current_rpm: 19,
          protection_plan_tier: null,
          recommended_concurrency: null,
          max_sessions_source: null,
          base_rpm_source: null
        })
      },
      global: { plugins: [i18n] }
    })

    const text = wrapper.text()
    expect(text).toContain('3/20')
    expect(text).toContain('4/∞')
    expect(text).toContain('19/∞')
    expect(text).not.toContain('[A]')
    expect(text).not.toContain('速刷·不限')
  })
})
