import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountLifecycleView from '../AccountLifecycleView.vue'
import zhLifecycle from '@/i18n/locales/zh/admin/accountLifecycle'
import { accountLifecycleAPI } from '@/api/admin/accountLifecycle'

const showSuccessMock = vi.fn()
const showErrorMock = vi.fn()
const routeQueryMock = { account_id: '' as string | undefined }

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: routeQueryMock })
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock
  })
}))

vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<div data-testid="app-layout"><slot /></div>' }
}))

vi.mock('@/components/common/LoadingSpinner.vue', () => ({
  default: { template: '<div data-testid="spinner" />' }
}))

vi.mock('@/components/icons/Icon.vue', () => ({
  default: { template: '<span />' }
}))

vi.mock('@/components/account/AccountLifecycleDetailModal.vue', () => ({
  default: {
    props: ['show', 'accountId'],
    template: '<div v-if="show" data-testid="detail-modal">detail:{{ accountId }}</div>'
  }
}))

vi.mock('@/components/account/AccountLifecycleWeComModal.vue', () => ({
  default: {
    props: ['show'],
    template: '<div v-if="show" data-testid="wecom-modal" />'
  }
}))

vi.mock('@/components/account/AccountLifecyclePanoramaModal.vue', () => ({
  default: {
    props: ['show'],
    template: '<div v-if="show" data-testid="panorama-modal" />'
  }
}))

vi.mock('@/api/admin/accountLifecycle', () => ({
  accountLifecycleAPI: {
    list: vi.fn(),
    triggerSync: vi.fn(),
    exportMigrationBundle: vi.fn()
  }
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      common: { search: '搜索', close: '关闭' },
      admin: { ...zhLifecycle }
    }
  }
})

const mockListResp = {
  items: [
    {
      profile: {
        account_id: 21,
        account_name: 'plus-alpha@example.com',
        platform: 'openai',
        account_type: 'oauth',
        account_email: 'plus-alpha@example.com',
        plan_type: 'plus',
        lifecycle_stage: 'active',
        live_status: 'active',
        live_schedulable: true,
        live_error_message: '',
        archive_reason: '',
        archive_reason_auto: false,
        review_notes: '',
        registered_at: null,
        upgrade_status: '',
        source_batch: 'Batch-1',
        monthly_cost: 20,
        monthly_cost_currency: 'USD',
        created_at: '2026-12-01T00:00:00Z',
        first_used_at: '2026-12-01T01:00:00Z',
        last_used_at: '2026-12-22T00:00:00Z',
        expires_at: null,
        archived_at: null,
        survival_days: 21,
        snapshot_status: 'active',
        snapshot_error_message: '',
        snapshot_proxy_id: 1,
        snapshot_proxy_name: 'JP-1',
        snapshot_groups: [],
        external_meta: {}
      },
      metrics: {
        success_requests: 190,
        error_total: 15,
        error_401: 0,
        error_403: 1,
        error_429: 5,
        error_503: 9,
        error_5xx: 0,
        error_other: 0,
        non_429_errors: 10,
        total_attempts: 205,
        effective_attempts: 200,
        effective_success_rate: 95,
        total_success_rate: 92.68,
        input_tokens: 100000,
        output_tokens: 50000,
        cache_creation_tokens: 50000,
        cache_read_tokens: 450000,
        total_tokens: 650000,
        cache_hit_rate: 75,
        standard_cost: 88.5,
        account_cost: 88.5,
        user_cost: 70.8,
        avg_duration_ms: 1100,
        avg_first_token_ms: 280,
        model_mismatch_count: 0,
        active_days: 15,
        daily_avg_standard_cost: 5.9,
        roi_multiple: 4.43
      },
      degradation: {
        monitor_status: 'degraded',
        last_round_result: 'degraded',
        last_probe_at: '2026-12-22T05:00:00Z',
        last_degraded_at: '2026-12-22T05:00:00Z',
        normal_streak_days: 0,
        degraded_events: 2,
        total_probe_runs: 10,
        degraded_probe_runs: 3,
        wobble_probe_runs: 1,
        probe_pass_rate: 70,
        region: 'US',
        stop_code: 0
      }
    }
  ],
  total: 1,
  page: 1,
  page_size: 20,
  range: 'all',
  start_date: '',
  end_date: '',
  overview: {
    total_accounts: 1,
    active_accounts: 1,
    archived_accounts: 2,
    normal_monitor_accounts: 0,
    mild_degraded_accounts: 0,
    degraded_accounts: 1,
    avg_survival_days: 21,
    avg_standard_cost_per_account: 88.5,
    metrics: {
      success_requests: 190,
      error_total: 15,
      error_401: 0,
      error_403: 1,
      error_429: 5,
      error_503: 9,
      error_5xx: 0,
      error_other: 0,
      non_429_errors: 10,
      total_attempts: 205,
      effective_attempts: 200,
      effective_success_rate: 95,
      total_success_rate: 92.68,
      input_tokens: 100000,
      output_tokens: 50000,
      cache_creation_tokens: 50000,
      cache_read_tokens: 450000,
      total_tokens: 650000,
      cache_hit_rate: 75,
      standard_cost: 88.5,
      account_cost: 88.5,
      user_cost: 70.8,
      avg_duration_ms: 1100,
      avg_first_token_ms: 280,
      model_mismatch_count: 0,
      active_days: 15,
      daily_avg_standard_cost: 5.9,
      roi_multiple: null
    },
    archive_reason_counts: {
      banned_403: 2
    }
  },
  last_synced_at: '2026-12-22T06:00:00Z'
}

