import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountMonitorView from '../AccountMonitorView.vue'
import zhMonitor from '@/i18n/locales/zh/admin/accountMonitor'
import { accountMonitorAPI } from '@/api/admin/accountMonitor'

const showSuccessMock = vi.fn()
const showErrorMock = vi.fn()

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock
  })
}))

vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<div data-testid="app-layout"><slot /></div>' }
}))

vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    props: ['show', 'title'],
    emits: ['close'],
    template:
      '<div v-if="show" data-testid="base-dialog"><h3>{{ title }}</h3><slot /><slot name="footer" /></div>'
  }
}))

vi.mock('@/components/common/LoadingSpinner.vue', () => ({
  default: { template: '<div data-testid="spinner" />' }
}))

vi.mock('@/components/icons/Icon.vue', () => ({
  default: { template: '<span />' }
}))

vi.mock('@/components/account/AccountMonitorSettingsModal.vue', () => ({
  default: {
    props: ['show'],
    template: '<div v-if="show" data-testid="settings-modal">settings</div>'
  }
}))

vi.mock('@/api/admin/accountMonitor', () => ({
  accountMonitorAPI: {
    getDashboard: vi.fn(),
    updateAccount: vi.fn(),
    batchHealthyGroups: vi.fn(),
    probeAccount: vi.fn(),
    batchProbe: vi.fn(),
    resumeAccount: vi.fn(),
    previewLegacyImport: vi.fn(),
    importFromLegacyPlugin: vi.fn()
  }
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      common: { close: '关闭', edit: '编辑', delete: '删除' },
      admin: { ...zhMonitor }
    }
  }
})

