<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accountLifecycle.panorama.title')"
    width="extra-wide"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <!-- Top Controls -->
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <div class="inline-flex rounded-lg bg-gray-100 p-0.5 text-xs dark:bg-dark-800">
            <button
              v-for="d in dayOptions"
              :key="d"
              type="button"
              :class="[
                'rounded-md px-2.5 py-1 font-medium transition',
                days === d
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-500 hover:text-gray-700 dark:text-gray-400'
              ]"
              @click="changeDays(d)"
            >
              {{ t('admin.accountLifecycle.panorama.daysLabel', { days: d }) }}
            </button>
          </div>

          <div class="inline-flex rounded-lg bg-gray-100 p-0.5 text-xs dark:bg-dark-800">
            <button
              type="button"
              :class="[
                'rounded-md px-2.5 py-1 font-medium transition',
                viewMode === 'interactive'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-500 hover:text-gray-700 dark:text-gray-400'
              ]"
              @click="viewMode = 'interactive'"
            >
              {{ t('admin.accountLifecycle.panorama.modeInteractive') }}
            </button>
            <button
              type="button"
              :class="[
                'rounded-md px-2.5 py-1 font-medium transition',
                viewMode === 'png'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-500 hover:text-gray-700 dark:text-gray-400'
              ]"
              @click="switchToPng"
            >
              {{ t('admin.accountLifecycle.panorama.modePng') }}
            </button>
          </div>
        </div>

        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-secondary h-8 px-3 text-xs"
            :disabled="loadingPng"
            @click="downloadPng"
          >
            {{ t('admin.accountLifecycle.panorama.downloadPng') }}
          </button>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading" class="flex items-center justify-center py-16">
        <LoadingSpinner />
      </div>

      <div
        v-else-if="loadError"
        class="rounded-xl border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300"
      >
        {{ loadError }}
      </div>

      <!-- Mode 1: Exact WeCom PNG Preview -->
      <div v-else-if="viewMode === 'png'" class="space-y-2">
        <div class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accountLifecycle.panorama.pngHint') }}
        </div>
        <div class="overflow-auto rounded-xl border border-gray-200 bg-white p-2 dark:border-dark-700">
          <div v-if="loadingPng" class="flex items-center justify-center py-16">
            <LoadingSpinner />
          </div>
          <img
            v-else-if="pngObjectUrl"
            :src="pngObjectUrl"
            :alt="t('admin.accountLifecycle.panorama.title')"
            class="mx-auto block max-w-full rounded-lg"
          />
        </div>
      </div>

      <!-- Mode 2: Interactive Swimlane + Dual-Axis Chart -->
      <template v-else-if="panorama">
        <!-- Summary & Legend + Fixed-Height Hover Readout Bar (never wraps / shifts layout) -->
        <div class="space-y-1.5 rounded-xl border border-gray-200 bg-gray-50/70 px-3.5 py-2 text-xs dark:border-dark-700 dark:bg-dark-800/70">
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span class="font-semibold text-gray-900 dark:text-white">
              {{ t('admin.accountLifecycle.panorama.summaryLine', { total: panorama.total_accounts, days: panorama.days, rate: panorama.current_normal_rate.toFixed(1), peak: panorama.peak_normal_rate.toFixed(1) }) }}
            </span>
            <span class="inline-flex items-center gap-1 text-gray-600 dark:text-gray-300"><i class="inline-block h-2.5 w-2.5 rounded-sm bg-emerald-500" />{{ t('admin.accountLifecycle.panorama.legendNormal') }}</span>
            <span class="inline-flex items-center gap-1 text-gray-600 dark:text-gray-300"><i class="inline-block h-2.5 w-2.5 rounded-sm bg-rose-500" />{{ t('admin.accountLifecycle.panorama.legendDegraded') }}</span>
            <span class="inline-flex items-center gap-1 text-gray-600 dark:text-gray-300"><i class="inline-block h-2.5 w-2.5 rounded-sm bg-amber-400" />{{ t('admin.accountLifecycle.panorama.legendFlicker') }}</span>
            <span class="inline-flex items-center gap-1 text-gray-600 dark:text-gray-300"><i class="inline-block h-2.5 w-2.5 rounded-sm bg-gray-200 dark:bg-dark-600" />{{ t('admin.accountLifecycle.panorama.legendEmpty') }}</span>
          </div>
          <div class="flex h-5 items-center overflow-hidden border-t border-gray-200/70 pt-1 text-[11px] font-medium tabular-nums dark:border-dark-700/70">
            <span
              v-if="hoveredAccount"
              class="truncate text-indigo-700 dark:text-indigo-300"
            >
              {{ hoveredAccount.account_name }} · {{ hoveredAccount.region }} · {{ t('admin.accountLifecycle.panorama.hoverMeta', { ratio: hoveredAccount.normal_ratio.toFixed(1), cost: hoveredAccount.standard_cost.toFixed(2) }) }}
            </span>
            <span v-else class="truncate text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.panorama.clickRowHint') }}
            </span>
          </div>
        </div>

        <div v-if="panorama.groups.length === 0" class="py-12 text-center text-sm text-gray-400">
          {{ t('admin.accountLifecycle.panorama.empty') }}
        </div>

        <div v-else class="space-y-3">
          <!-- Swimlanes grouped strictly by (Plan, Region) -->
          <div
            class="rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-900/50"
            @mouseleave="hoveredAccount = null"
          >
            <div class="max-h-[420px] space-y-2.5 overflow-y-auto pr-1">
              <div
                v-for="group in panorama.groups"
                :key="group.key"
                class="flex items-stretch gap-3 border-b border-gray-100 pb-2 last:border-b-0 last:pb-0 dark:border-dark-700"
              >
                <!-- Left Group Label -->
                <div class="flex w-44 shrink-0 flex-col justify-center text-right text-xs">
                  <div class="font-semibold text-gray-800 dark:text-gray-100">
                    {{ group.plan_label }} · {{ group.region }}
                  </div>
                  <div class="text-[11px] text-gray-500 tabular-nums dark:text-gray-400">
                    {{ group.total_count }} 个 ·
                    <span :class="group.normal_rate >= 50 ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'">
                      正常 {{ group.normal_rate.toFixed(0) }}%
                    </span>
                  </div>
                </div>

                <!-- Right Account Rows (contiguous py-0.5 hit boxes eliminate inter-row jitter) -->
                <div class="flex flex-1 flex-col">
                  <button
                    v-for="acct in group.accounts"
                    :key="acct.account_id"
                    type="button"
                    class="group flex w-full items-center py-0.5 text-left focus:outline-none"
                    @mouseenter="hoveredAccount = acct"
                    @focus="hoveredAccount = acct"
                    @click="emit('select-account', acct.account_id)"
                  >
                    <span
                      :class="[
                        'relative flex h-3 w-full overflow-hidden rounded-sm bg-gray-100 transition dark:bg-dark-800',
                        hoveredAccount?.account_id === acct.account_id
                          ? 'ring-2 ring-indigo-500'
                          : 'group-hover:ring-2 group-hover:ring-indigo-400'
                      ]"
                    >
                      <span
                        v-for="(sp, idx) in accountSpans(acct)"
                        :key="idx"
                        :style="{ width: `${sp.pct}%` }"
                        :class="[
                          'h-full shrink-0',
                          sp.kind === 'normal'
                            ? 'bg-emerald-500'
                            : sp.kind === 'degraded'
                              ? 'bg-rose-500'
                              : sp.kind === 'flicker'
                                ? 'bg-amber-400'
                                : 'bg-gray-100 dark:bg-dark-800'
                        ]"
                      />
                    </span>
                  </button>
                </div>
                <div class="w-14 shrink-0" />
              </div>
            </div>

            <!-- Clear Date Tick Axis aligned with right swimlane column -->
            <div class="mt-2 flex items-center gap-3 border-t border-gray-200 pt-1.5 dark:border-dark-700">
              <div class="w-44 shrink-0 text-right text-[11px] text-gray-400">
                {{ t('admin.accountLifecycle.panorama.dateAxisLabel') }}
              </div>
              <div class="relative h-5 flex-1">
                <span
                  v-for="(tick, idx) in dateTicks"
                  :key="tick.label"
                  :style="{ left: `${tick.pct}%` }"
                  :class="[
                    'absolute whitespace-nowrap text-[11px] font-medium text-gray-600 tabular-nums dark:text-gray-300',
                    idx === 0 ? 'translate-x-0' : idx === dateTicks.length - 1 ? '-translate-x-full' : '-translate-x-1/2'
                  ]"
                >
                  {{ tick.label }}
                </span>
              </div>
              <div class="w-14 shrink-0" />
            </div>
          </div>

          <!-- Aligned Bottom Chart: Pool Normal Rate (%) + Daily Paid Output ($) -->
          <div class="rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-900/50">
            <div class="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs">
              <span class="font-semibold text-gray-800 dark:text-gray-100">
                {{ t('admin.accountLifecycle.panorama.bottomChartTitle') }}
              </span>
              <div class="flex flex-wrap items-center gap-4 text-[11px] text-gray-600 dark:text-gray-300">
                <span class="inline-flex items-center gap-1.5 font-medium"><i class="inline-block h-1 w-4 rounded-full bg-blue-700" />{{ t('admin.accountLifecycle.panorama.rateSeriesLabel') }}</span>
                <span class="inline-flex items-center gap-1.5 font-medium"><i class="inline-block h-2.5 w-3 rounded-sm border border-amber-500/80 bg-amber-400/65" />{{ t('admin.accountLifecycle.panorama.costSeriesLabel') }}</span>
                <span v-if="avgDailyCost > 0" class="inline-flex items-center gap-1.5 font-medium text-amber-700 tabular-nums dark:text-amber-400">
                  <i class="inline-block w-4 border-t-2 border-dashed border-amber-700 dark:border-amber-400" />
                  日均 ${{ Math.round(avgDailyCost).toLocaleString() }}
                </span>
              </div>
            </div>

            <!-- Aligned Plot Row (left % axis + SVG chart + right $ axis share exact h-40) -->
            <div class="flex items-stretch gap-3">
              <div class="flex h-40 w-44 shrink-0 flex-col justify-between text-right text-[11px] leading-none font-medium text-blue-700 tabular-nums dark:text-blue-400">
                <span>100%</span>
                <span>50%</span>
                <span>0%</span>
              </div>
              <div class="relative h-40 flex-1">
                <svg viewBox="0 0 1000 150" preserveAspectRatio="none" class="h-full w-full overflow-visible">
                  <!-- Horizontal guidelines (0%, 25%, 50%, 75%, 100%) -->
                  <line x1="0" y1="0" x2="1000" y2="0" stroke="currentColor" class="text-gray-200 dark:text-dark-700" stroke-dasharray="4 4" />
                  <line x1="0" y1="37.5" x2="1000" y2="37.5" stroke="currentColor" class="text-gray-100 dark:text-dark-800" stroke-dasharray="4 4" />
                  <line x1="0" y1="75" x2="1000" y2="75" stroke="currentColor" class="text-gray-200 dark:text-dark-700" stroke-dasharray="4 4" />
                  <line x1="0" y1="112.5" x2="1000" y2="112.5" stroke="currentColor" class="text-gray-100 dark:text-dark-800" stroke-dasharray="4 4" />
                  <line x1="0" y1="150" x2="1000" y2="150" stroke="currentColor" class="text-gray-300 dark:text-dark-600" />

                  <!-- Daily Paid Output Bars (Warm Amber, exact 1:1 with right $ axis) -->
                  <rect
                    v-for="bar in costBars"
                    :key="bar.date"
                    :x="bar.x"
                    :y="bar.y"
                    :width="bar.w"
                    :height="bar.h"
                    rx="2"
                    fill="#F59E0B"
                    fill-opacity="0.45"
                    stroke="#D97706"
                    stroke-opacity="0.8"
                    stroke-width="1"
                  >
                    <title>{{ bar.label }}{{ bar.isToday ? '（今日进行中）' : '' }} · ${{ bar.cost.toFixed(2) }}</title>
                  </rect>

                  <!-- Average Daily Output Reference Line -->
                  <line
                    v-if="avgCostLineY !== null"
                    x1="0"
                    :y1="avgCostLineY"
                    x2="1000"
                    :y2="avgCostLineY"
                    stroke="#B45309"
                    stroke-width="1.6"
                    stroke-dasharray="7 5"
                  />

                  <!-- Subtle Normal Rate Area + Bold Cobalt Line -->
                  <path v-if="rateAreaPath" :d="rateAreaPath" fill="#1D4ED8" fill-opacity="0.1" />
                  <path v-if="rateLinePath" :d="rateLinePath" fill="none" stroke="#1D4ED8" stroke-width="3" stroke-linejoin="round" stroke-linecap="round" />

                  <!-- Peak & Current Dots -->
                  <circle v-if="peakDot" :cx="peakDot.x" :cy="peakDot.y" r="5" fill="#10B981" stroke="#FFFFFF" stroke-width="1.5" />
                  <circle v-if="currentDot" :cx="currentDot.x" :cy="currentDot.y" r="5" fill="#EF4444" stroke="#FFFFFF" stroke-width="1.5" />
                </svg>

                <!-- Crisp non-stretched HTML tag on the left of the average output reference line (avoids right-edge dot collision) -->
                <span
                  v-if="avgCostLineTopPct !== null"
                  :style="{ top: `${avgCostLineTopPct}%` }"
                  class="pointer-events-none absolute left-1 -translate-y-full rounded bg-amber-100/95 px-1.5 py-0.5 text-[10px] font-semibold text-amber-800 shadow-sm tabular-nums dark:bg-amber-950/90 dark:text-amber-300"
                >
                  日均 ${{ Math.round(avgDailyCost).toLocaleString() }}
                </span>
              </div>
              <div class="flex h-40 w-14 shrink-0 flex-col justify-between text-left text-[11px] leading-none font-medium text-amber-600 tabular-nums dark:text-amber-400">
                <span>${{ maxDailyCostLabel }}</span>
                <span>${{ halfDailyCostLabel }}</span>
                <span>$0</span>
              </div>
            </div>

            <!-- Matching Bottom Date Labels Row -->
            <div class="mt-2 flex items-center gap-3">
              <div class="w-44 shrink-0" />
              <div class="relative h-5 flex-1">
                <span
                  v-for="(tick, idx) in dateTicks"
                  :key="`bot-${tick.label}`"
                  :style="{ left: `${tick.pct}%` }"
                  :class="[
                    'absolute whitespace-nowrap text-[11px] font-medium text-gray-500 tabular-nums dark:text-gray-400',
                    idx === 0 ? 'translate-x-0' : idx === dateTicks.length - 1 ? '-translate-x-full' : '-translate-x-1/2'
                  ]"
                >
                  {{ tick.label }}
                </span>
              </div>
              <div class="w-14 shrink-0" />
            </div>
          </div>
        </div>
      </template>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary h-9 px-4 text-sm" @click="emit('close')">
          {{ t('common.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import {
  accountLifecycleAPI,
  type AccountLifecyclePanoramaAccount,
  type AccountLifecyclePanoramaData
} from '@/api/admin/accountLifecycle'

const props = defineProps<{
  show: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'select-account', accountId: number): void
}>()

const { t } = useI18n()

const dayOptions = [14, 30, 60]
const days = ref(30)
const viewMode = ref<'interactive' | 'png'>('interactive')
const loading = ref(false)
const loadingPng = ref(false)
const loadError = ref('')
const panorama = ref<AccountLifecyclePanoramaData | null>(null)
const hoveredAccount = ref<AccountLifecyclePanoramaAccount | null>(null)
const pngObjectUrl = ref('')

function revokePngUrl() {
  if (pngObjectUrl.value) {
    URL.revokeObjectURL(pngObjectUrl.value)
    pngObjectUrl.value = ''
  }
}

async function loadPanorama() {
  loading.value = true
  loadError.value = ''
  hoveredAccount.value = null
  try {
    panorama.value = await accountLifecycleAPI.getPanorama(days.value)
  } catch (err: any) {
    loadError.value = err?.message || 'Failed to load panorama'
  } finally {
    loading.value = false
  }
}

async function loadPngBlob(): Promise<string> {
  loadingPng.value = true
  try {
    const blob = await accountLifecycleAPI.getPanoramaPngBlob(days.value)
    revokePngUrl()
    pngObjectUrl.value = URL.createObjectURL(blob)
    return pngObjectUrl.value
  } finally {
    loadingPng.value = false
  }
}

async function switchToPng() {
  viewMode.value = 'png'
  if (!pngObjectUrl.value) {
    try {
      await loadPngBlob()
    } catch (err: any) {
      loadError.value = err?.message || 'Failed to render PNG'
    }
  }
}

async function downloadPng() {
  try {
    const url = pngObjectUrl.value || (await loadPngBlob())
    const a = document.createElement('a')
    a.href = url
    a.download = `sub2api-paid-panorama-${days.value}d.png`
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
  } catch {
    // ignore
  }
}

async function changeDays(d: number) {
  if (days.value === d) return
  days.value = d
  revokePngUrl()
  await loadPanorama()
  if (viewMode.value === 'png') {
    await loadPngBlob()
  }
}

const windowBounds = computed(() => {
  const p = panorama.value
  if (!p) return { start: 0, end: 1, span: 1, tzSuffix: '+08:00', todayKey: '' }
  const start = Date.parse(p.window_start)
  const end = Date.parse(p.window_end)
  const tzMatch = p.window_end.match(/([+-]\d{2}:\d{2}|Z)$/)
  const tzSuffix = tzMatch ? tzMatch[1] : '+08:00'
  const todayKey = p.window_end.slice(0, 10)
  return { start, end, span: Math.max(1, end - start), tzSuffix, todayKey }
})

function parseBizDayStartMs(dateStr: string, tzSuffix: string): number {
  const parsed = Date.parse(`${dateStr}T00:00:00${tzSuffix}`)
  if (Number.isFinite(parsed)) return parsed
  const [y, m, d] = dateStr.split('-').map(Number)
  return new Date(y, (m || 1) - 1, d || 1, 0, 0, 0, 0).getTime()
}

function parseOffsetMs(tzSuffix: string): number {
  const m = tzSuffix.match(/^([+-])(\d{2}):(\d{2})$/)
  if (!m) return 0
  const sign = m[1] === '-' ? -1 : 1
  return sign * (Number(m[2]) * 60 + Number(m[3])) * 60_000
}

function formatBizMonthDay(ms: number, tzSuffix: string): string {
  const d = new Date(ms + parseOffsetMs(tzSuffix))
  return `${String(d.getUTCMonth() + 1).padStart(2, '0')}-${String(d.getUTCDate()).padStart(2, '0')}`
}

const dateTicks = computed(() => {
  const { start, end, span, tzSuffix, todayKey } = windowBounds.value
  if (!panorama.value || span <= 1) return []
  const stepDays = days.value <= 14 ? 2 : days.value <= 30 ? 3 : 6
  const startMs = parseBizDayStartMs(panorama.value.window_start.slice(0, 10), tzSuffix)
  let lastMs = parseBizDayStartMs(todayKey, tzSuffix)
  // Right after midnight (<6h into today), anchor the final tick on yesterday so today's date isn't stamped under yesterday's bar.
  if (end - lastMs < 6 * 3600_000 && lastMs > startMs) {
    lastMs -= 86400_000
  }
  const out: Array<{ label: string; pct: number }> = []
  for (let ms = startMs; ms <= lastMs; ms += stepDays * 86400_000) {
    const pct = Math.min(100, Math.max(0, ((ms - start) / span) * 100))
    out.push({ label: formatBizMonthDay(ms, tzSuffix), pct })
  }
  const endLabel = formatBizMonthDay(lastMs, tzSuffix)
  const endPct = Math.min(100, Math.max(0, ((lastMs - start) / span) * 100))
  if (!out.length || out[out.length - 1].label !== endLabel) {
    if (out.length && endPct - out[out.length - 1].pct < 6) {
      out.pop()
    }
    out.push({ label: endLabel, pct: endPct })
  }
  return out
})

function accountSpans(acct: AccountLifecyclePanoramaAccount) {
  const { start, end, span } = windowBounds.value
  const segs = acct.segments || []
  if (!segs.length) return [{ kind: 'empty', pct: 100 }]
  const out: Array<{ kind: 'normal' | 'degraded' | 'flicker' | 'empty'; pct: number }> = []
  let cursor = start
  for (let i = 0; i < segs.length; i++) {
    const seg = segs[i]
    const sRaw = Date.parse(seg.start)
    const eRaw = seg.end ? Date.parse(seg.end) : i + 1 < segs.length ? Date.parse(segs[i + 1].start) : end
    if (!Number.isFinite(sRaw) || !Number.isFinite(eRaw)) continue
    const s = Math.max(start, sRaw)
    const e = Math.min(end, eRaw)
    if (e <= s) continue
    if (s > cursor) {
      out.push({ kind: 'empty', pct: ((s - cursor) / span) * 100 })
    }
    const kind = seg.state === 'degraded' ? (eRaw - sRaw < 3600_000 ? 'flicker' : 'degraded') : 'normal'
    out.push({ kind, pct: ((e - s) / span) * 100 })
    cursor = Math.max(cursor, e)
  }
  if (cursor < end) {
    out.push({ kind: 'empty', pct: ((end - cursor) / span) * 100 })
  }
  return out
}

const ratePoints = computed(() => {
  const list = panorama.value?.rate_series || []
  const { start, span } = windowBounds.value
  return list.map((pt) => {
    const x = Math.min(1000, Math.max(0, ((Date.parse(pt.at) - start) / span) * 1000))
    const y = 150 - Math.min(150, Math.max(0, (pt.normal_rate / 100) * 150))
    return { x, y, rate: pt.normal_rate, at: pt.at }
  })
})

const rateLinePath = computed(() => {
  if (ratePoints.value.length < 2) return ''
  return ratePoints.value.map((p, i) => `${i === 0 ? 'M' : 'L'}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')
})

const rateAreaPath = computed(() => {
  if (ratePoints.value.length < 2) return ''
  const first = ratePoints.value[0]
  const last = ratePoints.value[ratePoints.value.length - 1]
  return `M${first.x.toFixed(1)},150 ${ratePoints.value.map((p) => `L${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')} L${last.x.toFixed(1)},150 Z`
})

const peakDot = computed(() => {
  if (!panorama.value?.peak_at) return null
  const { start, span } = windowBounds.value
  const x = Math.min(1000, Math.max(0, ((Date.parse(panorama.value.peak_at) - start) / span) * 1000))
  const y = 150 - Math.min(150, Math.max(0, (panorama.value.peak_normal_rate / 100) * 150))
  return { x, y }
})

const currentDot = computed(() => {
  if (!ratePoints.value.length) return null
  return ratePoints.value[ratePoints.value.length - 1]
})

const maxDailyCost = computed(() => {
  const costs = panorama.value?.daily_costs || []
  const raw = costs.reduce((mx, c) => Math.max(mx, c.standard_cost || 0), 0)
  if (raw <= 0) return 100
  // Add ~12% headroom so top bars sit cleanly below 100% while matching the right $ axis 1:1
  const padded = raw * 1.12
  if (padded <= 100) return Math.ceil(padded / 20) * 20
  if (padded <= 1000) return Math.ceil(padded / 100) * 100
  return Math.ceil(padded / 200) * 200
})

const avgDailyCost = computed(() => {
  const { todayKey } = windowBounds.value
  // Exclude incomplete current day from daily average so midnight partial days don't skew 日均.
  const complete = (panorama.value?.daily_costs || []).filter(
    (c) => (c.standard_cost || 0) > 0 && c.date !== todayKey
  )
  const list = complete.length
    ? complete
    : (panorama.value?.daily_costs || []).filter((c) => (c.standard_cost || 0) > 0)
  if (!list.length) return 0
  return list.reduce((acc, c) => acc + c.standard_cost, 0) / list.length
})

const avgCostLineY = computed<number | null>(() => {
  if (avgDailyCost.value <= 0 || maxDailyCost.value <= 0) return null
  const frac = Math.min(1, Math.max(0, avgDailyCost.value / maxDailyCost.value))
  return 150 * (1 - frac)
})

const avgCostLineTopPct = computed<number | null>(() => {
  if (avgCostLineY.value === null) return null
  return Math.max(12, Math.min(92, (avgCostLineY.value / 150) * 100))
})

const maxDailyCostLabel = computed(() => Math.round(maxDailyCost.value).toLocaleString())
const halfDailyCostLabel = computed(() => Math.round(maxDailyCost.value / 2).toLocaleString())

const costBars = computed(() => {
  const costs = panorama.value?.daily_costs || []
  if (!costs.length) return []
  const { start, end, span, tzSuffix, todayKey } = windowBounds.value
  const ceil = maxDailyCost.value || 1
  const out: Array<{
    date: string
    label: string
    cost: number
    isToday: boolean
    x: number
    y: number
    w: number
    h: number
  }> = []
  for (const c of costs) {
    if (!c.standard_cost || c.standard_cost <= 0) continue
    const dStart = parseBizDayStartMs(c.date, tzSuffix)
    const dEnd = dStart + 86400_000
    const s = Math.max(start, dStart)
    const e = Math.min(end, dEnd)
    if (e <= s) continue
    const x0 = ((s - start) / span) * 1000 + 2
    const x1 = ((e - start) / span) * 1000 - 2
    const isToday = c.date === todayKey
    // Skip unreadable <4px sliver right after midnight for today's partial day
    if (isToday && x1 - x0 < 4) continue
    const w = Math.max(3, x1 - x0)
    const h = Math.max(2, (c.standard_cost / ceil) * 150)
    out.push({ date: c.date, label: c.label, cost: c.standard_cost, isToday, x: x0, y: 150 - h, w, h })
  }
  return out
})

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      viewMode.value = 'interactive'
      revokePngUrl()
      loadPanorama()
    }
  }
)

onBeforeUnmount(() => {
  revokePngUrl()
})
</script>
