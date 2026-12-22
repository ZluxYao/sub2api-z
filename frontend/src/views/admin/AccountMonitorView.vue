<template>
  <AppLayout>
    <div class="space-y-5">
      <!-- Top Mode & Global Slots Banner -->
      <div class="card p-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2.5">
            <span
              :class="[
                'rounded-full px-3 py-1 text-xs font-semibold',
                config.dispatch_mode === 'active'
                  ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                  : config.dispatch_mode === 'shadow'
                    ? 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                    : 'bg-gray-200 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
              ]"
            >
              {{ t(`admin.accountMonitor.dispatchModes.${config.dispatch_mode}`) }}
            </span>

            <span class="text-xs text-gray-600 dark:text-gray-300">
              {{ t('admin.accountMonitor.labels.mildGroupSlot') }}:
              <strong class="font-semibold text-gray-900 dark:text-white">{{ groupNameById(config.mild_degraded_group_id) }}</strong>
            </span>
            <span class="text-gray-300 dark:text-dark-600">|</span>
            <span class="text-xs text-gray-600 dark:text-gray-300">
              {{ t('admin.accountMonitor.labels.degradedGroupSlot') }}:
              <strong class="font-semibold text-gray-900 dark:text-white">{{ groupNameById(config.degraded_group_id) }}</strong>
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button type="button" class="btn btn-secondary h-8 px-3 text-xs" :disabled="loading" @click="loadDashboard">
              <Icon name="refresh" size="sm" :class="['mr-1', loading && 'animate-spin']" />
              {{ t('admin.accountMonitor.actions.refresh') }}
            </button>
            <button type="button" class="btn btn-secondary h-8 px-3 text-xs" @click="openLegacyImport">
              {{ t('admin.accountMonitor.actions.importLegacyPlugin') }}
            </button>
            <button type="button" class="btn btn-primary h-8 px-3 text-xs" @click="showSettings = true">
              {{ t('admin.accountMonitor.actions.settings') }}
            </button>
          </div>
        </div>
      </div>

      <!-- Summary KPI Strip -->
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6">
        <div class="card p-3.5">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.summary.normal') }}</div>
          <div class="mt-1 text-2xl font-bold text-emerald-600 dark:text-emerald-400">{{ summary.normal_count }}</div>
        </div>
        <div class="card p-3.5">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.summary.mildDegraded') }}</div>
          <div class="mt-1 text-2xl font-bold text-amber-600 dark:text-amber-400">{{ summary.mild_degraded_count }}</div>
        </div>
        <div class="card p-3.5">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.summary.degraded') }}</div>
          <div class="mt-1 text-2xl font-bold text-rose-600 dark:text-rose-400">{{ summary.degraded_count }}</div>
        </div>
        <div class="card p-3.5">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.summary.unknown') }}</div>
          <div class="mt-1 text-2xl font-bold text-gray-700 dark:text-gray-300">{{ summary.unknown_count }}</div>
        </div>
        <div class="card p-3.5">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.summary.healthyBound') }}</div>
          <div class="mt-1 text-lg font-bold text-primary-600 dark:text-primary-400">{{ summary.bound_healthy_count }}</div>
          <div class="text-[11px] text-gray-500 dark:text-gray-400">
            {{ t('admin.accountMonitor.summary.boundSplit', { bound: summary.bound_healthy_count, unbound: summary.unbound_healthy_count }) }}
          </div>
        </div>
        <div
          class="card cursor-pointer p-3.5 transition hover:border-primary-400"
          @click="showRegionStats = !showRegionStats"
        >
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.summary.paidNormalRate') }}</div>
          <div class="mt-1 text-lg font-bold text-indigo-600 dark:text-indigo-400">
            {{ summary.paid_normal_rate !== null ? `${summary.paid_normal_rate.toFixed(1)}%` : '—' }}
          </div>
          <div class="text-[11px] text-gray-500 dark:text-gray-400">
            {{ t('admin.accountMonitor.summary.paidSplit', { normal: summary.paid_normal, total: summary.paid_total }) }}
          </div>
        </div>
      </div>

      <!-- Expandable Region Normal/Survival Panel -->
      <div v-if="showRegionStats && summary.region_stats?.length" class="card p-4">
        <div class="mb-2.5 text-xs font-semibold text-gray-800 dark:text-gray-200">
          {{ t('admin.accountMonitor.summary.regionPanelTitle') }}
        </div>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
          <div
            v-for="rs in summary.region_stats"
            :key="rs.region"
            class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700"
          >
            <div class="flex items-center justify-between font-semibold text-gray-900 dark:text-white">
              <span>{{ rs.region }}</span>
              <span>{{ rs.normal }}/{{ rs.total }} ({{ rs.normal_rate.toFixed(1) }}%)</span>
            </div>
            <div class="mt-1 flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400">
              <span>{{ t('admin.accountMonitor.filters.upgradeReady') }}: {{ rs.upgrade_ready }} ({{ rs.survival_rate.toFixed(1) }}%)</span>
              <span>{{ t('admin.accountMonitor.statuses.degraded') }}: {{ rs.degraded }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Tabs, Filters & Batch Bar -->
      <div class="card p-4 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
            <button
              v-for="tab in typeTabs"
              :key="tab.value"
              type="button"
              :class="[
                'rounded-lg px-3 py-1.5 text-xs font-medium transition',
                typeTab === tab.value
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
              ]"
              @click="typeTab = tab.value"
            >
              {{ tab.label }} ({{ tab.count }})
            </button>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <div class="relative w-56">
              <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
              <input
                v-model.trim="searchText"
                type="text"
                class="input h-8 pl-8 text-xs"
                :placeholder="t('admin.accountMonitor.filters.searchPlaceholder')"
              />
            </div>

            <select v-model="statusFilter" class="input h-8 w-36 text-xs">
              <option value="">{{ t('admin.accountMonitor.filters.all') }}</option>
              <option value="normal">{{ t('admin.accountMonitor.statuses.normal') }}</option>
              <option value="mild_degraded">{{ t('admin.accountMonitor.statuses.mild_degraded') }}</option>
              <option value="degraded">{{ t('admin.accountMonitor.statuses.degraded') }}</option>
              <option value="unknown">{{ t('admin.accountMonitor.statuses.unknown') }}</option>
              <option value="unbound">{{ t('admin.accountMonitor.filters.unbound') }}</option>
              <option value="upgrade_ready">{{ t('admin.accountMonitor.filters.upgradeReady') }}</option>
              <option value="expiring_soon">{{ t('admin.accountMonitor.filters.expiringSoon') }}</option>
              <option value="stopped">{{ t('admin.accountMonitor.filters.stopped') }}</option>
            </select>

            <select v-if="regionOptions.length" v-model="regionFilter" class="input h-8 w-32 text-xs">
              <option value="">{{ t('admin.accountMonitor.filters.allRegions') }}</option>
              <option v-for="reg in regionOptions" :key="reg" :value="reg">{{ reg }}</option>
            </select>
          </div>
        </div>

        <!-- Batch Action Bar -->
        <div
          v-if="selectedIds.length > 0"
          class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary-200 bg-primary-50/70 px-3 py-2 dark:border-primary-800/50 dark:bg-primary-950/30"
        >
          <span class="text-xs font-semibold text-primary-800 dark:text-primary-200">
            {{ t('admin.accountMonitor.labels.selectedCount', { count: selectedIds.length }) }}
          </span>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-primary h-7 px-3 text-xs" :disabled="batchBusy" @click="runBatchProbe">
              {{ t('admin.accountMonitor.actions.batchProbe', { count: selectedIds.length }) }}
            </button>
            <button type="button" class="btn btn-secondary h-7 px-3 text-xs" :disabled="batchBusy" @click="openBatchHealthyModal">
              {{ t('admin.accountMonitor.actions.batchSetHealthy') }}
            </button>
            <button type="button" class="btn btn-secondary h-7 px-3 text-xs" :disabled="batchBusy" @click="applyCurrentAsHealthyBatch">
              {{ t('admin.accountMonitor.actions.useCurrentAsHealthy') }}
            </button>
          </div>
        </div>
      </div>

      <!-- Main Table -->
      <div class="card overflow-hidden">
        <div v-if="loading && accounts.length === 0" class="flex items-center justify-center py-16">
          <LoadingSpinner />
        </div>

        <div v-else class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-800/80">
              <tr>
                <th class="w-10 px-3 py-3 text-center">
                  <input type="checkbox" :checked="allVisibleSelected" @change="toggleSelectAll" />
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.columns.account') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.columns.status') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.columns.groups') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.columns.policy') }}
                </th>
                <th class="px-3 py-3 text-left text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.columns.bars') }}
                </th>
                <th class="px-4 py-3 text-right text-xs font-semibold text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.columns.actions') }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-900/40">
              <tr v-if="filteredAccounts.length === 0">
                <td colspan="7" class="px-4 py-10 text-center text-xs text-gray-500 dark:text-gray-400">
                  {{ t('admin.accountMonitor.labels.emptyAccounts') }}
                </td>
              </tr>
              <tr v-for="row in filteredAccounts" :key="row.account_id" class="hover:bg-gray-50/90 dark:hover:bg-dark-800/60">
                <td class="px-3 py-3 text-center">
                  <input
                    type="checkbox"
                    :checked="selectedIds.includes(row.account_id)"
                    @change="toggleSelect(row.account_id)"
                  />
                </td>

                <!-- Account -->
                <td class="px-3 py-3">
                  <div class="max-w-[240px]">
                    <div class="flex items-center gap-1.5">
                      <span class="truncate text-sm font-medium text-gray-900 dark:text-white" :title="row.account_name">
                        {{ row.account_name }}
                      </span>
                      <span class="shrink-0 font-mono text-[11px] text-gray-400">#{{ row.account_id }}</span>
                    </div>
                    <div class="mt-0.5 flex flex-wrap items-center gap-1 text-[11px] text-gray-500 dark:text-gray-400">
                      <span
                        :class="[
                          'rounded px-1.5 py-0.5 font-medium',
                          row.account_type === 'apikey'
                            ? 'bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
                            : 'bg-indigo-50 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300'
                        ]"
                      >
                        {{ row.account_type === 'apikey' ? 'API Key' : (row.plan_type || 'OAuth').toUpperCase() }}
                      </span>
                      <span v-if="row.state.region" class="rounded bg-gray-100 px-1.5 py-0.5 dark:bg-dark-700">
                        {{ row.state.region }}
                      </span>
                      <span v-if="row.proxy_name" class="truncate max-w-[110px]">{{ row.proxy_name }}</span>
                      <span v-if="row.state.renewal_off" class="rounded bg-rose-50 px-1.5 py-0.5 text-rose-600 dark:bg-rose-900/30 dark:text-rose-300">
                        {{ t('admin.accountMonitor.accountModal.renewalOff') }}
                      </span>
                    </div>
                  </div>
                </td>

                <!-- Monitor Status & Streak -->
                <td class="whitespace-nowrap px-3 py-3">
                  <div class="space-y-1">
                    <span :class="['inline-flex rounded-full px-2.5 py-0.5 text-xs font-semibold', statusBadgeClass(row.state.monitor_status)]">
                      {{ t(`admin.accountMonitor.statuses.${row.state.monitor_status || 'unknown'}`) }}
                    </span>
                    <div v-if="row.streak_days > 0" class="text-[11px] text-emerald-600 dark:text-emerald-400">
                      {{ t('admin.accountMonitor.labels.streakDays', { days: row.streak_days }) }}
                      <span v-if="row.upgrade_ready" class="ml-1 rounded bg-emerald-100 px-1 py-0.5 text-[10px] font-semibold dark:bg-emerald-900/40">
                        {{ t('admin.accountMonitor.filters.upgradeReady') }}
                      </span>
                    </div>
                    <div v-if="row.state.stop_code > 0" class="text-[11px] font-medium text-rose-600 dark:text-rose-400">
                      {{ t('admin.accountMonitor.labels.stopBadge', { code: row.state.stop_code }) }}
                    </div>
                  </div>
                </td>

                <!-- Healthy Groups & Current Groups -->
                <td class="px-3 py-3 text-xs">
                  <div v-if="row.account_type === 'apikey'" class="text-sky-600 dark:text-sky-400">
                    {{ t('admin.accountMonitor.labels.apiKeyNoMove') }}
                  </div>
                  <div v-else class="space-y-1">
                    <div class="flex flex-wrap items-center gap-1">
                      <span class="text-[11px] text-gray-400">{{ t('admin.accountMonitor.labels.healthyGroups') }}:</span>
                      <template v-if="row.healthy_groups?.length">
                        <span
                          v-for="g in row.healthy_groups"
                          :key="g.id"
                          class="rounded bg-emerald-50 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                        >
                          {{ g.name }}
                        </span>
                      </template>
                      <span v-else class="text-[11px] text-gray-400">
                        {{ t('admin.accountMonitor.labels.unboundHint') }}
                      </span>
                    </div>
                    <div class="flex flex-wrap items-center gap-1">
                      <span class="text-[11px] text-gray-400">{{ t('admin.accountMonitor.labels.currentGroups') }}:</span>
                      <span
                        v-for="g in row.current_groups"
                        :key="g.id"
                        class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-700 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ g.name }}
                      </span>
                      <span v-if="!row.current_groups?.length" class="text-[11px] text-gray-400">—</span>
                    </div>
                  </div>
                </td>

                <!-- Effective Policy -->
                <td class="whitespace-nowrap px-3 py-3 text-xs">
                  <div class="font-medium text-gray-900 dark:text-gray-100">
                    {{ row.effective_policy_name || '—' }}
                  </div>
                  <div class="text-[11px] text-gray-500 dark:text-gray-400">
                    {{ t(`admin.accountMonitor.policySources.${row.effective_policy_source || 'none'}`) }}
                    <span v-if="row.effective_model"> · {{ row.effective_model }}</span>
                  </div>
                </td>

                <!-- IQ Color Bars -->
                <td class="px-3 py-3">
                  <div v-if="row.recent_runs?.length" class="flex flex-wrap items-center gap-1">
                    <button
                      v-for="run in row.recent_runs"
                      :key="run.id"
                      type="button"
                      :title="`${t(`admin.accountMonitor.roundResults.${run.round_result}`)} · ${run.model} · ${run.duration_ms}ms`"
                      :class="['h-5 w-2.5 rounded-sm transition hover:scale-125', runBarClass(run.round_result)]"
                      @click="inspectRun(run)"
                    />
                  </div>
                  <span v-else class="text-xs text-gray-400">{{ t('admin.accountMonitor.labels.noRunsYet') }}</span>
                </td>

                <!-- Actions -->
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="inline-flex items-center gap-1.5">
                    <button
                      type="button"
                      class="rounded-lg bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 hover:bg-primary-100 disabled:opacity-50 dark:bg-primary-900/30 dark:text-primary-300"
                      :disabled="probingIds.has(row.account_id)"
                      @click="probeSingle(row.account_id)"
                    >
                      {{ probingIds.has(row.account_id) ? t('admin.accountMonitor.actions.probing') : t('admin.accountMonitor.actions.probeNow') }}
                    </button>
                    <button
                      type="button"
                      class="rounded-lg bg-gray-100 px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200"
                      @click="openAccountModal(row)"
                    >
                      {{ t('admin.accountMonitor.actions.accountSettings') }}
                    </button>
                    <button
                      v-if="row.state.stop_code > 0"
                      type="button"
                      class="rounded-lg bg-emerald-100 px-2.5 py-1 text-xs font-medium text-emerald-700 hover:bg-emerald-200 dark:bg-emerald-900/40 dark:text-emerald-300"
                      @click="resumeStopped(row.account_id)"
                    >
                      {{ t('admin.accountMonitor.actions.resume') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <!-- Settings Modal -->
    <AccountMonitorSettingsModal
      :show="showSettings"
      :config="config"
      :questions="questions"
      :policies="policies"
      :groups="groups"
      :dispatch-logs="dispatchLogs"
      @close="showSettings = false"
      @updated="loadDashboard"
    />

    <!-- Single Account Settings Dialog -->
    <BaseDialog
      :show="showAccountModal"
      :title="t('admin.accountMonitor.accountModal.title')"
      width="normal"
      @close="showAccountModal = false"
    >
      <div v-if="editingRow" class="space-y-4">
        <div class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ editingRow.account_name }} <span class="font-mono text-xs text-gray-400">#{{ editingRow.account_id }}</span>
        </div>

        <div v-if="editingRow.account_type === 'apikey'" class="rounded-lg bg-sky-50 px-3 py-2 text-xs text-sky-700 dark:bg-sky-950/30 dark:text-sky-300">
          {{ t('admin.accountMonitor.accountModal.apiKeyReadonlyHint') }}
        </div>
        <div v-else class="space-y-2">
          <label class="input-label text-xs">{{ t('admin.accountMonitor.accountModal.healthyGroups') }}</label>
          <p class="text-[11px] text-gray-500 dark:text-gray-400">
            {{ t('admin.accountMonitor.accountModal.healthyGroupsHint') }}
          </p>
          <div class="flex flex-wrap gap-2">
            <label
              v-for="g in healthyCandidateGroups"
              :key="g.id"
              class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200 px-2.5 py-1 text-xs dark:border-dark-700"
            >
              <input
                type="checkbox"
                :checked="acctDraft.healthy_group_ids.includes(g.id)"
                @change="toggleDraftGroup(acctDraft.healthy_group_ids, g.id)"
              />
              <span>{{ g.name }}</span>
            </label>
          </div>
          <label class="flex items-center gap-2 pt-1 text-xs text-gray-700 dark:text-gray-200">
            <input v-model="acctDraft.auto_dispatch_enabled" type="checkbox" class="rounded" />
            {{ t('admin.accountMonitor.accountModal.autoDispatch') }}
          </label>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.accountModal.policyOverride') }}</label>
            <select v-model="acctDraft.policy_id" class="input text-xs">
              <option :value="null">{{ t('admin.accountMonitor.accountModal.followDefault') }}</option>
              <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.accountModal.manualStatus') }}</label>
            <select v-model="acctDraft.monitor_status" class="input text-xs">
              <option value="normal">{{ t('admin.accountMonitor.statuses.normal') }}</option>
              <option value="mild_degraded">{{ t('admin.accountMonitor.statuses.mild_degraded') }}</option>
              <option value="degraded">{{ t('admin.accountMonitor.statuses.degraded') }}</option>
              <option value="unknown">{{ t('admin.accountMonitor.statuses.unknown') }}</option>
            </select>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.accountModal.region') }}</label>
            <input
              v-model.trim="acctDraft.region"
              type="text"
              class="input text-xs"
              :placeholder="t('admin.accountMonitor.accountModal.regionPlaceholder')"
            />
          </div>
          <div class="flex flex-col justify-end gap-1.5">
            <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="acctDraft.policy_disabled" type="checkbox" class="rounded" />
              {{ t('admin.accountMonitor.accountModal.disableSchedule') }}
            </label>
            <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="acctDraft.renewal_off" type="checkbox" class="rounded" />
              {{ t('admin.accountMonitor.accountModal.renewalOff') }}
            </label>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="showAccountModal = false">
            {{ t('admin.accountMonitor.actions.cancel') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="savingAccount" @click="saveAccountSettings">
            {{ t('admin.accountMonitor.actions.saveAndFinish') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Batch Set Healthy Groups Dialog -->
    <BaseDialog
      :show="showBatchHealthy"
      :title="t('admin.accountMonitor.batchModal.title', { count: selectedIds.length })"
      width="normal"
      @close="showBatchHealthy = false"
    >
      <div class="space-y-3">
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.batchModal.hint') }}</p>
        <div class="flex flex-wrap gap-2">
          <label
            v-for="g in healthyCandidateGroups"
            :key="g.id"
            class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200 px-2.5 py-1.5 text-xs dark:border-dark-700"
          >
            <input
              type="checkbox"
              :checked="batchHealthyIds.includes(g.id)"
              @change="toggleDraftGroup(batchHealthyIds, g.id)"
            />
            <span>{{ g.name }}</span>
          </label>
        </div>
        <p class="text-[11px] text-gray-400">{{ t('admin.accountMonitor.batchModal.clearHint') }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="showBatchHealthy = false">
            {{ t('admin.accountMonitor.actions.cancel') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="batchBusy" @click="submitBatchHealthy">
            {{ t('admin.accountMonitor.actions.saveAndFinish') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Run Inspector Dialog -->
    <BaseDialog
      :show="Boolean(inspectedRun)"
      :title="t('admin.accountMonitor.runModal.title')"
      width="wide"
      @close="inspectedRun = null"
    >
      <div v-if="inspectedRun" class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
          <span>
            {{ inspectedRun.model }} · {{ t(`admin.accountMonitor.roundResults.${inspectedRun.round_result}`) }} · {{ inspectedRun.duration_ms }}ms
          </span>
          <span>{{ formatDateTime(inspectedRun.created_at) }}</span>
        </div>
        <div
          v-for="qr in inspectedRun.question_results"
          :key="`${qr.question_id}-${qr.question_name}`"
          class="rounded-xl border border-gray-200 p-3 space-y-1.5 text-xs dark:border-dark-700"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <span class="font-semibold text-gray-900 dark:text-white">{{ qr.question_name }}</span>
              <span
                :class="[
                  'rounded-full px-2 py-0.5 text-[10px] font-semibold',
                  qr.error
                    ? 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-200'
                    : qr.passed
                      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                      : 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
                ]"
              >
                {{ qr.error ? qr.error : qr.passed ? 'PASS' : 'FAIL' }}
              </span>
            </div>
            <span class="text-[11px] text-gray-400">HTTP {{ qr.http_status || '-' }} · {{ qr.duration_ms }}ms</span>
          </div>
          <div class="text-gray-600 dark:text-gray-300">
            <strong>{{ t('admin.accountMonitor.runModal.expected') }}:</strong>
            {{ qr.match_mode }} = {{ qr.expected_answer }}
          </div>
          <div v-if="qr.answer_text" class="rounded bg-gray-50 p-2 font-mono text-[11px] text-gray-800 dark:bg-dark-800 dark:text-gray-200">
            {{ qr.answer_text }}
          </div>
          <div v-if="qr.response_preview" class="space-y-1">
            <div class="text-[11px] font-medium text-rose-600 dark:text-rose-400">
              {{ t('admin.accountMonitor.runModal.preview') }}
            </div>
            <pre class="max-h-40 overflow-auto rounded bg-gray-900 p-2 text-[11px] text-gray-100">{{ qr.response_preview }}</pre>
          </div>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="copyRunDetails">
            {{ t('admin.accountMonitor.runModal.copy') }}
          </button>
          <button type="button" class="btn btn-primary" @click="inspectedRun = null">
            {{ t('common.close') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Legacy Plugin Import Dialog -->
    <BaseDialog
      :show="showLegacyImport"
      :title="t('admin.accountMonitor.legacyImport.title')"
      width="wide"
      @close="showLegacyImport = false"
    >
      <div class="space-y-4">
        <div class="rounded-xl border border-amber-200 bg-amber-50/70 px-3 py-2 text-xs text-amber-800 dark:border-amber-800/50 dark:bg-amber-950/30 dark:text-amber-200">
          {{ t('admin.accountMonitor.legacyImport.safetyNotice') }}
        </div>

        <div v-if="legacyPreviewLoading" class="flex items-center justify-center py-8">
          <LoadingSpinner />
        </div>

        <div v-else-if="legacyPreview && !legacyPreview.plugin_found" class="rounded-xl border border-gray-200 p-4 text-center text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400">
          {{ t('admin.accountMonitor.legacyImport.notFound') }}
        </div>

        <template v-else-if="legacyPreview">
          <div class="text-xs font-medium text-gray-700 dark:text-gray-200">
            {{
              t('admin.accountMonitor.legacyImport.detectedVersion', {
                version: legacyPreview.plugin_version || '-',
                state: legacyPreview.plugin_state || '-'
              })
            }}
          </div>

          <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
            <div class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700">
              <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.legacyImport.statQuestions') }}</div>
              <div class="mt-0.5 text-base font-bold text-gray-900 dark:text-white">{{ legacyPreview.questions_count }}</div>
            </div>
            <div class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700">
              <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.legacyImport.statPolicies') }}</div>
              <div class="mt-0.5 text-base font-bold text-gray-900 dark:text-white">{{ legacyPreview.policies_count }}</div>
            </div>
            <div class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700">
              <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.legacyImport.statRegions') }}</div>
              <div class="mt-0.5 text-base font-bold text-gray-900 dark:text-white">
                {{ legacyPreview.account_regions_count }} / {{ legacyPreview.renewal_off_count }}
              </div>
            </div>
            <div class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700">
              <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.legacyImport.statStates') }}</div>
              <div class="mt-0.5 text-base font-bold text-gray-900 dark:text-white">
                {{ Math.max(legacyPreview.dispatch_state_count, legacyPreview.timeline_accounts_count) }} / {{ legacyPreview.stopped_accounts_count }}
              </div>
            </div>
            <div class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700">
              <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.legacyImport.statRuns') }}</div>
              <div class="mt-0.5 text-base font-bold text-primary-600 dark:text-primary-400">{{ legacyPreview.estimated_runs_count }}</div>
            </div>
            <div class="rounded-lg border border-gray-200 px-3 py-2 text-xs dark:border-dark-700">
              <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accountMonitor.legacyImport.statLogs') }}</div>
              <div class="mt-0.5 text-base font-bold text-gray-900 dark:text-white">{{ legacyPreview.dispatch_events_count }}</div>
            </div>
          </div>

          <div class="rounded-lg bg-gray-50 px-3 py-2 text-[11px] text-gray-600 dark:bg-dark-800 dark:text-gray-300">
            {{
              t('admin.accountMonitor.legacyImport.detectedGroups', {
                healthy: legacyPreview.detected_healthy_group_ids?.length
                  ? legacyPreview.detected_healthy_group_ids.map((id) => groupNameById(id)).join(', ')
                  : '—',
                mild: groupNameById(legacyPreview.detected_mild_group_id),
                degraded: groupNameById(legacyPreview.detected_degraded_group_id)
              })
            }}
          </div>

          <div class="space-y-2">
            <div class="text-xs font-semibold text-gray-800 dark:text-gray-200">
              {{ t('admin.accountMonitor.legacyImport.optionsTitle') }}
            </div>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_config" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optConfig') }}</span>
            </label>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_questions" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optQuestions') }}</span>
            </label>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_policies" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optPolicies') }}</span>
            </label>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_account_states" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optAccountStates') }}</span>
            </label>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_healthy_groups" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optHealthyGroups') }}</span>
            </label>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_history" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optHistory') }}</span>
            </label>
            <label class="flex items-start gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="legacyOpts.import_dispatch_logs" type="checkbox" class="mt-0.5 rounded" />
              <span>{{ t('admin.accountMonitor.legacyImport.optLogs') }}</span>
            </label>
          </div>
        </template>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="showLegacyImport = false">
            {{ t('admin.accountMonitor.actions.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="legacyImporting || !legacyPreview?.plugin_found"
            @click="runLegacyImport"
          >
            {{
              legacyImporting
                ? t('admin.accountMonitor.legacyImport.importing')
                : t('admin.accountMonitor.legacyImport.startImport')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import AccountMonitorSettingsModal from '@/components/account/AccountMonitorSettingsModal.vue'
import { useAppStore } from '@/stores'
import {
  accountMonitorAPI,
  type AccountMonitorAccountRow,
  type AccountMonitorConfig,
  type AccountMonitorDispatchLog,
  type AccountMonitorPolicy,
  type AccountMonitorQuestion,
  type AccountMonitorRun,
  type AccountMonitorSummary,
  type LegacyPluginImportPreview,
  type MonitorGroupOption,
  type MonitorStatus
} from '@/api/admin/accountMonitor'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const batchBusy = ref(false)
const showSettings = ref(false)
const showRegionStats = ref(false)
const typeTab = ref<'oauth' | 'apikey' | 'all'>('oauth')
const statusFilter = ref('')
const regionFilter = ref('')
const searchText = ref('')
const selectedIds = ref<number[]>([])
const probingIds = ref<Set<number>>(new Set())

const config = ref<AccountMonitorConfig>({
  platform: 'openai',
  dispatch_mode: 'off',
  mild_degraded_group_id: null,
  degraded_group_id: null,
  default_policy_id: null,
  status_policy_normal_id: null,
  status_policy_mild_id: null,
  status_policy_degraded_id: null,
  degrade_rounds: 2,
  recover_rounds: 1,
  mild_review_interval_minutes: 15,
  degraded_cooldown_hours: 24,
  streak_ignore_hours: 2,
  upgrade_days: 9,
  expiry_days: 7,
  obs_503_enabled: false,
  obs_503_window_minutes: 10,
  obs_503_threshold: 5,
  obs_503_count_retry: true,
  stop_codes: [],
  min_normal_reserve: 0,
  max_concurrent_probes: 3
})

const summary = ref<AccountMonitorSummary>({
  total_accounts: 0,
  oauth_count: 0,
  apikey_count: 0,
  normal_count: 0,
  mild_degraded_count: 0,
  degraded_count: 0,
  unknown_count: 0,
  bound_healthy_count: 0,
  unbound_healthy_count: 0,
  stopped_count: 0,
  paid_total: 0,
  paid_normal: 0,
  paid_normal_rate: null,
  region_stats: []
})

const accounts = ref<AccountMonitorAccountRow[]>([])
const questions = ref<AccountMonitorQuestion[]>([])
const policies = ref<AccountMonitorPolicy[]>([])
const groups = ref<MonitorGroupOption[]>([])
const dispatchLogs = ref<AccountMonitorDispatchLog[]>([])

// Single account modal state
const showAccountModal = ref(false)
const savingAccount = ref(false)
const editingRow = ref<AccountMonitorAccountRow | null>(null)
const acctDraft = reactive({
  healthy_group_ids: [] as number[],
  policy_id: null as number | null,
  policy_disabled: false,
  auto_dispatch_enabled: true,
  monitor_status: 'unknown' as MonitorStatus,
  region: '',
  renewal_off: false
})

// Batch healthy groups modal state
const showBatchHealthy = ref(false)
const batchHealthyIds = ref<number[]>([])

// Run inspector modal state
const inspectedRun = ref<AccountMonitorRun | null>(null)

// Legacy plugin import dialog state
const showLegacyImport = ref(false)
const legacyPreviewLoading = ref(false)
const legacyImporting = ref(false)
const legacyPreview = ref<LegacyPluginImportPreview | null>(null)
const legacyOpts = reactive({
  import_config: true,
  import_questions: true,
  import_policies: true,
  import_account_states: true,
  import_healthy_groups: true,
  import_history: true,
  import_dispatch_logs: true
})

const typeTabs = computed(() => [
  { value: 'oauth' as const, label: t('admin.accountMonitor.tabs.oauth'), count: summary.value.oauth_count },
  { value: 'apikey' as const, label: t('admin.accountMonitor.tabs.apikey'), count: summary.value.apikey_count },
  { value: 'all' as const, label: t('admin.accountMonitor.tabs.all'), count: summary.value.total_accounts }
])

const regionOptions = computed(() => {
  const set = new Set<string>()
  for (const a of accounts.value) {
    if (a.state.region) set.add(a.state.region)
  }
  return Array.from(set).sort()
})

const healthyCandidateGroups = computed(() => {
  return groups.value.filter(
    (g) => g.id !== config.value.mild_degraded_group_id && g.id !== config.value.degraded_group_id
  )
})

const filteredAccounts = computed(() => {
  const q = searchText.value.toLowerCase()
  return accounts.value.filter((row) => {
    if (typeTab.value === 'oauth' && row.account_type === 'apikey') return false
    if (typeTab.value === 'apikey' && row.account_type !== 'apikey') return false
    if (regionFilter.value && row.state.region !== regionFilter.value) return false
    if (statusFilter.value) {
      if (statusFilter.value === 'unbound') {
        if (row.account_type === 'apikey' || row.healthy_groups_bound) return false
      } else if (statusFilter.value === 'upgrade_ready') {
        if (!row.upgrade_ready) return false
      } else if (statusFilter.value === 'expiring_soon') {
        if (!row.expiring_soon) return false
      } else if (statusFilter.value === 'stopped') {
        if (row.state.stop_code <= 0) return false
      } else if (row.state.monitor_status !== statusFilter.value) {
        return false
      }
    }
    if (q) {
      const hay = `${row.account_id} ${row.account_name} ${row.proxy_name} ${row.state.region} ${row.plan_type}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const allVisibleSelected = computed(() => {
  if (!filteredAccounts.value.length) return false
  return filteredAccounts.value.every((r) => selectedIds.value.includes(r.account_id))
})

async function loadDashboard() {
  loading.value = true
  try {
    const res = await accountMonitorAPI.getDashboard('openai')
    config.value = res.config
    summary.value = res.summary
    accounts.value = res.accounts || []
    questions.value = res.questions || []
    policies.value = res.policies || []
    groups.value = res.groups || []
    dispatchLogs.value = res.dispatch_logs || []
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to load monitor dashboard')
  } finally {
    loading.value = false
  }
}

function toggleSelect(id: number) {
  const idx = selectedIds.value.indexOf(id)
  if (idx >= 0) selectedIds.value.splice(idx, 1)
  else selectedIds.value.push(id)
}

function toggleSelectAll() {
  if (allVisibleSelected.value) {
    const visibleSet = new Set(filteredAccounts.value.map((r) => r.account_id))
    selectedIds.value = selectedIds.value.filter((id) => !visibleSet.has(id))
  } else {
    const merged = new Set([...selectedIds.value, ...filteredAccounts.value.map((r) => r.account_id)])
    selectedIds.value = Array.from(merged)
  }
}

function toggleDraftGroup(arr: number[], gid: number) {
  const idx = arr.indexOf(gid)
  if (idx >= 0) arr.splice(idx, 1)
  else arr.push(gid)
}

function openAccountModal(row: AccountMonitorAccountRow) {
  editingRow.value = row
  acctDraft.healthy_group_ids = [...(row.state.healthy_group_ids || [])]
  acctDraft.policy_id = row.state.policy_id
  acctDraft.policy_disabled = row.state.policy_disabled
  acctDraft.auto_dispatch_enabled = row.state.auto_dispatch_enabled
  acctDraft.monitor_status = (row.state.monitor_status || 'unknown') as MonitorStatus
  acctDraft.region = row.state.region || ''
  acctDraft.renewal_off = row.state.renewal_off
  showAccountModal.value = true
}

async function saveAccountSettings() {
  if (!editingRow.value) return
  savingAccount.value = true
  try {
    await accountMonitorAPI.updateAccount(editingRow.value.account_id, {
      healthy_group_ids: editingRow.value.account_type === 'apikey' ? undefined : acctDraft.healthy_group_ids,
      policy_id: acctDraft.policy_id,
      clear_policy_id: acctDraft.policy_id === null,
      policy_disabled: acctDraft.policy_disabled,
      auto_dispatch_enabled: acctDraft.auto_dispatch_enabled,
      monitor_status: acctDraft.monitor_status,
      region: acctDraft.region,
      renewal_off: acctDraft.renewal_off
    })
    showAccountModal.value = false
    appStore.showSuccess(t('admin.accountMonitor.messages.saved'))
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Save failed')
  } finally {
    savingAccount.value = false
  }
}

function openBatchHealthyModal() {
  batchHealthyIds.value = []
  showBatchHealthy.value = true
}

async function submitBatchHealthy() {
  batchBusy.value = true
  try {
    const res = await accountMonitorAPI.batchHealthyGroups({
      account_ids: selectedIds.value,
      mode: batchHealthyIds.value.length > 0 ? 'set' : 'clear',
      healthy_group_ids: batchHealthyIds.value
    })
    showBatchHealthy.value = false
    appStore.showSuccess(t('admin.accountMonitor.messages.batchHealthyDone', { updated: res.updated, skipped: res.skipped }))
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Batch update failed')
  } finally {
    batchBusy.value = false
  }
}

async function applyCurrentAsHealthyBatch() {
  batchBusy.value = true
  try {
    const res = await accountMonitorAPI.batchHealthyGroups({
      account_ids: selectedIds.value,
      mode: 'from_current'
    })
    appStore.showSuccess(t('admin.accountMonitor.messages.batchHealthyDone', { updated: res.updated, skipped: res.skipped }))
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Batch update failed')
  } finally {
    batchBusy.value = false
  }
}

async function probeSingle(accountId: number) {
  probingIds.value = new Set([...probingIds.value, accountId])
  try {
    const run = await accountMonitorAPI.probeAccount(accountId)
    appStore.showSuccess(
      t('admin.accountMonitor.messages.probeDone', {
        result: t(`admin.accountMonitor.roundResults.${run.round_result}`)
      })
    )
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Probe failed')
  } finally {
    const next = new Set(probingIds.value)
    next.delete(accountId)
    probingIds.value = next
  }
}

async function runBatchProbe() {
  batchBusy.value = true
  try {
    await accountMonitorAPI.batchProbe(selectedIds.value)
    appStore.showSuccess(t('admin.accountMonitor.messages.batchProbeDone', { count: selectedIds.value.length }))
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Batch probe failed')
  } finally {
    batchBusy.value = false
  }
}

async function resumeStopped(accountId: number) {
  try {
    await accountMonitorAPI.resumeAccount(accountId)
    appStore.showSuccess(t('admin.accountMonitor.messages.resumed'))
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Resume failed')
  }
}

function inspectRun(run: AccountMonitorRun) {
  inspectedRun.value = run
}

async function openLegacyImport() {
  showLegacyImport.value = true
  legacyPreviewLoading.value = true
  legacyPreview.value = null
  try {
    legacyPreview.value = await accountMonitorAPI.previewLegacyImport()
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to inspect legacy plugin')
  } finally {
    legacyPreviewLoading.value = false
  }
}

async function runLegacyImport() {
  legacyImporting.value = true
  try {
    const res = await accountMonitorAPI.importFromLegacyPlugin({ ...legacyOpts })
    appStore.showSuccess(
      t('admin.accountMonitor.messages.legacyImportDone', {
        states: res.account_states_imported,
        runs: res.runs_imported,
        questions: res.questions_imported,
        policies: res.policies_imported,
        events: res.lifecycle_events_added
      })
    )
    showLegacyImport.value = false
    await loadDashboard()
  } catch (err: any) {
    appStore.showError(err?.message || 'Legacy plugin import failed')
  } finally {
    legacyImporting.value = false
  }
}

async function copyRunDetails() {
  if (!inspectedRun.value) return
  try {
    await navigator.clipboard.writeText(JSON.stringify(inspectedRun.value, null, 2))
    appStore.showSuccess(t('admin.accountMonitor.runModal.copied'))
  } catch {
    // ignore clipboard error
  }
}

function groupNameById(id: number | null): string {
  if (!id) return t('admin.accountMonitor.labels.notConfigured')
  const g = groups.value.find((item) => item.id === id)
  return g ? g.name : `#${id}`
}

function statusBadgeClass(status: string): string {
  switch (status) {
    case 'normal':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'mild_degraded':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    case 'degraded':
      return 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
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

function formatDateTime(raw: string): string {
  const d = new Date(raw)
  return Number.isNaN(d.getTime()) ? raw : d.toLocaleString()
}

onMounted(() => {
  loadDashboard()
})
</script>
