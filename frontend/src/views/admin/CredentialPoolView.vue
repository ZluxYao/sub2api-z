<template>
  <AppLayout>
    <div class="space-y-5">
      <!-- Compact Status & Action Toolbar -->
      <div class="card px-4 py-3.5">
        <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <div class="flex flex-wrap items-center gap-2">
            <!-- Enabled badge -->
            <span
              :class="[
                'inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-1 text-xs font-medium',
                settings?.enabled
                  ? 'bg-emerald-50 text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-900/30 dark:text-emerald-300 dark:ring-emerald-800'
                  : 'bg-gray-100 text-gray-600 ring-1 ring-inset ring-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:ring-dark-600'
              ]"
            >
              <span
                :class="[
                  'h-1.5 w-1.5 rounded-full',
                  settings?.enabled ? 'bg-emerald-500' : 'bg-gray-400'
                ]"
              />
              {{
                settings?.enabled
                  ? t('admin.credentialPool.statusEnabled')
                  : t('admin.credentialPool.statusDisabled')
              }}
            </span>

            <!-- Vault badge -->
            <span
              :class="[
                'inline-flex items-center gap-1 whitespace-nowrap rounded-full px-2.5 py-1 text-xs font-medium',
                overview?.vault?.ready
                  ? 'bg-sky-50 text-sky-700 ring-1 ring-inset ring-sky-200 dark:bg-sky-900/30 dark:text-sky-300 dark:ring-sky-800'
                  : 'bg-amber-50 text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-900/30 dark:text-amber-300 dark:ring-amber-800'
              ]"
            >
              <Icon name="lock" size="xs" />
              {{
                overview?.vault?.ready
                  ? t('admin.credentialPool.vaultReady')
                  : t('admin.credentialPool.vaultUnset')
              }}
            </span>

            <!-- Worker Runtime badge -->
            <span
              :class="['inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-1 text-xs font-medium', workerBadgeClass]"
              :title="overview?.runtime?.message || overview?.runtime?.reason || ''"
            >
              <span :class="['h-1.5 w-1.5 rounded-full', workerDotClass]" />
              {{ workerStatusLabel }}
            </span>

            <button
              v-if="canStartLocalWorker"
              type="button"
              class="inline-flex items-center gap-1 whitespace-nowrap rounded-full border border-primary-200 bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 transition hover:bg-primary-100 disabled:opacity-50 dark:border-primary-800 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/50"
              :disabled="startingWorker"
              @click="handleEnsureWorker"
            >
              <Icon name="play" size="xs" />
              {{
                startingWorker
                  ? t('admin.credentialPool.startingWorker')
                  : t('admin.credentialPool.startWorker')
              }}
            </button>
          </div>

          <!-- Action buttons -->
          <div class="flex flex-wrap items-center gap-2 shrink-0">
            <button
              type="button"
              class="btn btn-secondary text-xs"
              :disabled="runningCycle"
              @click="handleRunCycle"
            >
              <Icon name="bolt" size="sm" :class="{ 'animate-pulse': runningCycle }" />
              <span>{{
                runningCycle
                  ? t('admin.credentialPool.runningCycle')
                  : t('admin.credentialPool.runCycle')
              }}</span>
            </button>

            <button type="button" class="btn btn-primary text-xs" @click="openImportModal">
              <Icon name="plus" size="sm" />
              <span>{{ t('admin.credentialPool.importBtn') }}</span>
            </button>

            <button type="button" class="btn btn-secondary text-xs" @click="openSettingsModal">
              <Icon name="cog" size="sm" />
              <span>{{ t('admin.credentialPool.settingsBtn') }}</span>
            </button>

            <button
              type="button"
              class="btn btn-secondary text-xs"
              :disabled="loading"
              :title="t('admin.credentialPool.refresh')"
              @click="loadAll"
            >
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
              <span class="hidden sm:inline">{{ t('admin.credentialPool.refresh') }}</span>
            </button>
          </div>
        </div>
      </div>

      <!-- Load Error Alert -->
      <div
        v-if="loadError"
        class="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700 dark:border-rose-900/60 dark:bg-rose-950/30 dark:text-rose-300"
      >
        {{ loadError }}
      </div>

      <!-- Safety Auto-Pause Banner -->
      <div
        v-if="settings?.auto_paused_reason"
        class="flex flex-col gap-3 rounded-xl border border-amber-200 bg-amber-50/90 p-4 sm:flex-row sm:items-center sm:justify-between dark:border-amber-800/70 dark:bg-amber-950/30"
      >
        <div class="flex items-start gap-3">
          <Icon
            name="exclamationTriangle"
            size="md"
            class="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400"
          />
          <div class="space-y-0.5">
            <div class="text-sm font-semibold text-amber-900 dark:text-amber-200">
              {{ t('admin.credentialPool.autoPausedTitle') }}
            </div>
            <p class="text-xs text-amber-800/90 dark:text-amber-300/90">
              {{ settings.auto_paused_reason }}
            </p>
          </div>
        </div>
        <button
          type="button"
          class="btn btn-primary shrink-0 self-start sm:self-center"
          :disabled="resuming"
          @click="handleResume"
        >
          {{ t('admin.credentialPool.resumeBtn') }}
        </button>
      </div>

      <!-- KPI Cards -->
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <!-- Online Healthy -->
        <div
          :class="[
            'card p-4 transition',
            isBelowWatermark
              ? 'border-amber-300 bg-amber-50/40 dark:border-amber-700/80 dark:bg-amber-950/20'
              : ''
          ]"
        >
          <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-gray-400">
            <span>{{ t('admin.credentialPool.kpiOnline') }}</span>
            <Icon
              name="shield"
              size="sm"
              :class="isBelowWatermark ? 'text-amber-500' : 'text-emerald-500'"
            />
          </div>
          <div class="mt-2 flex items-baseline gap-1.5 tabular-nums">
            <span
              :class="[
                'text-2xl font-bold',
                isBelowWatermark
                  ? 'text-amber-600 dark:text-amber-400'
                  : 'text-gray-900 dark:text-white'
              ]"
            >
              {{ overview?.online_healthy_count ?? 0 }}
            </span>
            <span class="text-sm font-medium text-gray-400 dark:text-gray-500">
              / {{ settings?.min_online_count ?? 0 }}
            </span>
          </div>
          <p class="mt-1.5 truncate text-xs text-gray-500 dark:text-gray-400">
            <template v-if="hasTargetGroups">
              {{
                t('admin.credentialPool.kpiOnlineSub', {
                  min: settings?.min_online_count ?? 0,
                  dead: overview?.online_dead_count ?? 0,
                  degraded: overview?.online_degraded_count ?? 0
                })
              }}
            </template>
            <template v-else>
              {{ t('admin.credentialPool.kpiOnlineNoTarget') }}
            </template>
          </p>
        </div>

        <!-- Candidate Queue -->
        <div class="card p-4">
          <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-gray-400">
            <span>{{ t('admin.credentialPool.kpiCandidates') }}</span>
            <Icon name="users" size="sm" class="text-primary-500" />
          </div>
          <div class="mt-2 flex items-baseline gap-2 tabular-nums">
            <span class="text-2xl font-bold text-gray-900 dark:text-white">
              {{ overview?.candidate_count ?? 0 }}
            </span>
            <span
              v-if="(overview?.in_flight_count ?? 0) > 0"
              class="rounded-full bg-sky-100 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-900/40 dark:text-sky-300"
            >
              +{{ overview?.in_flight_count }}
            </span>
          </div>
          <p class="mt-1.5 truncate text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.credentialPool.kpiCandidatesSub', {
                twofa: overview?.candidate_2fa_count ?? 0,
                oauth: overview?.candidate_oauth_count ?? 0
              })
            }}
          </p>
        </div>

        <!-- Today Auto-Replace -->
        <div class="card p-4">
          <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-gray-400">
            <span>{{ t('admin.credentialPool.kpiToday') }}</span>
            <Icon name="sync" size="sm" class="text-indigo-500" />
          </div>
          <div class="mt-2 flex items-baseline gap-2 tabular-nums">
            <span class="text-2xl font-bold text-gray-900 dark:text-white">
              {{ overview?.replenished_today ?? 0 }}
            </span>
            <span
              v-if="(overview?.kicked_today ?? 0) > 0"
              class="rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
            >
              {{ t('admin.credentialPool.statuses.kicked') }} {{ overview?.kicked_today }}
            </span>
          </div>
          <p class="mt-1.5 truncate text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.credentialPool.kpiTodaySub', {
                hour: overview?.replenished_last_hour ?? 0,
                limit: settings?.max_replenish_per_hour ?? 10,
                failed: overview?.failed_item_count ?? 0
              })
            }}
          </p>
        </div>

        <!-- Login & Vault Engine -->
        <div class="card p-4">
          <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-gray-400">
            <span>{{ t('admin.credentialPool.kpiEngine') }}</span>
            <Icon name="key" size="sm" class="text-emerald-500" />
          </div>
          <div
            class="mt-2 text-sm font-semibold leading-snug text-gray-900 dark:text-white"
            :title="
              settings?.login_engine === 'session_studio'
                ? t('admin.credentialPool.engineStudio')
                : t('admin.credentialPool.engineLocal')
            "
          >
            {{
              settings?.login_engine === 'session_studio'
                ? t('admin.credentialPool.engineStudio')
                : t('admin.credentialPool.engineLocal')
            }}
          </div>
          <p class="mt-1.5 truncate text-xs text-gray-500 dark:text-gray-400">
            {{ workerStatusLabel }}
            <template v-if="overview?.runtime?.version">
              · {{ overview.runtime.version }}
            </template>
          </p>
        </div>
      </div>

      <!-- Main Tabs & Content -->
      <div class="card overflow-hidden">
        <!-- Tab Bar -->
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-200 px-4 py-3 dark:border-dark-700">
          <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
            <button
              v-for="tab in mainTabs"
              :key="tab.value"
              type="button"
              :class="[
                'flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-sm font-medium transition',
                activeTab === tab.value
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
              ]"
              @click="switchTab(tab.value)"
            >
              <span>{{ tab.label }}</span>
              <span
                v-if="tab.count !== null"
                :class="[
                  'rounded-full px-1.5 py-0.5 text-[11px] font-semibold leading-none tabular-nums',
                  activeTab === tab.value
                    ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300'
                    : 'bg-gray-200/80 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
                ]"
              >
                {{ tab.count }}
              </span>
            </button>
          </div>

          <!-- Items Filter & Search (only on items tab) -->
          <div v-if="activeTab === 'items'" class="flex flex-wrap items-center gap-2">
            <div class="relative">
              <Icon
                name="search"
                size="sm"
                class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-gray-400"
              />
              <input
                v-model="searchQuery"
                type="text"
                class="input h-8 w-52 pl-8 text-xs"
                :placeholder="t('admin.credentialPool.filters.searchPlaceholder')"
                @keydown.enter="loadItems"
              />
            </div>
          </div>
        </div>

        <!-- TAB 1: Candidate & Credential Items -->
        <div v-if="activeTab === 'items'">
          <!-- Status Filter Pills -->
          <div class="flex flex-wrap items-center gap-1.5 border-b border-gray-100 bg-gray-50/50 px-4 py-2.5 dark:border-dark-700/80 dark:bg-dark-800/40">
            <button
              v-for="filter in statusFilters"
              :key="filter.value"
              type="button"
              :class="[
                'rounded-lg px-2.5 py-1 text-xs font-medium transition',
                statusFilter === filter.value
                  ? 'bg-primary-600 text-white shadow-xs'
                  : 'bg-white text-gray-600 ring-1 ring-inset ring-gray-200 hover:bg-gray-50 dark:bg-dark-700 dark:text-gray-300 dark:ring-dark-600 dark:hover:bg-dark-600'
              ]"
              @click="selectStatusFilter(filter.value)"
            >
              {{ filter.label }}
            </button>
          </div>

          <div v-if="itemsLoading && items.length === 0" class="px-6 py-12 text-center text-sm text-gray-500 dark:text-gray-400">
            {{ t('common.loading') }}
          </div>

          <div v-else-if="filteredItems.length === 0" class="px-6 py-12 text-center text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.credentialPool.table.empty') }}
          </div>

          <div v-else class="overflow-x-auto">
            <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
              <thead class="bg-gray-50/70 text-xs font-medium text-gray-500 dark:bg-dark-800/60 dark:text-gray-400">
                <tr>
                  <th class="whitespace-nowrap px-3 py-2.5 text-left">{{ t('admin.credentialPool.table.account') }}</th>
                  <th class="whitespace-nowrap px-3 py-2.5 text-left">{{ t('admin.credentialPool.table.source') }}</th>
                  <th class="whitespace-nowrap px-3 py-2.5 text-left">{{ t('admin.credentialPool.table.status') }}</th>
                  <th class="whitespace-nowrap px-3 py-2.5 text-left">{{ t('admin.credentialPool.table.bound') }}</th>
                  <th class="whitespace-nowrap px-3 py-2.5 text-left">{{ t('admin.credentialPool.table.order') }}</th>
                  <th class="whitespace-nowrap px-3 py-2.5 text-right">{{ t('admin.credentialPool.table.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-900/20">
                <tr
                  v-for="(item, index) in filteredItems"
                  :key="item.id"
                  draggable="true"
                  :class="[
                    'transition hover:bg-gray-50/70 dark:hover:bg-dark-800/50',
                    dragOverId === item.id ? 'ring-2 ring-inset ring-primary-400 bg-primary-50/40 dark:bg-primary-900/20' : ''
                  ]"
                  @dragstart="onDragStart(item)"
                  @dragover.prevent="onDragOver(item)"
                  @dragleave="onDragLeave(item)"
                  @drop.prevent="onDrop(item)"
                  @dragend="onDragEnd"
                >
                  <!-- Email / Label -->
                  <td class="px-3 py-2.5">
                    <div class="max-w-[200px] truncate text-xs font-medium text-gray-900 dark:text-white" :title="item.email">
                      {{ item.email }}
                    </div>
                    <div class="mt-0.5 flex flex-wrap items-center gap-1 text-[11px] text-gray-500 dark:text-gray-400">
                      <span
                        v-if="item.plan_hint"
                        class="whitespace-nowrap rounded bg-gray-100 px-1.5 py-0.5 font-medium uppercase text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ item.plan_hint }}
                      </span>
                      <span v-if="item.label" class="max-w-[120px] truncate" :title="item.label">
                        {{ item.label }}
                      </span>
                    </div>
                  </td>

                  <!-- Source / Encrypted credentials -->
                  <td class="whitespace-nowrap px-3 py-2.5">
                    <div class="text-xs font-medium text-gray-800 dark:text-gray-200">
                      {{
                        item.source_kind === 'oauth_account'
                          ? t('admin.credentialPool.table.sourceOAuth')
                          : t('admin.credentialPool.table.source2fa')
                      }}
                    </div>
                    <div v-if="item.source_kind === 'password_2fa'" class="mt-1 flex items-center gap-1">
                      <span
                        v-if="item.has_password"
                        class="whitespace-nowrap rounded bg-emerald-50 px-1.5 py-0.5 text-[11px] text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                      >
                        {{ t('admin.credentialPool.table.hasPwd') }}
                      </span>
                      <span
                        :class="[
                          'whitespace-nowrap rounded px-1.5 py-0.5 text-[11px]',
                          item.has_totp
                            ? 'bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
                            : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                        ]"
                      >
                        {{
                          item.has_totp
                            ? t('admin.credentialPool.table.hasTotp')
                            : t('admin.credentialPool.table.noTotp')
                        }}
                      </span>
                    </div>
                  </td>

                  <!-- Status + Updated Time -->
                  <td class="px-3 py-2.5">
                    <span :class="['inline-flex items-center whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium', itemStatusClass(item.status)]">
                      {{ itemStatusLabel(item.status) }}
                    </span>
                    <div
                      v-if="item.last_error || item.kicked_reason"
                      class="mt-1 max-w-[160px] truncate text-[11px] text-rose-600 dark:text-rose-400"
                      :title="item.last_error || item.kicked_reason"
                    >
                      {{ item.last_error || item.kicked_reason }}
                    </div>
                    <div class="mt-0.5 whitespace-nowrap text-[11px] tabular-nums text-gray-400 dark:text-gray-500">
                      {{ formatTime(item.updated_at) }}
                    </div>
                  </td>

                  <!-- Bound Account -->
                  <td class="whitespace-nowrap px-3 py-2.5">
                    <template v-if="item.bound_account_id > 0">
                      <div class="flex items-center gap-1 text-xs font-medium text-gray-900 dark:text-white">
                        <span class="font-mono text-gray-500 dark:text-gray-400">#{{ item.bound_account_id }}</span>
                        <span class="max-w-[110px] truncate" :title="item.account_name || ''">
                          {{ item.account_name || '-' }}
                        </span>
                      </div>
                      <div class="mt-0.5 flex items-center gap-1 text-[11px] text-gray-500 dark:text-gray-400">
                        <span v-if="item.account_status">{{ item.account_status }}</span>
                        <span
                          v-if="item.monitor_status"
                          :class="[
                            'rounded px-1.5 py-0.5',
                            item.monitor_status === 'degraded'
                              ? 'bg-rose-50 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
                              : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
                          ]"
                        >
                          {{ item.monitor_status }}
                        </span>
                      </div>
                    </template>
                    <span v-else class="text-xs text-gray-400 dark:text-gray-500">
                      {{ t('admin.credentialPool.table.unbound') }}
                    </span>
                  </td>

                  <!-- Sort Order (drag + accessible move buttons) -->
                  <td class="whitespace-nowrap px-3 py-2.5">
                    <div class="flex items-center gap-0.5 text-xs tabular-nums text-gray-600 dark:text-gray-300">
                      <span class="w-6 text-center font-mono">{{ item.sort_order }}</span>
                      <button
                        type="button"
                        class="rounded p-1 text-gray-400 transition hover:bg-gray-100 hover:text-gray-700 disabled:opacity-30 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                        :disabled="index === 0 || busyItemId === item.id"
                        aria-label="Move up"
                        @click="moveItemOrder(index, -1)"
                      >
                        <Icon name="arrowUp" size="xs" />
                      </button>
                      <button
                        type="button"
                        class="rounded p-1 text-gray-400 transition hover:bg-gray-100 hover:text-gray-700 disabled:opacity-30 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                        :disabled="index === filteredItems.length - 1 || busyItemId === item.id"
                        aria-label="Move down"
                        @click="moveItemOrder(index, 1)"
                      >
                        <Icon name="arrowDown" size="xs" />
                      </button>
                    </div>
                  </td>

                  <!-- Actions -->
                  <td class="whitespace-nowrap px-3 py-2.5 text-right">
                    <div class="inline-flex items-center justify-end gap-1">
                      <button
                        v-if="item.status === 'candidate' || item.status === 'failed' || item.status === 'kicked'"
                        type="button"
                        class="rounded-lg border border-primary-200 bg-primary-50 px-2 py-1 text-xs font-medium text-primary-700 transition hover:bg-primary-100 disabled:opacity-50 dark:border-primary-800 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/50"
                        :disabled="busyItemId === item.id"
                        @click="handlePromote(item)"
                      >
                        {{
                          item.status === 'failed'
                            ? t('admin.credentialPool.table.retry')
                            : t('admin.credentialPool.table.promote')
                        }}
                      </button>

                      <button
                        v-if="item.status === 'active'"
                        type="button"
                        class="rounded-lg border border-amber-200 bg-amber-50 px-2 py-1 text-xs font-medium text-amber-700 transition hover:bg-amber-100 disabled:opacity-50 dark:border-amber-800 dark:bg-amber-900/30 dark:text-amber-300 dark:hover:bg-amber-900/50"
                        :disabled="busyItemId === item.id"
                        @click="handleKick(item)"
                      >
                        {{ t('admin.credentialPool.table.kickReplace') }}
                      </button>

                      <button
                        v-if="item.status === 'disabled' || item.status === 'failed' || item.status === 'kicked'"
                        type="button"
                        class="rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-50 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700"
                        :disabled="busyItemId === item.id"
                        @click="handleToggleStatus(item, 'candidate')"
                      >
                        {{ t('admin.credentialPool.table.enable') }}
                      </button>

                      <button
                        v-if="item.status === 'candidate'"
                        type="button"
                        class="rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs font-medium text-gray-600 transition hover:bg-gray-50 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700"
                        :disabled="busyItemId === item.id"
                        @click="handleToggleStatus(item, 'disabled')"
                      >
                        {{ t('admin.credentialPool.table.disable') }}
                      </button>

                      <button
                        type="button"
                        class="rounded-lg p-1 text-gray-400 transition hover:bg-rose-50 hover:text-rose-600 disabled:opacity-50 dark:hover:bg-rose-900/30 dark:hover:text-rose-400"
                        :title="t('admin.credentialPool.table.delete')"
                        :disabled="busyItemId === item.id"
                        @click="deletingItem = item"
                      >
                        <Icon name="trash" size="sm" />
                      </button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- TAB 2: Auto-Replenish Events -->
        <div v-else-if="activeTab === 'events'">
          <div v-if="events.length === 0" class="px-6 py-12 text-center text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.credentialPool.events.empty') }}
          </div>
          <div v-else class="overflow-x-auto">
            <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
              <thead class="bg-gray-50/70 text-xs font-medium text-gray-500 dark:bg-dark-800/60 dark:text-gray-400">
                <tr>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.events.type') }}</th>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.events.summary') }}</th>
                  <th class="px-4 py-2.5 text-right">{{ t('admin.credentialPool.events.time') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-900/20">
                <tr v-for="ev in events" :key="ev.id" class="hover:bg-gray-50/60 dark:hover:bg-dark-800/40">
                  <td class="whitespace-nowrap px-4 py-2.5">
                    <span :class="['inline-flex rounded-full px-2 py-0.5 text-xs font-medium', eventBadgeClass(ev.event_type)]">
                      {{ ev.event_type }}
                    </span>
                  </td>
                  <td class="px-4 py-2.5 text-xs text-gray-800 dark:text-gray-200">
                    {{ ev.summary }}
                    <span v-if="ev.account_id > 0" class="ml-1.5 font-mono text-gray-400">
                      #{{ ev.account_id }}
                    </span>
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-right text-xs tabular-nums text-gray-500 dark:text-gray-400">
                    {{ formatTime(ev.created_at) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- TAB 3: Login Jobs -->
        <div v-else>
          <div v-if="jobs.length === 0" class="px-6 py-12 text-center text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.credentialPool.jobs.empty') }}
          </div>
          <div v-else class="overflow-x-auto">
            <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
              <thead class="bg-gray-50/70 text-xs font-medium text-gray-500 dark:bg-dark-800/60 dark:text-gray-400">
                <tr>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.jobs.email') }}</th>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.jobs.trigger') }}</th>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.jobs.engine') }}</th>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.jobs.status') }}</th>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.jobs.stage') }}</th>
                  <th class="px-4 py-2.5 text-left">{{ t('admin.credentialPool.jobs.error') }}</th>
                  <th class="px-4 py-2.5 text-right">{{ t('admin.credentialPool.jobs.time') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-900/20">
                <tr v-for="job in jobs" :key="job.id" class="hover:bg-gray-50/60 dark:hover:bg-dark-800/40">
                  <td class="max-w-[200px] truncate px-4 py-2.5 text-xs font-medium text-gray-900 dark:text-white" :title="job.item_email || ''">
                    {{ job.item_email || `#${job.item_id}` }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-xs text-gray-600 dark:text-gray-300">
                    {{ job.trigger_type }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-xs text-gray-600 dark:text-gray-300">
                    {{ job.engine }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5">
                    <span :class="['inline-flex rounded-full px-2 py-0.5 text-xs font-medium', jobStatusClass(job.status)]">
                      {{ job.status }}
                    </span>
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-xs font-mono text-gray-500 dark:text-gray-400">
                    {{ job.stage || '-' }}
                  </td>
                  <td class="max-w-[240px] truncate px-4 py-2.5 text-xs text-rose-600 dark:text-rose-400" :title="job.error_message || job.error_code || ''">
                    {{ job.error_message || job.error_code || '-' }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-right text-xs tabular-nums text-gray-500 dark:text-gray-400">
                    {{ formatTime(job.updated_at || job.created_at) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- Batch Import Modal -->
      <BaseDialog
        :show="importModalOpen"
        :title="t('admin.credentialPool.importModal.title')"
        width="wide"
        @close="closeImportModal"
      >
        <div class="space-y-4">
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.credentialPool.importModal.subtitle') }}
          </p>

          <!-- Sub-tabs -->
          <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
            <button
              type="button"
              :class="[
                'rounded-lg px-3.5 py-1.5 text-xs font-semibold transition',
                importTab === '2fa'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
              ]"
              @click="importTab = '2fa'; importError = ''"
            >
              {{ t('admin.credentialPool.importModal.tab2fa') }}
            </button>
            <button
              type="button"
              :class="[
                'rounded-lg px-3.5 py-1.5 text-xs font-semibold transition',
                importTab === 'oauth'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
              ]"
              @click="switchImportToOAuth"
            >
              {{ t('admin.credentialPool.importModal.tabOAuth') }}
            </button>
          </div>

          <div
            v-if="importError"
            class="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:border-rose-900/60 dark:bg-rose-950/30 dark:text-rose-300"
          >
            {{ importError }}
          </div>

          <!-- 2FA Import Form -->
          <div v-if="importTab === '2fa'" class="space-y-3">
            <div>
              <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.credentialPool.importModal.linesLabel') }}
              </label>
              <textarea
                v-model="importDraft.lines"
                rows="6"
                class="input w-full font-mono text-xs"
                :placeholder="t('admin.credentialPool.importModal.linesPlaceholder')"
              />
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.importModal.label') }}
                </label>
                <input
                  v-model="importDraft.label"
                  type="text"
                  class="input w-full text-sm"
                  :placeholder="t('admin.credentialPool.importModal.labelPlaceholder')"
                />
              </div>

              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.importModal.planHint') }}
                </label>
                <select v-model="importDraft.plan_hint" class="input w-full text-sm">
                  <option value="team">team</option>
                  <option value="plus">plus</option>
                  <option value="pro">pro</option>
                  <option value="enterprise">enterprise</option>
                </select>
              </div>

              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.importModal.proxyOptional') }}
                </label>
                <select v-model.number="importDraft.proxy_id" class="input w-full text-sm">
                  <option :value="0">{{ t('admin.credentialPool.importModal.proxyAuto') }}</option>
                  <option v-for="proxy in availableProxies" :key="proxy.id" :value="proxy.id">
                    #{{ proxy.id }} {{ proxy.name }} ({{ proxy.host }}:{{ proxy.port }})
                  </option>
                </select>
              </div>
            </div>

            <label class="flex items-start gap-2.5 rounded-xl border border-gray-200 bg-gray-50/70 px-3 py-2.5 text-xs text-gray-700 dark:border-dark-700 dark:bg-dark-800/50 dark:text-gray-300">
              <input v-model="importDraft.auto_login_now" type="checkbox" class="mt-0.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500" />
              <span>{{ t('admin.credentialPool.importModal.autoLoginNow') }}</span>
            </label>
          </div>

          <!-- OAuth Standby Binding Form -->
          <div v-else class="space-y-3">
            <p class="text-xs text-gray-600 dark:text-gray-300">
              {{ t('admin.credentialPool.importModal.oauthHint') }}
            </p>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.importModal.label') }}
                </label>
                <input
                  v-model="importDraft.label"
                  type="text"
                  class="input w-full text-sm"
                  :placeholder="t('admin.credentialPool.importModal.labelPlaceholder')"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.importModal.planHint') }}
                </label>
                <select v-model="importDraft.plan_hint" class="input w-full text-sm">
                  <option value="team">team</option>
                  <option value="plus">plus</option>
                  <option value="pro">pro</option>
                  <option value="enterprise">enterprise</option>
                </select>
              </div>
            </div>

            <div class="max-h-64 overflow-y-auto rounded-xl border border-gray-200 dark:border-dark-700">
              <div v-if="oauthAccountsLoading" class="p-6 text-center text-xs text-gray-500">
                {{ t('common.loading') }}
              </div>
              <div v-else-if="oauthAccounts.length === 0" class="p-6 text-center text-xs text-gray-500">
                {{ t('admin.credentialPool.importModal.oauthEmpty') }}
              </div>
              <div v-else class="divide-y divide-gray-100 dark:divide-dark-700">
                <label
                  v-for="acc in oauthAccounts"
                  :key="acc.id"
                  class="flex cursor-pointer items-center justify-between gap-3 px-3.5 py-2.5 text-xs hover:bg-gray-50 dark:hover:bg-dark-800/60"
                >
                  <div class="flex min-w-0 items-center gap-2.5">
                    <input
                      v-model="selectedOAuthAccountIds"
                      type="checkbox"
                      :value="acc.id"
                      class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                    />
                    <span class="font-mono text-gray-400">#{{ acc.id }}</span>
                    <span class="truncate font-medium text-gray-900 dark:text-white">{{ acc.name }}</span>
                  </div>
                  <div class="flex shrink-0 items-center gap-1.5">
                    <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                      {{ acc.status }}
                    </span>
                  </div>
                </label>
              </div>
            </div>
          </div>
        </div>

        <template #footer>
          <div class="flex items-center justify-end gap-2">
            <button type="button" class="btn btn-secondary" :disabled="importing" @click="closeImportModal">
              {{ t('admin.credentialPool.importModal.cancel') }}
            </button>
            <button type="button" class="btn btn-primary" :disabled="importing" @click="handleSubmitImport">
              {{
                importing
                  ? t('admin.credentialPool.importModal.submitting')
                  : t('admin.credentialPool.importModal.submit')
              }}
            </button>
          </div>
        </template>
      </BaseDialog>

      <!-- Watermark & Rules Settings Modal -->
      <BaseDialog
        :show="settingsModalOpen"
        :title="t('admin.credentialPool.settingsModal.title')"
        width="wide"
        @close="closeSettingsModal"
      >
        <div class="space-y-5">
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.credentialPool.settingsModal.subtitle') }}
          </p>

          <div
            v-if="settingsError"
            class="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:border-rose-900/60 dark:bg-rose-950/30 dark:text-rose-300"
          >
            {{ settingsError }}
          </div>

          <!-- Core Enable & Watermark -->
          <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <label class="flex items-center gap-2.5 text-sm font-medium text-gray-900 dark:text-white">
              <input
                v-model="settingsDraft.enabled"
                type="checkbox"
                class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              />
              <span>{{ t('admin.credentialPool.settingsModal.enabled') }}</span>
            </label>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.credentialPool.settingsModal.targetGroups') }}
              </label>
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="group in openaiGroups"
                  :key="group.id"
                  type="button"
                  :class="[
                    'rounded-lg border px-2.5 py-1 text-xs font-medium transition',
                    settingsDraft.target_group_ids.includes(group.id)
                      ? 'border-primary-500 bg-primary-50 text-primary-700 dark:border-primary-500 dark:bg-primary-900/30 dark:text-primary-300'
                      : 'border-gray-200 bg-white text-gray-600 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300'
                  ]"
                  @click="toggleTargetGroup(group.id)"
                >
                  #{{ group.id }} {{ group.name }}
                </button>
              </div>
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.credentialPool.settingsModal.targetGroupsHint') }}
              </p>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.minOnline') }}
                </label>
                <input
                  v-model.number="settingsDraft.min_online_count"
                  type="number"
                  min="0"
                  max="500"
                  class="input w-full text-sm tabular-nums"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.checkInterval') }}
                </label>
                <input
                  v-model.number="settingsDraft.check_interval_seconds"
                  type="number"
                  min="30"
                  max="3600"
                  class="input w-full text-sm tabular-nums"
                />
              </div>
            </div>
          </div>

          <!-- Kick Rules -->
          <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <h4 class="text-xs font-semibold uppercase tracking-wide text-gray-500 dark:text-gray-400">
              {{ t('admin.credentialPool.settingsModal.kickSection') }}
            </h4>
            <div class="space-y-2">
              <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
                <input v-model="settingsDraft.kick_on_dead" type="checkbox" class="rounded border-gray-300 text-primary-600" />
                <span>{{ t('admin.credentialPool.settingsModal.kickOnDead') }}</span>
              </label>
              <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
                <input v-model="settingsDraft.kick_on_degraded" type="checkbox" class="rounded border-gray-300 text-primary-600" />
                <span>{{ t('admin.credentialPool.settingsModal.kickOnDegraded') }}</span>
              </label>
              <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
                <input v-model="settingsDraft.kick_on_quota_exhausted" type="checkbox" class="rounded border-gray-300 text-primary-600" />
                <span>{{ t('admin.credentialPool.settingsModal.kickOnQuota') }}</span>
              </label>
              <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
                <input v-model="settingsDraft.verify_before_online" type="checkbox" class="rounded border-gray-300 text-primary-600" />
                <span>{{ t('admin.credentialPool.settingsModal.verifyBeforeOnline') }}</span>
              </label>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.kickAction') }}
                </label>
                <select v-model="settingsDraft.kick_action" class="input w-full text-sm">
                  <option value="pause">{{ t('admin.credentialPool.settingsModal.kickPause') }}</option>
                  <option value="move_group">{{ t('admin.credentialPool.settingsModal.kickMoveGroup') }}</option>
                  <option value="delete">{{ t('admin.credentialPool.settingsModal.kickDelete') }}</option>
                </select>
              </div>
              <div v-if="settingsDraft.kick_action === 'move_group'">
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.kickTargetGroup') }}
                </label>
                <select v-model.number="settingsDraft.kick_target_group_id" class="input w-full text-sm">
                  <option :value="0">--</option>
                  <option v-for="group in openaiGroups" :key="group.id" :value="group.id">
                    #{{ group.id }} {{ group.name }}
                  </option>
                </select>
              </div>
            </div>
          </div>

          <!-- Guardrails -->
          <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <h4 class="text-xs font-semibold uppercase tracking-wide text-gray-500 dark:text-gray-400">
              {{ t('admin.credentialPool.settingsModal.guardSection') }}
            </h4>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.maxPerHour') }}
                </label>
                <input v-model.number="settingsDraft.max_replenish_per_hour" type="number" min="1" max="100" class="input w-full text-sm tabular-nums" />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.maxConsecutiveFail') }}
                </label>
                <input v-model.number="settingsDraft.max_consecutive_failures" type="number" min="1" max="50" class="input w-full text-sm tabular-nums" />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.defaultConcurrency') }}
                </label>
                <input v-model.number="settingsDraft.default_concurrency" type="number" min="1" max="100" class="input w-full text-sm tabular-nums" />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.defaultPriority') }}
                </label>
                <input v-model.number="settingsDraft.default_priority" type="number" min="1" max="1000" class="input w-full text-sm tabular-nums" />
              </div>
            </div>
          </div>

          <!-- Proxy & Login Engine -->
          <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <h4 class="text-xs font-semibold uppercase tracking-wide text-gray-500 dark:text-gray-400">
              {{ t('admin.credentialPool.settingsModal.proxySection') }}
            </h4>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.proxyMode') }}
                </label>
                <select v-model="settingsDraft.proxy_mode" class="input w-full text-sm">
                  <option value="auto_pool">{{ t('admin.credentialPool.settingsModal.proxyAutoPool') }}</option>
                  <option value="fixed">{{ t('admin.credentialPool.settingsModal.proxyFixed') }}</option>
                  <option value="none">{{ t('admin.credentialPool.settingsModal.proxyNone') }}</option>
                </select>
              </div>
              <div v-if="settingsDraft.proxy_mode === 'fixed'">
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.fixedProxy') }}
                </label>
                <select v-model.number="settingsDraft.fixed_proxy_id" class="input w-full text-sm">
                  <option :value="0">--</option>
                  <option v-for="proxy in availableProxies" :key="proxy.id" :value="proxy.id">
                    #{{ proxy.id }} {{ proxy.name }} ({{ proxy.host }}:{{ proxy.port }})
                  </option>
                </select>
              </div>
            </div>

            <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
              <input v-model="settingsDraft.require_proxy" type="checkbox" class="rounded border-gray-300 text-primary-600" />
              <span>{{ t('admin.credentialPool.settingsModal.requireProxy') }}</span>
            </label>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.loginEngine') }}
                </label>
                <select v-model="settingsDraft.login_engine" class="input w-full text-sm">
                  <option value="local_worker">{{ t('admin.credentialPool.engineLocal') }}</option>
                  <option value="session_studio">{{ t('admin.credentialPool.engineStudio') }}</option>
                </select>
              </div>

              <div v-if="settingsDraft.login_engine === 'local_worker'">
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.workerConcurrency') }}
                </label>
                <input
                  v-model.number="settingsDraft.worker_concurrency"
                  type="number"
                  min="1"
                  max="8"
                  class="input w-full text-sm tabular-nums"
                />
              </div>

              <div v-else>
                <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.credentialPool.settingsModal.studioUrl') }}
                </label>
                <input
                  v-model="settingsDraft.session_studio_url"
                  type="url"
                  class="input w-full text-sm"
                  :placeholder="t('admin.credentialPool.settingsModal.studioUrlPlaceholder')"
                />
              </div>
            </div>

            <p v-if="settingsDraft.login_engine === 'local_worker'" class="text-[11px] text-gray-500 dark:text-gray-400">
              {{ t('admin.credentialPool.settingsModal.localWorkerHint') }}
            </p>
          </div>
        </div>

        <template #footer>
          <div class="flex items-center justify-end gap-2">
            <button type="button" class="btn btn-secondary" :disabled="savingSettings" @click="closeSettingsModal">
              {{ t('admin.credentialPool.settingsModal.cancel') }}
            </button>
            <button type="button" class="btn btn-primary" :disabled="savingSettings" @click="handleSaveSettings">
              {{
                savingSettings
                  ? t('admin.credentialPool.settingsModal.saving')
                  : t('admin.credentialPool.settingsModal.save')
              }}
            </button>
          </div>
        </template>
      </BaseDialog>

      <!-- Delete Confirm Modal -->
      <BaseDialog
        :show="!!deletingItem"
        :title="t('admin.credentialPool.table.delete')"
        width="narrow"
        @close="deletingItem = null"
      >
        <p class="text-sm text-gray-700 dark:text-gray-300">
          {{ t('admin.credentialPool.table.deleteConfirm', { email: deletingItem?.email || '' }) }}
        </p>
        <template #footer>
          <div class="flex items-center justify-end gap-2">
            <button type="button" class="btn btn-secondary" :disabled="deleting" @click="deletingItem = null">
              {{ t('common.cancel') }}
            </button>
            <button type="button" class="btn btn-danger" :disabled="deleting" @click="handleConfirmDelete">
              {{ deleting ? t('common.processing') : t('admin.credentialPool.table.delete') }}
            </button>
          </div>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type {
  CredentialItemStatus,
  CredentialPoolEvent,
  CredentialPoolItem,
  CredentialPoolJob,
  CredentialPoolKickAction,
  CredentialPoolLoginEngine,
  CredentialPoolOverview,
  CredentialPoolProxyMode,
  CredentialPoolSettings
} from '@/api/admin/credentialPool'
import type { AccountListItem, AdminGroup, Proxy } from '@/types'

const { t } = useI18n()
const appStore = useAppStore()

type MainTab = 'items' | 'events' | 'jobs'

const activeTab = ref<MainTab>('items')
const loading = ref(false)
const itemsLoading = ref(false)
const loadError = ref('')
const runningCycle = ref(false)
const startingWorker = ref(false)
const resuming = ref(false)
const busyItemId = ref<number | null>(null)

const overview = ref<CredentialPoolOverview | null>(null)
const items = ref<CredentialPoolItem[]>([])
const events = ref<CredentialPoolEvent[]>([])
const jobs = ref<CredentialPoolJob[]>([])
const openaiGroups = ref<AdminGroup[]>([])
const availableProxies = ref<Proxy[]>([])

const statusFilter = ref<string>('all')
const searchQuery = ref('')

// Drag reorder state
const draggingItem = ref<CredentialPoolItem | null>(null)
const dragOverId = ref<number | null>(null)

// Import modal state
const importModalOpen = ref(false)
const importTab = ref<'2fa' | 'oauth'>('2fa')
const importing = ref(false)
const importError = ref('')
const importDraft = ref({
  lines: '',
  label: '',
  plan_hint: 'team',
  proxy_id: 0,
  auto_login_now: false
})
const oauthAccounts = ref<AccountListItem[]>([])
const oauthAccountsLoading = ref(false)
const selectedOAuthAccountIds = ref<number[]>([])

// Settings modal state
const settingsModalOpen = ref(false)
const savingSettings = ref(false)
const settingsError = ref('')
const settingsDraft = ref<CredentialPoolSettings>(defaultSettingsDraft())

// Delete modal state
const deletingItem = ref<CredentialPoolItem | null>(null)
const deleting = ref(false)

function defaultSettingsDraft(): CredentialPoolSettings {
  return {
    enabled: false,
    target_group_ids: [],
    min_online_count: 3,
    kick_on_dead: true,
    kick_on_degraded: true,
    kick_on_quota_exhausted: false,
    kick_action: 'pause' as CredentialPoolKickAction,
    kick_target_group_id: 0,
    verify_before_online: true,
    login_engine: 'local_worker' as CredentialPoolLoginEngine,
    session_studio_url: '',
    has_session_studio_headers: false,
    proxy_mode: 'auto_pool' as CredentialPoolProxyMode,
    fixed_proxy_id: 0,
    require_proxy: true,
    max_replenish_per_hour: 10,
    max_consecutive_failures: 5,
    default_concurrency: 5,
    default_priority: 50,
    check_interval_seconds: 60,
    worker_concurrency: 2,
    consecutive_failures: 0,
    auto_paused_reason: ''
  }
}

const settings = computed(() => overview.value?.settings ?? null)
const hasTargetGroups = computed(() => (settings.value?.target_group_ids?.length ?? 0) > 0)
const isBelowWatermark = computed(() => {
  if (!overview.value || !hasTargetGroups.value) return false
  return overview.value.online_healthy_count < (overview.value.settings.min_online_count || 0)
})

const workerStatusLabel = computed(() => {
  const rt = overview.value?.runtime
  if (rt?.mode === 'external') {
    return overview.value?.worker_online
      ? t('admin.credentialPool.workerExternalOnline')
      : t('admin.credentialPool.workerExternalOffline')
  }
  switch (rt?.state) {
    case 'running':
      return t('admin.credentialPool.workerRunning')
    case 'preparing':
      return t('admin.credentialPool.workerPreparing')
    case 'unavailable':
      return t('admin.credentialPool.workerUnavailable')
    default:
      return t('admin.credentialPool.workerIdle')
  }
})

const workerBadgeClass = computed(() => {
  const rt = overview.value?.runtime
  if (rt?.mode === 'external') {
    return overview.value?.worker_online
      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-900/30 dark:text-emerald-300 dark:ring-emerald-800'
      : 'bg-amber-50 text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-900/30 dark:text-amber-300 dark:ring-amber-800'
  }
  switch (rt?.state) {
    case 'running':
      return 'bg-emerald-50 text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-900/30 dark:text-emerald-300 dark:ring-emerald-800'
    case 'preparing':
      return 'bg-sky-50 text-sky-700 ring-1 ring-inset ring-sky-200 dark:bg-sky-900/30 dark:text-sky-300 dark:ring-sky-800'
    case 'unavailable':
      return 'bg-rose-50 text-rose-700 ring-1 ring-inset ring-rose-200 dark:bg-rose-900/30 dark:text-rose-300 dark:ring-rose-800'
    default:
      return 'bg-gray-100 text-gray-600 ring-1 ring-inset ring-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:ring-dark-600'
  }
})

const workerDotClass = computed(() => {
  const rt = overview.value?.runtime
  if (rt?.mode === 'external') {
    return overview.value?.worker_online ? 'bg-emerald-500' : 'bg-amber-500'
  }
  switch (rt?.state) {
    case 'running':
      return 'bg-emerald-500'
    case 'preparing':
      return 'bg-sky-500 animate-pulse'
    case 'unavailable':
      return 'bg-rose-500'
    default:
      return 'bg-gray-400'
  }
})

const canStartLocalWorker = computed(() => {
  if (settings.value?.login_engine === 'session_studio') return false
  const rt = overview.value?.runtime
  if (!rt || rt.mode === 'external') return false
  return rt.state !== 'running' && rt.state !== 'preparing'
})

const mainTabs = computed(() => [
  { value: 'items' as MainTab, label: t('admin.credentialPool.tabs.items'), count: items.value.length },
  { value: 'events' as MainTab, label: t('admin.credentialPool.tabs.events'), count: events.value.length },
  { value: 'jobs' as MainTab, label: t('admin.credentialPool.tabs.jobs'), count: jobs.value.length }
])

const statusFilters = computed(() => [
  { value: 'all', label: t('admin.credentialPool.filters.all') },
  { value: 'candidate', label: t('admin.credentialPool.filters.candidate') },
  { value: 'logging_in', label: t('admin.credentialPool.filters.logging_in') },
  { value: 'active', label: t('admin.credentialPool.filters.active') },
  { value: 'failed', label: t('admin.credentialPool.filters.failed') },
  { value: 'kicked', label: t('admin.credentialPool.filters.kicked') },
  { value: 'disabled', label: t('admin.credentialPool.filters.disabled') }
])

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return items.value.filter((item) => {
    if (statusFilter.value !== 'all' && item.status !== statusFilter.value) {
      return false
    }
    if (!q) return true
    return (
      item.email.toLowerCase().includes(q) ||
      (item.label || '').toLowerCase().includes(q) ||
      (item.account_name || '').toLowerCase().includes(q) ||
      String(item.bound_account_id || '').includes(q)
    )
  })
})

function extractError(err: unknown): string {
  if (err && typeof err === 'object') {
    const e = err as { response?: { data?: { message?: string; error?: string } }; message?: string }
    return e.response?.data?.message || e.response?.data?.error || e.message || String(err)
  }
  return String(err)
}

function formatTime(value?: string | null): string {
  if (!value) return '-'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleString(undefined, {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit'
  })
}

function itemStatusLabel(status: CredentialItemStatus): string {
  return t(`admin.credentialPool.statuses.${status}`)
}

function itemStatusClass(status: CredentialItemStatus): string {
  switch (status) {
    case 'active':
      return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'candidate':
      return 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
    case 'logging_in':
    case 'verifying':
      return 'bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
    case 'failed':
      return 'bg-rose-50 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
    case 'kicked':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}

function jobStatusClass(status: string): string {
  switch (status) {
    case 'succeeded':
      return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'running':
    case 'queued':
      return 'bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
    case 'failed':
      return 'bg-rose-50 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}

function eventBadgeClass(eventType: string): string {
  if (eventType.includes('kick')) {
    return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  }
  if (eventType.includes('fail') || eventType.includes('pause')) {
    return 'bg-rose-50 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
  }
  if (eventType.includes('promote') || eventType.includes('succeeded') || eventType.includes('resume')) {
    return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  }
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
}

async function loadOverview() {
  overview.value = await adminAPI.credentialPool.getOverview()
}

async function loadItems() {
  itemsLoading.value = true
  try {
    const res = await adminAPI.credentialPool.listItems({ limit: 500 })
    items.value = res.items || []
  } finally {
    itemsLoading.value = false
  }
}

async function loadEvents() {
  const res = await adminAPI.credentialPool.listEvents(80)
  events.value = res.items || []
}

async function loadJobs() {
  const res = await adminAPI.credentialPool.listJobs(80)
  jobs.value = res.items || []
}

async function loadReferences() {
  const [groupsRes, proxiesRes] = await Promise.allSettled([
    adminAPI.groups.getAll('openai'),
    adminAPI.proxies.getAll()
  ])
  if (groupsRes.status === 'fulfilled') {
    openaiGroups.value = groupsRes.value || []
  }
  if (proxiesRes.status === 'fulfilled') {
    availableProxies.value = proxiesRes.value || []
  }
}

async function loadAll() {
  loading.value = true
  loadError.value = ''
  try {
    await Promise.all([loadOverview(), loadItems(), loadEvents(), loadJobs()])
  } catch (err) {
    loadError.value = extractError(err)
  } finally {
    loading.value = false
  }
}

function switchTab(tab: MainTab) {
  activeTab.value = tab
}

function selectStatusFilter(filter: string) {
  statusFilter.value = filter
}

async function handleRunCycle() {
  runningCycle.value = true
  try {
    const summary = await adminAPI.credentialPool.runCycle()
    appStore.showSuccess(
      t('admin.credentialPool.cycleResult', {
        kicked: summary.kicked_count,
        promoted: summary.promoted_count,
        queued: summary.queued_login_count
      })
    )
    await loadAll()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    runningCycle.value = false
  }
}

async function handleEnsureWorker() {
  startingWorker.value = true
  try {
    const rt = await adminAPI.credentialPool.ensureWorker()
    if (overview.value) {
      overview.value = { ...overview.value, runtime: rt }
    }
    if (rt.state === 'unavailable') {
      appStore.showWarning(rt.message || rt.reason || workerStatusLabel.value)
    } else {
      appStore.showSuccess(workerStatusLabel.value)
    }
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    startingWorker.value = false
  }
}

async function handleResume() {
  resuming.value = true
  try {
    await adminAPI.credentialPool.resumeAutoReplenish()
    appStore.showSuccess(t('admin.credentialPool.resumeBtn'))
    await loadAll()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    resuming.value = false
  }
}

async function handlePromote(item: CredentialPoolItem) {
  busyItemId.value = item.id
  try {
    await adminAPI.credentialPool.promoteItem(item.id)
    appStore.showSuccess(t('admin.credentialPool.table.promote'))
    await loadAll()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    busyItemId.value = null
  }
}

async function handleKick(item: CredentialPoolItem) {
  busyItemId.value = item.id
  try {
    const summary = await adminAPI.credentialPool.kickItem(item.id, true)
    appStore.showSuccess(
      t('admin.credentialPool.cycleResult', {
        kicked: summary.kicked_count,
        promoted: summary.promoted_count,
        queued: summary.queued_login_count
      })
    )
    await loadAll()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    busyItemId.value = null
  }
}

async function handleToggleStatus(item: CredentialPoolItem, nextStatus: 'candidate' | 'disabled') {
  busyItemId.value = item.id
  try {
    await adminAPI.credentialPool.updateItem(item.id, { status: nextStatus })
    await loadAll()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    busyItemId.value = null
  }
}

async function handleConfirmDelete() {
  if (!deletingItem.value) return
  deleting.value = true
  try {
    await adminAPI.credentialPool.deleteItem(deletingItem.value.id)
    deletingItem.value = null
    await loadAll()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    deleting.value = false
  }
}

// Reorder helpers (drag & drop + accessible up/down)
async function swapOrder(a: CredentialPoolItem, b: CredentialPoolItem) {
  const orderA = a.sort_order
  const orderB = b.sort_order
  const nextOrderA = orderB === orderA ? orderA + 1 : orderB
  const nextOrderB = orderB === orderA ? orderA : orderA
  busyItemId.value = a.id
  try {
    await Promise.all([
      adminAPI.credentialPool.updateItem(a.id, { sort_order: nextOrderA }),
      adminAPI.credentialPool.updateItem(b.id, { sort_order: nextOrderB })
    ])
    await loadItems()
  } catch (err) {
    appStore.showError(extractError(err))
  } finally {
    busyItemId.value = null
  }
}

function moveItemOrder(index: number, delta: -1 | 1) {
  const list = filteredItems.value
  const targetIdx = index + delta
  if (targetIdx < 0 || targetIdx >= list.length) return
  void swapOrder(list[index], list[targetIdx])
}

function onDragStart(item: CredentialPoolItem) {
  draggingItem.value = item
}

function onDragOver(item: CredentialPoolItem) {
  if (draggingItem.value && draggingItem.value.id !== item.id) {
    dragOverId.value = item.id
  }
}

function onDragLeave(item: CredentialPoolItem) {
  if (dragOverId.value === item.id) {
    dragOverId.value = null
  }
}

function onDrop(target: CredentialPoolItem) {
  const source = draggingItem.value
  dragOverId.value = null
  draggingItem.value = null
  if (!source || source.id === target.id) return
  void swapOrder(source, target)
}

function onDragEnd() {
  dragOverId.value = null
  draggingItem.value = null
}

// Import Modal
function openImportModal() {
  importError.value = ''
  importTab.value = '2fa'
  importDraft.value = {
    lines: '',
    label: '',
    plan_hint: 'team',
    proxy_id: 0,
    auto_login_now: false
  }
  selectedOAuthAccountIds.value = []
  importModalOpen.value = true
  void loadReferences()
}

function closeImportModal() {
  importModalOpen.value = false
  importError.value = ''
}

async function switchImportToOAuth() {
  importTab.value = 'oauth'
  importError.value = ''
  if (oauthAccounts.value.length > 0) return
  oauthAccountsLoading.value = true
  try {
    const res = await adminAPI.accounts.list(1, 200, { platform: 'openai', type: 'oauth' })
    oauthAccounts.value = res.items || []
  } catch (err) {
    importError.value = extractError(err)
  } finally {
    oauthAccountsLoading.value = false
  }
}

async function handleSubmitImport() {
  importing.value = true
  importError.value = ''
  try {
    if (importTab.value === '2fa') {
      const res = await adminAPI.credentialPool.batchImport({
        lines: importDraft.value.lines,
        label: importDraft.value.label.trim(),
        plan_hint: importDraft.value.plan_hint,
        proxy_id: importDraft.value.proxy_id,
        auto_login_now: importDraft.value.auto_login_now
      })
      appStore.showSuccess(
        t('admin.credentialPool.importModal.successSummary', {
          imported: res.imported,
          updated: res.updated,
          skipped: res.skipped,
          queued: res.queued
        })
      )
    } else {
      const res = await adminAPI.credentialPool.bindStandbyAccounts({
        account_ids: selectedOAuthAccountIds.value,
        label: importDraft.value.label.trim(),
        plan_hint: importDraft.value.plan_hint
      })
      appStore.showSuccess(
        t('admin.credentialPool.importModal.successSummary', {
          imported: res.imported,
          updated: res.updated,
          skipped: res.skipped,
          queued: res.queued
        })
      )
    }
    importModalOpen.value = false
    await loadAll()
  } catch (err) {
    importError.value = extractError(err)
  } finally {
    importing.value = false
  }
}

// Settings Modal
function openSettingsModal() {
  settingsError.value = ''
  const current = overview.value?.settings
  settingsDraft.value = current
    ? {
        ...current,
        target_group_ids: [...(current.target_group_ids || [])]
      }
    : defaultSettingsDraft()
  settingsModalOpen.value = true
  void loadReferences()
}

function closeSettingsModal() {
  settingsModalOpen.value = false
  settingsError.value = ''
}

function toggleTargetGroup(groupId: number) {
  const list = settingsDraft.value.target_group_ids
  const idx = list.indexOf(groupId)
  if (idx >= 0) {
    list.splice(idx, 1)
  } else {
    list.push(groupId)
  }
}

async function handleSaveSettings() {
  savingSettings.value = true
  settingsError.value = ''
  try {
    await adminAPI.credentialPool.updateSettings({
      enabled: settingsDraft.value.enabled,
      target_group_ids: settingsDraft.value.target_group_ids,
      min_online_count: settingsDraft.value.min_online_count,
      check_interval_seconds: settingsDraft.value.check_interval_seconds,
      kick_on_dead: settingsDraft.value.kick_on_dead,
      kick_on_degraded: settingsDraft.value.kick_on_degraded,
      kick_on_quota_exhausted: settingsDraft.value.kick_on_quota_exhausted,
      kick_action: settingsDraft.value.kick_action,
      kick_target_group_id: settingsDraft.value.kick_target_group_id,
      verify_before_online: settingsDraft.value.verify_before_online,
      max_replenish_per_hour: settingsDraft.value.max_replenish_per_hour,
      max_consecutive_failures: settingsDraft.value.max_consecutive_failures,
      default_concurrency: settingsDraft.value.default_concurrency,
      default_priority: settingsDraft.value.default_priority,
      proxy_mode: settingsDraft.value.proxy_mode,
      fixed_proxy_id: settingsDraft.value.fixed_proxy_id,
      require_proxy: settingsDraft.value.require_proxy,
      login_engine: settingsDraft.value.login_engine,
      worker_concurrency: settingsDraft.value.worker_concurrency,
      session_studio_url: settingsDraft.value.session_studio_url
    })
    appStore.showSuccess(t('admin.credentialPool.settingsModal.saved'))
    settingsModalOpen.value = false
    await loadAll()
  } catch (err) {
    settingsError.value = extractError(err)
  } finally {
    savingSettings.value = false
  }
}

onMounted(() => {
  void loadAll()
  void loadReferences()
})
</script>
