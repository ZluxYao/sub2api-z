<template>
  <div class="flex flex-col gap-0.5">
    <!-- 并发槽位 -->
    <CapacityBadge
      :color-class="concurrencyClass"
      :tooltip="concurrencyTooltip"
      :current="currentConcurrency"
      :max="account.concurrency"
      :suffix="concurrencySuffix"
    >
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
        <path stroke-linecap="round" stroke-linejoin="round" d="M3.75 6A2.25 2.25 0 016 3.75h2.25A2.25 2.25 0 0110.5 6v2.25a2.25 2.25 0 01-2.25 2.25H6a2.25 2.25 0 01-2.25-2.25V6zM3.75 15.75A2.25 2.25 0 016 13.5h2.25a2.25 2.25 0 012.25 2.25V18a2.25 2.25 0 01-2.25 2.25H6A2.25 2.25 0 013.75 18v-2.25zM13.5 6a2.25 2.25 0 012.25-2.25H18A2.25 2.25 0 0120.25 6v2.25A2.25 2.25 0 0118 10.5h-2.25a2.25 2.25 0 01-2.25-2.25V6zM13.5 15.75a2.25 2.25 0 012.25-2.25H18a2.25 2.25 0 012.25 2.25V18A2.25 2.25 0 0118 20.25h-2.25A2.25 2.25 0 0113.5 18v-2.25z" />
      </svg>
    </CapacityBadge>

    <!-- 5h窗口费用限制 -->
    <CapacityBadge v-if="showWindowCost" :color-class="windowCostClass" :tooltip="windowCostTooltip" :current="'$' + formatCost(currentWindowCost)" :max="'$' + formatCost(account.window_cost_limit)">
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
        <path stroke-linecap="round" stroke-linejoin="round" d="M12 6v12m-3-2.818l.879.659c1.171.879 3.07.879 4.242 0 1.172-.879 1.172-2.303 0-3.182C13.536 12.219 12.768 12 12 12c-.725 0-1.45-.22-2.003-.659-1.106-.879-1.106-2.303 0-3.182s2.9-.879 4.006 0l.415.33M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
      </svg>
    </CapacityBadge>

    <!-- 会话数量限制 / 全账号实时活跃会话观测（含 API Key 与无上限账号） -->
    <CapacityBadge
      v-if="showSessionLimit"
      :color-class="sessionLimitClass"
      :tooltip="sessionLimitTooltip"
      :current="activeSessions"
      :max="account.max_sessions!"
      :suffix="sessionSourceTag"
    >
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
        <path stroke-linecap="round" stroke-linejoin="round" d="M15 19.128a9.38 9.38 0 002.625.372 9.337 9.337 0 004.121-.952 4.125 4.125 0 00-7.533-2.493M15 19.128v-.003c0-1.113-.285-2.16-.786-3.07M15 19.128v.106A12.318 12.318 0 018.624 21c-2.331 0-4.512-.645-6.374-1.766l-.001-.109a6.375 6.375 0 0111.964-3.07M12 6.375a3.375 3.375 0 11-6.75 0 3.375 3.375 0 016.75 0zm8.25 2.25a2.625 2.625 0 11-5.25 0 2.625 2.625 0 015.25 0z" />
      </svg>
    </CapacityBadge>
    <CapacityBadge
      v-else-if="showSessionObserve"
      :color-class="sessionObserveClass"
      :tooltip="sessionObserveTooltip"
      :current="activeSessions"
      max="∞"
    >
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
        <path stroke-linecap="round" stroke-linejoin="round" d="M15 19.128a9.38 9.38 0 002.625.372 9.337 9.337 0 004.121-.952 4.125 4.125 0 00-7.533-2.493M15 19.128v-.003c0-1.113-.285-2.16-.786-3.07M15 19.128v.106A12.318 12.318 0 018.624 21c-2.331 0-4.512-.645-6.374-1.766l-.001-.109a6.375 6.375 0 0111.964-3.07M12 6.375a3.375 3.375 0 11-6.75 0 3.375 3.375 0 016.75 0zm8.25 2.25a2.625 2.625 0 11-5.25 0 2.625 2.625 0 015.25 0z" />
      </svg>
    </CapacityBadge>

    <!-- RPM 限制 / 全账号实时 RPM 观测（含 API Key 与无上限账号） -->
    <CapacityBadge v-if="showRpmLimit" :color-class="rpmClass" :tooltip="rpmTooltip" :current="currentRPM" :max="account.base_rpm!" :suffix="rpmStrategyTag">
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor">
        <path stroke-linecap="round" stroke-linejoin="round" d="M12 6v6h4.5m4.5 0a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z" />
      </svg>
    </CapacityBadge>
    <CapacityBadge v-else-if="showRpmObserve" :color-class="rpmObserveClass" :tooltip="rpmObserveTooltip" :current="currentRPM" max="∞">
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor">
        <path stroke-linecap="round" stroke-linejoin="round" d="M12 6v6h4.5m4.5 0a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z" />
      </svg>
    </CapacityBadge>

    <!-- OpenAI OAuth 全局保号护栏已关闭标识 -->
    <span
      v-if="showOpenAIGlobalDisabledBadge"
      :title="t('admin.accounts.capacity.globalDisabledTooltip')"
      class="inline-flex w-fit items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300"
    >
      <span>{{ t('admin.accounts.capacity.globalDisabledBadge') }}</span>
    </span>

    <!-- OpenAI OAuth 速刷/免限标识（并发 >= 20 自动免限或已手动关闭会话与 RPM 限流） -->
    <span
      v-else-if="showOpenAIBurstBadge"
      :title="t('admin.accounts.capacity.burstTooltip')"
      class="inline-flex w-fit items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium bg-indigo-100 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
    >
      <svg class="h-2.5 w-2.5" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor">
        <path stroke-linecap="round" stroke-linejoin="round" d="M3.75 13.5l10.5-11.25L12 10.5h8.25L9.75 21.75 12 13.5H3.75z" />
      </svg>
      <span>{{ t('admin.accounts.capacity.burstBadge') }}</span>
    </span>

    <!-- API Key 账号配额限制 -->
    <QuotaBadge v-if="showDailyQuota" :used="account.quota_daily_used ?? 0" :limit="account.quota_daily_limit!" label="D" />
    <QuotaBadge v-if="showWeeklyQuota" :used="account.quota_weekly_used ?? 0" :limit="account.quota_weekly_limit!" label="W" />
    <QuotaBadge v-if="showTotalQuota" :used="account.quota_used ?? 0" :limit="account.quota_limit!" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Account } from '@/types'
