import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountMonitorView from '../AccountMonitorView.vue'
import zhMonitor from '@/i18n/locales/zh/admin/accountMonitor'

vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<div data-testid="app-layout"><slot /></div>' }
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      admin: { ...zhMonitor }
    }
  }
})

describe('AccountMonitorView', () => {
  it('embeds the native /account-monitor/ page full-height with fullscreen support', () => {
    const wrapper = mount(AccountMonitorView, {
      global: { plugins: [i18n] }
    })
    const iframe = wrapper.find('iframe')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('src')).toBe('/account-monitor/')
    expect(iframe.attributes('allow')).toContain('fullscreen')
  })
})
