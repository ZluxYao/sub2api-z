import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import zhCommon from '@/i18n/locales/zh/common'
import zhAdmin from '@/i18n/locales/zh/admin'
import CredentialPoolView from '../CredentialPoolView.vue'
import { adminAPI } from '@/api/admin'

vi.mock('@/api/admin', () => ({
  adminAPI: {
    credentialPool: {
      getOverview: vi.fn(),
      updateSettings: vi.fn(),
      resumeAutoReplenish: vi.fn(),
      runCycle: vi.fn(),
      ensureWorker: vi.fn(),
      listItems: vi.fn(),
      batchImport: vi.fn(),
      bindStandbyAccounts: vi.fn(),
      updateItem: vi.fn(),
      deleteItem: vi.fn(),
      promoteItem: vi.fn(),
      kickItem: vi.fn(),
      listJobs: vi.fn(),
      listEvents: vi.fn()
    },
    groups: {
      getAll: vi.fn()
    },
    proxies: {
      getAll: vi.fn()
    },
    accounts: {
      list: vi.fn()
    }
  }
}))

const mockOverview = {
  settings: {
    enabled: true,
    target_group_ids: [10],
    min_online_count: 5,
    kick_on_dead: true,
    kick_on_degraded: true,
    kick_on_quota_exhausted: false,
    kick_action: 'pause' as const,
    kick_target_group_id: 0,
    verify_before_online: true,
    login_engine: 'local_worker' as const,
    session_studio_url: '',
    has_session_studio_headers: false,
    proxy_mode: 'auto_pool' as const,
    fixed_proxy_id: 0,
    require_proxy: true,
    max_replenish_per_hour: 10,
    max_consecutive_failures: 5,
    default_concurrency: 5,
    default_priority: 50,
    check_interval_seconds: 60,
    worker_concurrency: 2,
    consecutive_failures: 5,
    auto_paused_reason: 'consecutive_failures reached 5'
  },
  vault: { ready: true, source: 'file' },
  runtime: { mode: 'managed', state: 'idle', version: 'v0.2.32-z.30' },
  worker_online: false,
  online_healthy_count: 3,
  online_dead_count: 1,
  online_degraded_count: 1,
  online_total_in_targets: 5,
  in_flight_count: 0,
  candidate_count: 2,
  candidate_2fa_count: 1,
  candidate_oauth_count: 1,
  active_item_count: 1,
  failed_item_count: 0,
  kicked_item_count: 0,
  replenished_last_hour: 1,
  replenished_today: 2,
  kicked_today: 1
}

const mockItems = [
  {
    id: 1,
    email: 'team01@example.test',
    label: 'batch-a',
    plan_hint: 'team',
    source_kind: 'password_2fa' as const,
    has_password: true,
    has_totp: true,
    bound_account_id: 0,
    proxy_id: 0,
    status: 'candidate' as const,
    sort_order: 10,
    fail_count: 0,
    last_error: '',
    kicked_reason: '',
    created_at: '2026-12-30T01:00:00Z',
    updated_at: '2026-12-30T01:00:00Z'
  },
  {
    id: 2,
    email: 'team02@example.test',
    label: 'batch-a',
    plan_hint: 'team',
    source_kind: 'oauth_account' as const,
    has_password: false,
    has_totp: false,
    bound_account_id: 88,
    proxy_id: 0,
    status: 'active' as const,
    sort_order: 20,
    fail_count: 0,
    last_error: '',
    kicked_reason: '',
    created_at: '2026-12-30T01:00:00Z',
    updated_at: '2026-12-30T01:05:00Z',
    account_name: 'Team-88',
    account_status: 'active',
    monitor_status: 'normal'
  }
]

const mockEvents = [
  {
    id: 11,
    event_type: 'auto_kick',
    item_id: 0,
    account_id: 77,
    summary: '账号 #77 降智已移出目标组',
    created_at: '2026-12-30T01:10:00Z'
  }
]

const mockJobs = [
  {
    id: 21,
    item_id: 1,
    item_email: 'team01@example.test',
    trigger_type: 'auto_replenish',
    engine: 'local_worker',
    status: 'queued',
    stage: 'waiting_worker',
    worker_id: '',
    proxy_id: 0,
    error_code: '',
    error_message: '',
    created_at: '2026-12-30T01:12:00Z',
    updated_at: '2026-12-30T01:12:00Z'
  }
]

function mountView() {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh',
    messages: {
      zh: {
        ...zhCommon,
        admin: zhAdmin
      }
    }
  })

  return mount(CredentialPoolView, {
    global: {
      plugins: [createPinia(), i18n],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        BaseDialog: {
          props: ['show', 'title', 'width'],
          emits: ['close'],
          template:
            '<div v-if="show" class="mock-dialog"><h3>{{ title }}</h3><slot /><div class="dialog-footer"><slot name="footer" /></div></div>'
        },
        Icon: { template: '<span class="mock-icon" />' }
      }
    }
  })
}

