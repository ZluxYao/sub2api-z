import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import zhCommon from '@/i18n/locales/zh/common'
import zhAdmin from '@/i18n/locales/zh/admin'
import CostYieldView from '../CostYieldView.vue'
import costYieldAPI from '@/api/admin/costYield'

vi.mock('@/api/admin/costYield', () => ({
  default: {
    getOverview: vi.fn(),
    searchTargets: vi.fn(),
    updateSettings: vi.fn(),
    createEntry: vi.fn(),
    updateEntry: vi.fn(),
    deleteEntry: vi.fn()
  }
}))

vi.mock('vue-chartjs', () => ({
  Chart: {
    name: 'Chart',
    props: ['type', 'data', 'options'],
    template: '<div class="mock-chart" />'
  }
}))

const mockOverview = {
  month: '2026-12',
  start_date: '2026-12-01',
  end_date: '2026-12-31',
  is_custom: false,
  all_time: false,
  days_in_month: 31,
  timezone: 'Asia/Shanghai',
  queried_at: '2026-12-24 16:50',
  latest_data_at: '2026-12-15',
  scope: 'all' as const,
  target: null,
  settings: { default_usd_to_cny: 7.25, default_discount_zhe: 3.0 },
  summary: {
    total_requests: 320,
    active_days: 2,
    input_tokens: 3_000_000,
    output_tokens: 700_000,
    cache_creation_tokens: 600_000,
    cache_read_tokens: 10_700_000,
    total_tokens: 15_000_000,
    cache_hit_rate: 74.8,
    standard_cost_usd: 2500.0,
    actual_cost_usd: 2100.0,
    account_cost_usd: 2500.0,
    avg_daily_tokens: 7_500_000,
    avg_daily_standard_usd: 1250.0,
    peak_day: { date: '2026-12-15', total_tokens: 10_000_000, standard_cost_usd: 1500.0 },
    recorded_cost_cny: 10000,
    recorded_cost_usd: 1379.3103,
    global_cost_cny: 10000,
    global_cost_usd: 1379.3103,
    all_time_cost_cny: 10000,
    all_time_cost_usd: 1379.3103,
    all_time_entries_count: 1,
    scoped_entries_count: 1,
    cny_per_standard_usd: 4.0,
    usd_per_standard_usd: 0.5517,
    cost_per_million_cny: 666.67,
    cost_per_million_usd: 91.954,
    cost_breakdown: [
      { category: 'account' as const, amount_cny: 8800, amount_usd: 1213.79, share_percent: 88.0 },
      { category: 'proxy_ip' as const, amount_cny: 1200, amount_usd: 165.52, share_percent: 12.0 }
    ]
  },
  daily: [
    {
      date: '2026-12-01',
      day: 1,
      weekday: 2,
      requests: 120,
      input_tokens: 1_000_000,
      output_tokens: 200_000,
      cache_creation_tokens: 100_000,
      cache_read_tokens: 3_700_000,
      total_tokens: 5_000_000,
      standard_cost_usd: 1000.0,
      actual_cost_usd: 850.0,
      account_cost_usd: 1000.0,
      cache_hit_rate: 77.1,
      cost_cny: 10000,
      cost_usd: 1379.31
    },
    {
      date: '2026-12-02',
      day: 2,
      weekday: 3,
      requests: 0,
      input_tokens: 0,
      output_tokens: 0,
      cache_creation_tokens: 0,
      cache_read_tokens: 0,
      total_tokens: 0,
      standard_cost_usd: 0,
      actual_cost_usd: 0,
      account_cost_usd: 0,
      cache_hit_rate: 0,
      cost_cny: 0,
      cost_usd: 0
    }
  ],
  entries: [
    {
      id: 1,
      billing_month: '2026-12',
      entry_date: '2026-12-01',
      title: '12月运营总拨款',
      default_category: 'account' as const,
      input_currency: 'CNY' as const,
      amount_cny: 10000,
      amount_usd: 1379.3103,
      exchange_rate: 7.25,
      scope_type: 'global' as const,
      scope_id: null,
      scope_name: '',
      note: '首批资金',
      items: [
        {
          id: 11,
          entry_id: 1,
          category: 'proxy_ip' as const,
          label: '住宅代理 IP',
          input_currency: 'CNY' as const,
          amount_cny: 1200,
          amount_usd: 165.5172,
          exchange_rate: 7.25,
          scope_type: 'global' as const,
          scope_id: null,
          scope_name: '',
          note: '',
          sort_order: 0,
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z'
        }
      ],
      allocated_cny: 1200,
      allocated_usd: 165.5172,
      unallocated_cny: 8800,
      unallocated_usd: 1213.7931,
      created_at: '2026-12-01T00:00:00Z',
      updated_at: '2026-12-01T00:00:00Z'
    }
  ]
}