describe('AccountLifecycleView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    routeQueryMock.account_id = undefined
    vi.mocked(accountLifecycleAPI.list).mockResolvedValue(mockListResp as any)
    vi.mocked(accountLifecycleAPI.triggerSync).mockResolvedValue({
      full_backfill: false,
      synced_at: '2026-12-22T06:05:00Z',
      duration_ms: 42
    })
    vi.mocked(accountLifecycleAPI.exportMigrationBundle).mockResolvedValue({
      blob: new Blob(['{"format":"sentinel-migration-v1","version":1,"accounts":[]}'], { type: 'application/json' }),
      filename: 'sub2api-lifecycle-migration-all.json'
    })
  })

  it('loads active accounts, switches to historical tab, changes range, and opens detail modal', async () => {
    const wrapper = mount(AccountLifecycleView, {
      global: { plugins: [i18n] }
    })
    await flushPromises()

    expect(accountLifecycleAPI.list).toHaveBeenCalledWith(
      expect.objectContaining({ stage: 'paid_active', range: 'all', sort_by: 'account_name', sort_order: 'asc' })
    )
    expect(wrapper.text()).toContain('plus-alpha@example.com')
    expect(wrapper.text()).toContain('95.00%')
    expect(wrapper.text()).toContain('4.4x')
    expect(wrapper.text()).toContain('降智 3 次 · 通过率 70.00%')

    // Switch to all active accounts tab (currently in sub2api)
    const activeTab = wrapper.findAll('button').find((b) => b.text().includes('当前在用'))
    expect(activeTab).toBeTruthy()
    await activeTab!.trigger('click')
    await flushPromises()
    expect(accountLifecycleAPI.list).toHaveBeenLastCalledWith(expect.objectContaining({ stage: 'active' }))

    // Switch to historical accounts tab (deleted / lifecycle ended)
    const archivedTab = wrapper.findAll('button').find((b) => b.text().includes('历史已删'))
    expect(archivedTab).toBeTruthy()
    await archivedTab!.trigger('click')
    await flushPromises()
    expect(accountLifecycleAPI.list).toHaveBeenLastCalledWith(expect.objectContaining({ stage: 'archived' }))
    expect(wrapper.text()).toContain('生命周期已结束')

    // Open export modal and download migration bundle
    const origCreateObjectURL = URL.createObjectURL
    const origRevokeObjectURL = URL.revokeObjectURL
    URL.createObjectURL = vi.fn(() => 'blob:mock-export')
    URL.revokeObjectURL = vi.fn()
    const exportBtn = wrapper.findAll('button').find((b) => b.text().trim() === '导出迁移数据')
    expect(exportBtn).toBeTruthy()
    await exportBtn!.trigger('click')
    await flushPromises()
    const downloadBtn = wrapper.findAll('button').find((b) => b.text().trim() === '下载迁移 JSON')
    expect(downloadBtn).toBeTruthy()
    await downloadBtn!.trigger('click')
    await flushPromises()
    expect(accountLifecycleAPI.exportMigrationBundle).toHaveBeenCalledWith({
      scope: 'archived',
      platform: 'openai'
    })
    expect(showSuccessMock).toHaveBeenCalled()
    URL.createObjectURL = origCreateObjectURL
    URL.revokeObjectURL = origRevokeObjectURL

    // Switch to 30d range
    const range30d = wrapper.findAll('button').find((b) => b.text().trim() === '近 30 天')
    await range30d!.trigger('click')
    await flushPromises()
    expect(accountLifecycleAPI.list).toHaveBeenLastCalledWith(expect.objectContaining({ stage: 'archived', range: '30d' }))

    // Open detail modal
    const detailBtn = wrapper.findAll('button').find((b) => b.text().trim() === '生命周期档案')
    await detailBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="detail-modal"]').text()).toContain('detail:21')
  })

  it('auto-opens detail modal when account_id query param is provided', async () => {
    routeQueryMock.account_id = '21'
    const wrapper = mount(AccountLifecycleView, {
      global: { plugins: [i18n] }
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="detail-modal"]').text()).toContain('detail:21')
  })
})
