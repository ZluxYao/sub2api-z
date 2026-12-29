<template>
  <AppLayout>
    <div class="space-y-5">
      <!-- Top Controls: Stage Tabs + Range Pills + Sync Actions -->
      <div class="card p-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <!-- Stage Tabs: Active Pool vs Deleted/Ended Archive -->
          <div class="inline-flex flex-wrap items-center gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
            <template v-for="tab in stageTabs" :key="tab.value">
              <span
                v-if="tab.dividerBefore"
                class="mx-0.5 hidden h-4 w-px bg-gray-300 dark:bg-dark-600 sm:inline-block"
                aria-hidden="true"
              />
              <button
                type="button"
                :class="[
                  'flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium transition',
                  stage === tab.value
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
                ]"
                @click="switchStage(tab.value)"
              >
                <span>{{ tab.label }}</span>
                <span
                  v-if="tab.count !== null"
                  :class="[
                    'rounded-full px-1.5 py-0.5 text-[11px] font-semibold leading-none',
                    stage === tab.value
                      ? tab.ended
                        ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
                        : 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300'
                      : 'bg-gray-200/80 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
                  ]"
                >
                  {{ formatNumber(tab.count) }}
                </span>
              </button>
            </template>
          </div>

          <!-- Range Pills + Sync Buttons -->
          <div class="flex flex-wrap items-center gap-2">
            <div class="inline-flex flex-wrap items-center gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
              <button
                v-for="r in rangeOptions"
                :key="r.value"
                type="button"
                :class="[
                  'rounded-lg px-2.5 py-1 text-xs font-medium transition',
                  range === r.value
                    ? 'bg-primary-600 text-white shadow-sm'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
                ]"
                @click="selectRange(r.value)"
              >
                {{ r.label }}
              </button>
            </div>

            <template v-if="range === 'custom'">
              <input v-model="customStart" type="date" class="input h-8 w-36 py-1 text-xs" />
              <span class="text-xs text-gray-400">-</span>
              <input v-model="customEnd" type="date" class="input h-8 w-36 py-1 text-xs" />
              <button type="button" class="btn btn-primary h-8 px-3 text-xs" @click="reload(true)">
                {{ t('admin.accountLifecycle.actions.applyCustomRange') }}
              </button>
            </template>

            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              :disabled="syncing"
              @click="handleSync(false)"
            >
              <Icon name="refresh" size="sm" :class="['mr-1', syncing && 'animate-spin']" />
              {{ syncing ? t('admin.accountLifecycle.actions.syncing') : t('admin.accountLifecycle.actions.syncRecent') }}
            </button>
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              :disabled="syncing"
              @click="handleSync(true)"
            >
              {{ t('admin.accountLifecycle.actions.fullBackfill') }}
            </button>
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              @click="showPanoramaModal = true"
            >
              {{ t('admin.accountLifecycle.actions.panorama') }}
            </button>
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              @click="showWeComModal = true"
            >
              {{ t('admin.accountLifecycle.actions.wecomReport') }}
            </button>
            <button
              type="button"
              class="btn btn-primary h-8 px-3 text-xs"
              @click="openExportModal"
            >
              {{ t('admin.accountLifecycle.actions.exportMigration') }}
            </button>
          </div>
        </div>

        <div class="mt-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
          <span>{{ t('admin.accountLifecycle.description') }}</span>
          <span>
            {{
              lastSyncedAt
                ? t('admin.accountLifecycle.meta.lastSynced', { time: formatDateTime(lastSyncedAt) })
                : t('admin.accountLifecycle.meta.notSyncedYet')
            }}
          </span>
        </div>

        <div
          v-if="stage === 'archived'"
          class="mt-3 flex items-center gap-2 rounded-lg border border-amber-200/80 bg-amber-50/70 px-3 py-2 text-xs text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
        >
          <span>{{ t('admin.accountLifecycle.archivedNotice') }}</span>
        </div>
      </div>

      <!-- Cohort Overview Cards -->
      <div v-if="overview" class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-6">
        <div class="card p-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.accountsCount') }}
          </div>
          <div class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">
            {{ formatNumber(overview.total_accounts) }}
          </div>
          <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.accountLifecycle.overview.activeArchivedSplit', {
                active: formatNumber(overview.active_accounts),
                archived: formatNumber(overview.archived_accounts)
              })
            }}
          </div>
        </div>

        <div class="card p-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.totalStandardCost') }}
          </div>
          <div class="mt-1 text-2xl font-bold text-emerald-600 dark:text-emerald-400">
            ${{ formatCost(overview.metrics.standard_cost) }}
          </div>
          <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.accountLifecycle.overview.userAndAccountCost', {
                user: formatCost(overview.metrics.user_cost),
                account: formatCost(overview.metrics.account_cost)
              })
            }}
          </div>
        </div>

        <div class="card p-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.totalTokens') }}
          </div>
          <div class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">
            {{ formatTokens(overview.metrics.total_tokens) }}
          </div>
          <div class="mt-1 text-xs text-teal-600 dark:text-teal-400">
            {{ t('admin.accountLifecycle.overview.cacheHitRate', { rate: formatPercent(overview.metrics.cache_hit_rate) }) }}
          </div>
        </div>

        <div class="card p-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.effectiveSuccessRate') }}
          </div>
          <div :class="['mt-1 text-2xl font-bold', successRateColor(overview.metrics.effective_success_rate)]">
            {{ formatPercent(overview.metrics.effective_success_rate) }}
          </div>
          <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.accountLifecycle.overview.totalSuccessRate', {
                rate: formatPercent(overview.metrics.total_success_rate),
                errors: formatNumber(overview.metrics.non_429_errors)
              })
            }}
          </div>
        </div>

        <div class="card p-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.avgSurvival') }}
          </div>
          <div class="mt-1 text-2xl font-bold text-indigo-600 dark:text-indigo-400">
            {{ t('admin.accountLifecycle.meta.daysUnit', { days: overview.avg_survival_days }) }}
          </div>
          <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.avgCostPerAccount', { cost: formatCost(overview.avg_standard_cost_per_account) }) }}
          </div>
        </div>

        <div class="card p-4">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.overview.degradationTitle') }}
          </div>
          <div class="mt-1 flex items-baseline gap-2">
            <span class="text-2xl font-bold text-rose-600 dark:text-rose-400">
              {{ formatNumber(overview.degraded_accounts || 0) }}
            </span>
            <span class="text-xs text-gray-500 dark:text-gray-400">
              / {{ formatNumber((overview.normal_monitor_accounts || 0) + (overview.mild_degraded_accounts || 0) + (overview.degraded_accounts || 0)) }}
            </span>
          </div>
          <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.accountLifecycle.overview.degradationSplit', {
                normal: formatNumber(overview.normal_monitor_accounts || 0),
                mild: formatNumber(overview.mild_degraded_accounts || 0),
                degraded: formatNumber(overview.degraded_accounts || 0)
              })
            }}
          </div>
        </div>
      </div>

      <!-- Archive Reason Distribution Strip (visible when archived accounts exist) -->
      <div
        v-if="archiveReasonBreakdown.length > 0 && (stage === 'archived' || stage === 'all')"
        class="card flex flex-wrap items-center gap-2 px-4 py-3"
      >
        <span class="text-xs font-semibold text-gray-600 dark:text-gray-300">
          {{ t('admin.accountLifecycle.archiveDistribution') }}:
        </span>
        <button
          v-for="item in archiveReasonBreakdown"
          :key="item.reason"
          type="button"
          :class="[
            'inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium transition',
            filters.archive_reason === item.reason
              ? 'bg-rose-600 text-white'
              : 'bg-gray-100 text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600'
          ]"
          @click="toggleArchiveReasonFilter(item.reason)"
        >
          <span>{{ archiveReasonLabel(item.reason) }}</span>
          <span class="font-semibold">{{ item.count }}</span>
        </button>
      </div>

      <!-- Filter Bar -->
      <div class="card p-4">
        <div class="flex flex-wrap items-center gap-3">
          <div class="relative min-w-[220px] flex-1">
            <Icon
              name="search"
              size="sm"
              class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
            />
            <input
              v-model.trim="filters.search"
              type="text"
              class="input pl-9 text-sm"
              :placeholder="t('admin.accountLifecycle.filters.searchPlaceholder')"
              @keyup.enter="reload(true)"
            />
          </div>

          <select v-model="filters.platform" class="input w-36 text-sm" @change="reload(true)">
            <option value="">{{ t('admin.accountLifecycle.filters.allPlatforms') }}</option>
            <option value="openai">OpenAI</option>
            <option value="anthropic">Claude / Anthropic</option>
            <option value="gemini">Gemini</option>
            <option value="antigravity">Antigravity</option>
            <option value="grok">Grok</option>
          </select>

          <select v-if="stage !== 'archived'" v-model="filters.status" class="input w-36 text-sm" @change="reload(true)">
            <option value="">{{ t('admin.accountLifecycle.filters.allStatuses') }}</option>
            <option value="active">active</option>
            <option value="error">error</option>
            <option value="disabled">disabled</option>
          </select>

          <select v-model="filters.monitor_status" class="input w-36 text-sm" @change="reload(true)">
            <option value="">{{ t('admin.accountLifecycle.filters.allMonitorStatuses') }}</option>
            <option value="normal">{{ t('admin.accountLifecycle.detail.degradation.statuses.normal') }}</option>
            <option value="mild_degraded">{{ t('admin.accountLifecycle.detail.degradation.statuses.mild_degraded') }}</option>
            <option value="degraded">{{ t('admin.accountLifecycle.detail.degradation.statuses.degraded') }}</option>
            <option value="ever_degraded">{{ t('admin.accountLifecycle.filters.everDegraded') }}</option>
            <option value="unknown">{{ t('admin.accountLifecycle.detail.degradation.statuses.unknown') }}</option>
          </select>

          <select v-if="stage === 'archived' || stage === 'all'" v-model="filters.archive_reason" class="input w-40 text-sm" @change="reload(true)">
            <option value="">{{ t('admin.accountLifecycle.filters.allArchiveReasons') }}</option>
            <option value="banned_403">{{ t('admin.accountLifecycle.archiveReasons.banned_403') }}</option>
            <option value="auth_invalid">{{ t('admin.accountLifecycle.archiveReasons.auth_invalid') }}</option>
            <option value="degraded">{{ t('admin.accountLifecycle.archiveReasons.degraded') }}</option>
            <option value="expired">{{ t('admin.accountLifecycle.archiveReasons.expired') }}</option>
            <option value="manual">{{ t('admin.accountLifecycle.archiveReasons.manual') }}</option>
            <option value="other">{{ t('admin.accountLifecycle.archiveReasons.other') }}</option>
          </select>

          <select v-model="sortBy" class="input w-44 text-sm" @change="handleSortByChange">
            <option v-for="opt in sortOptions" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </option>
          </select>

          <button
            type="button"
            class="btn btn-secondary h-9 px-3 text-xs"
            @click="toggleSortOrder"
          >
            {{ sortOrder === 'desc' ? '↓ DESC' : '↑ ASC' }}
          </button>

          <button type="button" class="btn btn-primary h-9 px-4 text-sm" :disabled="loading" @click="reload(true)">
            {{ t('common.search') }}
          </button>
        </div>
      </div>

      <!-- Data Table -->
      <div class="card overflow-hidden">
        <div v-if="loading" class="flex items-center justify-center py-16">
          <LoadingSpinner />
        </div>

        <div v-else-if="items.length === 0" class="py-16 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ emptyMessage }}
        </div>

        <div v-else class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-800/80">
              <tr>
                <th class="px-4 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.account') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.stageAndStatus') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.degradation') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.survival') }}
                </th>
                <th class="px-3 py-3 text-right text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.cost') }}
                </th>
                <th class="px-3 py-3 text-right text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.tokens') }}
                </th>
                <th class="px-3 py-3 text-right text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.successRate') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.errors') }}
                </th>
                <th class="px-3 py-3 text-right text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.latency') }}
                </th>
                <th class="px-4 py-3 text-right text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountLifecycle.columns.actions') }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-900/40">
              <tr
                v-for="row in items"
                :key="row.profile.account_id"
                class="cursor-pointer transition hover:bg-gray-50/90 dark:hover:bg-dark-800/70"
                @click="openDetail(row.profile.account_id)"
              >
                <!-- Account -->
                <td class="px-4 py-3">
                  <div class="max-w-[260px]">
                    <div class="flex items-center gap-1.5">
                      <span class="truncate font-medium text-gray-900 dark:text-white" :title="row.profile.account_name">
                        {{ row.profile.account_name || `#${row.profile.account_id}` }}
                      </span>
                      <span class="shrink-0 font-mono text-[11px] text-gray-400">#{{ row.profile.account_id }}</span>
                    </div>
                    <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400">
                      <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium dark:bg-dark-700">
                        {{ row.profile.platform }}
                      </span>
                      <template v-if="planJourneySteps(row.profile).length > 1">
                        <span
                          class="inline-flex items-center gap-0.5 rounded bg-indigo-50 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                          :title="planJourneySteps(row.profile).map(formatPlanLabel).join(' → ')"
                        >
                          <template v-for="(step, idx) in planJourneySteps(row.profile)" :key="`${step}-${idx}`">
                            <span v-if="idx > 0" class="opacity-60">→</span>
                            <span :class="idx === planJourneySteps(row.profile).length - 1 ? 'font-bold' : 'opacity-80'">
                              {{ formatPlanLabel(step) }}
                            </span>
                          </template>
                        </span>
                      </template>
                      <span
                        v-else-if="row.profile.plan_type"
                        class="rounded bg-indigo-50 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                      >
                        {{ formatPlanLabel(row.profile.plan_type) }}
                      </span>
                      <span
                        v-if="row.profile.source_batch"
                        class="rounded bg-amber-50 px-1.5 py-0.5 text-[10px] text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
                      >
                        {{ row.profile.source_batch }}
                      </span>
                      <span v-if="row.profile.account_email" class="truncate max-w-[160px]" :title="row.profile.account_email">
                        {{ row.profile.account_email }}
                      </span>
                    </div>
                  </div>
                </td>

                <!-- Stage / Status -->
                <td class="whitespace-nowrap px-3 py-3">
                  <div class="flex flex-col gap-1">
                    <span
                      :class="[
                        'inline-flex w-fit rounded-full px-2 py-0.5 text-xs font-medium',
                        row.profile.lifecycle_stage === 'archived'
                          ? 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-200'
                          : row.profile.live_status === 'active'
                            ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                            : row.profile.live_status === 'error'
                              ? 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
                              : 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                      ]"
                    >
                      {{
                        row.profile.lifecycle_stage === 'archived'
                          ? archiveReasonLabel(row.profile.archive_reason)
                          : row.profile.live_status || 'active'
                      }}
                    </span>
                    <span v-if="row.profile.snapshot_proxy_name" class="text-[11px] text-gray-400">
                      {{ row.profile.snapshot_proxy_name }}
                    </span>
                  </div>
                </td>

                <!-- Degradation Status & Full Process -->
                <td class="whitespace-nowrap px-3 py-3 text-xs">
                  <div class="flex flex-col gap-1">
                    <div class="flex items-center gap-1.5">
                      <span :class="['inline-flex w-fit rounded-full px-2 py-0.5 text-[11px] font-semibold', monitorBadgeClass(row.degradation?.monitor_status)]">
                        {{ monitorStatusLabel(row.degradation?.monitor_status) }}
                      </span>
                      <span
                        v-if="row.degradation?.normal_time_ratio !== null && row.degradation?.normal_time_ratio !== undefined"
                        class="text-[11px] font-medium text-emerald-600 dark:text-emerald-400"
                      >
                        {{ t('admin.accountLifecycle.detail.journey.tableNormalRatio', { rate: formatPercent(row.degradation.normal_time_ratio) }) }}
                      </span>
                    </div>
                    <div
                      v-if="row.degradation?.timeline_segments?.length"
                      class="flex h-2 w-36 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700"
                      :title="timelineTooltip(row.degradation, row.profile.archived_at)"
                    >
                      <span
                        v-for="(seg, idx) in timelineBarItems(row.degradation, row.profile.archived_at)"
                        :key="idx"
                        :style="{ flexGrow: seg.weight }"
                        :class="seg.state === 'degraded' ? 'bg-rose-500' : 'bg-emerald-500'"
                      />
                    </div>
                    <span
                      v-if="row.degradation?.timeline_segments?.length"
                      class="text-[11px] text-gray-500 dark:text-gray-400"
                    >
                      {{
                        t('admin.accountLifecycle.detail.journey.tableProcessSummary', {
                          normal: formatShortSpan(row.degradation.total_normal_seconds || 0),
                          degraded: formatShortSpan(row.degradation.total_degraded_seconds || 0),
                          switches: row.degradation.merged_timeline_segments?.length
                            ? row.degradation.merged_transitions || 0
                            : row.degradation.state_transitions || 0
                        })
                      }}
                    </span>
                    <span
                      v-else-if="row.degradation && (row.degradation.total_probe_runs > 0 || row.degradation.degraded_events > 0)"
                      class="text-[11px] text-gray-500 dark:text-gray-400"
                    >
                      {{
                        t('admin.accountLifecycle.detail.degradation.summaryMeta', {
                          count: Math.max(row.degradation.degraded_events, row.degradation.degraded_probe_runs),
                          rate: formatPercent(row.degradation.probe_pass_rate)
                        })
                      }}
                    </span>
                    <span
                      v-else-if="row.degradation && row.degradation.normal_streak_days > 0"
                      class="text-[11px] text-emerald-600 dark:text-emerald-400"
                    >
                      {{ t('admin.accountLifecycle.meta.daysUnit', { days: row.degradation.normal_streak_days }) }}
                    </span>
                  </div>
                </td>

                <!-- Survival & Active Days -->
                <td class="whitespace-nowrap px-3 py-3 text-xs">
                  <div class="font-semibold text-gray-900 dark:text-gray-100">
                    {{ t('admin.accountLifecycle.meta.daysUnit', { days: row.profile.survival_days }) }}
                  </div>
                  <div class="text-gray-500 dark:text-gray-400">
                    {{ t('admin.accountLifecycle.meta.activeDaysHint', { days: row.metrics.active_days }) }}
                  </div>
                </td>

                <!-- Cost -->
                <td class="whitespace-nowrap px-3 py-3 text-right text-xs">
                  <div class="font-semibold text-emerald-600 dark:text-emerald-400">
                    ${{ formatCost(row.metrics.standard_cost) }}
                  </div>
                  <div class="text-gray-500 dark:text-gray-400">
                    ${{ formatCost(row.metrics.user_cost) }}
                    <span
                      v-if="row.metrics.roi_multiple !== null"
                      class="ml-1 rounded bg-primary-50 px-1 py-0.5 text-[10px] font-semibold text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                    >
                      {{ row.metrics.roi_multiple.toFixed(1) }}x
                    </span>
                  </div>
                </td>

                <!-- Tokens & Cache -->
                <td class="whitespace-nowrap px-3 py-3 text-right text-xs">
                  <div class="font-semibold text-gray-900 dark:text-gray-100">
                    {{ formatTokens(row.metrics.total_tokens) }}
                  </div>
                  <div class="text-teal-600 dark:text-teal-400">
                    {{ formatPercent(row.metrics.cache_hit_rate) }}
                  </div>
                </td>

                <!-- Success Rate -->
                <td class="whitespace-nowrap px-3 py-3 text-right text-xs">
                  <div :class="['font-semibold', successRateColor(row.metrics.effective_success_rate)]">
                    {{ formatPercent(row.metrics.effective_success_rate) }}
                  </div>
                  <div class="text-gray-500 dark:text-gray-400">
                    {{ formatNumber(row.metrics.success_requests) }} ok
                  </div>
                </td>

                <!-- Errors -->
                <td class="px-3 py-3">
                  <div v-if="row.metrics.error_total > 0" class="flex flex-wrap gap-1">
                    <span
                      v-if="row.metrics.error_403 > 0"
                      class="rounded bg-rose-100 px-1.5 py-0.5 text-[11px] font-medium text-rose-700 dark:bg-rose-900/40 dark:text-rose-300"
                    >
                      403: {{ row.metrics.error_403 }}
                    </span>
                    <span
                      v-if="row.metrics.error_503 > 0"
                      class="rounded bg-orange-100 px-1.5 py-0.5 text-[11px] font-medium text-orange-700 dark:bg-orange-900/40 dark:text-orange-300"
                    >
                      503: {{ row.metrics.error_503 }}
                    </span>
                    <span
                      v-if="row.metrics.error_401 > 0"
                      class="rounded bg-red-100 px-1.5 py-0.5 text-[11px] font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300"
                    >
                      401: {{ row.metrics.error_401 }}
                    </span>
                    <span
                      v-if="row.metrics.error_429 > 0"
                      class="rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-900/40 dark:text-amber-300"
                    >
                      429: {{ row.metrics.error_429 }}
                    </span>
                    <span
                      v-if="row.metrics.error_5xx > 0"
                      class="rounded bg-purple-100 px-1.5 py-0.5 text-[11px] font-medium text-purple-700 dark:bg-purple-900/40 dark:text-purple-300"
                    >
                      5xx: {{ row.metrics.error_5xx }}
                    </span>
                  </div>
                  <span v-else class="text-xs text-gray-400">0</span>
                </td>

                <!-- Latency -->
                <td class="whitespace-nowrap px-3 py-3 text-right text-xs text-gray-600 dark:text-gray-300">
                  <div>{{ formatDuration(row.metrics.avg_first_token_ms) }}</div>
                  <div class="text-gray-400">{{ formatDuration(row.metrics.avg_duration_ms) }}</div>
                </td>

                <!-- Actions -->
                <td class="whitespace-nowrap px-4 py-3 text-right" @click.stop>
                  <button
                    type="button"
                    class="rounded-lg bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 transition hover:bg-primary-100 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/50"
                    @click="openDetail(row.profile.account_id)"
                  >
                    {{ t('admin.accountLifecycle.actions.viewDetail') }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- Pagination -->
        <div
          v-if="total > pageSize"
          class="flex items-center justify-between border-t border-gray-200 px-4 py-3 text-xs text-gray-600 dark:border-dark-700 dark:text-gray-400"
        >
          <span>{{ page }} / {{ totalPages }} ({{ formatNumber(total) }})</span>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              :disabled="page <= 1 || loading"
              @click="goToPage(page - 1)"
            >
              ‹
            </button>
            <button
              type="button"
              class="btn btn-secondary h-8 px-3 text-xs"
              :disabled="page >= totalPages || loading"
              @click="goToPage(page + 1)"
            >
              ›
            </button>
          </div>
        </div>
      </div>
    </div>

    <AccountLifecycleDetailModal
      :show="showDetail"
      :account-id="detailAccountId"
      :initial-range="range"
      @close="showDetail = false"
      @updated="reload(false)"
    />

    <AccountLifecycleWeComModal :show="showWeComModal" @close="showWeComModal = false" />

    <AccountLifecyclePanoramaModal
      :show="showPanoramaModal"
      @close="showPanoramaModal = false"
      @select-account="handleSelectPanoramaAccount"
    />

    <!-- Migration Export Modal -->
    <div
      v-if="showExportModal"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
      @click.self="!exporting && (showExportModal = false)"
    >
      <div class="card w-full max-w-lg p-5 shadow-xl">
        <div class="flex items-start justify-between gap-3">
          <div>
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              {{ t('admin.accountLifecycle.exportModal.title') }}
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.exportModal.subtitle') }}
            </p>
          </div>
          <button
            type="button"
            class="rounded-lg p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-200"
            :disabled="exporting"
            @click="showExportModal = false"
          >
            ✕
          </button>
        </div>

        <div class="mt-4 space-y-4">
          <div>
            <div class="mb-2 text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.exportModal.scopeLabel') }}
            </div>
            <div class="space-y-2">
              <button
                v-for="opt in exportScopeOptions"
                :key="opt.value"
                type="button"
                :class="[
                  'flex w-full items-center justify-between gap-3 rounded-xl border px-3.5 py-2.5 text-left transition',
                  exportScope === opt.value
                    ? 'border-primary-500 bg-primary-50/70 dark:border-primary-500 dark:bg-primary-900/20'
                    : 'border-gray-200 hover:border-gray-300 dark:border-dark-700 dark:hover:border-dark-600'
                ]"
                @click="exportScope = opt.value"
              >
                <div>
                  <div class="text-sm font-medium text-gray-900 dark:text-white">{{ opt.label }}</div>
                  <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ opt.desc }}</div>
                </div>
                <span
                  v-if="opt.count !== null"
                  class="rounded-full bg-gray-100 px-2 py-0.5 text-xs font-semibold text-gray-700 dark:bg-dark-700 dark:text-gray-200"
                >
                  {{ formatNumber(opt.count) }}
                </span>
              </button>
            </div>
          </div>

          <div>
            <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.exportModal.platformLabel') }}
            </label>
            <select v-model="exportPlatform" class="input h-9 w-full py-1 text-sm">
              <option value="openai">{{ t('admin.accountLifecycle.exportModal.platformOpenAI') }}</option>
              <option value="all">{{ t('admin.accountLifecycle.exportModal.platformAll') }}</option>
            </select>
          </div>

          <div class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
            {{ t('admin.accountLifecycle.exportModal.securityHint') }}
          </div>
        </div>

        <div class="mt-5 flex items-center justify-end gap-2">
          <button
            type="button"
            class="btn btn-secondary h-9 px-4 text-sm"
            :disabled="exporting"
            @click="showExportModal = false"
          >
            {{ t('admin.accountLifecycle.actions.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary h-9 px-4 text-sm"
            :disabled="exporting"
            @click="handleExportMigration"
          >
            {{ exporting ? t('admin.accountLifecycle.actions.exporting') : t('admin.accountLifecycle.exportModal.confirm') }}
          </button>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import AccountLifecycleDetailModal from '@/components/account/AccountLifecycleDetailModal.vue'
import AccountLifecycleWeComModal from '@/components/account/AccountLifecycleWeComModal.vue'
import AccountLifecyclePanoramaModal from '@/components/account/AccountLifecyclePanoramaModal.vue'
import { useAppStore } from '@/stores'
import {
  accountLifecycleAPI,
  type AccountLifecycleDegradationSummary,
  type AccountLifecycleListItem,
  type AccountLifecycleOverview,
  type AccountLifecycleProfile,
  type AccountLifecycleRange,
  type AccountLifecycleStage
} from '@/api/admin/accountLifecycle'

const { t } = useI18n()
const route = useRoute()
const appStore = useAppStore()

const stage = ref<AccountLifecycleStage>('paid_active')
const range = ref<AccountLifecycleRange>('all')
const customStart = ref('')
const customEnd = ref('')
const sortBy = ref('account_name')
const sortOrder = ref<'asc' | 'desc'>('asc')
const page = ref(1)
const pageSize = ref(20)
const total = ref(0)
const loading = ref(false)
const syncing = ref(false)
const lastSyncedAt = ref<string | null>(null)
const items = ref<AccountLifecycleListItem[]>([])
const overview = ref<AccountLifecycleOverview | null>(null)

const filters = reactive({
  search: '',
  platform: '',
  status: '',
  monitor_status: '',
  archive_reason: ''
})

const showDetail = ref(false)
const detailAccountId = ref<number | null>(null)
const showWeComModal = ref(false)
const showPanoramaModal = ref(false)
const showExportModal = ref(false)
const exporting = ref(false)
const exportScope = ref<AccountLifecycleStage>('all')
const exportPlatform = ref('openai')

const stageTabs = computed(() => [
  {
    value: 'paid_active' as const,
    label: t('admin.accountLifecycle.tabs.paid_active'),
    count: overview.value?.paid_active_accounts ?? null,
    dividerBefore: false,
    ended: false
  },
  {
    value: 'active' as const,
    label: t('admin.accountLifecycle.tabs.active'),
    count: overview.value?.active_accounts ?? null,
    dividerBefore: false,
    ended: false
  },
  {
    value: 'expired_free' as const,
    label: t('admin.accountLifecycle.tabs.expired_free'),
    count: overview.value?.expired_free_accounts ?? null,
    dividerBefore: false,
    ended: false
  },
  {
    value: 'archived' as const,
    label: t('admin.accountLifecycle.tabs.archived'),
    count: overview.value?.archived_accounts ?? null,
    dividerBefore: true,
    ended: true
  },
  {
    value: 'all' as const,
    label: t('admin.accountLifecycle.tabs.all'),
    count: overview.value?.all_accounts ?? null,
    dividerBefore: false,
    ended: false
  }
])

const exportScopeOptions = computed(() => [
  {
    value: 'all' as const,
    label: t('admin.accountLifecycle.exportModal.scopeAll'),
    desc: t('admin.accountLifecycle.exportModal.scopeAllDesc'),
    count: overview.value?.all_accounts ?? null
  },
  {
    value: 'active' as const,
    label: t('admin.accountLifecycle.exportModal.scopeActive'),
    desc: t('admin.accountLifecycle.exportModal.scopeActiveDesc'),
    count: overview.value?.active_accounts ?? null
  },
  {
    value: 'archived' as const,
    label: t('admin.accountLifecycle.exportModal.scopeArchived'),
    desc: t('admin.accountLifecycle.exportModal.scopeArchivedDesc'),
    count: overview.value?.archived_accounts ?? null
  }
])

const rangeOptions = computed(() => [
  { value: 'today' as const, label: t('admin.accountLifecycle.ranges.today') },
  { value: '7d' as const, label: t('admin.accountLifecycle.ranges.7d') },
  { value: '30d' as const, label: t('admin.accountLifecycle.ranges.30d') },
  { value: 'all' as const, label: t('admin.accountLifecycle.ranges.all') },
  { value: 'custom' as const, label: t('admin.accountLifecycle.ranges.custom') }
])

const sortOptions = computed(() => [
  { value: 'account_name', label: t('admin.accountLifecycle.filters.sortOptions.account_name') },
  { value: 'email', label: t('admin.accountLifecycle.filters.sortOptions.email') },
  { value: 'standard_cost', label: t('admin.accountLifecycle.filters.sortOptions.standard_cost') },
  { value: 'user_cost', label: t('admin.accountLifecycle.filters.sortOptions.user_cost') },
  { value: 'total_tokens', label: t('admin.accountLifecycle.filters.sortOptions.total_tokens') },
  { value: 'success_requests', label: t('admin.accountLifecycle.filters.sortOptions.success_requests') },
  { value: 'effective_success_rate', label: t('admin.accountLifecycle.filters.sortOptions.effective_success_rate') },
  { value: 'error_total', label: t('admin.accountLifecycle.filters.sortOptions.error_total') },
  { value: 'error_403', label: t('admin.accountLifecycle.filters.sortOptions.error_403') },
  { value: 'error_503', label: t('admin.accountLifecycle.filters.sortOptions.error_503') },
  { value: 'survival_days', label: t('admin.accountLifecycle.filters.sortOptions.survival_days') },
  { value: 'archived_at', label: t('admin.accountLifecycle.filters.sortOptions.archived_at') },
  { value: 'created_at', label: t('admin.accountLifecycle.filters.sortOptions.created_at') }
])

const archiveReasonBreakdown = computed(() => {
  const counts = overview.value?.archive_reason_counts || {}
  return Object.entries(counts)
    .filter(([, count]) => count > 0)
    .map(([reason, count]) => ({ reason, count }))
    .sort((a, b) => b.count - a.count)
})

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))

const emptyMessage = computed(() => {
  if (stage.value === 'paid_active') return t('admin.accountLifecycle.empty.paid_active')
  if (stage.value === 'expired_free') return t('admin.accountLifecycle.empty.expired_free')
  if (stage.value === 'archived') return t('admin.accountLifecycle.empty.archived')
  if (stage.value === 'all') return t('admin.accountLifecycle.empty.all')
  return t('admin.accountLifecycle.empty.active')
})

async function reload(resetPage = false) {
  if (resetPage) page.value = 1
  loading.value = true
  try {
    const res = await accountLifecycleAPI.list({
      stage: stage.value,
      range: range.value,
      start_date: range.value === 'custom' ? customStart.value || undefined : undefined,
      end_date: range.value === 'custom' ? customEnd.value || undefined : undefined,
      platform: filters.platform || undefined,
      status: stage.value !== 'archived' ? filters.status || undefined : undefined,
      monitor_status: filters.monitor_status || undefined,
      archive_reason: stage.value === 'archived' || stage.value === 'all' ? filters.archive_reason || undefined : undefined,
      search: filters.search || undefined,
      sort_by: sortBy.value,
      sort_order: sortOrder.value,
      page: page.value,
      page_size: pageSize.value
    })
    items.value = res.items || []
    total.value = res.total || 0
    overview.value = res.overview || null
    lastSyncedAt.value = res.last_synced_at || null
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to load account lifecycle')
  } finally {
    loading.value = false
  }
}

function switchStage(next: AccountLifecycleStage) {
  if (stage.value === next) return
  stage.value = next
  if (next === 'archived') {
    filters.status = ''
  } else if (next === 'paid_active' || next === 'expired_free' || next === 'active') {
    filters.archive_reason = ''
  }
  reload(true)
}

function handleSortByChange() {
  sortOrder.value = sortBy.value === 'account_name' || sortBy.value === 'email' ? 'asc' : 'desc'
  reload(true)
}

function selectRange(next: AccountLifecycleRange) {
  range.value = next
  if (next !== 'custom') {
    reload(true)
  }
}

function toggleSortOrder() {
  sortOrder.value = sortOrder.value === 'desc' ? 'asc' : 'desc'
  reload(true)
}

function toggleArchiveReasonFilter(reason: string) {
  filters.archive_reason = filters.archive_reason === reason ? '' : reason
  reload(true)
}

function goToPage(p: number) {
  page.value = p
  reload(false)
}

function openDetail(accountId: number) {
  detailAccountId.value = accountId
  showDetail.value = true
}

function handleSelectPanoramaAccount(accountId: number) {
  showPanoramaModal.value = false
  openDetail(accountId)
}

async function handleSync(fullBackfill: boolean) {
  syncing.value = true
  try {
    const res = await accountLifecycleAPI.triggerSync(fullBackfill)
    appStore.showSuccess(t('admin.accountLifecycle.actions.syncSuccess', { ms: res.duration_ms }))
    await reload(false)
  } catch (err: any) {
    appStore.showError(err?.message || t('admin.accountLifecycle.actions.syncFailed'))
  } finally {
    syncing.value = false
  }
}

function openExportModal() {
  exportScope.value = stage.value === 'archived' ? 'archived' : stage.value === 'active' ? 'active' : 'all'
  exportPlatform.value = filters.platform === '' ? 'openai' : filters.platform
  showExportModal.value = true
}

async function handleExportMigration() {
  exporting.value = true
  try {
    const { blob, filename } = await accountLifecycleAPI.exportMigrationBundle({
      scope: exportScope.value,
      platform: exportPlatform.value
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    showExportModal.value = false
    appStore.showSuccess(t('admin.accountLifecycle.exportModal.success', { filename }))
  } catch (err: any) {
    appStore.showError(err?.message || t('admin.accountLifecycle.exportModal.failed'))
  } finally {
    exporting.value = false
  }
}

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

function formatDateTime(raw: string): string {
  const d = new Date(raw)
  return Number.isNaN(d.getTime()) ? raw : d.toLocaleString()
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

function planJourneySteps(profile: AccountLifecycleProfile): string[] {
  const steps: string[] = []
  for (const st of profile.plan_history || []) {
    const p = (st.plan || '').trim().toLowerCase()
    if (p && steps[steps.length - 1] !== p) {
      steps.push(p)
    }
  }
  const cur = (profile.plan_type || '').trim().toLowerCase()
  if (cur && steps[steps.length - 1] !== cur) {
    steps.push(cur)
  }
  return steps
}

function formatShortSpan(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds || 0))
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  const mins = Math.floor((s % 3600) / 60)
  if (days > 0) return hours > 0 ? `${days}天${hours}时` : `${days}天`
  if (hours > 0) return mins > 0 ? `${hours}时${mins}分` : `${hours}小时`
  if (mins > 0) return `${mins}分`
  return s > 0 ? '<1分' : '0'
}

function timelineBarItems(deg: AccountLifecycleDegradationSummary, archivedAt: string | null) {
  const segs = deg.merged_timeline_segments?.length ? deg.merged_timeline_segments : deg.timeline_segments || []
  const capMs = archivedAt ? Date.parse(archivedAt) : Date.now()
  const nowMs = Number.isFinite(capMs) ? capMs : Date.now()
  const durations = segs.map((seg, idx) => {
    const startMs = Date.parse(seg.start)
    const endMs = seg.end
      ? Date.parse(seg.end)
      : idx + 1 < segs.length
        ? Date.parse(segs[idx + 1].start)
        : nowMs
    const ms = Number.isFinite(startMs) && Number.isFinite(endMs) ? Math.max(60000, endMs - startMs) : 60000
    return { state: seg.state, ms }
  })
  const total = durations.reduce((acc, item) => acc + item.ms, 0) || 1
  return durations.map((item) => ({
    state: item.state,
    weight: Math.max(item.ms / total, 0.02)
  }))
}

function timelineTooltip(deg: AccountLifecycleDegradationSummary, archivedAt: string | null): string {
  const segs = deg.merged_timeline_segments?.length ? deg.merged_timeline_segments : deg.timeline_segments || []
  if (!segs.length) return ''
  const capMs = archivedAt ? Date.parse(archivedAt) : Date.now()
  const nowMs = Number.isFinite(capMs) ? capMs : Date.now()
  return segs
    .slice(-6)
    .map((seg, idx, arr) => {
      const startMs = Date.parse(seg.start)
      const endMs = seg.end ? Date.parse(seg.end) : idx + 1 < arr.length ? Date.parse(arr[idx + 1].start) : nowMs
      const dur = Number.isFinite(startMs) && Number.isFinite(endMs) ? formatShortSpan((endMs - startMs) / 1000) : '-'
      const label = seg.state === 'degraded' ? t('admin.accountLifecycle.detail.degradation.statuses.degraded') : t('admin.accountLifecycle.detail.degradation.statuses.normal')
      return `${label} ${dur}`
    })
    .join(' → ')
}

function syncDetailFromQuery() {
  const raw = Array.isArray(route?.query?.account_id) ? route.query.account_id[0] : route?.query?.account_id
  const id = Number(raw)
  if (Number.isSafeInteger(id) && id > 0) {
    openDetail(id)
  }
}

watch(
  () => route?.query?.account_id,
  () => {
    syncDetailFromQuery()
  }
)

onMounted(() => {
  reload(false)
  syncDetailFromQuery()
})
</script>
