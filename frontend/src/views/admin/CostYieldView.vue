<template>
  <AppLayout>
    <div class="space-y-5">
      <!-- Top Bar: Main Section Tabs (数据总览 | 成本录入 | Token 产出) + Tab-specific Controls -->
      <div class="card p-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <!-- Primary Tabs -->
          <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
            <button
              v-for="tab in mainTabs"
              :key="tab.value"
              type="button"
              :class="[
                'flex items-center gap-1.5 rounded-lg px-4 py-1.5 text-sm font-semibold transition',
                activeTab === tab.value
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
              ]"
              @click="switchMainTab(tab.value)"
            >
              <span>{{ tab.label }}</span>
              <span
                v-if="tab.badge !== null"
                :class="[
                  'rounded-full px-1.5 py-0.5 text-[11px] font-semibold leading-none tabular-nums',
                  activeTab === tab.value
                    ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300'
                    : 'bg-gray-200/80 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
                ]"
              >
                {{ tab.badge }}
              </span>
            </button>
          </div>

          <!-- Right: Date Filter (for Cost Entry & Token Yield tabs) + Cost-only FX Rate & Add Cost -->
          <div v-if="activeTab !== 'overview'" class="flex flex-wrap items-center gap-2">
            <!-- Date Mode Toggle -->
            <div class="inline-flex rounded-xl bg-gray-100 p-0.5 dark:bg-dark-800">
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 text-xs font-medium transition"
                :class="
                  dateMode === 'month'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
                "
                @click="switchDateMode('month')"
              >
                {{ t('admin.costYield.month.modeMonth') }}
              </button>
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 text-xs font-medium transition"
                :class="
                  dateMode === 'custom'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
                "
                @click="switchDateMode('custom')"
              >
                {{ t('admin.costYield.month.modeCustom') }}
              </button>
            </div>

            <!-- By Month Picker -->
            <div
              v-if="dateMode === 'month'"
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
                @change="reloadActiveView"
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

            <!-- Custom Date Range Picker -->
            <div v-else class="flex flex-wrap items-center gap-1.5">
              <input
                v-model="customStart"
                type="date"
                class="input h-9 w-36 text-xs tabular-nums"
                @change="reloadActiveView"
              />
              <span class="text-xs text-gray-400">—</span>
              <input
                v-model="customEnd"
                type="date"
                class="input h-9 w-36 text-xs tabular-nums"
                @change="reloadActiveView"
              />
            </div>

            <!-- Default FX Rate & Add Cost belong to Cost Entry tab -->
            <template v-if="activeTab === 'cost'">
              <button
                type="button"
                class="btn btn-secondary h-9 px-3 text-xs tabular-nums"
                @click="openFxModal"
              >
                {{ t('admin.costYield.fx.pillLabel') }} 1 USD = ¥{{ defaultRate.toFixed(2) }}
              </button>

              <button
                type="button"
                class="btn btn-primary h-9 px-3.5 text-sm"
                @click="openCreateEntryModal"
              >
                <Icon name="plus" size="sm" class="mr-1" />
                {{ t('admin.costYield.ledger.addEntry') }}
              </button>
            </template>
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

      <!-- ==================== TAB 0: 数据总览 ==================== -->
      <CostYieldOverviewPanel
        v-if="activeTab === 'overview'"
        :refresh-nonce="overviewRefreshNonce"
      />

      <!-- ==================== TAB 1: 成本录入 ==================== -->
      <template v-else-if="activeTab === 'cost'">
        <!-- Cost KPI Strip -->
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <!-- Monthly Total Spend -->
          <div class="card p-4">
            <div class="flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.costYield.costSummary.monthTotalCost') }}
              </span>
              <span class="rounded-md bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                {{ t('admin.costYield.kpi.entriesCount', { count: costOverview?.entries?.length ?? 0 }) }}
              </span>
            </div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
                {{ formatCNY(costSummary?.recorded_cost_cny ?? 0) }}
              </span>
              <span class="text-sm font-medium tabular-nums text-gray-500 dark:text-gray-400">
                {{ formatUSD(costSummary?.recorded_cost_usd ?? 0) }}
              </span>
            </div>
            <div class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ activeRangeLabel }}
            </div>
          </div>

          <!-- Account Cost (including unsplit remainder) -->
          <div class="card p-4">
            <div class="flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.costYield.costSummary.accountCost') }}
              </span>
              <span class="rounded-md bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
                {{ accountCostStats.share.toFixed(1) }}%
              </span>
            </div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-2xl font-bold tracking-tight tabular-nums text-emerald-600 dark:text-emerald-400">
                {{ formatCNY(accountCostStats.cny) }}
              </span>
              <span class="text-sm font-medium tabular-nums text-gray-500 dark:text-gray-400">
                {{ formatUSD(accountCostStats.usd) }}
              </span>
            </div>
            <div class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.costYield.ledger.unallocatedLabel', { category: t('admin.costYield.categories.account') }) }}
            </div>
          </div>

          <!-- Non-Account Splits (IP / Server / Channel / Other) -->
          <div class="card p-4">
            <div class="flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.costYield.costSummary.otherCost') }}
              </span>
              <span class="rounded-md bg-sky-50 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-900/30 dark:text-sky-300">
                {{ nonAccountCostStats.share.toFixed(1) }}%
              </span>
            </div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
                {{ formatCNY(nonAccountCostStats.cny) }}
              </span>
              <span class="text-sm font-medium tabular-nums text-gray-500 dark:text-gray-400">
                {{ formatUSD(nonAccountCostStats.usd) }}
              </span>
            </div>
            <div class="mt-1.5 flex flex-wrap gap-x-2.5 text-xs text-gray-500 dark:text-gray-400">
              <span v-for="b in nonAccountBreakdown" :key="b.category">
                {{ t(`admin.costYield.categories.${b.category}`) }} {{ formatCNY(b.amount_cny) }}
              </span>
              <span v-if="!nonAccountBreakdown.length">—</span>
            </div>
          </div>

          <!-- Overall Linked Multiplier Reference -->
          <div class="card p-4">
            <div class="flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.costYield.costSummary.overallMultiplier') }}
              </span>
              <span
                v-if="costSummary?.usd_per_standard_usd != null"
                class="rounded-md bg-primary-50 px-2 py-0.5 text-[11px] font-semibold text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
              >
                {{
                  t('admin.costYield.kpi.multiplierBadge', {
                    ratio: costSummary.usd_per_standard_usd.toFixed(3),
                    discount: (costSummary.usd_per_standard_usd * 10).toFixed(2)
                  })
                }}
              </span>
            </div>
            <div class="mt-2 flex items-baseline gap-1.5">
              <template v-if="costSummary?.cny_per_standard_usd != null">
                <span class="text-2xl font-bold tracking-tight tabular-nums text-primary-600 dark:text-primary-400">
                  {{ formatCNY(costSummary.cny_per_standard_usd) }}
                </span>
                <span class="text-xs text-gray-500 dark:text-gray-400">/ $1</span>
              </template>
              <span v-else class="text-2xl font-bold text-gray-300 dark:text-dark-500">—</span>
            </div>
            <div class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.costYield.costSummary.overallOutputRef', { usd: formatUSD(costSummary?.standard_cost_usd ?? 0) }) }}
            </div>
          </div>
        </div>

        <!-- Two-Level Cost Ledger Card -->
        <div class="card p-4">
          <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.costYield.ledger.title') }}
            </h3>
            <span class="text-xs text-gray-400 dark:text-gray-500">
              {{ t('admin.costYield.kpi.entriesCount', { count: costEntries.length }) }}
            </span>
          </div>

          <!-- Category Allocation Bar -->
          <div
            v-if="(costSummary?.cost_breakdown?.length ?? 0) > 0"
            class="mb-4 rounded-xl border border-gray-100 bg-gray-50/70 p-3 dark:border-dark-700 dark:bg-dark-800/50"
          >
            <div class="flex h-2 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
              <div
                v-for="item in costSummary!.cost_breakdown"
                :key="item.category"
                :class="categoryBarColor(item.category)"
                :style="{ width: `${item.share_percent}%` }"
                :title="`${t(`admin.costYield.categories.${item.category}`)}: ${formatCNY(item.amount_cny)} (${item.share_percent.toFixed(1)}%)`"
              />
            </div>
            <div class="mt-2.5 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
              <div
                v-for="item in costSummary!.cost_breakdown"
                :key="item.category"
                class="flex items-center gap-1.5"
              >
                <span class="h-2.5 w-2.5 rounded-full" :class="categoryBarColor(item.category)" />
                <span class="font-medium text-gray-700 dark:text-gray-200">
                  {{ t(`admin.costYield.categories.${item.category}`) }}
                </span>
                <span class="tabular-nums text-gray-600 dark:text-gray-300">
                  {{ formatCNY(item.amount_cny) }}
                </span>
                <span class="tabular-nums text-gray-400">
                  ({{ formatUSD(item.amount_usd) }} · {{ item.share_percent.toFixed(1) }}%)
                </span>
              </div>
            </div>
          </div>

          <!-- Empty State -->
          <div
            v-if="!costEntries.length"
            class="rounded-xl border border-dashed border-gray-200 px-6 py-12 text-center dark:border-dark-700"
          >
            <p class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.ledger.emptyTitle') }}
            </p>
            <p class="mx-auto mt-1 max-w-lg text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.costYield.ledger.emptyDesc') }}
            </p>
          </div>

          <!-- Compact Level-1 List (Level-2 collapsed by default; click to expand) -->
          <div v-else class="divide-y divide-gray-100 rounded-xl border border-gray-200/90 bg-white dark:divide-dark-700/80 dark:border-dark-700 dark:bg-dark-900/40">
            <div v-for="entry in costEntries" :key="entry.id">
              <!-- Level 1 Compact Row -->
              <div
                class="flex flex-col gap-2.5 px-4 py-3 transition sm:flex-row sm:items-center sm:justify-between"
                :class="
                  entry.items.length > 0
                    ? 'cursor-pointer hover:bg-gray-50/70 dark:hover:bg-dark-800/50'
                    : ''
                "
                @click="entry.items.length > 0 && toggleEntryExpand(entry.id)"
              >
                <div class="flex min-w-0 flex-1 items-start gap-2.5">
                  <!-- Expand Toggle Indicator -->
                  <button
                    v-if="entry.items.length > 0"
                    type="button"
                    class="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded text-gray-400 transition hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                    :title="
                      isEntryExpanded(entry.id)
                        ? t('admin.costYield.ledger.collapseSplits')
                        : t('admin.costYield.ledger.expandSplits')
                    "
                    @click.stop="toggleEntryExpand(entry.id)"
                  >
                    <Icon
                      name="chevronRight"
                      size="xs"
                      :class="['transition-transform duration-150', isEntryExpanded(entry.id) && 'rotate-90']"
                    />
                  </button>
                  <span v-else class="mt-2 h-1.5 w-1.5 shrink-0 rounded-full ml-1.5 mr-2" :class="categoryBarColor(entry.default_category)" />

                  <div class="min-w-0 flex-1">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="whitespace-nowrap text-xs font-medium tabular-nums text-gray-400 dark:text-gray-500">
                        {{ entry.entry_date }}
                      </span>
                      <span class="text-sm font-semibold text-gray-900 dark:text-white">
                        {{ entry.title }}
                      </span>
                      <!-- If unsplit, show single category pill; if split, show clickable split count pill -->
                      <span
                        v-if="entry.items.length === 0"
                        class="whitespace-nowrap rounded-md px-2 py-0.5 text-[11px] font-medium"
                        :class="categoryBadgeClass(entry.default_category)"
                      >
                        {{ t(`admin.costYield.categories.${entry.default_category}`) }}
                      </span>
                      <span
                        v-else
                        class="whitespace-nowrap rounded-md bg-primary-50 px-2 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                      >
                        {{ t('admin.costYield.ledger.splitCount', { count: entry.items.length }) }}
                      </span>
                      <span
                        v-if="entry.scope_type !== 'global'"
                        class="whitespace-nowrap rounded-md px-2 py-0.5 text-[11px] font-medium"
                        :class="scopeBadgeClass(entry.scope_type)"
                      >
                        {{ formatScopeBadge(entry.scope_type, entry.scope_name) }}
                      </span>
                    </div>
                    <p
                      v-if="entry.note"
                      class="mt-0.5 truncate text-xs text-gray-500 dark:text-gray-400"
                    >
                      {{ entry.note }}
                    </p>
                  </div>
                </div>

                <!-- Right: Dual Currency + Actions -->
                <div
                  class="flex shrink-0 items-center justify-between gap-4 border-t border-gray-100 pt-2 sm:justify-end sm:border-t-0 sm:pt-0 dark:border-dark-700/70"
                  @click.stop
                >
                  <div class="text-left tabular-nums sm:text-right">
                    <div class="text-sm font-bold text-gray-900 dark:text-white">
                      {{ formatCNY(entry.amount_cny) }}
                    </div>
                    <div class="text-[11px] text-gray-400 dark:text-gray-500">
                      {{ formatUSD(entry.amount_usd) }} · {{ t('admin.costYield.ledger.rateTag', { rate: entry.exchange_rate.toFixed(2) }) }}
                    </div>
                  </div>
                  <div class="flex items-center gap-1">
                    <button
                      type="button"
                      class="btn btn-secondary h-7 px-2.5 text-xs"
                      @click="openEditEntryModal(entry)"
                    >
                      {{ t('admin.costYield.ledger.editAndSplit') }}
                    </button>
                    <button
                      type="button"
                      class="inline-flex h-7 w-7 items-center justify-center rounded-lg text-gray-400 transition hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                      :title="t('admin.costYield.ledger.delete')"
                      @click="confirmDeleteEntry(entry)"
                    >
                      <Icon name="trash" size="sm" />
                    </button>
                  </div>
                </div>
              </div>

              <!-- Level 2 Breakdown (Hidden by default; shown only after clicking to expand) -->
              <div
                v-if="entry.items.length > 0 && isEntryExpanded(entry.id)"
                class="divide-y divide-gray-100 border-t border-gray-100 bg-gray-50/60 pl-7 dark:divide-dark-700/60 dark:border-dark-700/80 dark:bg-dark-800/40"
              >
                <div
                  v-for="item in entry.items"
                  :key="item.id"
                  class="flex flex-wrap items-center justify-between gap-2 px-4 py-2 text-xs"
                >
                  <div class="flex min-w-0 flex-wrap items-center gap-2">
                    <span
                      class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium"
                      :class="categoryBadgeClass(item.category)"
                    >
                      <span class="h-1.5 w-1.5 rounded-full" :class="categoryBarColor(item.category)" />
                      {{ t(`admin.costYield.categories.${item.category}`) }}
                    </span>
                    <span class="font-medium text-gray-800 dark:text-gray-200">
                      {{ item.label || t(`admin.costYield.categories.${item.category}`) }}
                    </span>
                    <span
                      v-if="item.scope_type !== 'global'"
                      class="rounded bg-blue-50 px-1.5 py-0.5 text-[10px] font-medium text-blue-700 dark:bg-blue-900/30 dark:text-blue-300"
                    >
                      {{ formatScopeBadge(item.scope_type, item.scope_name) }}
                    </span>
                    <span v-if="item.note" class="text-gray-400 dark:text-gray-500">
                      {{ item.note }}
                    </span>
                  </div>
                  <div class="flex items-center gap-2 tabular-nums">
                    <span class="font-semibold text-gray-800 dark:text-gray-200">
                      {{ formatCNY(item.amount_cny) }}
                    </span>
                    <span class="text-gray-400">{{ formatUSD(item.amount_usd) }}</span>
                  </div>
                </div>

                <!-- Remainder row (only shown inside expanded split view) -->
                <div
                  v-if="entry.unallocated_cny > 0"
                  class="flex flex-wrap items-center justify-between gap-2 bg-emerald-50/40 px-4 py-2 text-xs dark:bg-emerald-950/20"
                >
                  <div class="flex items-center gap-2">
                    <span
                      class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium"
                      :class="categoryBadgeClass(entry.default_category)"
                    >
                      <span class="h-1.5 w-1.5 rounded-full" :class="categoryBarColor(entry.default_category)" />
                      {{ t(`admin.costYield.categories.${entry.default_category}`) }}
                    </span>
                    <span class="text-emerald-700 dark:text-emerald-300">
                      {{
                        t('admin.costYield.ledger.unallocatedLabel', {
                          category: t(`admin.costYield.categories.${entry.default_category}`)
                        })
                      }}
                    </span>
                  </div>
                  <div class="flex items-center gap-2 tabular-nums">
                    <span class="font-semibold text-emerald-700 dark:text-emerald-300">
                      {{ formatCNY(entry.unallocated_cny) }}
                    </span>
                    <span class="text-emerald-600/70 dark:text-emerald-400/70">
                      {{ formatUSD(entry.unallocated_usd) }}
                    </span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- ==================== TAB 2: Token 产出 ==================== -->
      <template v-else>
        <!-- Token Yield Scope Selector Bar (全部汇总 / 指定账号 / 指定 API Key) -->
        <div class="card p-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex flex-wrap items-center gap-2.5">
              <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
                <button
                  v-for="tab in scopeTabs"
                  :key="tab.value"
                  type="button"
                  :class="[
                    'rounded-lg px-3.5 py-1.5 text-sm font-medium transition',
                    scope === tab.value
                      ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                      : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
                  ]"
                  @click="switchScope(tab.value)"
                >
                  {{ tab.label }}
                </button>
              </div>

              <!-- Searchable Target Combobox -->
              <div v-if="scope !== 'all'" ref="targetDropdownRef" class="relative w-72 sm:w-80">
                <button
                  type="button"
                  class="input flex h-9 w-full items-center justify-between gap-2 text-left text-sm"
                  @click="toggleTargetDropdown"
                >
                  <span class="min-w-0 truncate">
                    <template v-if="selectedTarget">
                      <span class="font-medium text-gray-900 dark:text-white">{{ selectedTarget.name }}</span>
                      <span
                        v-if="selectedTarget.plan_type"
                        class="ml-1.5 rounded bg-primary-50 px-1.5 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                      >
                        {{ selectedTarget.plan_type }}
                      </span>
                    </template>
                    <span v-else class="text-gray-400 dark:text-gray-500">
                      {{
                        scope === 'user'
                          ? t('admin.costYield.scope.selectUserPlaceholder')
                          : t('admin.costYield.scope.selectApiKeyPlaceholder')
                      }}
                    </span>
                  </span>
                  <Icon name="chevronDown" size="sm" class="shrink-0 text-gray-400" />
                </button>

                <!-- Dropdown Popover -->
                <div
                  v-if="targetDropdownOpen"
                  class="absolute left-0 top-full z-40 mt-1.5 w-full overflow-hidden rounded-xl border border-gray-200 bg-white shadow-xl dark:border-dark-600 dark:bg-dark-800"
                >
                  <div class="border-b border-gray-100 p-2 dark:border-dark-700">
                    <input
                      ref="targetSearchInputRef"
                      v-model="targetSearchQuery"
                      type="text"
                      class="input h-8 w-full text-xs"
                      :placeholder="
                        scope === 'user'
                          ? t('admin.costYield.scope.selectUserPlaceholder')
                          : t('admin.costYield.scope.selectApiKeyPlaceholder')
                      "
                      @input="onTargetSearchInput"
                    />
                  </div>
                  <div class="max-h-64 overflow-y-auto py-1">
                    <div v-if="targetsLoading" class="px-3 py-4 text-center text-xs text-gray-400">
                      {{ t('common.loading') }}
                    </div>
                    <div
                      v-else-if="activeTargetOptions.length === 0"
                      class="px-3 py-4 text-center text-xs text-gray-400"
                    >
                      {{
                        t('admin.costYield.scope.noTargetsFound', {
                          targetType:
                            scope === 'user'
                              ? t('admin.costYield.scope.userBadge')
                              : t('admin.costYield.scope.apiKeyBadge')
                        })
                      }}
                    </div>
                    <button
                      v-for="item in activeTargetOptions"
                      :key="item.id"
                      type="button"
                      class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left transition hover:bg-gray-50 dark:hover:bg-dark-700/70"
                      :class="
                        selectedTarget?.id === item.id
                          ? 'bg-primary-50/70 dark:bg-primary-900/20'
                          : ''
                      "
                      @click="selectTarget(item)"
                    >
                      <div class="min-w-0">
                        <div class="flex items-center gap-1.5">
                          <span class="truncate text-sm font-medium text-gray-900 dark:text-white">
                            {{ item.name }}
                          </span>
                          <span class="text-[11px] text-gray-400">#{{ item.id }}</span>
                          <span
                            v-if="item.archived"
                            class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                          >
                            {{ t('admin.costYield.scope.archivedTag') }}
                          </span>
                        </div>
                        <div v-if="item.subtitle" class="truncate text-xs text-gray-500 dark:text-gray-400">
                          {{ item.subtitle }}
                        </div>
                      </div>
                      <span
                        v-if="item.plan_type"
                        class="shrink-0 rounded-md bg-gray-100 px-1.5 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ item.plan_type }}
                      </span>
                    </button>
                  </div>
                </div>
              </div>
            </div>

            <!-- Selected target subtitle only (no cost-entry button inside Token Yield) -->
            <div v-if="scope !== 'all' && selectedTarget && selectedTarget.subtitle" class="text-xs text-gray-500 dark:text-gray-400">
              {{ selectedTarget.subtitle }}
            </div>
          </div>
        </div>

        <!-- Prompt when Account / API Key scope has no target selected -->
        <div
          v-if="scope !== 'all' && !selectedTarget"
          class="card flex flex-col items-center justify-center px-6 py-16 text-center"
        >
          <div class="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400">
            <Icon name="search" size="md" />
          </div>
          <p class="text-sm text-gray-600 dark:text-gray-300">
            {{
              t('admin.costYield.scope.pickTargetHint', {
                targetType:
                  scope === 'user'
                    ? t('admin.costYield.scope.userBadge')
                    : t('admin.costYield.scope.apiKeyBadge')
              })
            }}
          </p>
        </div>

        <!-- Token Yield Content -->
        <template v-else>
          <!-- 4 KPI Cards -->
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <!-- KPI 1: Total Tokens -->
            <div class="card p-4">
              <div class="flex items-center justify-between">
                <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.kpi.totalTokens') }}
                </span>
                <span class="rounded-md bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300">
                  {{ t('admin.costYield.kpi.cacheHit', { rate: (yieldSummary?.cache_hit_rate ?? 0).toFixed(1) }) }}
                </span>
              </div>
              <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-gray-900 dark:text-white">
                {{ formatCompactTokens(yieldSummary?.total_tokens ?? 0) }}
              </div>
              <div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                <span>{{ t('admin.costYield.kpi.avgDailyTokens', { value: formatCompactTokens(yieldSummary?.avg_daily_tokens ?? 0) }) }}</span>
                <span>{{ t('admin.costYield.kpi.activeDays', { days: yieldSummary?.active_days ?? 0, total: yieldOverview?.days_in_month ?? 30 }) }}</span>
              </div>
            </div>

            <!-- KPI 2: Standard USD -->
            <div class="card p-4">
              <div class="flex items-center justify-between">
                <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.kpi.standardCost') }}
                </span>
                <span class="rounded-md bg-primary-50 px-2 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
                  {{ formatNumber(yieldSummary?.total_requests ?? 0) }} req
                </span>
              </div>
              <div class="mt-2 text-2xl font-bold tracking-tight tabular-nums text-primary-600 dark:text-primary-400">
                {{ formatUSD(yieldSummary?.standard_cost_usd ?? 0) }}
              </div>
              <div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                <span>{{ t('admin.costYield.kpi.avgDailyUsd', { value: formatUSD(yieldSummary?.avg_daily_standard_usd ?? 0) }) }}</span>
                <span v-if="yieldSummary?.peak_day">
                  {{
                    t('admin.costYield.kpi.peakDay', {
                      date: yieldSummary.peak_day.date.slice(5),
                      value: formatUSD(yieldSummary.peak_day.standard_cost_usd)
                    })
                  }}
                </span>
                <span v-else>{{ t('admin.costYield.kpi.noPeakDay') }}</span>
              </div>
            </div>

            <!-- KPI 3: Token Structure (Input / Output / Cache Read) -->
            <div class="card p-4">
              <div class="flex items-center justify-between">
                <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.kpi.tokenStructure') }}
                </span>
                <span class="rounded-md bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ formatNumber(yieldSummary?.total_requests ?? 0) }} req
                </span>
              </div>
              <div class="mt-2 grid grid-cols-3 gap-2 tabular-nums">
                <div>
                  <div class="text-[11px] text-gray-400">{{ t('admin.costYield.kpi.inputLabel') }}</div>
                  <div class="text-sm font-bold text-gray-900 dark:text-white">
                    {{ formatCompactTokens(yieldSummary?.input_tokens ?? 0) }}
                  </div>
                </div>
                <div>
                  <div class="text-[11px] text-gray-400">{{ t('admin.costYield.kpi.outputLabel') }}</div>
                  <div class="text-sm font-bold text-gray-900 dark:text-white">
                    {{ formatCompactTokens(yieldSummary?.output_tokens ?? 0) }}
                  </div>
                </div>
                <div>
                  <div class="text-[11px] text-gray-400">{{ t('admin.costYield.kpi.cacheReadLabel') }}</div>
                  <div class="text-sm font-bold text-emerald-600 dark:text-emerald-400">
                    {{ formatCompactTokens(yieldSummary?.cache_read_tokens ?? 0) }}
                  </div>
                </div>
              </div>
            </div>

            <!-- KPI 4: Read-only Linked Unit Cost Reference -->
            <div class="card p-4">
              <div class="flex items-center justify-between">
                <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.kpi.effectiveRate') }}
                </span>
                <span
                  v-if="yieldSummary?.usd_per_standard_usd != null"
                  class="rounded-md bg-emerald-50 px-2 py-0.5 text-[11px] font-semibold text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                >
                  {{
                    t('admin.costYield.kpi.multiplierBadge', {
                      ratio: yieldSummary.usd_per_standard_usd.toFixed(3),
                      discount: (yieldSummary.usd_per_standard_usd * 10).toFixed(2)
                    })
                  }}
                </span>
              </div>
              <div class="mt-2 flex items-baseline gap-1.5">
                <template v-if="yieldSummary?.cny_per_standard_usd != null">
                  <span class="text-2xl font-bold tracking-tight tabular-nums text-emerald-600 dark:text-emerald-400">
                    {{ formatCNY(yieldSummary.cny_per_standard_usd) }}
                  </span>
                  <span class="text-xs text-gray-500 dark:text-gray-400">/ $1</span>
                </template>
                <span v-else class="text-2xl font-bold text-gray-300 dark:text-dark-500">—</span>
              </div>
              <div class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                <template v-if="yieldSummary?.cost_per_million_cny != null">
                  {{ t('admin.costYield.kpi.perMillionTokens', { cny: formatCNY(yieldSummary.cost_per_million_cny) }) }}
                </template>
                <template v-else>
                  {{ t('admin.costYield.kpi.rateUnavailable') }}
                </template>
              </div>
            </div>
          </div>

          <!-- Monthly Daily Trend Chart -->
          <div class="card p-4">
            <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ t('admin.costYield.chart.title') }}
                </h3>
                <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                  {{
                    t('admin.costYield.chart.subtitle', {
                      range: activeRangeLabel,
                      days: yieldOverview?.days_in_month || dailyRows.length || 30,
                      tz: yieldOverview?.timezone || 'Asia/Shanghai'
                    })
                  }}
                </p>
              </div>
              <div class="inline-flex rounded-lg bg-gray-100 p-0.5 dark:bg-dark-800">
                <button
                  v-for="m in chartModes"
                  :key="m.value"
                  type="button"
                  class="rounded-md px-2.5 py-1 text-xs font-medium transition"
                  :class="
                    chartMode === m.value
                      ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                      : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
                  "
                  @click="chartMode = m.value"
                >
                  {{ m.label }}
                </button>
              </div>
            </div>

            <div class="relative h-72 w-full">
              <div
                v-if="loading && !yieldOverview"
                class="flex h-full items-center justify-center text-sm text-gray-400"
              >
                {{ t('common.loading') }}
              </div>
              <Chart v-else type="bar" :data="chartData" :options="chartOptions" />
            </div>
          </div>

          <!-- Daily Breakdown Table (Day 1 .. End of Month) -->
          <div class="card overflow-hidden">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
              <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ t('admin.costYield.dailyTable.title') }}
                <span class="ml-1.5 text-xs font-normal text-gray-400">
                  ({{ activeRangeLabel }})
                </span>
              </h3>
              <div class="flex items-center gap-3">
                <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-gray-600 dark:text-gray-300">
                  <input
                    v-model="onlyActiveDays"
                    type="checkbox"
                    class="h-3.5 w-3.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                  />
                  <span>{{ t('admin.costYield.dailyTable.onlyActiveDays') }}</span>
                </label>
                <button
                  type="button"
                  class="btn btn-secondary h-8 px-3 text-xs"
                  :disabled="!dailyRows.length"
                  @click="exportDailyCSV"
                >
                  <Icon name="download" size="sm" class="mr-1" />
                  {{ t('admin.costYield.dailyTable.exportCsv') }}
                </button>
              </div>
            </div>

            <div class="overflow-x-auto">
              <table class="min-w-full divide-y divide-gray-100 text-sm dark:divide-dark-700">
                <thead class="bg-gray-50/80 text-xs font-medium text-gray-500 dark:bg-dark-800/80 dark:text-gray-400">
                  <tr>
                    <th class="px-4 py-2.5 text-left">{{ t('admin.costYield.dailyTable.colDate') }}</th>
                    <th class="px-4 py-2.5 text-right">{{ t('admin.costYield.dailyTable.colRequests') }}</th>
                    <th class="px-4 py-2.5 text-right">{{ t('admin.costYield.dailyTable.colTotalTokens') }}</th>
                    <th class="hidden px-4 py-2.5 text-right lg:table-cell">
                      {{ t('admin.costYield.dailyTable.colBreakdown') }}
                    </th>
                    <th class="px-4 py-2.5 text-right">{{ t('admin.costYield.dailyTable.colCacheHit') }}</th>
                    <th class="px-4 py-2.5 text-right">{{ t('admin.costYield.dailyTable.colStandardUsd') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
                  <tr
                    v-for="row in visibleDailyRows"
                    :key="row.date"
                    class="transition hover:bg-gray-50/70 dark:hover:bg-dark-800/40"
                    :class="row.total_tokens === 0 && row.standard_cost_usd === 0 ? 'opacity-55' : ''"
                  >
                    <td class="whitespace-nowrap px-4 py-2 font-medium tabular-nums text-gray-900 dark:text-gray-100">
                      <span>{{ row.date }}</span>
                      <span
                        class="ml-1.5 rounded px-1 py-0.5 text-[10px]"
                        :class="
                          row.weekday === 0 || row.weekday === 6
                            ? 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                            : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                        "
                      >
                        {{ weekdayLabel(row.weekday) }}
                      </span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">
                      {{ row.requests > 0 ? formatNumber(row.requests) : '—' }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2 text-right font-semibold tabular-nums text-gray-900 dark:text-white">
                      {{ row.total_tokens > 0 ? formatNumber(row.total_tokens) : '—' }}
                    </td>
                    <td class="hidden whitespace-nowrap px-4 py-2 text-right text-xs tabular-nums text-gray-500 dark:text-gray-400 lg:table-cell">
                      <template v-if="row.total_tokens > 0">
                        {{ formatCompactTokens(row.input_tokens) }} / {{ formatCompactTokens(row.output_tokens) }} /
                        {{ formatCompactTokens(row.cache_read_tokens) }}
                      </template>
                      <template v-else>—</template>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">
                      {{ row.total_tokens > 0 ? `${row.cache_hit_rate.toFixed(1)}%` : '—' }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2 text-right font-semibold tabular-nums text-primary-600 dark:text-primary-400">
                      {{ row.standard_cost_usd > 0 ? formatUSD(row.standard_cost_usd) : '—' }}
                    </td>
                  </tr>
                </tbody>
                <tfoot class="border-t-2 border-gray-200 bg-gray-50 font-semibold dark:border-dark-600 dark:bg-dark-800/80">
                  <tr>
                    <td class="px-4 py-2.5 text-gray-900 dark:text-white">
                      {{ t('admin.costYield.dailyTable.totalRow') }}
                    </td>
                    <td class="px-4 py-2.5 text-right tabular-nums text-gray-800 dark:text-gray-200">
                      {{ formatNumber(yieldSummary?.total_requests ?? 0) }}
                    </td>
                    <td class="px-4 py-2.5 text-right tabular-nums text-gray-900 dark:text-white">
                      {{ formatNumber(yieldSummary?.total_tokens ?? 0) }}
                    </td>
                    <td class="hidden px-4 py-2.5 text-right text-xs tabular-nums text-gray-600 dark:text-gray-300 lg:table-cell">
                      {{ formatCompactTokens(yieldSummary?.input_tokens ?? 0) }} /
                      {{ formatCompactTokens(yieldSummary?.output_tokens ?? 0) }} /
                      {{ formatCompactTokens(yieldSummary?.cache_read_tokens ?? 0) }}
                    </td>
                    <td class="px-4 py-2.5 text-right tabular-nums text-gray-800 dark:text-gray-200">
                      {{ (yieldSummary?.cache_hit_rate ?? 0).toFixed(1) }}%
                    </td>
                    <td class="px-4 py-2.5 text-right tabular-nums text-primary-600 dark:text-primary-400">
                      {{ formatUSD(yieldSummary?.standard_cost_usd ?? 0) }}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>
          </div>
        </template>
      </template>

      <!-- Level 1 + Level 2 Cost Entry Modal -->
      <CostLedgerEntryModal
        :show="entryModalOpen"
        :entry="editingEntry"
        :default-month="month"
        :default-rate="defaultRate"
        :saving="entrySaving"
        :server-error="entrySaveError"
        @close="entryModalOpen = false"
        @submit="handleSaveEntry"
      />

      <!-- FX Rate Settings Modal -->
      <BaseDialog
        :show="fxModalOpen"
        :title="t('admin.costYield.fx.modalTitle')"
        width="narrow"
        @close="fxModalOpen = false"
      >
        <div class="space-y-3">
          <div
            v-if="fxError"
            class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300"
          >
            {{ fxError }}
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.fx.rateLabel') }}
            </label>
            <input
              v-model.number="fxDraftRate"
              type="number"
              min="0.01"
              max="1000"
              step="0.01"
              class="input h-9 w-full text-sm font-semibold tabular-nums"
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.costYield.fx.rateHint') }}
            </p>
          </div>
        </div>
        <template #footer>
          <div class="flex items-center justify-end gap-2">
            <button type="button" class="btn btn-secondary" :disabled="fxSaving" @click="fxModalOpen = false">
              {{ t('common.cancel') }}
            </button>
            <button type="button" class="btn btn-primary" :disabled="fxSaving" @click="handleSaveFx">
              {{ fxSaving ? t('common.saving') : t('common.save') }}
            </button>
          </div>
        </template>
      </BaseDialog>

      <!-- Delete Confirmation Modal -->
      <BaseDialog
        :show="deletingEntry !== null"
        :title="t('admin.costYield.ledger.deleteTitle')"
        width="narrow"
        @close="deletingEntry = null"
      >
        <div v-if="deletingEntry" class="space-y-2.5 text-sm text-gray-700 dark:text-gray-300">
          <p>
            {{
              t('admin.costYield.ledger.deleteMessage', {
                title: deletingEntry.title,
                cny: formatCNY(deletingEntry.amount_cny),
                usd: formatUSD(deletingEntry.amount_usd)
              })
            }}
          </p>
          <div
            v-if="deletingEntry.items.length > 0"
            class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-900/50 dark:bg-amber-900/20 dark:text-amber-300"
          >
            {{ t('admin.costYield.ledger.deleteSplitWarning', { count: deletingEntry.items.length }) }}
          </div>
        </div>
        <template #footer>
          <div class="flex items-center justify-end gap-2">
            <button type="button" class="btn btn-secondary" :disabled="deleting" @click="deletingEntry = null">
              {{ t('common.cancel') }}
            </button>
            <button type="button" class="btn btn-danger" :disabled="deleting" @click="handleConfirmDelete">
              {{ deleting ? t('common.processing') : t('common.delete') }}
            </button>
          </div>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  BarElement,
  LineElement,
  PointElement,
  BarController,
  LineController,
  Title,
  Tooltip,
  Legend,
  Filler,
  type ChartData,
  type ChartOptions
} from 'chart.js'
import { Chart } from 'vue-chartjs'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import CostLedgerEntryModal from '@/components/admin/costYield/CostLedgerEntryModal.vue'
import CostYieldOverviewPanel from '@/components/admin/costYield/CostYieldOverviewPanel.vue'
import { useAppStore } from '@/stores/app'
import costYieldAPI, {
  type CostCategory,
  type CostLedgerEntry,
  type CostLedgerScopeType,
  type CostYieldOverview,
  type CostYieldScope,
  type CostYieldTarget,
  type SaveCostLedgerEntryPayload
} from '@/api/admin/costYield'

ChartJS.register(
  CategoryScale,
  LinearScale,
  BarElement,
  LineElement,
  PointElement,
  BarController,
  LineController,
  Title,
  Tooltip,
  Legend,
  Filler
)

const { t } = useI18n()
const appStore = useAppStore()

type MainTab = 'overview' | 'cost' | 'yield'

function currentYearMonth(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
}

const activeTab = ref<MainTab>('overview')
const overviewRefreshNonce = ref(0)
const dateMode = ref<'month' | 'custom'>('month')
const month = ref(currentYearMonth())
const customStart = ref(`${currentYearMonth()}-01`)
const customEnd = ref(new Date().toISOString().slice(0, 10))
const scope = ref<CostYieldScope>('all')
const selectedTarget = ref<CostYieldTarget | null>(null)

// Separate cached overviews so Cost Entry always shows full monthly ledger,
// while Token Yield reflects All / Selected Account / Selected API Key cleanly.
const costOverview = ref<CostYieldOverview | null>(null)
const yieldOverview = ref<CostYieldOverview | null>(null)
const loading = ref(false)
const loadError = ref('')
const onlyActiveDays = ref(false)
const chartMode = ref<'dual' | 'usd' | 'tokens'>('dual')
const expandedEntryIds = ref<Set<number>>(new Set())

function isEntryExpanded(id: number): boolean {
  return expandedEntryIds.value.has(id)
}

function toggleEntryExpand(id: number) {
  const next = new Set(expandedEntryIds.value)
  if (next.has(id)) {
    next.delete(id)
  } else {
    next.add(id)
  }
  expandedEntryIds.value = next
}

// Target combobox state
const userOptions = ref<CostYieldTarget[]>([])
const apiKeyOptions = ref<CostYieldTarget[]>([])
const targetDropdownOpen = ref(false)
const targetSearchQuery = ref('')
const targetsLoading = ref(false)
const targetDropdownRef = ref<HTMLElement | null>(null)
const targetSearchInputRef = ref<HTMLInputElement | null>(null)
let targetSearchTimer: ReturnType<typeof setTimeout> | null = null

// Entry modal state
const entryModalOpen = ref(false)
const editingEntry = ref<CostLedgerEntry | null>(null)
const entrySaving = ref(false)
const entrySaveError = ref('')

// FX modal state
const fxModalOpen = ref(false)
const fxDraftRate = ref(7.25)
const fxSaving = ref(false)
const fxError = ref('')

// Delete modal state
const deletingEntry = ref<CostLedgerEntry | null>(null)
const deleting = ref(false)

const mainTabs = computed(() => [
  {
    value: 'overview' as MainTab,
    label: t('admin.costYield.tabs.overview'),
    badge: null
  },
  {
    value: 'cost' as MainTab,
    label: t('admin.costYield.tabs.cost'),
    badge: costOverview.value ? `${costOverview.value.entries.length}` : null
  },
  {
    value: 'yield' as MainTab,
    label: t('admin.costYield.tabs.yield'),
    badge: null
  }
])

const scopeTabs = computed(() => [
  { value: 'all' as CostYieldScope, label: t('admin.costYield.scope.all') },
  { value: 'user' as CostYieldScope, label: t('admin.costYield.scope.user') },
  { value: 'api_key' as CostYieldScope, label: t('admin.costYield.scope.apiKey') }
])

const activeRangeLabel = computed(() => {
  if (dateMode.value === 'custom') {
    return `${customStart.value} ~ ${customEnd.value}`
  }
  return yieldOverview.value?.month || costOverview.value?.month || month.value
})

const chartModes = computed(() => [
  { value: 'dual' as const, label: t('admin.costYield.chart.modeDual') },
  { value: 'usd' as const, label: t('admin.costYield.chart.modeUsd') },
  { value: 'tokens' as const, label: t('admin.costYield.chart.modeTokens') }
])

const defaultRate = computed(
  () =>
    costOverview.value?.settings?.default_usd_to_cny ??
    yieldOverview.value?.settings?.default_usd_to_cny ??
    7.25
)
const costSummary = computed(() => costOverview.value?.summary ?? null)
const costEntries = computed(() => costOverview.value?.entries ?? [])

const accountCostStats = computed(() => {
  const hit = costSummary.value?.cost_breakdown?.find((b) => b.category === 'account')
  return {
    cny: hit?.amount_cny ?? 0,
    usd: hit?.amount_usd ?? 0,
    share: hit?.share_percent ?? 0
  }
})

const nonAccountBreakdown = computed(() =>
  (costSummary.value?.cost_breakdown ?? []).filter((b) => b.category !== 'account')
)

const nonAccountCostStats = computed(() => {
  let cny = 0
  let usd = 0
  let share = 0
  for (const b of nonAccountBreakdown.value) {
    cny += b.amount_cny
    usd += b.amount_usd
    share += b.share_percent
  }
  return { cny, usd, share }
})

const yieldSummary = computed(() => yieldOverview.value?.summary ?? null)
const dailyRows = computed(() => yieldOverview.value?.daily ?? [])
const visibleDailyRows = computed(() =>
  onlyActiveDays.value
    ? dailyRows.value.filter((d) => d.total_tokens > 0 || d.standard_cost_usd > 0 || d.cost_cny > 0)
    : dailyRows.value
)

const activeTargetOptions = computed(() =>
  scope.value === 'user' ? userOptions.value : apiKeyOptions.value
)

const isDark = computed(() => document.documentElement.classList.contains('dark'))

const chartData = computed<ChartData<'bar' | 'line'>>(() => {
  const rows = dailyRows.value
  const labels = rows.map((d) => (dateMode.value === 'custom' ? d.date.slice(5) : `${d.day}`))
  const datasets: ChartData<'bar' | 'line'>['datasets'] = []

  if (chartMode.value === 'dual' || chartMode.value === 'usd') {
    datasets.push({
      type: 'bar',
      label: t('admin.costYield.chart.seriesStandardUsd'),
      data: rows.map((d) => d.standard_cost_usd),
      backgroundColor: 'rgba(20, 184, 166, 0.78)',
      hoverBackgroundColor: 'rgba(13, 148, 136, 0.95)',
      borderRadius: 4,
      maxBarThickness: 22,
      yAxisID: 'yUsd',
      order: 2
    })
  }
  if (chartMode.value === 'dual' || chartMode.value === 'tokens') {
    datasets.push({
      type: chartMode.value === 'tokens' ? 'bar' : 'line',
      label: t('admin.costYield.chart.seriesTotalTokens'),
      data: rows.map((d) => d.total_tokens),
      borderColor: '#f59e0b',
      backgroundColor:
        chartMode.value === 'tokens' ? 'rgba(245, 158, 11, 0.78)' : 'rgba(245, 158, 11, 0.14)',
      borderWidth: 2,
      pointRadius: 2.5,
      pointHoverRadius: 5,
      tension: 0.25,
      fill: chartMode.value === 'dual',
      borderRadius: chartMode.value === 'tokens' ? 4 : undefined,
      maxBarThickness: chartMode.value === 'tokens' ? 22 : undefined,
      yAxisID: chartMode.value === 'dual' ? 'yTokens' : 'yTokensOnly',
      order: 1
    })
  }

  return { labels, datasets }
})

const chartOptions = computed<ChartOptions<'bar' | 'line'>>(() => {
  const dark = isDark.value
  const gridColor = dark ? 'rgba(148, 163, 184, 0.12)' : 'rgba(148, 163, 184, 0.18)'
  const tickColor = dark ? '#94a3b8' : '#64748b'

  const scales: ChartOptions<'bar' | 'line'>['scales'] = {
    x: {
      grid: { display: false },
      ticks: { color: tickColor, font: { size: 11 } }
    }
  }

  if (chartMode.value === 'dual' || chartMode.value === 'usd') {
    scales.yUsd = {
      type: 'linear',
      position: 'left',
      beginAtZero: true,
      grid: { color: gridColor },
      ticks: {
        color: tickColor,
        font: { size: 11 },
        callback: (val) => `$${Number(val).toLocaleString()}`
      }
    }
  }

  if (chartMode.value === 'dual') {
    scales.yTokens = {
      type: 'linear',
      position: 'right',
      beginAtZero: true,
      grid: { drawOnChartArea: false },
      ticks: {
        color: '#d97706',
        font: { size: 11 },
        callback: (val) => formatCompactTokens(Number(val))
      }
    }
  } else if (chartMode.value === 'tokens') {
    scales.yTokensOnly = {
      type: 'linear',
      position: 'left',
      beginAtZero: true,
      grid: { color: gridColor },
      ticks: {
        color: tickColor,
        font: { size: 11 },
        callback: (val) => formatCompactTokens(Number(val))
      }
    }
  }

  return {
    responsive: true,
    maintainAspectRatio: false,
    interaction: { mode: 'index', intersect: false },
    plugins: {
      legend: {
        display: true,
        position: 'top',
        align: 'end',
        labels: { color: tickColor, boxWidth: 10, boxHeight: 10, usePointStyle: true, font: { size: 11 } }
      },
      tooltip: {
        padding: 10,
        callbacks: {
          title: (items) => {
            const idx = items[0]?.dataIndex ?? 0
            const row = dailyRows.value[idx]
            return row ? `${row.date} (${weekdayLabel(row.weekday)})` : ''
          },
          label: (ctx) => {
            const val = Number(ctx.raw ?? 0)
            if (ctx.dataset.yAxisID === 'yUsd') {
              return ` ${ctx.dataset.label}: ${formatUSD(val)}`
            }
            return ` ${ctx.dataset.label}: ${formatNumber(val)} (${formatCompactTokens(val)})`
          },
          afterBody: (items) => {
            const idx = items[0]?.dataIndex ?? 0
            const row = dailyRows.value[idx]
            if (!row) return []
            const lines: string[] = [
              `${t('admin.costYield.chart.tooltipRequests')}: ${formatNumber(row.requests)}`,
              `${t('admin.costYield.chart.tooltipInput')}: ${formatCompactTokens(row.input_tokens)} · ${t('admin.costYield.chart.tooltipOutput')}: ${formatCompactTokens(row.output_tokens)} · ${t('admin.costYield.chart.tooltipCacheRead')}: ${formatCompactTokens(row.cache_read_tokens)}`
            ]
            if (row.cost_cny > 0) {
              lines.push(
                `${t('admin.costYield.chart.tooltipDayCost')}: ${formatCNY(row.cost_cny)} (${formatUSD(row.cost_usd)})`
              )
            }
            return lines
          }
        }
      }
    },
    scales
  }
})

async function loadTargets(type: 'user' | 'api_key', query = '') {
  targetsLoading.value = true
  try {
    const list = await costYieldAPI.searchTargets({ type, q: query, limit: 80 })
    if (type === 'user') {
      userOptions.value = list
    } else {
      apiKeyOptions.value = list
    }
  } catch (err) {
    console.error('Failed to search targets:', err)
  } finally {
    targetsLoading.value = false
  }
}

function buildDateParams() {
  if (dateMode.value === 'custom' && customStart.value && customEnd.value) {
    return { start_date: customStart.value, end_date: customEnd.value }
  }
  return { month: month.value }
}

async function loadCostOverview() {
  loading.value = true
  loadError.value = ''
  try {
    const data = await costYieldAPI.getOverview({ ...buildDateParams(), scope: 'all' })
    costOverview.value = data
    if (scope.value === 'all') {
      yieldOverview.value = data
    }
  } catch (err: any) {
    loadError.value = err?.message || t('common.unknownError')
  } finally {
    loading.value = false
  }
}

async function loadYieldOverview() {
  if (scope.value !== 'all' && !selectedTarget.value) {
    return
  }
  loading.value = true
  loadError.value = ''
  try {
    const data = await costYieldAPI.getOverview({
      ...buildDateParams(),
      scope: scope.value,
      target_id: scope.value === 'all' ? undefined : selectedTarget.value?.id
    })
    yieldOverview.value = data
    if (scope.value === 'all') {
      costOverview.value = data
    }
  } catch (err: any) {
    loadError.value = err?.message || t('common.unknownError')
  } finally {
    loading.value = false
  }
}

function switchDateMode(nextMode: 'month' | 'custom') {
  if (dateMode.value === nextMode) return
  dateMode.value = nextMode
  if (nextMode === 'custom') {
    const [y, m] = month.value.split('-').map(Number)
    const lastDay = new Date(y, m || 1, 0).getDate()
    customStart.value = `${month.value}-01`
    customEnd.value = `${month.value}-${String(lastDay).padStart(2, '0')}`
  }
  reloadActiveView()
}

async function reloadActiveView() {
  if (scope.value === 'all') {
    await loadCostOverview()
    return
  }
  await Promise.all([loadCostOverview(), loadYieldOverview()])
}

async function switchMainTab(nextTab: MainTab) {
  if (activeTab.value === nextTab) return
  activeTab.value = nextTab
  targetDropdownOpen.value = false
  if (nextTab === 'yield' && !yieldOverview.value) {
    await loadYieldOverview()
  }
  if (nextTab === 'cost' && !costOverview.value) {
    await loadCostOverview()
  }
}

async function switchScope(nextScope: CostYieldScope) {
  if (scope.value === nextScope) return
  scope.value = nextScope
  targetDropdownOpen.value = false
  targetSearchQuery.value = ''

  if (nextScope === 'all') {
    selectedTarget.value = null
    await loadYieldOverview()
    return
  }

  selectedTarget.value = null
  const existingList = nextScope === 'user' ? userOptions.value : apiKeyOptions.value
  if (existingList.length === 0) {
    await loadTargets(nextScope, '')
  }
  const list = nextScope === 'user' ? userOptions.value : apiKeyOptions.value
  if (list.length > 0) {
    selectedTarget.value = list[0]
    await loadYieldOverview()
  }
}

async function toggleTargetDropdown() {
  targetDropdownOpen.value = !targetDropdownOpen.value
  if (targetDropdownOpen.value) {
    if (scope.value === 'user' || scope.value === 'api_key') {
      await loadTargets(scope.value, targetSearchQuery.value)
    }
    await nextTick()
    targetSearchInputRef.value?.focus()
  }
}

function onTargetSearchInput() {
  if (targetSearchTimer) clearTimeout(targetSearchTimer)
  targetSearchTimer = setTimeout(() => {
    if (scope.value === 'user' || scope.value === 'api_key') {
      loadTargets(scope.value, targetSearchQuery.value)
    }
  }, 200)
}

async function selectTarget(item: CostYieldTarget) {
  selectedTarget.value = item
  targetDropdownOpen.value = false
  await loadYieldOverview()
}

function shiftMonth(delta: number) {
  const [y, m] = month.value.split('-').map(Number)
  const dt = new Date(y, (m || 1) - 1 + delta, 1)
  month.value = `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}`
  reloadActiveView()
}

function jumpToCurrentMonth() {
  month.value = currentYearMonth()
  reloadActiveView()
}

function openFxModal() {
  fxError.value = ''
  fxDraftRate.value = defaultRate.value
  fxModalOpen.value = true
}

async function handleSaveFx() {
  fxError.value = ''
  if (!fxDraftRate.value || fxDraftRate.value < 0.01 || fxDraftRate.value > 1000) {
    fxError.value = t('admin.costYield.fx.invalidRate')
    return
  }
  fxSaving.value = true
  try {
    await costYieldAPI.updateSettings({ default_usd_to_cny: fxDraftRate.value })
    fxModalOpen.value = false
    appStore.showSuccess(t('admin.costYield.fx.saved'))
    overviewRefreshNonce.value++
    await reloadActiveView()
  } catch (err: any) {
    fxError.value = err?.message || t('common.unknownError')
  } finally {
    fxSaving.value = false
  }
}

function openCreateEntryModal() {
  editingEntry.value = null
  entrySaveError.value = ''
  entryModalOpen.value = true
}

function openEditEntryModal(entry: CostLedgerEntry) {
  editingEntry.value = entry
  entrySaveError.value = ''
  entryModalOpen.value = true
}

async function handleSaveEntry(payload: SaveCostLedgerEntryPayload, entryId: number | null) {
  entrySaving.value = true
  entrySaveError.value = ''
  try {
    if (entryId !== null) {
      await costYieldAPI.updateEntry(entryId, payload)
      appStore.showSuccess(t('admin.costYield.modal.savedUpdate'))
    } else {
      await costYieldAPI.createEntry(payload)
      appStore.showSuccess(t('admin.costYield.modal.savedCreate'))
    }
    entryModalOpen.value = false
    overviewRefreshNonce.value++
    await reloadActiveView()
  } catch (err: any) {
    entrySaveError.value = err?.message || t('common.unknownError')
  } finally {
    entrySaving.value = false
  }
}

function confirmDeleteEntry(entry: CostLedgerEntry) {
  deletingEntry.value = entry
}

async function handleConfirmDelete() {
  if (!deletingEntry.value) return
  deleting.value = true
  try {
    await costYieldAPI.deleteEntry(deletingEntry.value.id)
    deletingEntry.value = null
    appStore.showSuccess(t('admin.costYield.ledger.deleted'))
    overviewRefreshNonce.value++
    await reloadActiveView()
  } catch (err: any) {
    appStore.showError(err?.message || t('common.unknownError'))
  } finally {
    deleting.value = false
  }
}

function exportDailyCSV() {
  const headers = [
    'Date',
    'Requests',
    'InputTokens',
    'OutputTokens',
    'CacheCreationTokens',
    'CacheReadTokens',
    'TotalTokens',
    'CacheHitRate(%)',
    'StandardCostUSD',
    'RecordedCostCNY',
    'RecordedCostUSD'
  ]
  const lines = [headers.join(',')]
  for (const r of visibleDailyRows.value) {
    lines.push(
      [
        r.date,
        r.requests,
        r.input_tokens,
        r.output_tokens,
        r.cache_creation_tokens,
        r.cache_read_tokens,
        r.total_tokens,
        r.cache_hit_rate.toFixed(2),
        r.standard_cost_usd.toFixed(6),
        r.cost_cny.toFixed(4),
        r.cost_usd.toFixed(4)
      ].join(',')
    )
  }
  const blob = new Blob(['\ufeff' + lines.join('\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  const suffix =
    scope.value === 'all'
      ? 'all'
      : `${scope.value}-${selectedTarget.value?.id ?? 'unknown'}`
  link.href = url
  link.download = `cost-yield-${month.value}-${suffix}.csv`
  link.click()
  URL.revokeObjectURL(url)
  appStore.showSuccess(t('admin.costYield.dailyTable.exported'))
}

function categoryBarColor(cat: CostCategory): string {
  switch (cat) {
    case 'account':
      return 'bg-emerald-500'
    case 'proxy_ip':
      return 'bg-sky-500'
    case 'server':
      return 'bg-violet-500'
    case 'channel':
      return 'bg-amber-500'
    default:
      return 'bg-gray-400'
  }
}

function categoryBadgeClass(cat: CostCategory): string {
  switch (cat) {
    case 'account':
      return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'proxy_ip':
      return 'bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
    case 'server':
      return 'bg-violet-50 text-violet-700 dark:bg-violet-900/30 dark:text-violet-300'
    case 'channel':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    default:
      return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
  }
}

function scopeBadgeClass(scopeType: CostLedgerScopeType): string {
  switch (scopeType) {
    case 'user':
    case 'account':
      return 'bg-indigo-50 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300'
    case 'api_key':
      return 'bg-cyan-50 text-cyan-700 dark:bg-cyan-900/30 dark:text-cyan-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}

function formatScopeBadge(scopeType: CostLedgerScopeType, scopeName?: string): string {
  if (scopeType === 'user') {
    return `${t('admin.costYield.scope.userBadge')}: ${scopeName || ''}`
  }
  if (scopeType === 'account') {
    return `${t('admin.costYield.scope.accountBadge')}: ${scopeName || ''}`
  }
  if (scopeType === 'api_key') {
    return `${t('admin.costYield.scope.apiKeyBadge')}: ${scopeName || ''}`
  }
  return t('admin.costYield.scope.globalBadge')
}

function weekdayLabel(w: number): string {
  const keys = [
    'admin.costYield.dailyTable.weekday0',
    'admin.costYield.dailyTable.weekday1',
    'admin.costYield.dailyTable.weekday2',
    'admin.costYield.dailyTable.weekday3',
    'admin.costYield.dailyTable.weekday4',
    'admin.costYield.dailyTable.weekday5',
    'admin.costYield.dailyTable.weekday6'
  ] as const
  return keys[w] ? t(keys[w]) : ''
}

function formatNumber(v: number): string {
  return Number(v || 0).toLocaleString('en-US')
}

function formatCompactTokens(v: number): string {
  const n = Number(v || 0)
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return `${Math.round(n)}`
}

function formatCNY(v: number): string {
  return `¥${Number(v || 0).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

function formatUSD(v: number): string {
  return `$${Number(v || 0).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

function handleDocumentClick(ev: MouseEvent) {
  if (!targetDropdownOpen.value) return
  if (targetDropdownRef.value && !targetDropdownRef.value.contains(ev.target as Node)) {
    targetDropdownOpen.value = false
  }
}

onMounted(async () => {
  document.addEventListener('click', handleDocumentClick)
  await Promise.all([loadCostOverview(), loadTargets('user', ''), loadTargets('api_key', '')])
})

onUnmounted(() => {
  document.removeEventListener('click', handleDocumentClick)
  if (targetSearchTimer) clearTimeout(targetSearchTimer)
})
</script>