import { supportsAccountQuota } from '@/utils/accountQuota'
import CapacityBadge from '@/components/account/CapacityBadge.vue'
import QuotaBadge from '@/components/account/QuotaBadge.vue'

const props = defineProps<{
  account: Account
}>()

const { t } = useI18n()

// ====== 平台与保号能力判断 ======
const isAnthropicOAuthOrSetupToken = computed(() =>
  props.account.platform === 'anthropic' &&
  (props.account.type === 'oauth' || props.account.type === 'setup-token')
)

const isOpenAIOAuthProtectionEligible = computed(() =>
  props.account.platform === 'openai' &&
  (props.account.type === 'oauth' || props.account.type === 'setup-token') &&
  !props.account.parent_account_id
)

const protectionTierLabel = computed(() => {
  const tier = (props.account.protection_plan_tier || 'plus').toLowerCase()
  if (tier === 'pro500') return 'Pro 500'
  if (tier === 'pro') return 'Pro'
  if (tier === 'team') return 'Team'
  if (tier === 'free') return 'Free'
  return 'Plus'
})

const formatProtectionSource = (source?: string | null) => {
  if (source === 'global_disabled') return t('admin.accounts.capacity.source.globalDisabled')
  if (source === 'manual') return t('admin.accounts.capacity.source.manual')
  if (source === 'disabled') return t('admin.accounts.capacity.source.disabled')
  if (source === 'burst') return t('admin.accounts.capacity.source.burst')
  return t('admin.accounts.capacity.source.preset', { tier: protectionTierLabel.value })
}

const isOpenAIGlobalProtectionDisabled = computed(() =>
  isOpenAIOAuthProtectionEligible.value && (
    props.account.protection_global_enabled === false ||
    props.account.max_sessions_source === 'global_disabled' ||
    props.account.base_rpm_source === 'global_disabled'
  )
)

const showOpenAIGlobalDisabledBadge = computed(() => isOpenAIGlobalProtectionDisabled.value)

const isOpenAIBurstOrUnrestricted = computed(() =>
  isOpenAIOAuthProtectionEligible.value &&
  !isOpenAIGlobalProtectionDisabled.value &&
  (props.account.max_sessions == null || props.account.max_sessions <= 0) &&
  (props.account.base_rpm == null || props.account.base_rpm <= 0) &&
  (
    props.account.max_sessions_source === 'burst' ||
    props.account.base_rpm_source === 'burst' ||
    props.account.max_sessions_source === 'disabled' ||
    props.account.base_rpm_source === 'disabled'
  )
)

const showOpenAIBurstBadge = computed(() => isOpenAIBurstOrUnrestricted.value)

// ====== 并发 ======
const currentConcurrency = computed(() => props.account.current_concurrency || 0)