const mockDashboard = {
  config: {
    platform: 'openai',
    dispatch_mode: 'shadow',
    mild_degraded_group_id: 10,
    degraded_group_id: 20,
    default_policy_id: 1,
    status_policy_normal_id: null,
    status_policy_mild_id: null,
    status_policy_degraded_id: null,
    degrade_rounds: 2,
    recover_rounds: 1,
    mild_review_interval_minutes: 15,
    degraded_cooldown_hours: 24,
    streak_ignore_hours: 2,
    upgrade_days: 9,
    expiry_days: 7,
    obs_503_enabled: false,
    obs_503_window_minutes: 10,
    obs_503_threshold: 5,
    obs_503_count_retry: true,
    stop_codes: [401, 403],
    min_normal_reserve: 1,
    max_concurrent_probes: 3
  },
  summary: {
    total_accounts: 2,
    oauth_count: 1,
    apikey_count: 1,
    normal_count: 1,
    mild_degraded_count: 0,
    degraded_count: 0,
    unknown_count: 1,
    bound_healthy_count: 0,
    unbound_healthy_count: 1,
    stopped_count: 0,
    paid_total: 1,
    paid_normal: 1,
    paid_normal_rate: 100,
    region_stats: [
      {
        region: 'US',
        total: 1,
        normal: 1,
        mild: 0,
        degraded: 0,
        upgrade_ready: 1,
        normal_rate: 100,
        survival_rate: 100
      }
    ]
  },
  accounts: [
    {
      account_id: 101,
      account_name: 'pro-alpha@example.com',
      platform: 'openai',
      account_type: 'oauth',
      account_status: 'active',
      schedulable: true,
      plan_type: 'pro',
      proxy_name: 'US-1',
      expires_at: null,
      current_groups: [{ id: 1, name: '高速不降智', platform: 'openai' }],
      healthy_groups: [],
      healthy_groups_bound: false,
      effective_policy_id: 1,
      effective_policy_name: '默认策略',
      effective_policy_source: 'default',
      effective_model: 'gpt-5.4',
      streak_days: 10,
      upgrade_ready: true,
      expiring_soon: false,
      state: {
        account_id: 101,
        healthy_group_ids: [],
        policy_id: null,
        policy_disabled: false,
        auto_dispatch_enabled: true,
        monitor_status: 'normal',
        consecutive_fails: 0,
        consecutive_passes: 3,
        last_round_result: 'normal',
        last_probe_at: '2026-12-22T08:00:00Z',
        cooldown_until: null,
        normal_streak_start_at: '2026-12-12T08:00:00Z',
        last_degraded_at: null,
        stop_code: 0,
        stop_message: '',
        stopped_at: null,
        region: 'US',
        renewal_off: false
      },
      recent_runs: [
        {
          id: 501,
          account_id: 101,
          policy_id: 1,
          trigger_type: 'manual',
          model: 'gpt-5.4',
          round_result: 'normal',
          http_status: 200,
          duration_ms: 820,
          error_summary: '',
          question_results: [
            {
              question_id: 2,
              question_name: '糖果推理',
              role: 'judge',
              match_mode: 'number',
              expected_answer: '21',
              answer_text: '答案是 21 个糖果。',
              passed: true,
              http_status: 200,
              duration_ms: 820,
              response_preview: 'data: {"output_text":"21"}'
            }
          ],
          created_at: '2026-12-22T08:00:00Z'
        }
      ]
    },
    {
      account_id: 202,
      account_name: 'openai-api-key-1',
      platform: 'openai',
      account_type: 'apikey',
      account_status: 'active',
      schedulable: true,
      plan_type: '',
      proxy_name: 'JP-1',
      expires_at: null,
      current_groups: [{ id: 1, name: '高速不降智', platform: 'openai' }],
      healthy_groups: [],
      healthy_groups_bound: false,
      effective_policy_id: 1,
      effective_policy_name: '默认策略',
      effective_policy_source: 'default',
      effective_model: 'gpt-5.4',
      streak_days: 0,
      upgrade_ready: false,
      expiring_soon: false,
      state: {
        account_id: 202,
        healthy_group_ids: [],
        policy_id: null,
        policy_disabled: false,
        auto_dispatch_enabled: false,
        monitor_status: 'unknown',
        consecutive_fails: 0,
        consecutive_passes: 0,
        last_round_result: '',
        last_probe_at: null,
        cooldown_until: null,
        normal_streak_start_at: null,
        last_degraded_at: null,
        stop_code: 0,
        stop_message: '',
        stopped_at: null,
        region: '',
        renewal_off: false
      },
      recent_runs: []
    }
  ],
  questions: [],
  policies: [
    {
      id: 1,
      platform: 'openai',
      name: '默认策略',
      model: 'gpt-5.4',
      reasoning_effort: 'medium',
      timeout_seconds: 60,
      schedule_enabled: false,
      interval_minutes: 60,
      jitter_percent: 15,
      question_ids: [1, 2, 3],
      is_default: true
    }
  ],
  groups: [
    { id: 1, name: '高速不降智', platform: 'openai' },
    { id: 10, name: '微降智观察', platform: 'openai' },
    { id: 20, name: 'GPT-降智', platform: 'openai' }
  ],
  dispatch_logs: []
}

