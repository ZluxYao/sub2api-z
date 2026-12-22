<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accountMonitor.settingsModal.title')"
    width="extra-wide"
    @close="handleClose"
  >
    <div class="space-y-4">
      <!-- Tabs -->
      <div class="inline-flex flex-wrap rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
        <button
          v-for="tab in tabs"
          :key="tab.value"
          type="button"
          :class="[
            'rounded-lg px-3.5 py-1.5 text-xs font-medium transition',
            activeTab === tab.value
              ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
              : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
          ]"
          @click="activeTab = tab.value"
        >
          {{ tab.label }}
        </button>
      </div>

      <div
        v-if="errorMsg"
        class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300"
      >
        {{ errorMsg }}
      </div>

      <!-- Tab 1: Dispatch & 3-Rule Groups -->
      <div v-if="activeTab === 'dispatch'" class="space-y-4">
        <!-- 3-Rule Clarity Card -->
        <div class="rounded-xl border border-primary-200/80 bg-primary-50/60 p-3.5 text-xs dark:border-primary-800/50 dark:bg-primary-950/20">
          <div class="font-semibold text-primary-900 dark:text-primary-200">
            {{ t('admin.accountMonitor.rulesCard.title') }}
          </div>
          <ul class="mt-2 space-y-1 text-primary-800/90 dark:text-primary-300/90">
            <li>• {{ t('admin.accountMonitor.rulesCard.ruleNormal') }}</li>
            <li>• {{ t('admin.accountMonitor.rulesCard.ruleMild') }}</li>
            <li>• {{ t('admin.accountMonitor.rulesCard.ruleDegraded') }}</li>
            <li class="pt-1 font-medium text-primary-700 dark:text-primary-200">
              • {{ t('admin.accountMonitor.rulesCard.ruleSafety') }}
            </li>
          </ul>
        </div>

        <!-- Mode Selector -->
        <div>
          <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.dispatchMode') }}</label>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <button
              v-for="mode in dispatchModeOptions"
              :key="mode.value"
              type="button"
              :class="[
                'rounded-xl border px-3 py-2.5 text-left text-xs font-medium transition',
                cfgDraft.dispatch_mode === mode.value
                  ? 'border-primary-500 bg-primary-50 text-primary-800 ring-1 ring-primary-500 dark:bg-primary-900/30 dark:text-primary-200'
                  : 'border-gray-200 bg-white text-gray-700 hover:bg-gray-50 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-300'
              ]"
              @click="cfgDraft.dispatch_mode = mode.value"
            >
              {{ mode.label }}
            </button>
          </div>
        </div>

        <!-- Global 2 Group Slots -->
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.mildGroup') }}</label>
            <select v-model="cfgDraft.mild_degraded_group_id" class="input text-xs">
              <option :value="null">{{ t('admin.accountMonitor.labels.notConfigured') }}</option>
              <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }} (#{{ g.id }})</option>
            </select>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.degradedGroup') }}</label>
            <select v-model="cfgDraft.degraded_group_id" class="input text-xs">
              <option :value="null">{{ t('admin.accountMonitor.labels.notConfigured') }}</option>
              <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }} (#{{ g.id }})</option>
            </select>
          </div>
        </div>

        <!-- Thresholds -->
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.degradeRounds') }}</label>
            <input v-model.number="cfgDraft.degrade_rounds" type="number" min="1" max="20" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.recoverRounds') }}</label>
            <input v-model.number="cfgDraft.recover_rounds" type="number" min="1" max="20" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.mildReviewInterval') }}</label>
            <input v-model.number="cfgDraft.mild_review_interval_minutes" type="number" min="1" max="1440" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.degradedCooldown') }}</label>
            <input v-model.number="cfgDraft.degraded_cooldown_hours" type="number" min="1" max="720" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.upgradeDays') }}</label>
            <input v-model.number="cfgDraft.upgrade_days" type="number" min="1" max="3650" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.expiryDays') }}</label>
            <input v-model.number="cfgDraft.expiry_days" type="number" min="1" max="3650" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.minNormalReserve') }}</label>
            <input v-model.number="cfgDraft.min_normal_reserve" type="number" min="0" max="10000" class="input text-xs" />
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.maxConcurrent') }}</label>
            <input v-model.number="cfgDraft.max_concurrent_probes" type="number" min="1" max="10" class="input text-xs" />
          </div>
        </div>

        <!-- 503 Observation & Stop Codes -->
        <div class="rounded-xl border border-gray-200 p-3.5 space-y-3 dark:border-dark-700">
          <div class="flex flex-wrap items-center gap-4">
            <label class="flex items-center gap-2 text-xs font-medium text-gray-700 dark:text-gray-200">
              <input v-model="cfgDraft.obs_503_enabled" type="checkbox" class="rounded" />
              {{ t('admin.accountMonitor.settingsModal.fields.obs503Enabled') }}
            </label>
            <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
              <input v-model="cfgDraft.obs_503_count_retry" type="checkbox" class="rounded" />
              {{ t('admin.accountMonitor.settingsModal.fields.obs503CountRetry') }}
            </label>
          </div>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.obs503Window') }}</label>
              <input v-model.number="cfgDraft.obs_503_window_minutes" type="number" min="1" max="1440" class="input text-xs" />
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.obs503Threshold') }}</label>
              <input v-model.number="cfgDraft.obs_503_threshold" type="number" min="1" max="1000" class="input text-xs" />
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.stopCodes') }}</label>
              <input v-model.trim="stopCodesText" type="text" class="input text-xs" placeholder="401,403" />
            </div>
          </div>
        </div>
      </div>

      <!-- Tab 2: Question Bank -->
      <div v-else-if="activeTab === 'questions'" class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-primary h-8 px-3 text-xs" @click="openNewQuestion">
              + {{ t('admin.accountMonitor.actions.addQuestion') }}
            </button>
            <button type="button" class="btn btn-secondary h-8 px-3 text-xs" @click="exportQuestions">
              {{ t('admin.accountMonitor.actions.exportJson') }}
            </button>
            <button type="button" class="btn btn-secondary h-8 px-3 text-xs" @click="showImportBox = !showImportBox">
              {{ t('admin.accountMonitor.actions.importJson') }}
            </button>
          </div>
        </div>

        <!-- JSON Import Panel -->
        <div v-if="showImportBox" class="rounded-xl border border-gray-200 bg-gray-50 p-3 space-y-2 dark:border-dark-700 dark:bg-dark-800">
          <div class="text-xs font-semibold text-gray-800 dark:text-gray-200">
            {{ t('admin.accountMonitor.settingsModal.importTitle') }}
          </div>
          <textarea
            v-model="importJsonText"
            rows="4"
            class="input font-mono text-xs"
            :placeholder="t('admin.accountMonitor.settingsModal.importPlaceholder')"
          />
          <div class="flex flex-wrap items-center justify-between gap-2">
            <label class="flex items-center gap-2 text-xs text-gray-600 dark:text-gray-300">
              <input v-model="importReplaceAll" type="checkbox" class="rounded" />
              {{ t('admin.accountMonitor.settingsModal.importReplace') }}
            </label>
            <div class="flex gap-2">
              <button type="button" class="btn btn-secondary h-7 px-3 text-xs" @click="showImportBox = false">
                {{ t('admin.accountMonitor.actions.cancel') }}
              </button>
              <button type="button" class="btn btn-primary h-7 px-3 text-xs" :disabled="saving" @click="submitImportQuestions">
                {{ t('admin.accountMonitor.settingsModal.importConfirm') }}
              </button>
            </div>
          </div>
        </div>

        <!-- Question Editor Form -->
        <div v-if="editingQuestion" class="rounded-xl border border-primary-300 bg-white p-3.5 space-y-3 dark:border-primary-800 dark:bg-dark-800">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.questionForm.name') }}</label>
              <input v-model.trim="qForm.name" type="text" class="input text-xs" />
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.questionForm.matchMode') }}</label>
              <select v-model="qForm.match_mode" class="input text-xs">
                <option value="contains">{{ t('admin.accountMonitor.matchModes.contains') }}</option>
                <option value="number">{{ t('admin.accountMonitor.matchModes.number') }}</option>
                <option value="exact">{{ t('admin.accountMonitor.matchModes.exact') }}</option>
                <option value="regex">{{ t('admin.accountMonitor.matchModes.regex') }}</option>
              </select>
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.questionForm.role') }}</label>
              <select v-model="qForm.role" class="input text-xs">
                <option value="judge">{{ t('admin.accountMonitor.roles.judge') }}</option>
                <option value="observe">{{ t('admin.accountMonitor.roles.observe') }}</option>
              </select>
            </div>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.questionForm.prompt') }}</label>
            <textarea v-model="qForm.prompt" rows="3" class="input text-xs" />
          </div>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.questionForm.expectedAnswer') }}</label>
              <input v-model="qForm.expected_answer" type="text" class="input text-xs" />
            </div>
            <div class="flex items-end pb-1.5">
              <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-200">
                <input v-model="qForm.enabled" type="checkbox" class="rounded" />
                {{ t('admin.accountMonitor.settingsModal.questionForm.enabled') }}
              </label>
            </div>
          </div>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary h-8 px-3 text-xs" @click="editingQuestion = false">
              {{ t('admin.accountMonitor.actions.cancel') }}
            </button>
            <button type="button" class="btn btn-primary h-8 px-3 text-xs" :disabled="saving" @click="saveQuestionForm">
              {{ t('admin.accountMonitor.actions.saveAndFinish') }}
            </button>
          </div>
        </div>

        <!-- Questions List (Draggable + Up/Down Keyboard Support) -->
        <div class="space-y-2">
          <div
            v-for="(q, idx) in localQuestions"
            :key="q.id"
            draggable="true"
            class="flex flex-wrap items-start justify-between gap-3 rounded-xl border border-gray-200 bg-white p-3 transition dark:border-dark-700 dark:bg-dark-800/70"
            @dragstart="dragIdx = idx"
            @dragover.prevent
            @drop="onDropQuestion(idx)"
          >
            <div class="min-w-0 flex-1 space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="cursor-grab text-gray-400 select-none">⋮⋮</span>
                <span class="font-semibold text-sm text-gray-900 dark:text-white">{{ q.name }}</span>
                <span
                  :class="[
                    'rounded-full px-2 py-0.5 text-[11px] font-medium',
                    q.role === 'judge'
                      ? 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
                      : 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                  ]"
                >
                  {{ t(`admin.accountMonitor.roles.${q.role}`) }}
                </span>
                <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ t(`admin.accountMonitor.matchModes.${q.match_mode}`) }}: {{ q.expected_answer }}
                </span>
                <span v-if="!q.enabled" class="rounded bg-gray-200 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-600 dark:text-gray-300">
                  OFF
                </span>
              </div>
              <p class="line-clamp-2 text-xs text-gray-500 dark:text-gray-400">{{ q.prompt }}</p>
              <div v-if="q.used_by_policies?.length" class="text-[11px] text-primary-600 dark:text-primary-400">
                {{ t('admin.accountMonitor.labels.usedBy', { names: q.used_by_policies.join('、') }) }}
              </div>
            </div>
            <div class="flex items-center gap-1.5">
              <button type="button" class="btn btn-secondary h-7 px-2 text-xs" :disabled="idx === 0" @click="moveQuestion(idx, -1)">↑</button>
              <button type="button" class="btn btn-secondary h-7 px-2 text-xs" :disabled="idx === localQuestions.length - 1" @click="moveQuestion(idx, 1)">↓</button>
              <button type="button" class="btn btn-secondary h-7 px-2.5 text-xs" @click="openEditQuestion(q)">
                {{ t('common.edit') }}
              </button>
              <button type="button" class="btn btn-danger h-7 px-2.5 text-xs" @click="requestDeleteQuestion(q.id, false)">
                {{ t('common.delete') }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- Tab 3: Policies & Status Slots -->
      <div v-else-if="activeTab === 'policies'" class="space-y-4">
        <!-- Global & Status Policy Slots -->
        <div class="rounded-xl border border-gray-200 p-3.5 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4 dark:border-dark-700">
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.defaultPolicy') }}</label>
            <select v-model="cfgDraft.default_policy_id" class="input text-xs">
              <option :value="null">—</option>
              <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.normalPolicy') }}</label>
            <select v-model="cfgDraft.status_policy_normal_id" class="input text-xs">
              <option :value="null">—</option>
              <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.mildPolicy') }}</label>
            <select v-model="cfgDraft.status_policy_mild_id" class="input text-xs">
              <option :value="null">—</option>
              <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.fields.degradedPolicy') }}</label>
            <select v-model="cfgDraft.status_policy_degraded_id" class="input text-xs">
              <option :value="null">—</option>
              <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
        </div>

        <div class="flex justify-between items-center">
          <button type="button" class="btn btn-primary h-8 px-3 text-xs" @click="openNewPolicy">
            + {{ t('admin.accountMonitor.actions.addPolicy') }}
          </button>
        </div>

        <!-- Policy Editor Form -->
        <div v-if="editingPolicy" class="rounded-xl border border-primary-300 bg-white p-3.5 space-y-3 dark:border-primary-800 dark:bg-dark-800">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-4">
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.name') }}</label>
              <input v-model.trim="pForm.name" type="text" class="input text-xs" />
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.model') }}</label>
              <input v-model.trim="pForm.model" type="text" class="input text-xs" placeholder="gpt-5.4" />
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.reasoningEffort') }}</label>
              <select v-model="pForm.reasoning_effort" class="input text-xs">
                <option value="">default</option>
                <option value="low">low</option>
                <option value="medium">medium</option>
                <option value="high">high</option>
                <option value="xhigh">xhigh</option>
              </select>
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.timeoutSeconds') }}</label>
              <input v-model.number="pForm.timeout_seconds" type="number" min="5" max="600" class="input text-xs" />
            </div>
          </div>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <label class="flex items-center gap-2 text-xs text-gray-700 dark:text-gray-200">
              <input v-model="pForm.schedule_enabled" type="checkbox" class="rounded" />
              {{ t('admin.accountMonitor.settingsModal.policyForm.scheduleEnabled') }}
            </label>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.intervalMinutes') }}</label>
              <input v-model.number="pForm.interval_minutes" type="number" min="1" max="10080" class="input text-xs" />
            </div>
            <div>
              <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.jitterPercent') }}</label>
              <input v-model.number="pForm.jitter_percent" type="number" min="0" max="50" class="input text-xs" />
            </div>
          </div>
          <div>
            <label class="input-label text-xs">{{ t('admin.accountMonitor.settingsModal.policyForm.questions') }}</label>
            <div class="flex flex-wrap gap-2">
              <label
                v-for="q in localQuestions"
                :key="q.id"
                class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200 px-2.5 py-1 text-xs dark:border-dark-700"
              >
                <input
                  type="checkbox"
                  :checked="pForm.question_ids.includes(q.id)"
                  @change="togglePolicyQuestion(q.id)"
                />
                <span>{{ q.name }}</span>
              </label>
            </div>
          </div>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary h-8 px-3 text-xs" @click="editingPolicy = false">
              {{ t('admin.accountMonitor.actions.cancel') }}
            </button>
            <button type="button" class="btn btn-primary h-8 px-3 text-xs" :disabled="saving" @click="savePolicyForm">
              {{ t('admin.accountMonitor.actions.saveAndFinish') }}
            </button>
          </div>
        </div>

        <!-- Policies List -->
        <div class="space-y-2">
          <div
            v-for="p in policies"
            :key="p.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-800/70"
          >
            <div class="space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="font-semibold text-sm text-gray-900 dark:text-white">{{ p.name }}</span>
                <span class="rounded bg-blue-50 px-1.5 py-0.5 font-mono text-[11px] text-blue-700 dark:bg-blue-900/30 dark:text-blue-300">
                  {{ p.model }}
                </span>
                <span
                  :class="[
                    'rounded-full px-2 py-0.5 text-[11px]',
                    p.schedule_enabled
                      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                      : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
                  ]"
                >
                  {{ p.schedule_enabled ? `${p.interval_minutes}m (±${p.jitter_percent}%)` : 'Manual' }}
                </span>
              </div>
              <div class="text-xs text-gray-500 dark:text-gray-400">
                {{ p.question_ids.length }} questions
                <span v-if="p.used_by_slots?.length"> · {{ p.used_by_slots.join(' / ') }}</span>
                <span v-if="p.used_by_accounts"> · {{ p.used_by_accounts }} accounts</span>
              </div>
            </div>
            <div class="flex gap-1.5">
              <button type="button" class="btn btn-secondary h-7 px-2.5 text-xs" @click="openEditPolicy(p)">
                {{ t('common.edit') }}
              </button>
              <button type="button" class="btn btn-danger h-7 px-2.5 text-xs" @click="requestDeletePolicy(p.id, false)">
                {{ t('common.delete') }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- Tab 4: Dispatch Logs -->
      <div v-else class="space-y-2">
        <div v-if="dispatchLogs.length === 0" class="py-10 text-center text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accountMonitor.settingsModal.noLogs') }}
        </div>
        <div v-else class="max-h-96 space-y-2 overflow-y-auto pr-1">
          <div
            v-for="log in dispatchLogs"
            :key="log.id"
            class="rounded-xl border border-gray-200 bg-white p-3 text-xs dark:border-dark-700 dark:bg-dark-800/70"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="font-semibold text-gray-900 dark:text-white">
                  {{ log.account_name || `#${log.account_id}` }}
                </span>
                <span
                  :class="[
                    'rounded-full px-2 py-0.5 text-[10px] font-semibold',
                    log.dry_run
                      ? 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                      : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                  ]"
                >
                  {{ log.dry_run ? 'SHADOW' : 'APPLIED' }} · {{ log.action }}
                </span>
                <span v-if="log.from_status || log.to_status" class="text-gray-500 dark:text-gray-400">
                  {{ log.from_status }} → {{ log.to_status }}
                </span>
              </div>
              <span class="text-[11px] text-gray-400">{{ formatDateTime(log.created_at) }}</span>
            </div>
            <div v-if="log.reason" class="mt-1 text-gray-600 dark:text-gray-300">{{ log.reason }}</div>
            <div v-if="log.from_group_ids?.length || log.to_group_ids?.length" class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
              Groups: [{{ formatGroupNames(log.from_group_ids) }}] → [{{ formatGroupNames(log.to_group_ids) }}]
            </div>
          </div>
        </div>
      </div>

      <!-- Delete Conflict Inline Confirmation -->
      <div
        v-if="deleteConflict"
        class="rounded-xl border border-rose-300 bg-rose-50 p-3.5 text-xs dark:border-rose-800 dark:bg-rose-950/30"
      >
        <div class="font-semibold text-rose-800 dark:text-rose-200">
          {{ t('admin.accountMonitor.settingsModal.deleteConflictTitle') }}
        </div>
        <p class="mt-1 text-rose-700 dark:text-rose-300">
          {{ t('admin.accountMonitor.settingsModal.deleteConflictHint', { names: deleteConflict.boundNames.join('、') }) }}
        </p>
        <div class="mt-2.5 flex justify-end gap-2">
          <button type="button" class="btn btn-secondary h-7 px-3 text-xs" @click="deleteConflict = null">
            {{ t('admin.accountMonitor.actions.cancel') }}
          </button>
          <button type="button" class="btn btn-danger h-7 px-3 text-xs" :disabled="saving" @click="confirmForceDelete">
            {{ t('admin.accountMonitor.actions.unbindAndDelete') }}
          </button>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="handleClose">
          {{ t('admin.accountMonitor.actions.cancel') }}
        </button>
        <button
          v-if="activeTab === 'dispatch' || activeTab === 'policies'"
          type="button"
          class="btn btn-primary"
          :disabled="saving"
          @click="saveGlobalConfig"
        >
          {{ t('admin.accountMonitor.actions.saveAndFinish') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores'
import {
  accountMonitorAPI,
  type AccountMonitorConfig,
  type AccountMonitorDispatchLog,
  type AccountMonitorPolicy,
  type AccountMonitorQuestion,
  type MonitorGroupOption
} from '@/api/admin/accountMonitor'

const props = defineProps<{
  show: boolean
  config: AccountMonitorConfig
  questions: AccountMonitorQuestion[]
  policies: AccountMonitorPolicy[]
  groups: MonitorGroupOption[]
  dispatchLogs: AccountMonitorDispatchLog[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated'): void
}>()

const { t } = useI18n()
const appStore = useAppStore()

const activeTab = ref<'dispatch' | 'questions' | 'policies' | 'logs'>('dispatch')
const saving = ref(false)
const errorMsg = ref('')

const cfgDraft = reactive<AccountMonitorConfig>({ ...props.config })
const stopCodesText = ref('')
const localQuestions = ref<AccountMonitorQuestion[]>([])
const dragIdx = ref<number | null>(null)

const editingQuestion = ref(false)
const qForm = reactive({
  id: 0,
  name: '',
  prompt: '',
  expected_answer: '',
  match_mode: 'contains' as AccountMonitorQuestion['match_mode'],
  role: 'judge' as AccountMonitorQuestion['role'],
  enabled: true,
  sort_order: 0
})

const showImportBox = ref(false)
const importJsonText = ref('')
const importReplaceAll = ref(false)

const editingPolicy = ref(false)
const pForm = reactive({
  id: 0,
  name: '',
  model: 'gpt-5.4',
  reasoning_effort: '',
  timeout_seconds: 60,
  schedule_enabled: false,
  interval_minutes: 60,
  jitter_percent: 15,
  question_ids: [] as number[],
  is_default: false
})

const deleteConflict = ref<{ kind: 'question' | 'policy'; id: number; boundNames: string[] } | null>(null)

const tabs = computed(() => [
  { value: 'dispatch' as const, label: t('admin.accountMonitor.settingsModal.tabs.dispatch') },
  { value: 'questions' as const, label: t('admin.accountMonitor.settingsModal.tabs.questions') },
  { value: 'policies' as const, label: t('admin.accountMonitor.settingsModal.tabs.policies') },
  { value: 'logs' as const, label: t('admin.accountMonitor.settingsModal.tabs.logs') }
])

const dispatchModeOptions = computed(() => [
  { value: 'off' as const, label: t('admin.accountMonitor.dispatchModes.off') },
  { value: 'shadow' as const, label: t('admin.accountMonitor.dispatchModes.shadow') },
  { value: 'active' as const, label: t('admin.accountMonitor.dispatchModes.active') }
])

function syncFromProps() {
  Object.assign(cfgDraft, { ...props.config })
  stopCodesText.value = (props.config.stop_codes || []).join(',')
  localQuestions.value = props.questions.map((q) => ({ ...q }))
  errorMsg.value = ''
  deleteConflict.value = null
}

watch(
  () => [props.show, props.config, props.questions] as const,
  ([visible]) => {
    if (visible) syncFromProps()
  },
  { immediate: true }
)

function handleClose() {
  editingQuestion.value = false
  editingPolicy.value = false
  showImportBox.value = false
  deleteConflict.value = null
  errorMsg.value = ''
  emit('close')
}

async function saveGlobalConfig() {
  saving.value = true
  errorMsg.value = ''
  try {
    const parsedCodes = stopCodesText.value
      .split(/[,，\s]+/)
      .map((s) => Number(s.trim()))
      .filter((n) => Number.isInteger(n) && n >= 400 && n <= 599)
    await accountMonitorAPI.saveConfig({
      ...cfgDraft,
      stop_codes: parsedCodes
    })
    appStore.showSuccess(t('admin.accountMonitor.messages.saved'))
    emit('updated')
    emit('close')
  } catch (err: any) {
    errorMsg.value = err?.message || 'Save failed'
  } finally {
    saving.value = false
  }
}

function openNewQuestion() {
  Object.assign(qForm, {
    id: 0,
    name: '',
    prompt: '',
    expected_answer: '',
    match_mode: 'contains',
    role: 'judge',
    enabled: true,
    sort_order: localQuestions.value.length + 1
  })
  editingQuestion.value = true
}

function openEditQuestion(q: AccountMonitorQuestion) {
  Object.assign(qForm, { ...q })
  editingQuestion.value = true
}

async function saveQuestionForm() {
  saving.value = true
  errorMsg.value = ''
  try {
    if (qForm.id > 0) {
      await accountMonitorAPI.updateQuestion(qForm.id, { ...qForm })
    } else {
      await accountMonitorAPI.createQuestion({ ...qForm })
    }
    editingQuestion.value = false
    appStore.showSuccess(t('admin.accountMonitor.messages.saved'))
    emit('updated')
  } catch (err: any) {
    errorMsg.value = err?.message || 'Save question failed'
  } finally {
    saving.value = false
  }
}

async function requestDeleteQuestion(id: number, force: boolean) {
  saving.value = true
  errorMsg.value = ''
  try {
    await accountMonitorAPI.deleteQuestion(id, force)
    deleteConflict.value = null
    appStore.showSuccess(t('admin.accountMonitor.messages.deleted'))
    emit('updated')
  } catch (err: any) {
    const bound = err?.response?.data?.bound_names
    if (Array.isArray(bound) && bound.length > 0) {
      deleteConflict.value = { kind: 'question', id, boundNames: bound }
    } else {
      errorMsg.value = err?.message || 'Delete failed'
    }
  } finally {
    saving.value = false
  }
}

async function moveQuestion(idx: number, delta: number) {
  const target = idx + delta
  if (target < 0 || target >= localQuestions.value.length) return
  const arr = [...localQuestions.value]
  const [moved] = arr.splice(idx, 1)
  arr.splice(target, 0, moved)
  localQuestions.value = arr
  await accountMonitorAPI.reorderQuestions(arr.map((q) => q.id))
  emit('updated')
}

async function onDropQuestion(targetIdx: number) {
  if (dragIdx.value === null || dragIdx.value === targetIdx) return
  const arr = [...localQuestions.value]
  const [moved] = arr.splice(dragIdx.value, 1)
  arr.splice(targetIdx, 0, moved)
  dragIdx.value = null
  localQuestions.value = arr
  await accountMonitorAPI.reorderQuestions(arr.map((q) => q.id))
  emit('updated')
}

async function exportQuestions() {
  const payload = localQuestions.value.map((q) => ({
    name: q.name,
    prompt: q.prompt,
    expected_answer: q.expected_answer,
    match_mode: q.match_mode,
    role: q.role,
    enabled: q.enabled,
    sort_order: q.sort_order
  }))
  const text = JSON.stringify(payload, null, 2)
  try {
    await navigator.clipboard.writeText(text)
    appStore.showSuccess(t('admin.accountMonitor.messages.exported'))
  } catch {
    importJsonText.value = text
    showImportBox.value = true
  }
}

async function submitImportQuestions() {
  saving.value = true
  errorMsg.value = ''
  try {
    const parsed = JSON.parse(importJsonText.value)
    if (!Array.isArray(parsed)) {
      errorMsg.value = 'JSON must be an array of questions'
      return
    }
    const res = await accountMonitorAPI.importQuestions(parsed, importReplaceAll.value)
    showImportBox.value = false
    importJsonText.value = ''
    appStore.showSuccess(t('admin.accountMonitor.messages.imported', { count: res.imported }))
    emit('updated')
  } catch (err: any) {
    errorMsg.value = err?.message || 'Invalid JSON'
  } finally {
    saving.value = false
  }
}

function openNewPolicy() {
  Object.assign(pForm, {
    id: 0,
    name: '',
    model: 'gpt-5.4',
    reasoning_effort: '',
    timeout_seconds: 60,
    schedule_enabled: false,
    interval_minutes: 60,
    jitter_percent: 15,
    question_ids: localQuestions.value.filter((q) => q.enabled).map((q) => q.id),
    is_default: false
  })
  editingPolicy.value = true
}

function openEditPolicy(p: AccountMonitorPolicy) {
  Object.assign(pForm, {
    ...p,
    question_ids: [...(p.question_ids || [])]
  })
  editingPolicy.value = true
}

function togglePolicyQuestion(qid: number) {
  const idx = pForm.question_ids.indexOf(qid)
  if (idx >= 0) pForm.question_ids.splice(idx, 1)
  else pForm.question_ids.push(qid)
}

async function savePolicyForm() {
  saving.value = true
  errorMsg.value = ''
  try {
    if (pForm.id > 0) {
      await accountMonitorAPI.updatePolicy(pForm.id, { ...pForm })
    } else {
      await accountMonitorAPI.createPolicy({ ...pForm })
    }
    editingPolicy.value = false
    appStore.showSuccess(t('admin.accountMonitor.messages.saved'))
    emit('updated')
  } catch (err: any) {
    errorMsg.value = err?.message || 'Save policy failed'
  } finally {
    saving.value = false
  }
}

async function requestDeletePolicy(id: number, force: boolean) {
  saving.value = true
  errorMsg.value = ''
  try {
    await accountMonitorAPI.deletePolicy(id, force)
    deleteConflict.value = null
    appStore.showSuccess(t('admin.accountMonitor.messages.deleted'))
    emit('updated')
  } catch (err: any) {
    const bound = err?.response?.data?.bound_names
    if (Array.isArray(bound) && bound.length > 0) {
      deleteConflict.value = { kind: 'policy', id, boundNames: bound }
    } else {
      errorMsg.value = err?.message || 'Delete failed'
    }
  } finally {
    saving.value = false
  }
}

async function confirmForceDelete() {
  if (!deleteConflict.value) return
  if (deleteConflict.value.kind === 'question') {
    await requestDeleteQuestion(deleteConflict.value.id, true)
  } else {
    await requestDeletePolicy(deleteConflict.value.id, true)
  }
}

function formatGroupNames(ids: number[]): string {
  if (!ids?.length) return '-'
  const map = new Map(props.groups.map((g) => [g.id, g.name]))
  return ids.map((id) => map.get(id) || `#${id}`).join(', ')
}

function formatDateTime(raw: string): string {
  const d = new Date(raw)
  return Number.isNaN(d.getTime()) ? raw : d.toLocaleString()
}
</script>
