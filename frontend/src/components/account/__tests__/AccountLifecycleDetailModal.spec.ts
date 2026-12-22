import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountLifecycleDetailModal from '../AccountLifecycleDetailModal.vue'
import zhLifecycle from '@/i18n/locales/zh/admin/accountLifecycle'
import { accountLifecycleAPI } from '@/api/admin/accountLifecycle'

const showSuccessMock = vi.fn()
const showErrorMock = vi.fn()

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock
  })
}))

vi.mock('vue-chartjs', () => ({
  Line: { template: '<div data-testid="trend-chart" />' }
}))

vi.mock('@/components/charts/ModelDistributionChart.vue', () => ({
  default: { template: '<div data-testid="model-chart" />' }
}))

vi.mock('@/components/charts/EndpointDistributionChart.vue', () => ({
  default: { template: '<div data-testid="endpoint-chart" />' }
}))

vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    props: ['show', 'title'],
    template: '<div v-if="show" data-testid="base-dialog"><slot /><slot name="footer" /></div>'
  }
}))

vi.mock('@/components/common/LoadingSpinner.vue', () => ({
  default: { template: '<div data-testid="spinner" />' }
}))

vi.mock('@/api/admin/accountLifecycle', () => ({
  accountLifecycleAPI: {
    getDetail: vi.fn(),
    updateProfile: vi.fn()
  }
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      common: { close: '关闭' },
      usage: { inboundEndpoint: '入站端点', upstreamEndpoint: '上游端点' },
      admin: { ...zhLifecycle }
    }
  }
})

function buildMockDetail(overrides: Record<string, any> = {}) {
  return {
    profile: {
      account_id: 101,
      account_name: '0-plus-demo@example.com',
      platform: 'openai',
      account_type: 'oauth',
      account_email: 'demo@example.com',
      plan_type: 'plus',
      lifecycle_stage: 'archived',
      live_status: 'error',
      live_schedulable: false,
      live_error_message: 'Access forbidden (403)',
      archive_reason: 'banned_403',
      archive_reason_auto: true,
      review_notes: '初始备注',
      registered_at: '2026-10-01T00:00:00Z',
      upgrade_status: 'Plus',
      source_batch: 'Batch-A',
      monthly_cost: 20,
      monthly_cost_currency: 'USD',
      created_at: '2026-11-01T00:00:00Z',
      first_used_at: '2026-11-01T01:00:00Z',
      last_used_at: '2026-11-15T00:00:00Z',
      expires_at: null,
      archived_at: '2026-11-16T00:00:00Z',
      survival_days: 15,
      snapshot_status: 'error',
      snapshot_error_message: 'Access forbidden (403)',
      snapshot_proxy_id: 5,
      snapshot_proxy_name: 'US-Proxy-1',
      snapshot_groups: [{ id: 1, name: 'codex-normal' }],
      external_meta: {}
    },
    range: 'all',
    start_date: '',
    end_date: '',
    summary: {
      success_requests: 90,
      error_total: 15,
      error_401: 1,
      error_403: 3,
      error_429: 5,
      error_503: 6,
      error_5xx: 0,
      error_other: 0,
      non_429_errors: 10,
      total_attempts: 105,
      effective_attempts: 100,
      effective_success_rate: 90,
      total_success_rate: 85.71,
      input_tokens: 100000,
      output_tokens: 50000,
      cache_creation_tokens: 50000,
      cache_read_tokens: 350000,
      total_tokens: 550000,
      cache_hit_rate: 70,
      standard_cost: 120,
      account_cost: 120,
      user_cost: 96,
      avg_duration_ms: 1400,
      avg_first_token_ms: 350,
      model_mismatch_count: 0,
      active_days: 10,
      daily_avg_standard_cost: 12,
      roi_multiple: 6
    },
    lifetime: {
      success_requests: 90,
      error_total: 15,
      error_401: 1,
      error_403: 3,
      error_429: 5,
      error_503: 6,
      error_5xx: 0,
      error_other: 0,
      non_429_errors: 10,
      total_attempts: 105,
      effective_attempts: 100,
      effective_success_rate: 90,
      total_success_rate: 85.71,
      input_tokens: 100000,
      output_tokens: 50000,
      cache_creation_tokens: 50000,
      cache_read_tokens: 350000,
      total_tokens: 550000,
      cache_hit_rate: 70,
      standard_cost: 120,
      account_cost: 120,
      user_cost: 96,
      avg_duration_ms: 1400,
      avg_first_token_ms: 350,
      model_mismatch_count: 0,
      active_days: 10,
      daily_avg_standard_cost: 12,
      roi_multiple: 6
    },
    daily_trend: [
      {
        date: '2026-11-10',
        label: '11/10',
        success_requests: 30,
        error_total: 2,
        error_401: 0,
        error_403: 1,
        error_429: 1,
        error_503: 0,
        error_5xx: 0,
        error_other: 0,
        effective_success_rate: 96.77,
        total_success_rate: 93.75,
        input_tokens: 30000,
        output_tokens: 10000,
        cache_creation_tokens: 10000,
        cache_read_tokens: 80000,
        total_tokens: 130000,
        standard_cost: 40,
        account_cost: 40,
        user_cost: 32,
        avg_duration_ms: 1200,
        avg_first_token_ms: 300
      }
    ],
    models: [],
    endpoints: [],
    upstream_endpoints: [],
    events: [
      {
        id: 1,
        account_id: 101,
        event_type: 'archived',
        severity: 'warning',
        source: 'admin',
        title: '账号归档删除',
        detail: '自动推断归档原因：banned_403',
        metadata: {},
        occurred_at: '2026-11-16T00:00:00Z'
      }
    ],
    events_total: 1,
    related_accounts: [
      {
        account_id: 88,
        account_name: 'old-demo@example.com',
        platform: 'openai',
        plan_type: 'plus',
        lifecycle_stage: 'archived',
        archive_reason: 'expired',
        created_at: '2026-09-01T00:00:00Z',
        archived_at: '2026-10-01T00:00:00Z',
        survival_days: 30,
        standard_cost: 80,
        total_tokens: 200000
      }
    ],
    last_synced_at: '2026-12-22T06:00:00Z',
    ...overrides
  }
}