const isConcurrencyOverRecommended = computed(() =>
  isOpenAIOAuthProtectionEligible.value &&
  !isOpenAIGlobalProtectionDisabled.value &&
  !isOpenAIBurstOrUnrestricted.value &&
  props.account.recommended_concurrency != null &&
  props.account.recommended_concurrency > 0 &&
  props.account.concurrency > props.account.recommended_concurrency
)

const concurrencyClass = computed(() => {
  const current = currentConcurrency.value
  const max = props.account.concurrency
  if (current >= max) return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-400'
  if (current > 0) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  if (isConcurrencyOverRecommended.value) return 'bg-amber-50 text-amber-700 dark:bg-amber-900/20 dark:text-amber-400'
  return 'bg-gray-100 text-gray-600 dark:bg-gray-800 dark:text-gray-400'
})

const concurrencySuffix = computed(() => {
  if (!isOpenAIOAuthProtectionEligible.value || !props.account.recommended_concurrency) return undefined
  if (isConcurrencyOverRecommended.value) return `>${props.account.recommended_concurrency}`
  return undefined
})

const concurrencyTooltip = computed(() => {
  if (!isOpenAIOAuthProtectionEligible.value || !props.account.recommended_concurrency) return undefined
  const params = {
    tier: protectionTierLabel.value,
    recommended: props.account.recommended_concurrency,
    max: props.account.concurrency
  }
  if (isConcurrencyOverRecommended.value) {
    return t('admin.accounts.capacity.concurrency.openaiOverRecommended', params)
  }
  return t('admin.accounts.capacity.concurrency.openaiHint', params)
})

// ====== 窗口费用 ======
const showWindowCost = computed(() =>
  isAnthropicOAuthOrSetupToken.value &&
  props.account.window_cost_limit != null &&
  props.account.window_cost_limit > 0
)

const currentWindowCost = computed(() => props.account.current_window_cost ?? 0)

const windowCostClass = computed(() => {
  if (!showWindowCost.value) return ''
  const current = currentWindowCost.value
  const limit = props.account.window_cost_limit || 0
  const reserve = props.account.window_cost_sticky_reserve || 10
  if (current >= limit + reserve) return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-400'
  if (current >= limit) return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-400'
  if (current >= limit * 0.8) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400'
})

const windowCostTooltip = computed(() => {
  if (!showWindowCost.value) return ''
  const current = currentWindowCost.value
  const limit = props.account.window_cost_limit || 0
  const reserve = props.account.window_cost_sticky_reserve || 10
  if (current >= limit + reserve) return t('admin.accounts.capacity.windowCost.blocked')
  if (current >= limit) return t('admin.accounts.capacity.windowCost.stickyOnly')
  return t('admin.accounts.capacity.windowCost.normal')
})

// ====== 会话限制与观测 ======
const showSessionLimit = computed(() =>
  (isAnthropicOAuthOrSetupToken.value || isOpenAIOAuthProtectionEligible.value) &&
  props.account.max_sessions != null &&
  props.account.max_sessions > 0
)

const showSessionObserve = computed(() =>
  !showSessionLimit.value &&
  props.account.active_sessions != null
)

const activeSessions = computed(() => props.account.active_sessions ?? 0)

const sessionObserveClass = computed(() =>
  activeSessions.value > 0
    ? 'bg-sky-50 text-sky-700 dark:bg-sky-900/25 dark:text-sky-300'
    : 'bg-gray-100 text-gray-500 dark:bg-gray-800 dark:text-gray-400'
)

const sessionObserveTooltip = computed(() =>
  t('admin.accounts.capacity.sessions.observeOnly', {
    count: activeSessions.value,
    idle: props.account.session_idle_timeout_minutes || 5
  })
)

const sessionSourceTag = computed(() => {
  if (!isOpenAIOAuthProtectionEligible.value) return undefined
  if (props.account.max_sessions_source === 'preset') return '[A]'
  if (props.account.max_sessions_source === 'manual') return '[M]'
  return undefined
})

const sessionLimitClass = computed(() => {
  if (!showSessionLimit.value) return ''
  const current = activeSessions.value
  const max = props.account.max_sessions || 0
  if (current >= max) return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-400'
  if (current >= max * 0.8) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400'
})

const sessionLimitTooltip = computed(() => {
  if (!showSessionLimit.value) return ''
  const current = activeSessions.value
  const max = props.account.max_sessions || 0
  const idle = props.account.session_idle_timeout_minutes || 5
  if (isOpenAIOAuthProtectionEligible.value) {
    const source = formatProtectionSource(props.account.max_sessions_source)
    if (current >= max) return t('admin.accounts.capacity.sessions.openaiFull', { idle, source })
    return t('admin.accounts.capacity.sessions.openaiNormal', { idle, source })
  }
  if (current >= max) return t('admin.accounts.capacity.sessions.full', { idle })
  return t('admin.accounts.capacity.sessions.normal', { idle })
})