describe('CredentialPoolView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()

    vi.mocked(adminAPI.credentialPool.getOverview).mockResolvedValue(mockOverview)
    vi.mocked(adminAPI.credentialPool.listItems).mockResolvedValue({ items: mockItems })
    vi.mocked(adminAPI.credentialPool.listEvents).mockResolvedValue({ items: mockEvents })
    vi.mocked(adminAPI.credentialPool.listJobs).mockResolvedValue({ items: mockJobs })
    vi.mocked(adminAPI.credentialPool.resumeAutoReplenish).mockResolvedValue({
      ...mockOverview.settings,
      auto_paused_reason: ''
    })
    vi.mocked(adminAPI.credentialPool.batchImport).mockResolvedValue({
      imported: 2,
      updated: 0,
      skipped: 0,
      queued: 1
    })
    vi.mocked(adminAPI.credentialPool.updateSettings).mockResolvedValue(mockOverview.settings)
    vi.mocked(adminAPI.credentialPool.promoteItem).mockResolvedValue(mockItems[0])
    vi.mocked(adminAPI.credentialPool.kickItem).mockResolvedValue({
      online_healthy_before: 3,
      kicked_count: 1,
      promoted_count: 1,
      queued_login_count: 0,
      auto_paused: false
    })
    vi.mocked(adminAPI.groups.getAll).mockResolvedValue([
      { id: 10, name: 'OpenAI Team 正常组', platform: 'openai' } as any
    ])
    vi.mocked(adminAPI.proxies.getAll).mockResolvedValue([
      { id: 3, name: 'US-Res-1', host: '127.0.0.1', port: 1080 } as any
    ])
    vi.mocked(adminAPI.accounts.list).mockResolvedValue({
      items: [{ id: 99, name: 'Standby-99', status: 'active' } as any],
      total: 1,
      page: 1,
      page_size: 200,
      pages: 1
    })
  })

  it('renders KPI overview, auto-pause banner, and candidate list', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.text()).toContain('自动补位已开启')
    expect(wrapper.text()).toContain('目标池在线正常')
    expect(wrapper.text()).toContain('自动补位已触发安全暂停')
    expect(wrapper.text()).toContain('consecutive_failures reached 5')
    expect(wrapper.text()).toContain('team01@example.test')
    expect(wrapper.text()).toContain('team02@example.test')
    expect(wrapper.text()).toContain('#88')
  })

  it('resumes auto-replenish when clicking resume button', async () => {
    const wrapper = mountView()
    await flushPromises()

    const resumeBtn = wrapper.findAll('button').find((b) => b.text().includes('恢复自动补位'))
    expect(resumeBtn).toBeDefined()
    await resumeBtn!.trigger('click')
    await flushPromises()

    expect(adminAPI.credentialPool.resumeAutoReplenish).toHaveBeenCalledTimes(1)
  })

  it('switches to events and jobs tabs', async () => {
    const wrapper = mountView()
    await flushPromises()

    const eventsTab = wrapper.findAll('button').find((b) => b.text().includes('自动换号流水'))
    await eventsTab!.trigger('click')
    expect(wrapper.text()).toContain('账号 #77 降智已移出目标组')

    const jobsTab = wrapper.findAll('button').find((b) => b.text().includes('登录任务队列'))
    await jobsTab!.trigger('click')
    expect(wrapper.text()).toContain('waiting_worker')
  })

  it('opens batch import modal and submits 2FA credentials', async () => {
    const wrapper = mountView()
    await flushPromises()

    const openBtn = wrapper.findAll('button').find((b) => b.text().includes('批量导入候补'))
    await openBtn!.trigger('click')
    await flushPromises()

    const textarea = wrapper.find('textarea')
    await textarea.setValue('new01@example.test----Pass123----JBSWY3DPEHPK3PXP')

    const submitBtn = wrapper.findAll('button').find((b) => b.text().includes('确认导入'))
    await submitBtn!.trigger('click')
    await flushPromises()

    expect(adminAPI.credentialPool.batchImport).toHaveBeenCalledWith(
      expect.objectContaining({
        lines: 'new01@example.test----Pass123----JBSWY3DPEHPK3PXP',
        plan_hint: 'team'
      })
    )
  })

  it('opens rules settings modal and saves min_online_count', async () => {
    const wrapper = mountView()
    await flushPromises()

    const settingsBtn = wrapper.findAll('button').find((b) => b.text().includes('水位与规则设置'))
    await settingsBtn!.trigger('click')
    await flushPromises()

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并完成'))
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(adminAPI.credentialPool.updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        enabled: true,
        min_online_count: 5,
        target_group_ids: [10],
        login_engine: 'local_worker'
      })
    )
  })

  it('triggers promote and kick actions on table rows', async () => {
    const wrapper = mountView()
    await flushPromises()

    const promoteBtn = wrapper.findAll('button').find((b) => b.text().includes('立即上线'))
    await promoteBtn!.trigger('click')
    await flushPromises()
    expect(adminAPI.credentialPool.promoteItem).toHaveBeenCalledWith(1)

    const kickBtn = wrapper.findAll('button').find((b) => b.text().includes('踢出并换新'))
    await kickBtn!.trigger('click')
    await flushPromises()
    expect(adminAPI.credentialPool.kickItem).toHaveBeenCalledWith(2, true)
  })
})