describe('CostYieldView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.mocked(costYieldAPI.getOverview).mockResolvedValue(mockOverview)
    vi.mocked(costYieldAPI.searchTargets).mockImplementation(async ({ type }) =>
      type === 'user'
        ? [{ type: 'user', id: 1001, name: '主站核心客户', subtitle: 'prod-client@example.com' }]
        : [{ type: 'api_key', id: 201, name: '生产主站 Key', subtitle: 'sk-pro...9f2a' }]
    )
  })

  it('splits Cost Entry and Token Yield into top tabs and renders both views', async () => {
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

    const wrapper = mount(CostYieldView, {
      global: {
        plugins: [i18n],
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          BaseDialog: { props: ['show', 'title'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
          Icon: { template: '<span />' }
        }
      }
    })

    await flushPromises()

    // Default tab: 数据总览
    expect(wrapper.text()).toContain('数据总览')
    expect(wrapper.text()).toContain('成本录入')
    expect(wrapper.text()).toContain('Token 产出')
    expect(wrapper.text()).toContain('月度产出成本')
    expect(wrapper.text()).toContain('每 $1 标准产出成本')
    expect(wrapper.text()).toContain('产出收益预估（美元）')
    expect(wrapper.text()).toContain('$0.5517')
    expect(wrapper.text()).toContain('15,000,000')

    // Switch to 成本录入 tab (Level-2 splits collapsed by default; click to expand)
    const costTabBtn = wrapper.findAll('button').find((b) => b.text().includes('成本录入'))
    expect(costTabBtn).toBeTruthy()
    await costTabBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('默认汇率')
    expect(wrapper.text()).toContain('自定义日期')
    expect(wrapper.text()).toContain('¥10,000.00')
    expect(wrapper.text()).toContain('12月运营总拨款')
    expect(wrapper.text()).toContain('1 项拆分')
    expect(wrapper.text()).not.toContain('住宅代理 IP')
    expect(wrapper.text()).not.toContain('每日明细')

    // Click to expand Level-2 splits
    const expandBtn = wrapper.findAll('button').find((b) => b.attributes('title') === '展开二级拆分')
    expect(expandBtn).toBeTruthy()
    await expandBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('住宅代理 IP')
    expect(wrapper.text()).toContain('¥8,800.00')

    // Switch to Token 产出 tab (no FX rate, no record-cost button, 指定用户 + 指定 API Key shown)
    const yieldTabBtn = wrapper.findAll('button').find((b) => b.text().includes('Token 产出'))
    expect(yieldTabBtn).toBeTruthy()
    await yieldTabBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).not.toContain('默认汇率')
    expect(wrapper.text()).not.toContain('为当前对象记一笔')
    expect(wrapper.text()).toContain('指定用户')
    expect(wrapper.text()).toContain('指定 API Key')
    expect(wrapper.text()).toContain('15.00M')
    expect(wrapper.text()).toContain('$2,500.00')
    expect(wrapper.text()).toContain('¥4.00')
    expect(wrapper.text()).toContain('2026-12-01')
  })
})