// ====== RPM 限制与观测 ======
const showRpmLimit = computed(() =>
  (isAnthropicOAuthOrSetupToken.value || isOpenAIOAuthProtectionEligible.value) &&
  props.account.base_rpm != null &&
  props.account.base_rpm > 0
)

const showRpmObserve = computed(() =>
  !showRpmLimit.value &&
  props.account.current_rpm != null
)

const currentRPM = computed(() => props.account.current_rpm ?? 0)

const rpmObserveClass = computed(() =>
  currentRPM.value > 0
    ? 'bg-sky-50 text-sky-700 dark:bg-sky-900/25 dark:text-sky-300'
    : 'bg-gray-100 text-gray-500 dark:bg-gray-800 dark:text-gray-400'
)

const rpmObserveTooltip = computed(() =>
  t('admin.accounts.capacity.rpm.observeOnly', {
    count: currentRPM.value
  })
)
const rpmStrategy = computed(() => props.account.rpm_strategy || 'tiered')
const rpmStrategyTag = computed(() => {
  if (isOpenAIOAuthProtectionEligible.value) {
    return props.account.base_rpm_source === 'preset' ? '[A]' : '[M]'
  }
  return rpmStrategy.value === 'sticky_exempt' ? '[S]' : '[T]'
})

const rpmBuffer = computed(() => {
  const base = props.account.base_rpm || 0
  return props.account.rpm_sticky_buffer ?? (base > 0 ? Math.max(1, Math.floor(base / 5)) : 0)
})

const openAIRpmSoftLimit = computed(() => {
  const base = props.account.base_rpm ?? 0
  if (props.account.rpm_soft_limit != null && props.account.rpm_soft_limit > 0) {
    return props.account.rpm_soft_limit
  }
  return base > 1 ? Math.min(base - 1, Math.ceil(base * 0.8)) : base
})

const rpmClass = computed(() => {
  if (!showRpmLimit.value) return ''
  const current = currentRPM.value
  const base = props.account.base_rpm ?? 0
  if (isOpenAIOAuthProtectionEligible.value) {
    if (current >= base) return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-400'
    if (current >= openAIRpmSoftLimit.value) return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-400'
    if (current >= base * 0.6) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400'
  }
  const buffer = rpmBuffer.value
  if (rpmStrategy.value === 'tiered') {
    if (current >= base + buffer) return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-400'
    if (current >= base) return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-400'
  } else {
    if (current >= base) return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-400'
  }
  if (current >= base * 0.8) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400'
})

const rpmTooltip = computed(() => {
  if (!showRpmLimit.value) return ''
  const current = currentRPM.value
  const base = props.account.base_rpm ?? 0
  if (isOpenAIOAuthProtectionEligible.value) {
    const soft = openAIRpmSoftLimit.value
    const source = formatProtectionSource(props.account.base_rpm_source)
    if (current >= base) return t('admin.accounts.capacity.rpm.openaiHardBlocked', { base, soft, source })
    if (current >= soft) return t('admin.accounts.capacity.rpm.openaiSoftOnly', { base, soft, source })
    return t('admin.accounts.capacity.rpm.openaiNormal', { base, soft, source })
  }
  const buffer = rpmBuffer.value
  if (rpmStrategy.value === 'tiered') {
    if (current >= base + buffer) return t('admin.accounts.capacity.rpm.tieredBlocked', { buffer })
    if (current >= base) return t('admin.accounts.capacity.rpm.tieredStickyOnly', { buffer })
    if (current >= base * 0.8) return t('admin.accounts.capacity.rpm.tieredWarning')
    return t('admin.accounts.capacity.rpm.tieredNormal')
  } else {
    if (current >= base) return t('admin.accounts.capacity.rpm.stickyExemptOver')
    if (current >= base * 0.8) return t('admin.accounts.capacity.rpm.stickyExemptWarning')
    return t('admin.accounts.capacity.rpm.stickyExemptNormal')
  }
})

// 格式化费用显示
const formatCost = (value: number | null | undefined) => {
  if (value === null || value === undefined) return '0'
  return value.toFixed(2)
}

// ====== 配额 ======
const isQuotaEligible = computed(() => supportsAccountQuota(props.account.type))

const showDailyQuota = computed(() =>
  isQuotaEligible.value && props.account.quota_daily_limit != null && props.account.quota_daily_limit > 0
)
const showWeeklyQuota = computed(() =>
  isQuotaEligible.value && props.account.quota_weekly_limit != null && props.account.quota_weekly_limit > 0
)
const showTotalQuota = computed(() =>
  isQuotaEligible.value && props.account.quota_limit != null && props.account.quota_limit > 0
)
</script>
