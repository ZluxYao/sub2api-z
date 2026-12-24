<template>
  <div class="space-y-5">
    <!-- Top Overview Control Card -->
    <div class="card p-4">
      <div class="flex flex-col gap-3">
        <div>
          <h2 class="text-base font-bold text-gray-900 dark:text-white">
            {{ t('admin.costYield.overview.heading') }}
          </h2>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.subheading') }}
          </p>
        </div>

        <!-- Period Selector + Date Control + Actions -->
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <div class="flex flex-wrap items-center gap-2">
            <!-- Period Mode Pills -->
            <div class="inline-flex rounded-xl bg-gray-100 p-0.5 dark:bg-dark-800">
              <button
                v-for="p in periodOptions"
                :key="p.value"
                type="button"
                class="rounded-lg px-3 py-1.5 text-xs font-medium transition"
                :class="
                  periodMode === p.value
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
                "
                @click="switchPeriodMode(p.value)"
              >
                {{ p.label }}
              </button>
            </div>

            <!-- Week Navigator -->
            <div
              v-if="periodMode === 'week'"
              class="inline-flex items-center rounded-xl border border-gray-200 bg-white p-0.5 dark:border-dark-600 dark:bg-dark-800"
            >
              <button
                type="button"
                class="flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 transition hover:bg-gray-100 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white"
                :title="t('admin.costYield.overview.prevWeek')"
                @click="shiftWeek(-1)"
              >
                <Icon name="chevronLeft" size="sm" />
              </button>
              <span class="px-2.5 text-xs font-semibold tabular-nums text-gray-900 dark:text-white">
                {{ weekStart }} ~ {{ weekEnd }}
              </span>
              <button
                type="button"
                class="flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 transition hover:bg-gray-100 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white"
                :title="t('admin.costYield.overview.nextWeek')"
                @click="shiftWeek(1)"
              >
                <Icon name="chevronRight" size="sm" />
              </button>
              <button
                type="button"
                class="mx-0.5 rounded-lg px-2 py-1 text-xs font-medium text-primary-600 transition hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                @click="jumpToThisWeek"
              >
                {{ t('admin.costYield.overview.thisWeek') }}
              </button>
            </div>

            <!-- Month Navigator -->
            <div
              v-else-if="periodMode === 'month'"
              class="inline-flex items-center rounded-xl border border-gray-200 bg-white p-0.5 dark:border-dark-600 dark:bg-dark-800"
            >
              <button
                type="button"
                class="flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 transition hover:bg-gray-100 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white"
                :title="t('admin.costYield.month.prev')"
                @click="shiftMonth(-1)"
              >
                <Icon name="chevronLeft" size="sm" />
              </button>
              <input
                v-model="month"
                type="month"
                class="h-8 border-0 bg-transparent px-2 text-sm font-semibold tabular-nums text-gray-900 focus:outline-none dark:text-white"
                @change="loadData"
              />
              <button
                type="button"
                class="flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 transition hover:bg-gray-100 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white"
                :title="t('admin.costYield.month.next')"
                @click="shiftMonth(1)"
              >
                <Icon name="chevronRight" size="sm" />
              </button>
              <button
                type="button"
                class="mx-0.5 rounded-lg px-2 py-1 text-xs font-medium text-primary-600 transition hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                @click="jumpToCurrentMonth"
              >
                {{ t('admin.costYield.month.current') }}
              </button>
            </div>

            <!-- Custom Date Range -->
            <div v-else-if="periodMode === 'custom'" class="flex flex-wrap items-center gap-1.5">
              <input
                v-model="customStart"
                type="date"
                class="input h-9 w-36 text-xs tabular-nums"
                @change="loadData"
              />
              <span class="text-xs text-gray-400">—</span>
              <input
                v-model="customEnd"
                type="date"
                class="input h-9 w-36 text-xs tabular-nums"
                @change="loadData"
              />
            </div>

            <!-- All-Time Badge -->
            <span
              v-else
              class="rounded-lg bg-primary-50 px-2.5 py-1.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
            >
              {{ t('admin.costYield.overview.allHistoryBadge') }}
            </span>
          </div>

          <!-- Refresh + Export Summary -->
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              :disabled="loading"
              @click="loadData"
            >
              <Icon name="refresh" size="xs" :class="['mr-1', loading && 'animate-spin']" />
              {{ t('admin.costYield.overview.refreshLedger') }}
            </button>
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              :disabled="!overview"
              @click="exportReportCSV('full')"
            >
              <Icon name="download" size="xs" class="mr-1" />
              {{ t('admin.costYield.overview.exportSummary') }}
            </button>
          </div>
        </div>

        <!-- All-time cumulative footnote -->
        <div class="space-y-0.5 pt-1 text-xs text-gray-500 dark:text-gray-400">
          <div class="font-medium text-gray-600 dark:text-gray-300">
            {{
              t('admin.costYield.overview.allTimeLine', {
                cny: formatCNY(summary?.all_time_cost_cny ?? 0),
                usd: formatUSD(summary?.all_time_cost_usd ?? 0),
                count: summary?.all_time_entries_count ?? 0
              })
            }}
          </div>
          <div>{{ t('admin.costYield.overview.allTimeFootnote') }}</div>
        </div>
      </div>
    </div>

    <!-- Error Alert -->
    <div
      v-if="loadError"
      class="rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300"
    >
      {{ loadError }}
    </div>

    <!-- Card 1: Period Yield Cost (6-Card 3x2 Grid) -->
    <div class="card p-5">
      <div class="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h3 class="text-sm font-bold text-gray-900 dark:text-white">
            {{ sectionTitle }}
          </h3>
          <div class="mt-1.5 flex flex-wrap items-center gap-2">
            <span
              v-if="overview"
              class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-[11px] font-medium tabular-nums text-gray-600 dark:bg-dark-700 dark:text-gray-300"
            >
              {{
                t('admin.costYield.overview.rangeBadge', {
                  start: overview.start_date,
                  end: overview.end_date,
                  tz: overview.timezone
                })
              }}
              <template v-if="overview.latest_data_at">
                · {{ t('admin.costYield.overview.dataUntil', { date: overview.latest_data_at }) }}
              </template>
            </span>
          </div>
        </div>

        <!-- Currency Switcher + Export + Refresh -->
        <div class="flex flex-wrap items-center gap-2">
          <div class="inline-flex rounded-lg bg-gray-100 p-0.5 dark:bg-dark-800">
            <button
              type="button"
              class="rounded-md px-2.5 py-1 text-xs font-medium transition"
              :class="
                displayCurrency === 'USD'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
              "
              @click="displayCurrency = 'USD'"
            >
              {{ t('admin.costYield.overview.currencyUsd') }}
            </button>
            <button
              type="button"
              class="rounded-md px-2.5 py-1 text-xs font-medium transition"
              :class="
                displayCurrency === 'CNY'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
              "
              @click="displayCurrency = 'CNY'"
            >
              {{ t('admin.costYield.overview.currencyCny') }}
            </button>
          </div>

          <button
            type="button"
            class="btn btn-secondary h-8 px-3 text-xs"
            :disabled="!overview"
            @click="exportReportCSV('calc')"
          >
            {{ t('admin.costYield.overview.exportCalc') }}
          </button>
          <button
            type="button"
            class="btn btn-primary h-8 px-3 text-xs"
            :disabled="loading"
            @click="loadData"
          >
            {{ t('admin.costYield.overview.refreshYield') }}
          </button>
        </div>
      </div>

      <!-- 3x2 Metric Cards Grid -->
      <div class="grid grid-cols-1 gap-3.5 md:grid-cols-3">
        <!-- 1. Period Cost -->
        <div class="rounded-xl border border-gray-200/90 bg-white p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{
              displayCurrency === 'USD'
                ? t('admin.costYield.overview.metricCostUsd')
                : t('admin.costYield.overview.metricCostCny')
            }}
          </div>
          <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
            {{
              displayCurrency === 'USD'
                ? formatUSD(summary?.recorded_cost_usd ?? 0)
                : formatCNY(summary?.recorded_cost_cny ?? 0)
            }}
          </div>
        </div>

        <!-- 2. Total Tokens (Full exact integer) -->
        <div class="rounded-xl border border-gray-200/90 bg-white p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.metricTotalTokens') }}
          </div>
          <div class="mt-2 truncate text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
            {{ formatNumber(summary?.total_tokens ?? 0) }}
          </div>
        </div>

        <!-- 3. Cost per 1M Tokens -->
        <div class="rounded-xl border border-gray-200/90 bg-white p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.metricCostPerMillion') }}
          </div>
          <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
            <template v-if="displayCurrency === 'USD' && summary?.cost_per_million_usd != null">
              {{ formatUSDFour(summary.cost_per_million_usd) }}
            </template>
            <template v-else-if="displayCurrency === 'CNY' && summary?.cost_per_million_cny != null">
              {{ formatCNY(summary.cost_per_million_cny) }}
            </template>
            <span v-else class="text-gray-300 dark:text-dark-500">—</span>
          </div>
        </div>

        <!-- 4. Highlighted Focal Card: Cost per $1 Standard Yield -->
        <div class="rounded-xl border-2 border-primary-300 bg-primary-50/40 p-4 dark:border-primary-600/60 dark:bg-primary-950/25">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-primary-700 dark:text-primary-300">
              {{ t('admin.costYield.overview.metricCostPerStandardUsd') }}
            </span>
            <span
              v-if="summary?.usd_per_standard_usd != null"
              class="rounded-md bg-white/90 px-1.5 py-0.5 text-[11px] font-semibold tabular-nums text-primary-700 shadow-sm dark:bg-dark-800 dark:text-primary-300"
            >
              {{ (summary.usd_per_standard_usd * 10).toFixed(2) }} {{ t('admin.costYield.overview.discountUnit') }}
            </span>
          </div>
          <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-primary-600 dark:text-primary-400">
            <template v-if="displayCurrency === 'USD' && summary?.usd_per_standard_usd != null">
              {{ formatUSDFour(summary.usd_per_standard_usd) }}
            </template>
            <template v-else-if="displayCurrency === 'CNY' && summary?.cny_per_standard_usd != null">
              {{ formatCNYFour(summary.cny_per_standard_usd) }}
            </template>
            <span v-else class="text-gray-300 dark:text-dark-500">—</span>
          </div>
        </div>

        <!-- 5. Standard Output (USD) -->
        <div class="rounded-xl border border-gray-200/90 bg-white p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.metricStandardOutput') }}
          </div>
          <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
            {{ formatUSD(summary?.standard_cost_usd ?? 0) }}
          </div>
        </div>

        <!-- 6. Cache Hit Rate -->
        <div class="rounded-xl border border-gray-200/90 bg-white p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.metricCacheHit') }}
          </div>
          <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
            {{ (summary?.cache_hit_rate ?? 0).toFixed(2) }}%
          </div>
        </div>
      </div>

      <!-- Detailed Footnotes -->
      <div class="mt-4 space-y-1 border-t border-gray-100 pt-3 text-xs text-gray-500 dark:border-dark-700/70 dark:text-gray-400">
        <div v-if="overview" class="tabular-nums">
          {{
            t('admin.costYield.overview.queriedLine', {
              start: overview.start_date,
              end: overview.latest_data_at || overview.end_date,
              tz: overview.timezone,
              at: overview.queried_at
            })
          }}
        </div>
        <div class="tabular-nums text-gray-600 dark:text-gray-300">
          {{
            t('admin.costYield.overview.tokenSplitLine', {
              input: formatNumber(summary?.input_tokens ?? 0),
              output: formatNumber(summary?.output_tokens ?? 0),
              cacheCreate: formatNumber(summary?.cache_creation_tokens ?? 0),
              cacheRead: formatNumber(summary?.cache_read_tokens ?? 0)
            })
          }}
        </div>
        <div>{{ t('admin.costYield.overview.formulaLine') }}</div>
      </div>
    </div>

    <!-- Card 2: Estimated Yield Revenue & Profit -->
    <div class="card p-5">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 class="text-sm font-bold text-gray-900 dark:text-white">
            {{
              displayCurrency === 'USD'
                ? t('admin.costYield.overview.revenueTitleUsd')
                : t('admin.costYield.overview.revenueTitleCny')
            }}
          </h3>
          <span
            v-if="overview"
            class="mt-1.5 inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-[11px] font-medium tabular-nums text-gray-600 dark:bg-dark-700 dark:text-gray-300"
          >
            {{
              t('admin.costYield.overview.rangeBadge', {
                start: overview.start_date,
                end: overview.end_date,
                tz: overview.timezone
              })
            }}
            <template v-if="overview.latest_data_at">
              · {{ t('admin.costYield.overview.dataUntil', { date: overview.latest_data_at }) }}
            </template>
          </span>
        </div>
      </div>

      <!-- Discount Control Row -->
      <div class="mb-4 flex flex-wrap items-center gap-2.5">
        <span class="text-xs font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.costYield.overview.discountLabel') }}
        </span>
        <div class="inline-flex items-center rounded-lg border border-gray-200 bg-white px-2 dark:border-dark-600 dark:bg-dark-800">
          <input
            v-model.number="discountDraft"
            type="number"
            min="0.01"
            max="100"
            step="0.1"
            class="h-8 w-20 border-0 bg-transparent text-sm font-semibold tabular-nums text-gray-900 focus:outline-none dark:text-white"
          />
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.discountUnit') }}
          </span>
        </div>
        <button
          type="button"
          class="btn btn-secondary h-8 px-3 text-xs"
          :disabled="discountSaving || !discountDirty"
          @click="handleSaveDiscount"
        >
          {{ discountSaving ? t('common.saving') : t('admin.costYield.overview.saveDiscount') }}
        </button>
        <span class="text-xs text-gray-500 dark:text-gray-400">
          {{
            t('admin.costYield.overview.discountRatePreview', {
              zhe: effectiveDiscountZhe.toFixed(2),
              percent: (effectiveDiscountZhe * 10).toFixed(2)
            })
          }}
        </span>
      </div>

      <!-- 4 Estimation Cards -->
      <div class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-4">
        <div class="rounded-xl border border-gray-200/90 bg-gray-50/50 p-3.5 dark:border-dark-700 dark:bg-dark-800/40">
          <div class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.estRevenue') }}
          </div>
          <div class="mt-1.5 text-xl font-bold tabular-nums text-gray-900 dark:text-white">
            {{ formatMoney(estimation.revenue) }}
          </div>
        </div>

        <div class="rounded-xl border border-gray-200/90 bg-gray-50/50 p-3.5 dark:border-dark-700 dark:bg-dark-800/40">
          <div class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.estNetCost') }}
          </div>
          <div class="mt-1.5 text-xl font-bold tabular-nums text-gray-900 dark:text-white">
            {{ formatMoney(estimation.netCost) }}
          </div>
        </div>

        <div class="rounded-xl border border-gray-200/90 bg-gray-50/50 p-3.5 dark:border-dark-700 dark:bg-dark-800/40">
          <div class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.estProfit') }}
          </div>
          <div
            class="mt-1.5 text-xl font-bold tabular-nums"
            :class="
              estimation.profit >= 0
                ? 'text-emerald-600 dark:text-emerald-400'
                : 'text-red-600 dark:text-red-400'
            "
          >
            {{ estimation.profit >= 0 ? '+' : '-' }}{{ formatMoney(Math.abs(estimation.profit)) }}
          </div>
        </div>

        <div class="rounded-xl border border-gray-200/90 bg-gray-50/50 p-3.5 dark:border-dark-700 dark:bg-dark-800/40">
          <div class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.overview.estRoi') }}
          </div>
          <div
            class="mt-1.5 text-xl font-bold tabular-nums"
            :class="
              estimation.roi == null
                ? 'text-gray-300 dark:text-dark-500'
                : estimation.roi >= 0
                  ? 'text-emerald-600 dark:text-emerald-400'
                  : 'text-red-600 dark:text-red-400'
            "
          >
            <template v-if="estimation.roi != null">
              {{ estimation.roi >= 0 ? '+' : '' }}{{ estimation.roi.toFixed(1) }}%
            </template>
            <template v-else>—</template>
          </div>
        </div>
      </div>

      <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">
        {{
          t('admin.costYield.overview.revenueFormulaLine', {
            cost: formatMoney(estimation.netCost)
          })
        }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import costYieldAPI, { type CostCurrency, type CostYieldOverview } from '@/api/admin/costYield'

type PeriodMode = 'week' | 'month' | 'custom' | 'all'

interface Props {
  refreshNonce?: number
}

const props = withDefaults(defineProps<Props>(), {
  refreshNonce: 0
})

const { t } = useI18n()
const appStore = useAppStore()

function formatDateLocal(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function currentYearMonth(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
}

function getMondayOfDate(d: Date): Date {
  const dt = new Date(d.getFullYear(), d.getMonth(), d.getDate())
  const day = dt.getDay()
  const diff = day === 0 ? -6 : 1 - day
  dt.setDate(dt.getDate() + diff)
  return dt
}

const periodMode = ref<PeriodMode>('month')
const month = ref(currentYearMonth())
const weekAnchor = ref(getMondayOfDate(new Date()))
const customStart = ref(`${currentYearMonth()}-01`)
const customEnd = ref(formatDateLocal(new Date()))
const displayCurrency = ref<CostCurrency>('USD')

const overview = ref<CostYieldOverview | null>(null)
const loading = ref(false)
const loadError = ref('')

const savedDiscountZhe = ref(3.0)
const discountDraft = ref(3.0)
const discountSaving = ref(false)

const weekStart = computed(() => formatDateLocal(weekAnchor.value))
const weekEnd = computed(() => {
  const end = new Date(weekAnchor.value)
  end.setDate(end.getDate() + 6)
  return formatDateLocal(end)
})

const periodOptions = computed(() => [
  { value: 'week' as PeriodMode, label: t('admin.costYield.overview.periodWeek') },
  { value: 'month' as PeriodMode, label: t('admin.costYield.overview.periodMonth') },
  { value: 'custom' as PeriodMode, label: t('admin.costYield.overview.periodCustom') },
  { value: 'all' as PeriodMode, label: t('admin.costYield.overview.periodAll') }
])

const sectionTitle = computed(() => {
  switch (periodMode.value) {
    case 'week':
      return t('admin.costYield.overview.sectionTitleWeek')
    case 'custom':
      return t('admin.costYield.overview.sectionTitleCustom')
    case 'all':
      return t('admin.costYield.overview.sectionTitleAll')
    default:
      return t('admin.costYield.overview.sectionTitleMonth')
  }
})

const summary = computed(() => overview.value?.summary ?? null)
const fxRate = computed(() => overview.value?.settings?.default_usd_to_cny ?? 7.25)

const effectiveDiscountZhe = computed(() => {
  const v = Number(discountDraft.value)
  return Number.isFinite(v) && v > 0 ? v : 0
})

const discountDirty = computed(
  () => Math.abs(effectiveDiscountZhe.value - savedDiscountZhe.value) > 0.0001
)

// 0.1 折 = 1% = 0.01 multiplier; 3.0 折 = 30% = 0.30 multiplier.
const estimation = computed(() => {
  const stdUsd = summary.value?.standard_cost_usd ?? 0
  const mult = effectiveDiscountZhe.value * 0.1
  const revUsd = stdUsd * mult
  const costUsd = summary.value?.recorded_cost_usd ?? 0
  const costCny = summary.value?.recorded_cost_cny ?? 0

  if (displayCurrency.value === 'CNY') {
    const revCny = revUsd * fxRate.value
    const profit = revCny - costCny
    const roi = costCny > 0 ? (profit / costCny) * 100 : null
    return { revenue: revCny, netCost: costCny, profit, roi }
  }
  const profit = revUsd - costUsd
  const roi = costUsd > 0 ? (profit / costUsd) * 100 : null
  return { revenue: revUsd, netCost: costUsd, profit, roi }
})

async function loadData() {
  loading.value = true
  loadError.value = ''
  try {
    let params: {
      month?: string
      start_date?: string
      end_date?: string
      all_time?: boolean
      scope: 'all'
    } = { scope: 'all' }

    if (periodMode.value === 'all') {
      params.all_time = true
    } else if (periodMode.value === 'week') {
      params.start_date = weekStart.value
      params.end_date = weekEnd.value
    } else if (periodMode.value === 'custom') {
      params.start_date = customStart.value
      params.end_date = customEnd.value
    } else {
      params.month = month.value
    }

    const data = await costYieldAPI.getOverview(params)
    overview.value = data
    if (data.settings?.default_discount_zhe > 0) {
      savedDiscountZhe.value = data.settings.default_discount_zhe
      if (!discountDirty.value || discountDraft.value === 3.0) {
        discountDraft.value = data.settings.default_discount_zhe
      }
    }
  } catch (err: any) {
    loadError.value = err?.message || t('common.unknownError')
  } finally {
    loading.value = false
  }
}

function switchPeriodMode(next: PeriodMode) {
  if (periodMode.value === next) return
  periodMode.value = next
  if (next === 'custom') {
    const [y, m] = month.value.split('-').map(Number)
    const lastDay = new Date(y, m || 1, 0).getDate()
    customStart.value = `${month.value}-01`
    customEnd.value = `${month.value}-${String(lastDay).padStart(2, '0')}`
  }
  loadData()
}

function shiftWeek(deltaWeeks: number) {
  const next = new Date(weekAnchor.value)
  next.setDate(next.getDate() + deltaWeeks * 7)
  weekAnchor.value = next
  loadData()
}

function jumpToThisWeek() {
  weekAnchor.value = getMondayOfDate(new Date())
  loadData()
}

function shiftMonth(delta: number) {
  const [y, m] = month.value.split('-').map(Number)
  const dt = new Date(y, (m || 1) - 1 + delta, 1)
  month.value = `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}`
  loadData()
}

function jumpToCurrentMonth() {
  month.value = currentYearMonth()
  loadData()
}

async function handleSaveDiscount() {
  const v = Number(discountDraft.value)
  if (!Number.isFinite(v) || v < 0.01 || v > 100) {
    appStore.showError(t('admin.costYield.overview.discountInvalid'))
    return
  }
  discountSaving.value = true
  try {
    const updated = await costYieldAPI.updateSettings({ default_discount_zhe: v })
    savedDiscountZhe.value = updated.default_discount_zhe
    discountDraft.value = updated.default_discount_zhe
    appStore.showSuccess(t('admin.costYield.overview.discountSaved'))
  } catch (err: any) {
    appStore.showError(err?.message || t('common.unknownError'))
  } finally {
    discountSaving.value = false
  }
}

function exportReportCSV(kind: 'full' | 'calc') {
  if (!overview.value || !summary.value) return
  const s = summary.value
  const rows: string[][] = [
    ['Period', `${overview.value.start_date} ~ ${overview.value.end_date}`],
    ['Currency', displayCurrency.value],
    ['PeriodCostUSD', s.recorded_cost_usd.toFixed(4)],
    ['PeriodCostCNY', s.recorded_cost_cny.toFixed(4)],
    ['TotalTokens', String(s.total_tokens)],
    ['InputTokens', String(s.input_tokens)],
    ['OutputTokens', String(s.output_tokens)],
    ['CacheCreationTokens', String(s.cache_creation_tokens)],
    ['CacheReadTokens', String(s.cache_read_tokens)],
    ['CacheHitRate(%)', s.cache_hit_rate.toFixed(2)],
    ['StandardYieldUSD', s.standard_cost_usd.toFixed(4)],
    ['CostPer1MUSD', s.cost_per_million_usd != null ? s.cost_per_million_usd.toFixed(4) : ''],
    ['CostPer1MCNY', s.cost_per_million_cny != null ? s.cost_per_million_cny.toFixed(4) : ''],
    ['CostPerStandardUSD_USD', s.usd_per_standard_usd != null ? s.usd_per_standard_usd.toFixed(4) : ''],
    ['CostPerStandardUSD_CNY', s.cny_per_standard_usd != null ? s.cny_per_standard_usd.toFixed(4) : ''],
    ['DiscountZhe', effectiveDiscountZhe.value.toFixed(2)],
    ['EstimatedRevenue', estimation.value.revenue.toFixed(4)],
    ['EstimatedProfit', estimation.value.profit.toFixed(4)],
    ['EstimatedROI(%)', estimation.value.roi != null ? estimation.value.roi.toFixed(2) : '']
  ]

  if (kind === 'full' && overview.value.daily.length > 0) {
    rows.push([])
    rows.push(['Date', 'Requests', 'TotalTokens', 'StandardYieldUSD', 'RecordedCostCNY', 'RecordedCostUSD'])
    for (const d of overview.value.daily) {
      rows.push([
        d.date,
        String(d.requests),
        String(d.total_tokens),
        d.standard_cost_usd.toFixed(4),
        d.cost_cny.toFixed(4),
        d.cost_usd.toFixed(4)
      ])
    }
  }

  const csv = '\ufeff' + rows.map((r) => r.join(',')).join('\n')
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `cost-yield-overview-${overview.value.start_date}-${overview.value.end_date}.csv`
  link.click()
  URL.revokeObjectURL(url)
  appStore.showSuccess(t('admin.costYield.overview.exportedSummary'))
}

function formatNumber(v: number): string {
  return Number(v || 0).toLocaleString('en-US')
}

function formatUSD(v: number): string {
  return `$${Number(v || 0).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

function formatUSDFour(v: number): string {
  return `$${Number(v || 0).toLocaleString('en-US', { minimumFractionDigits: 4, maximumFractionDigits: 4 })}`
}

function formatCNY(v: number): string {
  return `¥${Number(v || 0).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

function formatCNYFour(v: number): string {
  return `¥${Number(v || 0).toLocaleString('zh-CN', { minimumFractionDigits: 4, maximumFractionDigits: 4 })}`
}

function formatMoney(v: number): string {
  return displayCurrency.value === 'CNY' ? formatCNY(v) : formatUSD(v)
}

watch(
  () => props.refreshNonce,
  () => {
    loadData()
  }
)

onMounted(() => {
  loadData()
})
</script>
