<template>
  <AppLayout>
    <div class="mx-auto max-w-5xl space-y-5">
      <form class="card p-5" @submit.prevent="submit">
        <label class="input-label" for="upstream-group">{{ t('upstreamUsage.group') }}</label>
        <div class="flex items-center gap-3">
          <input
            id="upstream-group"
            v-model="input"
            name="group"
            class="input min-w-0 flex-1"
            :placeholder="t('upstreamUsage.placeholder')"
            autocapitalize="none"
            :spellcheck="false"
            required
          />
          <button class="btn btn-primary shrink-0" :disabled="!input.trim() || (loading && sameGroup)">
            <Icon :name="sameGroup ? 'refresh' : 'search'" size="sm" class="mr-2" :class="{ 'animate-spin': loading && sameGroup }" />
            {{ sameGroup ? t('common.refresh') : t('upstreamUsage.search') }}
          </button>
        </div>
        <div v-if="groups.length" class="mt-3 flex flex-wrap items-center gap-2 text-xs">
          <span class="text-gray-500 dark:text-gray-400">{{ t('upstreamUsage.myGroups') }}</span>
          <RouterLink
            v-for="group in groups"
            :key="group"
            :to="{ query: { ...route.query, group } }"
            class="rounded-lg bg-gray-100 px-2.5 py-1.5 font-medium text-gray-700 hover:text-primary-600 dark:bg-dark-700 dark:text-gray-200"
          >
            {{ group }}
          </RouterLink>
        </div>
        <p class="mt-3 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('upstreamUsage.hint') }}</p>
      </form>

      <p v-if="loading" class="card p-6 text-center text-gray-500" role="status">{{ t('common.loading') }}</p>
      <p v-else-if="error" class="card p-5 text-sm text-amber-700 dark:text-amber-300" role="alert">{{ t(error) }}</p>
      <section v-else-if="snapshot" class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="flex items-center gap-3 font-semibold text-gray-900 dark:text-white">
            {{ snapshot.group }}
            <span class="rounded-lg bg-primary-50 px-2 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/40 dark:text-primary-300">
              {{ t('upstreamUsage.count', { count: snapshot.accounts.length }) }}
            </span>
          </h2>
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('upstreamUsage.fetched', { time: formatDateTime(snapshot.fetched_at) }) }}
          </span>
        </div>
        <p v-if="!snapshot.accounts.length" class="card p-6 text-center text-gray-500">{{ t('upstreamUsage.empty') }}</p>
        <article v-for="(account, index) in snapshot.accounts" :key="index" class="card p-5 sm:p-6">
          <header class="flex flex-wrap items-center gap-3">
            <h3 class="font-medium text-gray-900 dark:text-white">{{ t('upstreamUsage.account', { n: index + 1 }) }}</h3>
            <span class="flex items-center gap-1.5 text-xs text-gray-600 dark:text-gray-300">
              <span class="h-2 w-2 rounded-full" :class="account.active && account.schedulable ? 'bg-emerald-500' : 'bg-amber-500'" />
              {{ !account.active ? t('upstreamUsage.inactive') : account.schedulable ? t('upstreamUsage.enabled') : t('upstreamUsage.paused') }}
            </span>
          </header>
          <div class="mt-5 grid gap-6 sm:grid-cols-2">
            <div v-for="period in periods" :key="period.key">
              <div class="flex items-baseline justify-between gap-2">
                <span class="text-sm text-gray-600 dark:text-gray-300">{{ t(period.label) }}</span>
                <strong class="text-xl tabular-nums text-gray-900 dark:text-white">
                  {{ percent(account.quota?.[period.key]) }}
                </strong>
              </div>
              <div class="my-2 h-2 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                <div
                  class="h-full rounded-full"
                  :class="barColor(account.quota?.[period.key])"
                  :style="{ width: barWidth(account.quota?.[period.key]) }"
                />
              </div>
              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{ resetLabel(account.quota?.[period.key]) }}
              </p>
            </div>
          </div>
          <dl class="mt-5 grid grid-cols-2 gap-4 border-t border-gray-100 pt-4 dark:border-dark-700 sm:grid-cols-3">
            <div v-for="metric in metrics" :key="metric.key">
              <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t(metric.label) }}</dt>
              <dd class="mt-1 font-semibold tabular-nums text-gray-900 dark:text-white">
                {{ account.today?.[metric.key]?.toLocaleString() ?? '—' }}
              </dd>
            </div>
            <div class="col-span-2 sm:col-span-1">
              <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('upstreamUsage.updated') }}</dt>
              <dd class="mt-1 text-sm text-gray-700 dark:text-gray-200">{{ account.quota?.updated_at ? formatDateTime(account.quota.updated_at) : '—' }}</dd>
            </div>
          </dl>
          <p v-if="!account.today || !account.quota" class="mt-3 text-xs text-amber-700 dark:text-amber-300">
            {{ t('upstreamUsage.partial') }}
          </p>
        </article>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getUpstreamUsage, type UpstreamUsage, type UpstreamWindow } from '@/api/upstreamUsage'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const periods = [
  { key: 'five_hour', label: 'upstreamUsage.fiveHour' },
  { key: 'seven_day', label: 'upstreamUsage.sevenDay' }
] as const
const metrics = [
  { key: 'requests', label: 'upstreamUsage.requests' },
  { key: 'tokens', label: 'upstreamUsage.tokens' }
] as const
const subscriptions = useSubscriptionStore()
const groups = computed(() => subscriptions.activeSubscriptions
  .map(sub => sub.group?.name ?? '')
  .filter(name => /^codex_b[0-9]+$/.test(name))
)
const input = ref('')
const refresh = ref(0)
const loading = ref(false)
const error = ref('')
const snapshot = ref<UpstreamUsage>()
const selected = computed(() => typeof route.query.group === 'string' ? route.query.group.trim() : '')
const sameGroup = computed(() => !!selected.value && input.value.trim() === selected.value)