describe('AccountLifecycleDetailModal', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(accountLifecycleAPI.getDetail).mockResolvedValue(buildMockDetail() as any)
    vi.mocked(accountLifecycleAPI.updateProfile).mockResolvedValue(buildMockDetail().profile as any)
  })

  it('renders archived dossier, metrics, snapshot groups, timeline, and related accounts', async () => {
    const wrapper = mount(AccountLifecycleDetailModal, {
      props: { show: true, accountId: 101 },
      global: { plugins: [i18n] }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('0-plus-demo@example.com')
    expect(wrapper.text()).toContain('codex-normal')
    expect(wrapper.text()).toContain('US-Proxy-1')
    expect(wrapper.text()).toContain('90.00%')
    expect(wrapper.text()).toContain('6.00x')
    expect(wrapper.text()).toContain('账号归档删除')
    expect(wrapper.text()).toContain('#88')
  })

  it('discards draft on cancel and preserves draft on save failure', async () => {
    const wrapper = mount(AccountLifecycleDetailModal, {
      props: { show: true, accountId: 101 },
      global: { plugins: [i18n] }
    })
    await flushPromises()

    const editBtn = wrapper.findAll('button').find((b) => b.text().includes('编辑复盘档案'))
    expect(editBtn).toBeTruthy()
    await editBtn!.trigger('click')

    const textarea = wrapper.find('textarea')
    await textarea.setValue('临时修改草稿')

    // Cancel discards draft
    const cancelBtn = wrapper.findAll('button').find((b) => b.text().trim() === '取消')
    await cancelBtn!.trigger('click')
    expect((wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('初始备注')

    // Re-open edit and fail save -> keeps draft and shows error
    await wrapper.findAll('button').find((b) => b.text().includes('编辑复盘档案'))!.trigger('click')
    await wrapper.find('textarea').setValue('保存失败仍保留')
    vi.mocked(accountLifecycleAPI.updateProfile).mockRejectedValueOnce(new Error('network error'))

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并完成'))
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('network error')
    expect((wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('保存失败仍保留')
  })

  it('switches to related account when clicked', async () => {
    const wrapper = mount(AccountLifecycleDetailModal, {
      props: { show: true, accountId: 101 },
      global: { plugins: [i18n] }
    })
    await flushPromises()

    const relBtn = wrapper.findAll('button').find((b) => b.text().includes('#88'))
    expect(relBtn).toBeTruthy()
    await relBtn!.trigger('click')
    await flushPromises()

    expect(accountLifecycleAPI.getDetail).toHaveBeenLastCalledWith(88, expect.objectContaining({ range: 'all' }))
  })

  it('renders plan upgrade journey (Free -> Plus -> Pro 200), normal/degraded full process, and saves edited plan history', async () => {
    const detailed = buildMockDetail({
      profile: {
        ...buildMockDetail().profile,
        lifecycle_stage: 'active',
        archived_at: null,
        plan_type: 'pro200',
        plan_history: [
          { plan: 'free', at: '2026-10-01T00:00:00Z', source: 'manual' },
          { plan: 'plus', at: '2026-10-10T00:00:00Z', source: 'auto' },
          { plan: 'pro200', at: '2026-11-01T00:00:00Z', source: 'auto' }
        ]
      },
      degradation: {
        monitor_status: 'normal',
        last_round_result: 'normal',
        last_probe_at: '2026-12-22T06:00:00Z',
        last_degraded_at: '2026-11-20T00:00:00Z',
        normal_streak_days: 32,
        degraded_events: 1,
        total_probe_runs: 30,
        degraded_probe_runs: 4,
        wobble_probe_runs: 1,
        probe_pass_rate: 86.7,
        region: 'US',
        stop_code: 0,
        total_normal_seconds: 10 * 86400,
        total_degraded_seconds: 2 * 86400,
        normal_time_ratio: 83.3,
        state_transitions: 2,
        timeline_segments: [
          { state: 'normal', start: '2026-11-01T00:00:00Z', end: '2026-11-05T00:00:00Z', last: '2026-11-05T00:00:00Z', rounds: 10 },
          { state: 'degraded', start: '2026-11-05T00:00:00Z', end: '2026-11-07T00:00:00Z', last: '2026-11-07T00:00:00Z', rounds: 4 },
          { state: 'normal', start: '2026-11-07T00:00:00Z', end: null, last: '2026-11-13T00:00:00Z', rounds: 16 }
        ],
        recent_runs: []
      }
    })
    vi.mocked(accountLifecycleAPI.getDetail).mockResolvedValueOnce(detailed as any)

    const wrapper = mount(AccountLifecycleDetailModal, {
      props: { show: true, accountId: 101 },
      global: { plugins: [i18n] }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Free')
    expect(wrapper.text()).toContain('Plus')
    expect(wrapper.text()).toContain('Pro 200')
    expect(wrapper.text()).toContain('83.30%')
    expect(wrapper.text()).toContain('2 次（共 3 段）')

    // Open inline plan history editor and save
    const editPlanBtn = wrapper.findAll('button').find((b) => b.text().includes('编辑套餐历程'))
    expect(editPlanBtn).toBeTruthy()
    await editPlanBtn!.trigger('click')

    const presetBtn = wrapper.findAll('button').find((b) => b.text().includes('Free → Plus → Pro 500'))
    expect(presetBtn).toBeTruthy()
    await presetBtn!.trigger('click')

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并完成'))
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(accountLifecycleAPI.updateProfile).toHaveBeenCalledWith(
      101,
      expect.objectContaining({
        plan_history: expect.arrayContaining([
          expect.objectContaining({ plan: 'free' }),
          expect.objectContaining({ plan: 'plus' }),
          expect.objectContaining({ plan: 'pro500' })
        ])
      })
    )
  })
})
