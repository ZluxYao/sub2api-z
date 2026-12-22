<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accountLifecycle.detail.title')"
    width="extra-wide"
    @close="handleClose"
  >
    <div class="space-y-5">
      <!-- Loading -->
      <div v-if="loading" class="flex items-center justify-center py-16">
        <LoadingSpinner />
      </div>

      <!-- Error -->
      <div
        v-else-if="loadError"
        class="rounded-xl border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300"
      >
        {{ loadError }}
      </div>

      <template v-else-if="detail">
        <!-- Identity & Stage Header -->
        <div
          class="rounded-xl border border-gray-200 bg-gradient-to-r from-gray-50 to-white p-4 dark:border-dark-700 dark:from-dark-800 dark:to-dark-800/60"
        >
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0 flex-1 space-y-1.5">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="truncate text-base font-semibold text-gray-900 dark:text-white">
                  {{ detail.profile.account_name || `#${detail.profile.account_id}` }}
                </h3>
                <span class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  #{{ detail.profile.account_id }}
                </span>
                <span
                  class="rounded-full bg-blue-50 px-2 py-0.5 text-xs font-medium text-blue-700 dark:bg-blue-900/30 dark:text-blue-300"
                >
                  {{ detail.profile.platform || '-' }} · {{ detail.profile.account_type || '-' }}
                </span>
                <span
                  v-if="detail.profile.plan_type"
                  class="rounded-full bg-indigo-50 px-2 py-0.5 text-xs font-semibold text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                >
                  {{ formatPlanLabel(detail.profile.plan_type) }}
                </span>
                <span
                  v-if="detail.profile.source_batch"
                  class="rounded-full bg-amber-50 px-2 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
                >
                  {{ detail.profile.source_batch }}
                </span>
              </div>

              <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
                <span>
                  {{ detail.profile.account_email || t('admin.accountLifecycle.meta.noEmail') }}
                </span>
                <span>
                  {{ t('admin.accountLifecycle.detail.snapshot.proxy') }}:
                  <strong class="font-medium text-gray-700 dark:text-gray-200">
                    {{ detail.profile.snapshot_proxy_name || t('admin.accountLifecycle.meta.directProxy') }}
                  </strong>
                </span>
                <span class="flex flex-wrap items-center gap-1">
                  <span>{{ t('admin.accountLifecycle.detail.snapshot.groups') }}:</span>
                  <template v-if="detail.profile.snapshot_groups?.length">
                    <span
                      v-for="g in detail.profile.snapshot_groups"
                      :key="g.id"
                      class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-700 dark:bg-dark-700 dark:text-gray-200"
                    >
                      {{ g.name }}
                    </span>
                  </template>
                  <span v-else>{{ t('admin.accountLifecycle.detail.snapshot.noGroups') }}</span>
                </span>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <span
                :class="[
                  'rounded-full px-2.5 py-1 text-xs font-semibold',
                  detail.profile.lifecycle_stage === 'archived'
                    ? 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-200'
                    : detail.profile.live_status === 'active'
                      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                      : detail.profile.live_status === 'error'
                        ? 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
                        : 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                ]"
              >
                {{
                  detail.profile.lifecycle_stage === 'archived'
                    ? t('admin.accountLifecycle.tabs.archived')
                    : detail.profile.live_status || 'active'
                }}
              </span>
              <span
                v-if="detail.profile.archive_reason"
                class="rounded-full bg-rose-100 px-2.5 py-1 text-xs font-medium text-rose-700 dark:bg-rose-900/30 dark:text-rose-300"
              >
                {{ archiveReasonLabel(detail.profile.archive_reason) }}
                <span v-if="detail.profile.archive_reason_auto" class="opacity-75">
                  ({{ t('admin.accountLifecycle.meta.autoInferred') }})
                </span>
              </span>
              <span class="rounded-full bg-primary-50 px-2.5 py-1 text-xs font-semibold text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
                {{ t('admin.accountLifecycle.meta.daysUnit', { days: detail.profile.survival_days }) }}
                ·
                {{ t('admin.accountLifecycle.meta.activeDaysHint', { days: detail.lifetime.active_days }) }}
              </span>
              <span
                v-if="detail.degradation && detail.degradation.monitor_status && detail.degradation.monitor_status !== 'unknown'"
                :class="['rounded-full px-2.5 py-1 text-xs font-semibold', monitorBadgeClass(detail.degradation.monitor_status)]"
              >
                {{ monitorStatusLabel(detail.degradation.monitor_status) }}
              </span>
            </div>
          </div>

          <!-- Milestones strip -->
          <div class="mt-3 grid grid-cols-2 gap-2 border-t border-gray-200/80 pt-3 sm:grid-cols-3 lg:grid-cols-6 dark:border-dark-700">
            <div v-for="m in milestones" :key="m.label" class="rounded-lg bg-white/80 px-2.5 py-1.5 dark:bg-dark-900/50">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ m.label }}</div>
              <div class="mt-0.5 truncate text-xs font-medium text-gray-900 dark:text-gray-100" :title="m.value">
                {{ m.value }}
              </div>
            </div>
          </div>

          <!-- Last error callout if present -->
          <div
            v-if="detail.profile.live_error_message || detail.profile.snapshot_error_message"
            class="mt-3 rounded-lg border border-red-200/80 bg-red-50/70 px-3 py-2 text-xs text-red-700 dark:border-red-900/40 dark:bg-red-950/30 dark:text-red-300"
          >
            <span class="font-semibold">{{ t('admin.accountLifecycle.detail.snapshot.lastError') }}: </span>
            <span class="break-all">{{ detail.profile.live_error_message || detail.profile.snapshot_error_message }}</span>
          </div>
        </div>

        <!-- Full Lifecycle Journey Card: Plan Upgrades (Free -> Plus -> Pro) + Normal/Degraded Full Process -->
        <div class="card p-4 space-y-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.accountLifecycle.detail.journey.title') }}
            </h4>
            <button
              v-if="!editingPlanHistory"
              type="button"
              class="btn btn-secondary h-7 px-2.5 text-xs"
              @click="startEditPlanHistory"
            >
              {{ t('admin.accountLifecycle.detail.journey.editPlanPath') }}
            </button>
          </div>

          <!-- Part A: Plan Upgrade Path -->
          <div class="space-y-2">
            <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.detail.journey.planPathTitle') }}
            </div>

            <div
              v-if="planJourneyDisplay.length > 0 && !editingPlanHistory"
              class="flex flex-wrap items-center gap-1.5"
            >
              <template v-for="(stage, idx) in planJourneyDisplay" :key="`${stage.plan}-${stage.at}-${idx}`">
                <span v-if="idx > 0" class="text-xs font-semibold text-gray-400 dark:text-gray-500">→</span>
                <div
                  :class="[
                    'inline-flex flex-col rounded-lg border px-2.5 py-1.5 text-xs',
                    stage.isCurrent
                      ? 'border-indigo-300 bg-indigo-50/90 text-indigo-900 dark:border-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-200'
                      : 'border-gray-200 bg-gray-50 text-gray-700 dark:border-dark-600 dark:bg-dark-800/70 dark:text-gray-200'
                  ]"
                >
                  <div class="flex items-center gap-1.5">
                    <span :class="['h-2.5 w-2.5 rounded-full', planDotClass(stage.plan)]" />
                    <span class="font-semibold">{{ formatPlanLabel(stage.plan) }}</span>
                    <span
                      v-if="stage.isCurrent"
                      class="rounded bg-indigo-600 px-1 py-0.5 text-[10px] font-medium leading-none text-white"
                    >
                      {{ t('admin.accountLifecycle.detail.journey.currentTag') }}
                    </span>
                    <span v-if="stage.durationText" class="text-[11px] opacity-75">
                      {{ stage.durationText }}
                    </span>
                    <span
                      v-if="stage.standardCost > 0"
                      class="font-semibold text-emerald-700 dark:text-emerald-400"
                    >
                      ${{ formatCost(stage.standardCost) }}
                    </span>
                  </div>
                  <div class="mt-0.5 flex items-center gap-1.5 text-[10px] opacity-70">
                    <span>{{ formatDateOnly(stage.at) }}{{ stage.end ? ` ~ ${formatDateOnly(stage.end)}` : '' }}</span>
                    <span v-if="stage.note" class="max-w-[140px] truncate" :title="stage.note">· {{ stage.note }}</span>
                  </div>
                </div>
              </template>
              <template v-if="detail.profile.lifecycle_stage === 'archived'">
                <span class="text-xs font-semibold text-gray-400 dark:text-gray-500">→</span>
                <div class="inline-flex flex-col rounded-lg border border-rose-200 bg-rose-50 px-2.5 py-1.5 text-xs text-rose-800 dark:border-rose-900/50 dark:bg-rose-950/30 dark:text-rose-300">
                  <span class="font-semibold">{{ archiveReasonLabel(detail.profile.archive_reason) }}</span>
                  <span class="mt-0.5 text-[10px] opacity-75">{{ formatDateOnly(detail.profile.archived_at) }}</span>
                </div>
              </template>
            </div>
            <div v-else-if="!editingPlanHistory" class="text-xs text-gray-400">
              {{ t('admin.accountLifecycle.detail.journey.planEmpty') }}
            </div>

            <!-- Inline Plan History Editor -->
            <div
              v-if="editingPlanHistory"
              class="space-y-2.5 rounded-xl border border-indigo-200/80 bg-indigo-50/40 p-3 dark:border-indigo-900/50 dark:bg-indigo-950/20"
            >
              <div
                v-if="planSaveError"
                class="rounded-lg border border-red-200 bg-red-50 px-3 py-1.5 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300"
              >
                {{ planSaveError }}
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  class="btn btn-secondary h-7 px-2.5 text-[11px]"
                  @click="applyPlanPreset(['free', 'plus', 'pro200'])"
                >
                  {{ t('admin.accountLifecycle.detail.journey.presetFreePlusPro') }}
                </button>
                <button
                  type="button"
                  class="btn btn-secondary h-7 px-2.5 text-[11px]"
                  @click="applyPlanPreset(['free', 'plus', 'pro500'])"
                >
                  {{ t('admin.accountLifecycle.detail.journey.presetFreePlusPro500') }}
                </button>
                <button
                  type="button"
                  class="btn btn-secondary h-7 px-2.5 text-[11px]"
                  @click="applyPlanPreset(['plus', 'free'])"
                >
                  {{ t('admin.accountLifecycle.detail.journey.presetPlusToFree') }}
                </button>
                <button type="button" class="btn btn-secondary h-7 px-2.5 text-[11px]" @click="addPlanDraftRow">
                  + {{ t('admin.accountLifecycle.detail.journey.addPlanStage') }}
                </button>
              </div>
              <div class="space-y-2">
                <div
                  v-for="(row, idx) in planHistoryDraft"
                  :key="idx"
                  class="flex flex-wrap items-center gap-2"
                >
                  <select v-model="row.plan" class="input h-8 w-32 text-xs">
                    <option v-for="opt in planTierOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </option>
                  </select>
                  <input v-model="row.at" type="date" class="input h-8 w-36 text-xs" />
                  <input
                    v-model.trim="row.note"
                    type="text"
                    class="input h-8 min-w-[140px] flex-1 text-xs"
                    :placeholder="t('admin.accountLifecycle.detail.journey.planNotePlaceholder')"
                  />
                  <button
                    type="button"
                    class="rounded-lg px-2 py-1 text-xs text-rose-600 hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-950/40"
                    @click="removePlanDraftRow(idx)"
                  >
                    ×
                  </button>
                </div>
              </div>
              <div class="flex items-center justify-end gap-2 pt-1">
                <button
                  type="button"
                  class="btn btn-secondary h-8 px-3 text-xs"
                  :disabled="savingPlanHistory"
                  @click="cancelEditPlanHistory"
                >
                  {{ t('admin.accountLifecycle.actions.cancel') }}
                </button>
                <button
                  type="button"
                  class="btn btn-primary h-8 px-3 text-xs"
                  :disabled="savingPlanHistory"
                  @click="savePlanHistory"
                >
                  {{ t('admin.accountLifecycle.actions.saveProfile') }}
                </button>
              </div>
            </div>
          </div>

          <!-- Part B: Dual-Track Daily Health Grid (Plan Track + Daily IQ Cells, zero floating tooltip clutter) -->
          <div
            v-if="dailyHealthList.length > 0"
            class="space-y-2 border-t border-gray-100 pt-3 dark:border-dark-700"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.accountLifecycle.detail.journey.dailyHealthTitle') }}
              </span>
              <span
                v-if="activeDailyCell"
                class="rounded-md bg-gray-100 px-2.5 py-1 text-[11px] font-medium text-gray-700 tabular-nums dark:bg-dark-800 dark:text-gray-200"
              >
                {{ formatDailyReadout(activeDailyCell) }}
              </span>
            </div>

            <div class="space-y-1">
              <!-- Upper thin plan ribbon aligned day-for-day -->
              <div class="flex w-full gap-0.5">
                <div
                  v-for="cell in dailyHealthList"
                  :key="`plan-${cell.date}`"
                  :class="['h-2 flex-1 rounded-sm transition-opacity', planDotClass(cell.plan_type), hoveredDayDate === cell.date ? 'opacity-100 ring-1 ring-gray-700 dark:ring-white' : 'opacity-95']"
                  @mouseenter="hoveredDayDate = cell.date"
                  @click="hoveredDayDate = cell.date"
                />
              </div>
              <!-- Lower daily IQ status bars (Uptime style) -->
              <div class="flex w-full gap-0.5">
                <button
                  v-for="cell in dailyHealthList"
                  :key="`iq-${cell.date}`"
                  type="button"
                  :aria-label="formatDailyReadout(cell)"
                  :class="[
                    'h-7 flex-1 rounded-sm transition-transform',
                    dailyCellClass(cell.status),
                    hoveredDayDate === cell.date ? 'scale-y-110 ring-2 ring-gray-900/30 dark:ring-white/50' : 'opacity-90 hover:opacity-100'
                  ]"
                  @mouseenter="hoveredDayDate = cell.date"
                  @focus="hoveredDayDate = cell.date"
                  @click="hoveredDayDate = cell.date"
                />
              </div>
              <!-- Aligned Continuous Proportional Green/Red Bar (exact same day-axis as the cells above) -->
              <div
                v-if="alignedContinuousSpans.length > 0"
                class="flex h-3 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700"
              >
                <span
                  v-for="(span, idx) in alignedContinuousSpans"
                  :key="`aligned-bar-${timelineMode}-${idx}`"
                  :style="{ width: `${span.pct}%` }"
                  :title="span.tooltip"
                  :class="[
                    'h-full shrink-0 transition-opacity hover:opacity-85',
                    span.state === 'degraded'
                      ? 'bg-rose-500'
                      : span.state === 'normal'
                        ? 'bg-emerald-500'
                        : 'bg-gray-200 dark:bg-dark-700'
                  ]"
                />
              </div>
              <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-[11px] text-gray-400">
                <span>{{ dailyHealthList[0].label }}</span>
                <div class="flex flex-wrap items-center gap-3 text-[10px]">
                  <span class="inline-flex items-center gap-1"><i class="inline-block h-2 w-2 rounded-sm bg-emerald-500" />{{ t('admin.accountLifecycle.detail.journey.dailyNormal') }}</span>
                  <span class="inline-flex items-center gap-1"><i class="inline-block h-2 w-2 rounded-sm bg-amber-400" />{{ t('admin.accountLifecycle.detail.journey.dailyMixed') }}</span>
                  <span class="inline-flex items-center gap-1"><i class="inline-block h-2 w-2 rounded-sm bg-rose-500" />{{ t('admin.accountLifecycle.detail.journey.dailyDegraded') }}</span>
                  <span class="inline-flex items-center gap-1"><i class="inline-block h-2 w-2 rounded-sm bg-gray-200 dark:bg-dark-600" />{{ t('admin.accountLifecycle.detail.journey.dailyNone') }}</span>
                </div>
                <span>{{ dailyHealthList[dailyHealthList.length - 1].label }}</span>
              </div>
            </div>
          </div>

          <!-- Part C: Mainline Normal / Degraded Phase List (Default merges <1h jitters) -->
          <div class="space-y-3 border-t border-gray-100 pt-3 dark:border-dark-700">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.detail.journey.processTitle') }}
                </span>
                <span
                  v-if="detail.degradation"
                  :class="['rounded-full px-2 py-0.5 text-[11px] font-semibold', monitorBadgeClass(detail.degradation.monitor_status)]"
                >
                  {{ monitorStatusLabel(detail.degradation.monitor_status) }}
                </span>
                <span
                  v-if="detail.degradation?.region"
                  class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                >
                  {{ detail.degradation.region }}
                </span>
              </div>
              <div v-if="rawProcessSegments.length > 0" class="inline-flex rounded-lg bg-gray-100 p-0.5 text-[11px] dark:bg-dark-800">
                <button
                  type="button"
                  :class="[
                    'rounded-md px-2 py-1 font-medium transition',
                    timelineMode === 'merged'
                      ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                      : 'text-gray-500 hover:text-gray-700 dark:text-gray-400'
                  ]"
                  @click="timelineMode = 'merged'"
                >
                  {{ t('admin.accountLifecycle.detail.journey.modeMerged', { count: mergedProcessSegments.length }) }}
                </button>
                <button
                  type="button"
                  :class="[
                    'rounded-md px-2 py-1 font-medium transition',
                    timelineMode === 'raw'
                      ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                      : 'text-gray-500 hover:text-gray-700 dark:text-gray-400'
                  ]"
                  @click="timelineMode = 'raw'"
                >
                  {{ t('admin.accountLifecycle.detail.journey.modeRaw', { count: rawProcessSegments.length }) }}
                </button>
              </div>
            </div>

            <template v-if="activeProcessSegments.length > 0">
              <!-- Fallback Continuous Proportional Bar when daily_health grid is absent -->
              <div v-if="dailyHealthList.length === 0" class="space-y-1">
                <div class="flex h-3.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
                  <span
                    v-for="(seg, idx) in activeProcessSegments"
                    :key="`fullbar-${timelineMode}-${idx}`"
                    :style="{ flexGrow: seg.shareWeight }"
                    :title="seg.tooltip"
                    :class="[
                      'h-full transition-opacity hover:opacity-85',
                      seg.state === 'degraded' ? 'bg-rose-500' : 'bg-emerald-500',
                      idx > 0 ? 'border-l border-white/50 dark:border-dark-900/50' : ''
                    ]"
                  />
                </div>
                <div class="flex items-center justify-between text-[11px] text-gray-400">
                  <span>{{ formatShortDateTime(activeProcessSegments[0].start) }}</span>
                  <span>
                    {{
                      detail.profile.archived_at
                        ? formatShortDateTime(detail.profile.archived_at)
                        : t('admin.accountLifecycle.detail.journey.toNow')
                    }}
                  </span>
                </div>
              </div>

              <!-- 4 Process Metrics -->
              <div class="grid grid-cols-2 gap-2.5 sm:grid-cols-4 text-xs">
                <div class="rounded-lg bg-emerald-50/70 px-3 py-2 dark:bg-emerald-950/25">
                  <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.journey.normalTotal') }}</div>
                  <div class="mt-0.5 text-sm font-bold text-emerald-700 dark:text-emerald-400">
                    {{ formatShortSpan(detail.degradation?.total_normal_seconds || 0) }}
                  </div>
                </div>
                <div class="rounded-lg bg-rose-50/70 px-3 py-2 dark:bg-rose-950/25">
                  <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.journey.degradedTotal') }}</div>
                  <div class="mt-0.5 text-sm font-bold text-rose-700 dark:text-rose-400">
                    {{ formatShortSpan(detail.degradation?.total_degraded_seconds || 0) }}
                  </div>
                </div>
                <div class="rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-800/70">
                  <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.journey.normalRatio') }}</div>
                  <div class="mt-0.5 text-sm font-bold text-indigo-600 dark:text-indigo-400">
                    {{ formatPercent(detail.degradation?.normal_time_ratio ?? null) }}
                  </div>
                </div>
                <div class="rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-800/70">
                  <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.journey.transitions') }}</div>
                  <div class="mt-0.5 text-sm font-bold text-gray-800 dark:text-gray-200">
                    {{
                      t('admin.accountLifecycle.detail.journey.transitionsValue', {
                        switches: Math.max(0, activeProcessSegments.length - 1),
                        segments: activeProcessSegments.length
                      })
                    }}
                  </div>
                </div>
              </div>

              <!-- Clean Vertical Phase List (replaces multi-row bubble wall) -->
              <div class="max-h-64 divide-y divide-gray-100 overflow-y-auto rounded-lg border border-gray-100 dark:divide-dark-700 dark:border-dark-700">
                <div
                  v-for="(seg, idx) in activeProcessSegments"
                  :key="`phase-${timelineMode}-${idx}`"
                  class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs hover:bg-gray-50/80 dark:hover:bg-dark-800/60"
                >
                  <div class="flex items-center gap-2.5 min-w-[220px]">
                    <span
                      :class="[
                        'inline-flex w-12 justify-center rounded-full py-0.5 text-[11px] font-semibold',
                        seg.state === 'degraded'
                          ? 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
                          : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                      ]"
                    >
                      {{ seg.label }}
                    </span>
                    <span class="font-mono text-[11px] text-gray-600 tabular-nums dark:text-gray-300">
                      {{ formatShortDateTime(seg.start) }} ~ {{ seg.isCurrent ? t('admin.accountLifecycle.detail.journey.toNow') : formatShortDateTime(seg.end) }}
                    </span>
                    <span
                      v-if="seg.isCurrent"
                      class="rounded bg-indigo-600 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white"
                    >
                      {{ t('admin.accountLifecycle.detail.journey.currentTag') }}
                    </span>
                  </div>

                  <div class="flex items-center gap-3">
                    <div class="hidden h-1.5 w-24 overflow-hidden rounded-full bg-gray-100 sm:block dark:bg-dark-700">
                      <div
                        :style="{ width: `${Math.min(100, Math.max(8, Math.round(seg.weight * 100)))}%` }"
                        :class="['h-full rounded-full', seg.state === 'degraded' ? 'bg-rose-500' : 'bg-emerald-500']"
                      />
                    </div>
                    <span class="w-20 text-right font-semibold text-gray-800 tabular-nums dark:text-gray-100">
                      {{ seg.durationText }}
                    </span>
                    <span class="min-w-[115px] text-right text-[11px] text-gray-500 dark:text-gray-400">
                      {{ seg.rounds }} 轮<template v-if="seg.absorbed_jitters"> · {{ t('admin.accountLifecycle.detail.journey.absorbedJitters', { count: seg.absorbed_jitters }) }}</template>
                    </span>
                  </div>
                </div>
              </div>
            </template>
            <div v-else class="text-xs text-gray-400">
              {{ t('admin.accountLifecycle.detail.journey.processEmpty') }}
            </div>

            <!-- Compact IQ Probe Stats + Recent 15-Round Bars -->
            <div
              v-if="detail.degradation && (detail.degradation.recent_runs?.length || detail.degradation.total_probe_runs > 0)"
              class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 pt-2.5 text-xs dark:border-dark-700"
            >
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.detail.degradation.recentBars') }}:
                </span>
                <div v-if="detail.degradation.recent_runs?.length" class="flex flex-wrap items-center gap-1">
                  <span
                    v-for="run in detail.degradation.recent_runs"
                    :key="run.id"
                    :title="`${run.round_result} · ${run.model || '-'} · ${run.duration_ms}ms · ${formatDateTime(run.created_at)}`"
                    :class="['inline-block h-4 w-2.5 rounded-sm', runBarClass(run.round_result)]"
                  />
                </div>
                <span v-else class="text-gray-400">{{ t('admin.accountLifecycle.detail.degradation.noData') }}</span>
              </div>
              <div class="flex flex-wrap items-center gap-3 text-gray-500 dark:text-gray-400">
                <span>
                  {{ t('admin.accountLifecycle.detail.degradation.passRate') }}:
                  <strong class="text-emerald-600 dark:text-emerald-400">{{ formatPercent(detail.degradation.probe_pass_rate) }}</strong>
                </span>
                <span>
                  {{ t('admin.accountLifecycle.detail.degradation.streakDays') }}:
                  <strong class="text-indigo-600 dark:text-indigo-400">{{ t('admin.accountLifecycle.meta.daysUnit', { days: detail.degradation.normal_streak_days }) }}</strong>
                </span>
                <span v-if="detail.degradation.last_degraded_at">
                  {{ t('admin.accountLifecycle.detail.degradation.lastDegraded') }}:
                  <strong class="text-gray-700 dark:text-gray-200">{{ formatShortDateTime(detail.degradation.last_degraded_at) }}</strong>
                </span>
              </div>
            </div>
          </div>
        </div>

        <!-- Same-email related history -->
        <div
          v-if="detail.related_accounts?.length"
          class="rounded-xl border border-indigo-200/70 bg-indigo-50/50 p-3 dark:border-indigo-900/40 dark:bg-indigo-950/20"
        >
          <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs font-semibold text-indigo-800 dark:text-indigo-300">
              {{ t('admin.accountLifecycle.detail.relatedTitle', { email: detail.profile.account_email }) }}
            </span>
            <span class="text-[11px] text-indigo-600/80 dark:text-indigo-400">
              {{ t('admin.accountLifecycle.detail.relatedHint') }}
            </span>
          </div>
          <div class="flex flex-wrap gap-2">
            <button
              v-for="rel in detail.related_accounts"
              :key="rel.account_id"
              type="button"
              class="inline-flex items-center gap-2 rounded-lg border border-indigo-200 bg-white px-2.5 py-1.5 text-xs transition hover:border-indigo-400 hover:bg-indigo-50 dark:border-indigo-800/60 dark:bg-dark-800 dark:hover:bg-dark-700"
              @click="switchAccount(rel.account_id)"
            >
              <span class="font-mono font-medium text-gray-800 dark:text-gray-200">#{{ rel.account_id }}</span>
              <span class="max-w-[140px] truncate text-gray-700 dark:text-gray-300">{{ rel.account_name }}</span>
              <span
                :class="[
                  'rounded px-1.5 py-0.5 text-[10px] font-medium',
                  rel.lifecycle_stage === 'archived'
                    ? 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
                    : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                ]"
              >
                {{ rel.lifecycle_stage === 'archived' ? archiveReasonLabel(rel.archive_reason) : t('admin.accountLifecycle.tabs.active') }}
              </span>
              <span class="text-gray-500 dark:text-gray-400">
                {{ t('admin.accountLifecycle.meta.daysUnit', { days: rel.survival_days }) }} · ${{ formatCost(rel.standard_cost) }}
              </span>
            </button>
          </div>
        </div>

        <!-- Range selector + Lifetime quick strip -->
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="opt in rangeOptions"
              :key="opt.value"
              type="button"
              :class="[
                'rounded-lg px-3 py-1.5 text-xs font-medium transition',
                selectedRange === opt.value
                  ? 'bg-primary-600 text-white shadow-sm'
                  : 'bg-gray-100 text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600'
              ]"
              @click="selectRange(opt.value)"
            >
              {{ opt.label }}
            </button>
            <template v-if="selectedRange === 'custom'">
              <input v-model="customStart" type="date" class="input h-8 w-36 py-1 text-xs" />
              <span class="text-xs text-gray-400">-</span>
              <input v-model="customEnd" type="date" class="input h-8 w-36 py-1 text-xs" />
              <button type="button" class="btn btn-primary h-8 px-3 py-1 text-xs" @click="loadDetail">
                {{ t('admin.accountLifecycle.actions.applyCustomRange') }}
              </button>
            </template>
          </div>

          <div
            v-if="selectedRange !== 'all'"
            class="flex flex-wrap items-center gap-3 rounded-lg bg-gray-100/80 px-3 py-1.5 text-xs text-gray-600 dark:bg-dark-700/70 dark:text-gray-300"
          >
            <span class="font-semibold text-gray-800 dark:text-gray-100">
              {{ t('admin.accountLifecycle.detail.lifetimeStrip') }}:
            </span>
            <span>${{ formatCost(detail.lifetime.standard_cost) }}</span>
            <span>{{ formatTokens(detail.lifetime.total_tokens) }} tok</span>
            <span>{{ formatPercent(detail.lifetime.effective_success_rate) }}</span>
          </div>
        </div>

        <!-- 4 Core KPI Cards -->
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
          <!-- Cost & ROI -->
          <div class="card p-4">
            <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.detail.cards.standardCost') }}
            </div>
            <div class="mt-1 text-2xl font-bold text-emerald-600 dark:text-emerald-400">
              ${{ formatCost(detail.summary.standard_cost) }}
            </div>
            <div class="mt-2 space-y-1 text-xs text-gray-600 dark:text-gray-300">
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.userCost') }}</span>
                <span class="font-medium">${{ formatCost(detail.summary.user_cost) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.accountCost') }}</span>
                <span class="font-medium">${{ formatCost(detail.summary.account_cost) }}</span>
              </div>
              <div v-if="detail.summary.roi_multiple !== null" class="flex justify-between pt-1 border-t border-gray-100 dark:border-dark-700">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.roiMultiple') }}</span>
                <span class="font-semibold text-primary-600 dark:text-primary-400">
                  {{ detail.summary.roi_multiple.toFixed(2) }}x
                </span>
              </div>
            </div>
          </div>

          <!-- Token Breakdown -->
          <div class="card p-4">
            <div class="flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.accountLifecycle.detail.cards.totalTokens') }}
              </span>
              <span
                v-if="detail.summary.cache_hit_rate !== null"
                class="rounded-full bg-teal-50 px-2 py-0.5 text-[11px] font-semibold text-teal-700 dark:bg-teal-900/30 dark:text-teal-300"
              >
                {{ t('admin.accountLifecycle.detail.cards.cacheHitRate') }} {{ formatPercent(detail.summary.cache_hit_rate) }}
              </span>
            </div>
            <div class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">
              {{ formatTokens(detail.summary.total_tokens) }}
            </div>
            <div class="mt-2 grid grid-cols-2 gap-x-3 gap-y-1 text-xs text-gray-600 dark:text-gray-300">
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.inputTokens') }}</span>
                <span class="font-medium">{{ formatTokens(detail.summary.input_tokens) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.outputTokens') }}</span>
                <span class="font-medium">{{ formatTokens(detail.summary.output_tokens) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.cacheRead') }}</span>
                <span class="font-medium">{{ formatTokens(detail.summary.cache_read_tokens) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.cacheCreate') }}</span>
                <span class="font-medium">{{ formatTokens(detail.summary.cache_creation_tokens) }}</span>
              </div>
            </div>
          </div>

          <!-- Success Rate & Performance -->
          <div class="card p-4">
            <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.detail.cards.effectiveRate') }}
            </div>
            <div :class="['mt-1 text-2xl font-bold', successRateColor(detail.summary.effective_success_rate)]">
              {{ formatPercent(detail.summary.effective_success_rate) }}
            </div>
            <div class="mt-2 space-y-1 text-xs text-gray-600 dark:text-gray-300">
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.totalRate') }}</span>
                <span class="font-medium">{{ formatPercent(detail.summary.total_success_rate) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.successRequests') }}</span>
                <span class="font-medium">{{ formatNumber(detail.summary.success_requests) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accountLifecycle.detail.cards.avgTtft') }} / {{ t('admin.accountLifecycle.detail.cards.avgDuration') }}</span>
                <span class="font-medium">{{ formatDuration(detail.summary.avg_first_token_ms) }} / {{ formatDuration(detail.summary.avg_duration_ms) }}</span>
              </div>
              <div v-if="detail.summary.model_mismatch_count > 0" class="flex justify-between text-amber-600 dark:text-amber-400">
                <span>{{ t('admin.accountLifecycle.detail.cards.modelMismatch') }}</span>
                <span class="font-semibold">{{ formatNumber(detail.summary.model_mismatch_count) }}</span>
              </div>
            </div>
          </div>

          <!-- Error Breakdown -->
          <div class="card p-4">
            <div class="flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.accountLifecycle.detail.cards.errorBreakdown') }}
              </span>
              <span class="text-xs font-semibold text-gray-700 dark:text-gray-200">
                {{ formatNumber(detail.summary.error_total) }}
              </span>
            </div>
            <div class="mt-3 grid grid-cols-3 gap-2">
              <div
                v-for="errItem in errorBreakdownItems"
                :key="errItem.label"
                :class="[
                  'rounded-lg px-2 py-1.5 text-center',
                  errItem.count > 0 ? errItem.activeClass : 'bg-gray-100/70 text-gray-400 dark:bg-dark-700/60 dark:text-gray-500'
                ]"
              >
                <div class="text-[11px] font-medium">{{ errItem.label }}</div>
                <div class="text-sm font-bold">{{ formatNumber(errItem.count) }}</div>
              </div>
            </div>
          </div>
        </div>

        <!-- Daily Trend Chart -->
        <div class="card p-4">
          <h4 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.accountLifecycle.detail.trendTitle') }}
          </h4>
          <div class="h-64">
            <Line v-if="trendChartData" :data="trendChartData" :options="lineChartOptions" />
            <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.detail.noTrendData') }}
            </div>
          </div>
        </div>

        <!-- Models & Endpoints -->
        <ModelDistributionChart v-if="detail.models?.length" :model-stats="detail.models" :loading="false" />
        <div v-if="detail.endpoints?.length || detail.upstream_endpoints?.length" class="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <EndpointDistributionChart
            v-if="detail.endpoints?.length"
            :endpoint-stats="detail.endpoints"
            :loading="false"
            :title="t('usage.inboundEndpoint')"
          />
          <EndpointDistributionChart
            v-if="detail.upstream_endpoints?.length"
            :endpoint-stats="detail.upstream_endpoints"
            :loading="false"
            :title="t('usage.upstreamEndpoint')"
          />
        </div>

        <!-- Bottom Two Columns: Timeline + Review Profile Form -->
        <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <!-- Event Timeline -->
          <div class="card flex flex-col p-4">
            <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
              <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ t('admin.accountLifecycle.detail.eventsTitle') }}
                <span class="ml-1 text-xs font-normal text-gray-400">({{ filteredEvents.length }}/{{ detail.events_total }})</span>
              </h4>
              <div class="inline-flex flex-wrap items-center gap-1 rounded-lg bg-gray-100 p-0.5 text-[11px] dark:bg-dark-800">
                <button
                  v-for="f in eventFilterTabs"
                  :key="f.value"
                  type="button"
                  :class="[
                    'rounded-md px-2 py-0.5 font-medium transition',
                    eventFilter === f.value
                      ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                      : 'text-gray-500 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
                  ]"
                  @click="eventFilter = f.value"
                >
                  {{ f.label }}
                </button>
              </div>
            </div>
            <p class="mb-3 text-[11px] text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.detail.degradationSlotHint') }}
            </p>
            <div v-if="filteredEvents.length" class="max-h-80 space-y-3 overflow-y-auto pr-1">
              <div
                v-for="ev in filteredEvents"
                :key="ev.id"
                class="relative border-l-2 border-gray-200 pl-3.5 dark:border-dark-600"
              >
                <span
                  :class="[
                    'absolute -left-[5px] top-1.5 h-2 w-2 rounded-full',
                    eventDotClass(ev.severity)
                  ]"
                />
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex items-center gap-1.5">
                    <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
                      {{ eventTypeLabel(ev.event_type) }}
                    </span>
                    <span class="text-xs font-semibold text-gray-900 dark:text-gray-100">{{ ev.title }}</span>
                  </div>
                  <span class="text-[11px] text-gray-400">{{ formatDateTime(ev.occurred_at) }}</span>
                </div>
                <p v-if="ev.detail" class="mt-0.5 break-all text-xs text-gray-600 dark:text-gray-300">
                  {{ ev.detail }}
                </p>
              </div>
            </div>
            <div v-else class="py-8 text-center text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.detail.eventsEmpty') }}
            </div>
          </div>

          <!-- Post-Mortem & Asset Metadata Editor -->
          <div class="card p-4">
            <div class="mb-3 flex items-center justify-between">
              <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ t('admin.accountLifecycle.detail.profileSection') }}
              </h4>
              <button
                v-if="!editingProfile"
                type="button"
                class="btn btn-secondary h-8 px-3 text-xs"
                @click="startEditProfile"
              >
                {{ t('admin.accountLifecycle.actions.editProfile') }}
              </button>
            </div>

            <div
              v-if="saveError"
              class="mb-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300"
            >
              {{ saveError }}
            </div>

            <div class="space-y-3">
              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.archiveReason') }}</label>
                  <select v-model="draft.archive_reason" class="input text-xs" :disabled="!editingProfile">
                    <option v-for="r in archiveReasonOptions" :key="r.value" :value="r.value">
                      {{ r.label }}
                    </option>
                  </select>
                </div>
                <div>
                  <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.registeredAt') }}</label>
                  <input v-model="draft.registered_at" type="date" class="input text-xs" :disabled="!editingProfile" />
                </div>
              </div>

              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.upgradeStatus') }}</label>
                  <input
                    v-model.trim="draft.upgrade_status"
                    type="text"
                    class="input text-xs"
                    :disabled="!editingProfile"
                    :placeholder="t('admin.accountLifecycle.detail.fields.upgradeStatusPlaceholder')"
                  />
                </div>
                <div>
                  <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.sourceBatch') }}</label>
                  <input
                    v-model.trim="draft.source_batch"
                    type="text"
                    class="input text-xs"
                    :disabled="!editingProfile"
                    :placeholder="t('admin.accountLifecycle.detail.fields.sourceBatchPlaceholder')"
                  />
                </div>
              </div>

              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.monthlyCost') }}</label>
                  <div class="flex gap-2">
                    <input
                      v-model="draft.monthly_cost"
                      type="number"
                      min="0"
                      step="0.01"
                      class="input flex-1 text-xs"
                      :disabled="!editingProfile"
                      :placeholder="t('admin.accountLifecycle.detail.fields.monthlyCostPlaceholder')"
                    />
                    <select v-model="draft.monthly_cost_currency" class="input w-24 text-xs" :disabled="!editingProfile">
                      <option value="USD">USD</option>
                      <option value="CNY">CNY</option>
                    </select>
                  </div>
                </div>
                <div>
                  <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.accountEmail') }}</label>
                  <input
                    v-model.trim="draft.account_email"
                    type="text"
                    class="input text-xs"
                    :disabled="!editingProfile"
                    :placeholder="t('admin.accountLifecycle.detail.fields.accountEmailPlaceholder')"
                  />
                </div>
              </div>

              <div>
                <label class="input-label text-xs">{{ t('admin.accountLifecycle.detail.fields.reviewNotes') }}</label>
                <textarea
                  v-model="draft.review_notes"
                  rows="3"
                  class="input text-xs"
                  :disabled="!editingProfile"
                  :placeholder="t('admin.accountLifecycle.detail.fields.reviewNotesPlaceholder')"
                />
              </div>

              <div v-if="editingProfile" class="flex items-center justify-end gap-2 pt-1">
                <button type="button" class="btn btn-secondary h-8 px-3 text-xs" :disabled="savingProfile" @click="cancelEditProfile">
                  {{ t('admin.accountLifecycle.actions.cancel') }}
                </button>
                <button type="button" class="btn btn-primary h-8 px-3 text-xs" :disabled="savingProfile" @click="saveProfile">
                  {{ t('admin.accountLifecycle.actions.saveProfile') }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button
          type="button"
          class="rounded-lg bg-gray-100 px-4 py-2 text-sm font-medium text-gray-700 transition-colors hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-300 dark:hover:bg-dark-500"
          @click="handleClose"
        >
          {{ t('common.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Title,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import EndpointDistributionChart from '@/components/charts/EndpointDistributionChart.vue'
import { useAppStore } from '@/stores'
import {
  accountLifecycleAPI,
  type AccountLifecycleDetailResponse,
  type AccountLifecycleRange
} from '@/api/admin/accountLifecycle'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Title, Tooltip, Legend, Filler)

const props = defineProps<{
  show: boolean
  accountId: number | null
  initialRange?: AccountLifecycleRange
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated'): void
}>()

const { t } = useI18n()
const appStore = useAppStore()

const activeAccountId = ref<number | null>(null)
const selectedRange = ref<AccountLifecycleRange>('all')
const customStart = ref('')
const customEnd = ref('')
const loading = ref(false)
const loadError = ref('')
const detail = ref<AccountLifecycleDetailResponse | null>(null)

const editingProfile = ref(false)
const savingProfile = ref(false)
const saveError = ref('')
const editingPlanHistory = ref(false)
const savingPlanHistory = ref(false)
const planSaveError = ref('')
const planHistoryDraft = ref<Array<{ plan: string; at: string; note: string }>>([])
const timelineMode = ref<'merged' | 'raw'>('merged')
const hoveredDayDate = ref<string>('')
const eventFilter = ref<'all' | 'plan' | 'degradation' | 'ops'>('all')

const planTierOptions = [
  { value: 'free', label: 'Free' },
  { value: 'go', label: 'Go' },
  { value: 'plus', label: 'Plus' },
  { value: 'team', label: 'Team' },
  { value: 'pro100', label: 'Pro 100' },
  { value: 'pro200', label: 'Pro 200' },
  { value: 'pro500', label: 'Pro 500' },
  { value: 'enterprise', label: 'Enterprise' }
]

const eventFilterTabs = computed(() => [
  { value: 'all' as const, label: t('admin.accountLifecycle.detail.journey.eventFilters.all') },
  { value: 'plan' as const, label: t('admin.accountLifecycle.detail.journey.eventFilters.plan') },
  { value: 'degradation' as const, label: t('admin.accountLifecycle.detail.journey.eventFilters.degradation') },
  { value: 'ops' as const, label: t('admin.accountLifecycle.detail.journey.eventFilters.ops') }
])

const filteredEvents = computed(() => {
  const list = detail.value?.events || []
  if (eventFilter.value === 'all') return list
  if (eventFilter.value === 'plan') {
    return list.filter((ev) => ev.event_type === 'plan_changed' || ev.event_type === 'created')
  }
  if (eventFilter.value === 'degradation') {
    return list.filter((ev) => ev.event_type === 'degradation_changed')
  }
  return list.filter((ev) => ev.event_type !== 'plan_changed' && ev.event_type !== 'degradation_changed')
})

const planJourneyDisplay = computed(() => {
  const p = detail.value?.profile
  if (!p) return []
  const stageMetrics = detail.value?.plan_stage_metrics || []
  if (stageMetrics.length > 0) {
    return stageMetrics.map((st, idx) => ({
      plan: st.plan,
      at: st.at,
      end: st.end || null,
      note: st.note || '',
      isCurrent: idx === stageMetrics.length - 1 && p.lifecycle_stage !== 'archived',
      durationText: st.duration_seconds > 0 ? formatShortSpan(st.duration_seconds) : '',
      standardCost: st.standard_cost || 0
    }))
  }
  const raw = [...(p.plan_history || [])]
  if (raw.length === 0 && p.plan_type) {
    raw.push({ plan: p.plan_type, at: p.registered_at || p.created_at, source: 'auto' })
  }
  const endCapMs = p.archived_at ? Date.parse(p.archived_at) : Date.now()
  const capMs = Number.isFinite(endCapMs) ? endCapMs : Date.now()
  return raw.map((st, idx) => {
    const startMs = Date.parse(st.at)
    const nextMs = idx + 1 < raw.length ? Date.parse(raw[idx + 1].at) : capMs
    const durSec = Number.isFinite(startMs) && Number.isFinite(nextMs) ? Math.max(0, (nextMs - startMs) / 1000) : 0
    return {
      ...st,
      end: idx + 1 < raw.length ? raw[idx + 1].at : null,
      isCurrent: idx === raw.length - 1 && p.lifecycle_stage !== 'archived',
      durationText: durSec > 0 ? formatShortSpan(durSec) : '',
      standardCost: 0
    }
  })
})

const dailyHealthList = computed(() => detail.value?.daily_health || [])

const activeDailyCell = computed(() => {
  const list = dailyHealthList.value
  if (!list.length) return null
  if (hoveredDayDate.value) {
    const hit = list.find((c) => c.date === hoveredDayDate.value)
    if (hit) return hit
  }
  return list[list.length - 1]
})

function planDotClass(plan: string): string {
  switch ((plan || '').toLowerCase()) {
    case 'pro500':
      return 'bg-amber-500'
    case 'pro200':
      return 'bg-fuchsia-500'
    case 'pro100':
      return 'bg-blue-700'
    case 'plus':
      return 'bg-sky-500'
    case 'team':
      return 'bg-orange-500'
    case 'go':
      return 'bg-teal-500'
    default:
      return 'bg-slate-400 dark:bg-slate-500'
  }
}

function dailyCellClass(status: string): string {
  switch (status) {
    case 'normal':
      return 'bg-emerald-500'
    case 'mixed':
      return 'bg-amber-400'
    case 'degraded':
      return 'bg-rose-500'
    default:
      return 'bg-gray-200 dark:bg-dark-700'
  }
}

function formatDailyReadout(cell: {
  label: string
  plan_type: string
  status: string
  normal_seconds: number
  degraded_seconds: number
  standard_cost: number
  success_requests: number
}): string {
  const plan = formatPlanLabel(cell.plan_type || detail.value?.profile?.plan_type || 'free')
  const cost = formatCost(cell.standard_cost || 0)
  const reqs = formatNumber(cell.success_requests || 0)
  if (cell.status === 'none') {
    return t('admin.accountLifecycle.detail.journey.dailyReadoutNone', {
      date: cell.label,
      plan,
      cost,
      reqs
    })
  }
  return t('admin.accountLifecycle.detail.journey.dailyReadout', {
    date: cell.label,
    plan,
    normal: formatShortSpan(cell.normal_seconds || 0),
    degraded: formatShortSpan(cell.degraded_seconds || 0),
    cost,
    reqs
  })
}

function normalizeDisplaySegments(segs: Array<{ state: string; start: string; end?: string | null; rounds: number; absorbed_jitters?: number }>) {
  if (!segs.length) return []
  const archivedAt = detail.value?.profile?.archived_at
  const capMs = archivedAt ? Date.parse(archivedAt) : Date.now()
  const nowMs = Number.isFinite(capMs) ? capMs : Date.now()
  const items = segs.map((seg, idx) => {
    const startMs = Date.parse(seg.start)
    const endRaw = seg.end || (idx + 1 < segs.length ? segs[idx + 1].start : null)
    const endMs = endRaw ? Date.parse(endRaw) : nowMs
    const durMs = Number.isFinite(startMs) && Number.isFinite(endMs) ? Math.max(60000, endMs - startMs) : 60000
    const isCurrent = idx === segs.length - 1 && !seg.end && !archivedAt
    const label =
      seg.state === 'degraded'
        ? t('admin.accountLifecycle.detail.degradation.statuses.degraded')
        : t('admin.accountLifecycle.detail.degradation.statuses.normal')
    const durationText = formatShortSpan(durMs / 1000)
    return {
      ...seg,
      end: endRaw || '',
      durMs,
      isCurrent,
      label,
      durationText,
      tooltip: `${label} ${durationText}（${formatShortDateTime(seg.start)} ~ ${isCurrent ? t('admin.accountLifecycle.detail.journey.toNow') : formatShortDateTime(endRaw || '')} · ${seg.rounds} 轮）`
    }
  })
  const maxDurMs = items.reduce((mx, item) => Math.max(mx, item.durMs), 1)
  const totalDurMs = items.reduce((sum, item) => sum + item.durMs, 0) || 1
  return items.map((item) => ({
    ...item,
    weight: item.durMs / maxDurMs,
    shareWeight: Math.max(item.durMs / totalDurMs, 0.008)
  }))
}

const rawProcessSegments = computed(() => normalizeDisplaySegments(detail.value?.degradation?.timeline_segments || []))

const mergedProcessSegments = computed(() => {
  const merged = detail.value?.degradation?.merged_timeline_segments
  if (merged && merged.length > 0) {
    return normalizeDisplaySegments(merged)
  }
  return rawProcessSegments.value
})

const activeProcessSegments = computed(() =>
  timelineMode.value === 'merged' ? mergedProcessSegments.value : rawProcessSegments.value
)

// Align the continuous proportional green/red bar strictly onto the exact [day0 00:00, lastDay+1 00:00]
// horizontal axis of dailyHealthList so every red/green transition lines up vertically with the daily bars above.
const alignedContinuousSpans = computed(() => {
  const days = dailyHealthList.value
  const segs = activeProcessSegments.value
  if (!days.length || !segs.length) return []
  const parseLocalDayStart = (dateStr: string) => {
    const [y, m, d] = dateStr.split('-').map(Number)
    return new Date(y, (m || 1) - 1, d || 1, 0, 0, 0, 0).getTime()
  }
  const axisStart = parseLocalDayStart(days[0].date)
  const axisEnd = parseLocalDayStart(days[days.length - 1].date) + 86400_000
  const totalAxis = Math.max(1, axisEnd - axisStart)
  const archivedAt = detail.value?.profile?.archived_at
  const nowCap = archivedAt ? Date.parse(archivedAt) : Date.now()
  const capMs = Number.isFinite(nowCap) ? Math.min(nowCap, axisEnd) : axisEnd

  const out: Array<{ state: string; pct: number; tooltip: string }> = []
  let cursor = axisStart
  for (const seg of segs) {
    const sRaw = Date.parse(seg.start)
    const eRaw = seg.end ? Date.parse(seg.end) : capMs
    if (!Number.isFinite(sRaw) || !Number.isFinite(eRaw)) continue
    const s = Math.max(axisStart, sRaw)
    const e = Math.min(capMs, eRaw)
    if (e <= s) continue
    if (s > cursor) {
      out.push({ state: 'none', pct: ((s - cursor) / totalAxis) * 100, tooltip: '' })
    }
    out.push({
      state: seg.state,
      pct: ((e - s) / totalAxis) * 100,
      tooltip: seg.tooltip
    })
    cursor = Math.max(cursor, e)
  }
  if (cursor < axisEnd) {
    out.push({ state: 'none', pct: ((axisEnd - cursor) / totalAxis) * 100, tooltip: '' })
  }
  return out
})

function startEditPlanHistory() {
  planSaveError.value = ''
  const p = detail.value?.profile
  const existing = p?.plan_history?.length
    ? p.plan_history
    : p?.plan_type
      ? [{ plan: p.plan_type, at: p.registered_at || p.created_at, note: '' }]
      : []
  planHistoryDraft.value = existing.map((st) => ({
    plan: (st.plan || 'free').toLowerCase(),
    at: st.at ? st.at.slice(0, 10) : new Date().toISOString().slice(0, 10),
    note: st.note || ''
  }))
  if (planHistoryDraft.value.length === 0) {
    planHistoryDraft.value.push({
      plan: 'free',
      at: new Date().toISOString().slice(0, 10),
      note: ''
    })
  }
  editingPlanHistory.value = true
}

function cancelEditPlanHistory() {
  planSaveError.value = ''
  editingPlanHistory.value = false
}

function addPlanDraftRow() {
  planHistoryDraft.value.push({
    plan: 'plus',
    at: new Date().toISOString().slice(0, 10),
    note: ''
  })
}

function removePlanDraftRow(idx: number) {
  planHistoryDraft.value.splice(idx, 1)
}

function applyPlanPreset(plans: string[]) {
  const p = detail.value?.profile
  const baseDate = p?.registered_at || p?.created_at || new Date().toISOString()
  const baseMs = Date.parse(baseDate)
  const startMs = Number.isFinite(baseMs) ? baseMs : Date.now()
  const nowMs = Date.now()
  const stepMs = plans.length > 1 ? Math.max(86400000, Math.floor((nowMs - startMs) / plans.length)) : 0
  planHistoryDraft.value = plans.map((plan, idx) => ({
    plan,
    at: new Date(Math.min(nowMs, startMs + stepMs * idx)).toISOString().slice(0, 10),
    note: ''
  }))
}

async function savePlanHistory() {
  if (!activeAccountId.value) return
  planSaveError.value = ''
  for (const row of planHistoryDraft.value) {
    if (!row.plan || !row.at) {
      planSaveError.value = '每个套餐阶段须填写套餐与日期'
      return
    }
  }
  savingPlanHistory.value = true
  try {
    const updated = await accountLifecycleAPI.updateProfile(activeAccountId.value, {
      plan_history: planHistoryDraft.value.map((row) => ({
        plan: row.plan,
        at: row.at,
        note: row.note,
        source: 'manual'
      }))
    })
    if (detail.value) {
      detail.value.profile = updated
    }
    editingPlanHistory.value = false
    appStore.showSuccess(t('admin.accountLifecycle.detail.journey.planSaved'))
    emit('updated')
    await loadDetail()
  } catch (err: any) {
    planSaveError.value = err?.message || t('admin.accountLifecycle.detail.journey.planSaveFailed')
  } finally {
    savingPlanHistory.value = false
  }
}
const draft = reactive({
  archive_reason: '',
  registered_at: '',
  upgrade_status: '',
  source_batch: '',
  monthly_cost: '',
  monthly_cost_currency: 'USD',
  account_email: '',
  review_notes: ''
})

const rangeOptions = computed(() => [
  { value: 'today' as const, label: t('admin.accountLifecycle.ranges.today') },
  { value: '7d' as const, label: t('admin.accountLifecycle.ranges.7d') },
  { value: '30d' as const, label: t('admin.accountLifecycle.ranges.30d') },
  { value: 'all' as const, label: t('admin.accountLifecycle.ranges.all') },
  { value: 'custom' as const, label: t('admin.accountLifecycle.ranges.custom') }
])

const archiveReasonOptions = computed(() => [
  { value: '', label: t('admin.accountLifecycle.archiveReasons.none') },
  { value: 'banned_403', label: t('admin.accountLifecycle.archiveReasons.banned_403') },
  { value: 'auth_invalid', label: t('admin.accountLifecycle.archiveReasons.auth_invalid') },
  { value: 'degraded', label: t('admin.accountLifecycle.archiveReasons.degraded') },
  { value: 'expired', label: t('admin.accountLifecycle.archiveReasons.expired') },
  { value: 'manual', label: t('admin.accountLifecycle.archiveReasons.manual') },
  { value: 'other', label: t('admin.accountLifecycle.archiveReasons.other') }
])

const milestones = computed(() => {
  const p = detail.value?.profile
  if (!p) return []
  return [
    { label: t('admin.accountLifecycle.detail.milestones.registered'), value: formatDateOnly(p.registered_at) },
    { label: t('admin.accountLifecycle.detail.milestones.created'), value: formatDateTime(p.created_at) },
    { label: t('admin.accountLifecycle.detail.milestones.firstUsed'), value: formatDateTime(p.first_used_at) },
    { label: t('admin.accountLifecycle.detail.milestones.lastUsed'), value: formatDateTime(p.last_used_at) },
    { label: t('admin.accountLifecycle.detail.milestones.expires'), value: formatDateTime(p.expires_at) },
    { label: t('admin.accountLifecycle.detail.milestones.archived'), value: formatDateTime(p.archived_at) }
  ]
})

const errorBreakdownItems = computed(() => {
  const s = detail.value?.summary
  if (!s) return []
  return [
    { label: '403', count: s.error_403, activeClass: 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300' },
    { label: '503/529', count: s.error_503, activeClass: 'bg-orange-100 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300' },
    { label: '401', count: s.error_401, activeClass: 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300' },
    { label: '429', count: s.error_429, activeClass: 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300' },
    { label: '5xx', count: s.error_5xx, activeClass: 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300' },
    { label: 'Other', count: s.error_other, activeClass: 'bg-gray-200 text-gray-800 dark:bg-dark-600 dark:text-gray-200' }
  ]
})

const isDarkMode = computed(() => document.documentElement.classList.contains('dark'))

const trendChartData = computed(() => {
  const pts = detail.value?.daily_trend
  if (!pts?.length) return null
  return {
    labels: pts.map((p) => p.label),
    datasets: [
      {
        label: t('admin.accountLifecycle.detail.trendCostSeries'),
        data: pts.map((p) => p.standard_cost),
        borderColor: '#10b981',
        backgroundColor: 'rgba(16, 185, 129, 0.12)',
        fill: true,
        tension: 0.3,
        yAxisID: 'y'
      },
      {
        label: t('admin.accountLifecycle.detail.trendRequestsSeries'),
        data: pts.map((p) => p.success_requests),
        borderColor: '#3b82f6',
        backgroundColor: 'rgba(59, 130, 246, 0.08)',
        fill: false,
        tension: 0.3,
        yAxisID: 'y1'
      },
      {
        label: t('admin.accountLifecycle.detail.trendErrorsSeries'),
        data: pts.map((p) => p.error_total),
        borderColor: '#f43f5e',
        backgroundColor: 'rgba(244, 63, 94, 0.08)',
        fill: false,
        tension: 0.25,
        borderDash: [4, 4],
        yAxisID: 'y1'
      }
    ]
  }
})

const lineChartOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: { intersect: false, mode: 'index' as const },
  plugins: {
    legend: {
      position: 'top' as const,
      labels: {
        color: isDarkMode.value ? '#e5e7eb' : '#374151',
        usePointStyle: true,
        font: { size: 11 }
      }
    }
  },
  scales: {
    x: {
      grid: { color: isDarkMode.value ? '#374151' : '#e5e7eb' },
      ticks: { color: isDarkMode.value ? '#d1d5db' : '#4b5563', font: { size: 10 } }
    },
    y: {
      type: 'linear' as const,
      position: 'left' as const,
      grid: { color: isDarkMode.value ? '#374151' : '#e5e7eb' },
      ticks: { color: '#10b981', font: { size: 10 } }
    },
    y1: {
      type: 'linear' as const,
      position: 'right' as const,
      grid: { drawOnChartArea: false },
      ticks: { color: '#3b82f6', font: { size: 10 } }
    }
  }
}))

function syncDraftFromProfile() {
  const p = detail.value?.profile
  if (!p) return
  draft.archive_reason = p.archive_reason || ''
  draft.registered_at = p.registered_at ? p.registered_at.slice(0, 10) : ''
  draft.upgrade_status = p.upgrade_status || ''
  draft.source_batch = p.source_batch || ''
  draft.monthly_cost = p.monthly_cost !== null && p.monthly_cost !== undefined ? String(p.monthly_cost) : ''
  draft.monthly_cost_currency = p.monthly_cost_currency || 'USD'
  draft.account_email = p.account_email || ''
  draft.review_notes = p.review_notes || ''
}

function startEditProfile() {
  saveError.value = ''
  syncDraftFromProfile()
  editingProfile.value = true
}

function cancelEditProfile() {
  saveError.value = ''
  editingProfile.value = false
  syncDraftFromProfile()
}

async function saveProfile() {
  if (!activeAccountId.value) return
  savingProfile.value = true
  saveError.value = ''
  try {
    const monthlyTrim = draft.monthly_cost.trim()
    const parsedMonthly = monthlyTrim === '' ? null : Number(monthlyTrim)
    if (parsedMonthly !== null && (Number.isNaN(parsedMonthly) || parsedMonthly < 0)) {
      saveError.value = 'Monthly cost must be a non-negative number'
      return
    }
    const updated = await accountLifecycleAPI.updateProfile(activeAccountId.value, {
      archive_reason: draft.archive_reason,
      registered_at: draft.registered_at,
      clear_registered_at: draft.registered_at === '',
      upgrade_status: draft.upgrade_status,
      source_batch: draft.source_batch,
      monthly_cost: parsedMonthly,
      clear_monthly_cost: monthlyTrim === '',
      monthly_cost_currency: draft.monthly_cost_currency,
      account_email: draft.account_email,
      review_notes: draft.review_notes
    })
    if (detail.value) {
      detail.value.profile = updated
    }
    editingProfile.value = false
    syncDraftFromProfile()
    appStore.showSuccess(t('admin.accountLifecycle.detail.profileSaved'))
    emit('updated')
    await loadDetail()
  } catch (err: any) {
    saveError.value = err?.message || t('admin.accountLifecycle.detail.profileSaveFailed')
  } finally {
    savingProfile.value = false
  }
}

async function loadDetail() {
  if (!activeAccountId.value) return
  loading.value = true
  loadError.value = ''
  try {
    const params: {
      range: AccountLifecycleRange
      start_date?: string
      end_date?: string
      event_limit?: number
    } = {
      range: selectedRange.value,
      event_limit: 80
    }
    if (selectedRange.value === 'custom' && customStart.value && customEnd.value) {
      params.start_date = customStart.value
      params.end_date = customEnd.value
    }
    detail.value = await accountLifecycleAPI.getDetail(activeAccountId.value, params)
    if (!editingProfile.value) {
      syncDraftFromProfile()
    }
  } catch (err: any) {
    loadError.value = err?.message || 'Failed to load account lifecycle detail'
  } finally {
    loading.value = false
  }
}

function selectRange(r: AccountLifecycleRange) {
  selectedRange.value = r
  if (r !== 'custom') {
    loadDetail()
  }
}

function switchAccount(id: number) {
  editingProfile.value = false
  editingPlanHistory.value = false
  saveError.value = ''
  planSaveError.value = ''
  timelineMode.value = 'merged'
  hoveredDayDate.value = ''
  eventFilter.value = 'all'
  activeAccountId.value = id
  loadDetail()
}

function handleClose() {
  editingProfile.value = false
  editingPlanHistory.value = false
  saveError.value = ''
  planSaveError.value = ''
  emit('close')
}

watch(
  () => [props.show, props.accountId] as const,
  ([visible, id]) => {
    if (visible && id) {
      activeAccountId.value = id
      selectedRange.value = props.initialRange || 'all'
      editingProfile.value = false
      editingPlanHistory.value = false
      saveError.value = ''
      planSaveError.value = ''
      timelineMode.value = 'merged'
      hoveredDayDate.value = ''
      eventFilter.value = 'all'
      loadDetail()
    }
  },
  { immediate: true }
)

function archiveReasonLabel(reason: string): string {
  const key = `admin.accountLifecycle.archiveReasons.${reason || 'none'}`
  const translated = t(key)
  return translated === key ? reason || '-' : translated
}

function monitorStatusLabel(status?: string): string {
  const key = `admin.accountLifecycle.detail.degradation.statuses.${status || 'unknown'}`
  const translated = t(key)
  return translated === key ? status || '-' : translated
}

function monitorBadgeClass(status?: string): string {
  switch (status) {
    case 'normal':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'mild_degraded':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    case 'degraded':
      return 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
    default:
      return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
  }
}

function runBarClass(result: string): string {
  switch (result) {
    case 'normal':
      return 'bg-emerald-500'
    case 'wobble':
      return 'bg-amber-400'
    case 'degraded':
      return 'bg-rose-500'
    default:
      return 'bg-gray-400 dark:bg-gray-500'
  }
}

function eventTypeLabel(eventType: string): string {
  const key = `admin.accountLifecycle.detail.eventTypes.${eventType}`
  const translated = t(key)
  return translated === key ? eventType : translated
}

function eventDotClass(severity: string): string {
  switch (severity) {
    case 'success':
      return 'bg-emerald-500'
    case 'warning':
      return 'bg-amber-500'
    case 'error':
      return 'bg-rose-500'
    default:
      return 'bg-blue-500'
  }
}

function successRateColor(rate: number | null): string {
  if (rate === null) return 'text-gray-400 dark:text-gray-500'
  if (rate >= 95) return 'text-emerald-600 dark:text-emerald-400'
  if (rate >= 85) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

function formatCost(v: number): string {
  if (!Number.isFinite(v)) return '0.00'
  if (v >= 100) return v.toFixed(2)
  if (v >= 1) return v.toFixed(3)
  return v.toFixed(4)
}

function formatNumber(v: number): string {
  return new Intl.NumberFormat().format(Math.round(v || 0))
}

function formatTokens(v: number): string {
  const n = v || 0
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return String(n)
}

function formatPercent(v: number | null): string {
  if (v === null || v === undefined) return '—'
  return `${v.toFixed(2)}%`
}

function formatDuration(ms: number): string {
  if (!ms || ms <= 0) return '—'
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`
  return `${Math.round(ms)}ms`
}

function formatDateTime(raw: string | null | undefined): string {
  if (!raw) return t('admin.accountLifecycle.detail.milestones.unset')
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  return d.toLocaleString()
}

function formatDateOnly(raw: string | null | undefined): string {
  if (!raw) return t('admin.accountLifecycle.detail.milestones.unset')
  return raw.slice(0, 10)
}

function formatShortDateTime(raw: string | null | undefined): string {
  if (!raw) return '-'
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw.slice(0, 16)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const PLAN_LABELS: Record<string, string> = {
  free: 'Free',
  go: 'Go',
  plus: 'Plus',
  team: 'Team',
  pro100: 'Pro 100',
  pro200: 'Pro 200',
  pro500: 'Pro 500',
  enterprise: 'Enterprise',
  edu: 'Edu',
  api: 'API'
}

function formatPlanLabel(plan: string): string {
  const key = (plan || '').trim().toLowerCase()
  return PLAN_LABELS[key] || (plan ? plan.toUpperCase() : '-')
}

function formatShortSpan(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds || 0))
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  const mins = Math.floor((s % 3600) / 60)
  if (days > 0) return hours > 0 ? `${days}天${hours}小时` : `${days}天`
  if (hours > 0) return mins > 0 ? `${hours}小时${mins}分` : `${hours}小时`
  if (mins > 0) return `${mins}分钟`
  return s > 0 ? '不到 1 分钟' : '0'
}
</script>