function submit() {
  if (!input.value.trim()) return
  if (sameGroup.value) refresh.value++
  else void router.push({ query: { ...route.query, group: input.value.trim() } })
}

const errors: Record<number, string> = {
  400: 'upstreamUsage.invalid',
  403: 'upstreamUsage.forbidden',
  404: 'upstreamUsage.missing',
  429: 'upstreamUsage.busy',
  503: 'upstreamUsage.disabled'
}

watch([selected, refresh], async ([group], _, onCleanup) => {
  input.value = group
  error.value = ''
  snapshot.value = undefined
  loading.value = !!group
  if (!group) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    const data = await getUpstreamUsage(group, controller.signal)
    if (!controller.signal.aborted) snapshot.value = data
  } catch (err) {
    if (!controller.signal.aborted) {
      const status = (err as { status?: number } | null)?.status ?? 0
      error.value = errors[status] || 'upstreamUsage.failed'
    }
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}, { immediate: true })

type UsageWindow = UpstreamWindow | null | undefined
function used(window: UsageWindow) {
  return window?.utilization_unknown ? null : window?.utilization
}
function percent(window: UsageWindow) {
  const value = used(window)
  return value == null ? '—' : value.toLocaleString(undefined, { maximumFractionDigits: 2 }) + '%'
}
function barWidth(window: UsageWindow) {
  return Math.min(100, Math.max(0, used(window) ?? 0)) + '%'
}
function barColor(window: UsageWindow) {
  const value = used(window) ?? 0
  return value >= 95 ? 'bg-red-500' : value >= 80 ? 'bg-amber-500' : 'bg-primary-500'
}
function resetLabel(window: UsageWindow) {
  if (!window?.resets_at) return t('upstreamUsage.noReset')
  return t('upstreamUsage.reset', { time: formatDateTime(window.resets_at) })
}
</script>
