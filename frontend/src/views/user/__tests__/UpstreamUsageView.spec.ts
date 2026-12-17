import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import UpstreamUsageView from '../UpstreamUsageView.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({ activeSubscriptions: [{ group: { name: 'codex_b01' } }] })
}))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))

enableAutoUnmount(afterEach)
beforeEach(() => get.mockReset())

const data = {
  group: 'codex_b01',
  fetched_at: '2026-12-17T14:29:16+08:00',
  accounts: [
    {
      active: true, schedulable: true,
      quota: {
        five_hour: { utilization: 0 },
        seven_day: { utilization: 11, resets_at: '2026-12-23T10:41:43+08:00' }
      },
      today: { requests: 697, tokens: 180 }
    },
    { active: true, schedulable: false, quota: null, today: null }
  ]
}

async function render(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/upstream-usage', component: UpstreamUsageView }]
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  const wrapper = mount(UpstreamUsageView, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

describe('UpstreamUsageView', () => {
  it('opens a shared URL and renders both accounts, including a zero and a missing quota', async () => {
    get.mockResolvedValue({ data })
    const { wrapper } = await render('/upstream-usage?group=b01')
    expect(get).toHaveBeenCalledWith('/usage/upstream', { params: { group: 'b01' }, signal: expect.anything() })
    expect(wrapper.get('input').element.value).toBe('b01')
    const rows = wrapper.findAll('article')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('0%')
    expect(rows[0].text()).toContain('11%')
    expect(rows[0].text()).toContain('2026-12-23')
    expect(rows[0].text()).toContain('697')
    expect(rows[1].text()).toContain('—')
    expect(rows[1].text()).not.toContain('0%')
  })

  it('updates the URL on manual submit, supports refresh and clears the previous query', async () => {
    get.mockResolvedValue({ data })
    const { wrapper, router } = await render('/upstream-usage')
    expect(get).not.toHaveBeenCalled()
    expect(wrapper.get('a').attributes('href')).toContain('group=codex_b01')
    await wrapper.get('input').setValue(' b01 ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(router.currentRoute.value.query.group).toBe('b01')
    expect(get).toHaveBeenCalledTimes(1)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(2)
    await router.push('/upstream-usage')
    expect(wrapper.find('article').exists()).toBe(false)
  })

  it('prevents a slow response from overwriting a later access denial', async () => {
    let finish!: () => void
    get.mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve({ data }) }))
    const { wrapper, router } = await render('/upstream-usage?group=b01')
    get.mockRejectedValueOnce({ status: 403 })
    await router.push('/upstream-usage?group=b02')
    finish()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('有效订阅')
    expect(wrapper.find('article').exists()).toBe(false)
  })
})