describe('AccountMonitorView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(accountMonitorAPI.getDashboard).mockResolvedValue(mockDashboard as any)
    vi.mocked(accountMonitorAPI.batchHealthyGroups).mockResolvedValue({ updated: 1, skipped: 0 })
    vi.mocked(accountMonitorAPI.probeAccount).mockResolvedValue(mockDashboard.accounts[0].recent_runs[0] as any)
    vi.mocked(accountMonitorAPI.previewLegacyImport).mockResolvedValue({
      plugin_found: true,
      plugin_key: 'local.account-monitor',
      plugin_version: '0.5.113',
      plugin_state: 'enabled',
      questions_count: 3,
      policies_count: 2,
      account_regions_count: 5,
      renewal_off_count: 1,
      account_policies_count: 2,
      dispatch_state_count: 4,
      stopped_accounts_count: 1,
      history_accounts_count: 6,
      estimated_runs_count: 42,
      timeline_accounts_count: 6,
      dispatch_events_count: 10,
      detected_healthy_group_ids: [1],
      detected_mild_group_id: 10,
      detected_degraded_group_id: 20,
      warnings: []
    })
    vi.mocked(accountMonitorAPI.importFromLegacyPlugin).mockResolvedValue({
      config_updated: true,
      questions_imported: 1,
      questions_matched: 2,
      policies_imported: 1,
      policies_matched: 1,
      account_states_imported: 5,
      healthy_groups_bound: 4,
      runs_imported: 42,
      runs_skipped: 0,
      dispatch_logs_imported: 10,
      dispatch_logs_skipped: 0,
      lifecycle_events_added: 3,
      warnings: []
    })
  })

  it('shows OAuth primary by default with unbound hint, supports 1-click current-as-healthy, probes, and inspects IQ bars', async () => {
    const wrapper = mount(AccountMonitorView, {
      global: { plugins: [i18n] }
    })
    await flushPromises()

    expect(accountMonitorAPI.getDashboard).toHaveBeenCalledWith('openai')
    // OAuth tab is active by default
    expect(wrapper.text()).toContain('pro-alpha@example.com')
    expect(wrapper.text()).toContain('未绑定（只检测，不自动调组）')
    expect(wrapper.text()).not.toContain('openai-api-key-1')

    // Select OAuth row and click "一键当前分组设为健康分组"
    const rowCheckbox = wrapper.findAll('tbody input[type="checkbox"]')[0]
    await rowCheckbox.trigger('change')
    await flushPromises()
    expect(wrapper.text()).toContain('已选 1 个账号')

    const currentAsHealthyBtn = wrapper.findAll('button').find((b) => b.text().trim() === '一键当前分组设为健康分组')
    expect(currentAsHealthyBtn).toBeTruthy()
    await currentAsHealthyBtn!.trigger('click')
    await flushPromises()
    expect(accountMonitorAPI.batchHealthyGroups).toHaveBeenCalledWith({
      account_ids: [101],
      mode: 'from_current'
    })

    // Trigger single probe
    const probeBtn = wrapper.findAll('button').find((b) => b.text().trim() === '立即检测')
    expect(probeBtn).toBeTruthy()
    await probeBtn!.trigger('click')
    await flushPromises()
    expect(accountMonitorAPI.probeAccount).toHaveBeenCalledWith(101)

    // Click IQ bar to inspect upstream response preview
    const barBtn = wrapper.find('button[title*="gpt-5.4"]')
    expect(barBtn.exists()).toBe(true)
    await barBtn.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('糖果推理')
    expect(wrapper.text()).toContain('答案是 21 个糖果。')
    expect(wrapper.text()).toContain('data: {"output_text":"21"}')
  })

  it('switches to API Key tab and shows monitor-only no-move indicator', async () => {
    const wrapper = mount(AccountMonitorView, {
      global: { plugins: [i18n] }
    })
    await flushPromises()

    const apiKeyTab = wrapper.findAll('button').find((b) => b.text().includes('API Key（仅测智商）'))
    expect(apiKeyTab).toBeTruthy()
    await apiKeyTab!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('openai-api-key-1')
    expect(wrapper.text()).toContain('API Key · 不挪组（仅监控智商）')
    expect(wrapper.text()).not.toContain('pro-alpha@example.com')
  })

  it('previews and imports legacy account-monitor plugin data', async () => {
    const wrapper = mount(AccountMonitorView, {
      global: { plugins: [i18n] }
    })
    await flushPromises()

    const importBtn = wrapper.findAll('button').find((b) => b.text().trim() === '从旧插件导入')
    expect(importBtn).toBeTruthy()
    await importBtn!.trigger('click')
    await flushPromises()

    expect(accountMonitorAPI.previewLegacyImport).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).toContain('0.5.113')
    expect(wrapper.text()).toContain('42')

    const startBtn = wrapper.findAll('button').find((b) => b.text().trim() === '开始导入')
    expect(startBtn).toBeTruthy()
    await startBtn!.trigger('click')
    await flushPromises()

    expect(accountMonitorAPI.importFromLegacyPlugin).toHaveBeenCalledWith(
      expect.objectContaining({
        import_config: true,
        import_account_states: true,
        import_history: true
      })
    )
    expect(showSuccessMock).toHaveBeenCalled()
  })
})
