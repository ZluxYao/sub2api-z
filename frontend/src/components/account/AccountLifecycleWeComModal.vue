<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accountLifecycle.wecom.title')"
    width="wide"
    @close="handleCancel"
  >
    <div class="space-y-4">
      <div v-if="loading" class="flex items-center justify-center py-12">
        <LoadingSpinner />
      </div>

      <template v-else>
        <div
          v-if="errorMessage"
          class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300"
        >
          {{ errorMessage }}
        </div>

        <!-- Enable Switch -->
        <div class="flex items-center justify-between rounded-xl border border-gray-200 bg-gray-50/70 px-4 py-3 dark:border-dark-700 dark:bg-dark-800/70">
          <div>
            <div class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.accountLifecycle.wecom.enableLabel') }}
            </div>
            <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.wecom.enableHint') }}
            </div>
          </div>
          <label class="relative inline-flex cursor-pointer items-center">
            <input v-model="draft.enabled" type="checkbox" class="peer sr-only" />
            <div class="h-6 w-11 rounded-full bg-gray-300 transition peer-checked:bg-primary-600 after:absolute after:left-[2px] after:top-[2px] after:h-5 after:w-5 after:rounded-full after:bg-white after:transition-all peer-checked:after:translate-x-full dark:bg-dark-600" />
          </label>
        </div>

        <!-- Webhook URL -->
        <div class="space-y-1.5">
          <div class="flex items-center justify-between">
            <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.wecom.webhookLabel') }}
            </label>
            <button
              v-if="configView?.has_webhook && !draft.clearWebhook"
              type="button"
              class="text-xs text-rose-600 hover:underline dark:text-rose-400"
              @click="handleClearWebhook"
            >
              {{ t('admin.accountLifecycle.wecom.clearWebhook') }}
            </button>
          </div>
          <input
            v-model.trim="draft.webhookUrl"
            type="url"
            class="input w-full font-mono text-xs"
            :placeholder="
              configView?.has_webhook && !draft.clearWebhook
                ? t('admin.accountLifecycle.wecom.webhookKeepPlaceholder')
                : t('admin.accountLifecycle.wecom.webhookPlaceholder')
            "
            @input="handleWebhookInput"
          />
          <div v-if="configView?.has_webhook && !draft.clearWebhook" class="text-[11px] text-emerald-600 dark:text-emerald-400">
            {{ t('admin.accountLifecycle.wecom.webhookSavedHint', { masked: configView.masked_webhook_url }) }}
          </div>
          <div v-else class="text-[11px] text-gray-500 dark:text-gray-400">
            {{ t('admin.accountLifecycle.wecom.webhookHowTo') }}
          </div>
        </div>

        <!-- Schedule & Thresholds -->
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <label class="space-y-1">
            <span class="block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.wecom.sendTimeLabel') }}
            </span>
            <input v-model="draft.sendTime" type="time" class="input w-full text-sm" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.wecom.expiringDaysLabel') }}
            </span>
            <input v-model.number="draft.expiringDays" type="number" min="1" max="30" class="input w-full text-sm" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.wecom.upgradeDaysLabel') }}
            </span>
            <input v-model.number="draft.upgradeStreakDays" type="number" min="1" max="90" class="input w-full text-sm" />
          </label>
        </div>

        <!-- Delivery Status -->
        <div
          v-if="configView?.status?.last_sent_at || configView?.status?.last_error"
          class="rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 text-xs dark:border-dark-700 dark:bg-dark-800/70"
        >
          <div v-if="configView.status.last_sent_at" class="text-gray-600 dark:text-gray-300">
            {{ t('admin.accountLifecycle.wecom.lastSentAt', { time: formatDateTime(configView.status.last_sent_at) }) }}
          </div>
          <div v-if="configView.status.last_error" class="mt-1 text-rose-600 dark:text-rose-400">
            {{ t('admin.accountLifecycle.wecom.lastError', { error: configView.status.last_error }) }}
          </div>
        </div>

        <!-- Attach 30-Day Paid Pool Panorama PNG Switch -->
        <div class="flex items-center justify-between rounded-xl border border-gray-200 bg-gray-50/70 px-4 py-2.5 dark:border-dark-700 dark:bg-dark-800/70">
          <div>
            <div class="text-xs font-semibold text-gray-900 dark:text-white">
              {{ t('admin.accountLifecycle.wecom.includePanoramaLabel') }}
            </div>
            <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
              {{ t('admin.accountLifecycle.wecom.includePanoramaHint') }}
            </div>
          </div>
          <label class="relative inline-flex cursor-pointer items-center">
            <input v-model="draft.includePanorama" type="checkbox" class="peer sr-only" />
            <div class="h-5 w-9 rounded-full bg-gray-300 transition peer-checked:bg-primary-600 after:absolute after:left-[2px] after:top-[2px] after:h-4 after:w-4 after:rounded-full after:bg-white after:transition-all peer-checked:after:translate-x-full dark:bg-dark-600" />
          </label>
        </div>

        <!-- Live Markdown Preview -->
        <div class="space-y-1.5">
          <div class="flex items-center justify-between text-xs">
            <span class="font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.wecom.previewTitle', { date: configView?.preview_date || '' }) }}
            </span>
            <span class="text-[11px] text-gray-400">
              {{ t('admin.accountLifecycle.wecom.previewHint') }}
            </span>
          </div>
          <pre
            class="max-h-60 overflow-auto whitespace-pre-wrap rounded-xl border border-gray-200 bg-gray-50 p-3 font-mono text-[11px] leading-relaxed text-gray-700 dark:border-dark-700 dark:bg-dark-900/70 dark:text-gray-200"
          >{{ previewText }}</pre>
        </div>

        <!-- Live Panorama PNG Thumbnail Preview -->
        <div v-if="draft.includePanorama" class="space-y-1.5">
          <div class="flex items-center justify-between text-xs">
            <span class="font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accountLifecycle.wecom.panoramaPreviewTitle') }}
            </span>
            <span class="text-[11px] text-gray-400">
              {{ t('admin.accountLifecycle.wecom.panoramaPreviewHint') }}
            </span>
          </div>
          <div class="overflow-hidden rounded-xl border border-gray-200 bg-white p-1.5 dark:border-dark-700">
            <img
              v-if="panoramaPreviewUrl"
              :src="panoramaPreviewUrl"
              :alt="t('admin.accountLifecycle.wecom.panoramaPreviewTitle')"
              class="mx-auto block max-h-64 w-auto rounded"
            />
            <div v-else class="py-8 text-center text-xs text-gray-400">
              {{ t('admin.accountLifecycle.wecom.panoramaLoading') }}
            </div>
          </div>
        </div>
      </template>
    </div>

    <template #footer>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          class="btn btn-secondary h-9 px-3 text-xs"
          :disabled="loading || saving || testing || (!draft.webhookUrl && !(configView?.has_webhook && !draft.clearWebhook))"
          @click="handleTestSend"
        >
          {{ testing ? t('admin.accountLifecycle.wecom.testing') : t('admin.accountLifecycle.wecom.testSend') }}
        </button>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-secondary h-9 px-3.5 text-sm"
            :disabled="saving || testing"
            @click="handleCancel"
          >
            {{ t('admin.accountLifecycle.actions.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary h-9 px-4 text-sm"
            :disabled="loading || saving || testing"
            @click="handleSave"
          >
            {{ saving ? t('admin.accountLifecycle.actions.syncing') : t('admin.accountLifecycle.actions.saveProfile') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { useAppStore } from '@/stores'
import {
  accountLifecycleAPI,
  type WeComDailyReportConfigView
} from '@/api/admin/accountLifecycle'

const props = defineProps<{
  show: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const errorMessage = ref('')
const configView = ref<WeComDailyReportConfigView | null>(null)
const latestTestMarkdown = ref('')
const panoramaPreviewUrl = ref('')

const draft = reactive({
  enabled: false,
  webhookUrl: '',
  clearWebhook: false,
  sendTime: '09:00',
  expiringDays: 3,
  upgradeStreakDays: 7,
  includePanorama: true
})

const previewText = computed(() => {
  const raw = latestTestMarkdown.value || configView.value?.preview_markdown || ''
  if (!raw) return t('admin.accountLifecycle.wecom.previewEmpty')
  // Strip WeCom font color tags in plain-text preview for clean readability
  return raw.replace(/<font[^>]*>/g, '').replace(/<\/font>/g, '')
})

function resetDraftFromView(view: WeComDailyReportConfigView) {
  draft.enabled = view.enabled
  draft.webhookUrl = ''
  draft.clearWebhook = false
  draft.sendTime = view.send_time || '09:00'
  draft.expiringDays = view.expiring_days || 3
  draft.upgradeStreakDays = view.upgrade_streak_days || 7
  draft.includePanorama = view.include_panorama ?? true
}

function revokePanoramaPreview() {
  if (panoramaPreviewUrl.value) {
    URL.revokeObjectURL(panoramaPreviewUrl.value)
    panoramaPreviewUrl.value = ''
  }
}

async function loadPanoramaPreview() {
  try {
    const blob = await accountLifecycleAPI.getPanoramaPngBlob(30)
    revokePanoramaPreview()
    panoramaPreviewUrl.value = URL.createObjectURL(blob)
  } catch {
    // non-fatal preview failure
  }
}

async function loadConfig() {
  loading.value = true
  errorMessage.value = ''
  latestTestMarkdown.value = ''
  try {
    const view = await accountLifecycleAPI.getWeComReportConfig()
    configView.value = view
    resetDraftFromView(view)
    if (draft.includePanorama) {
      loadPanoramaPreview()
    }
  } catch (err: any) {
    errorMessage.value = err?.message || t('admin.accountLifecycle.wecom.loadFailed')
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  saving.value = true
  errorMessage.value = ''
  try {
    const updated = await accountLifecycleAPI.updateWeComReportConfig({
      enabled: draft.enabled,
      webhook_url: draft.webhookUrl || undefined,
      clear_webhook: draft.clearWebhook,
      send_time: draft.sendTime,
      expiring_days: Number(draft.expiringDays) || 3,
      upgrade_streak_days: Number(draft.upgradeStreakDays) || 7,
      include_panorama: draft.includePanorama
    })
    configView.value = updated
    resetDraftFromView(updated)
    appStore.showSuccess(t('admin.accountLifecycle.wecom.saveSuccess'))
    emit('close')
  } catch (err: any) {
    errorMessage.value = err?.message || t('admin.accountLifecycle.wecom.saveFailed')
  } finally {
    saving.value = false
  }
}

async function handleTestSend() {
  testing.value = true
  errorMessage.value = ''
  try {
    const res = await accountLifecycleAPI.testWeComReport({
      webhook_url: draft.webhookUrl || undefined,
      expiring_days: Number(draft.expiringDays) || 3,
      upgrade_streak_days: Number(draft.upgradeStreakDays) || 7,
      include_panorama: draft.includePanorama
    })
    if (res.markdown) {
      latestTestMarkdown.value = res.markdown
    }
    appStore.showSuccess(t('admin.accountLifecycle.wecom.testSuccess'))
  } catch (err: any) {
    errorMessage.value = err?.message || t('admin.accountLifecycle.wecom.testFailed')
  } finally {
    testing.value = false
  }
}

function handleClearWebhook() {
  draft.clearWebhook = true
  draft.webhookUrl = ''
}

function handleWebhookInput() {
  if (draft.webhookUrl) {
    draft.clearWebhook = false
  }
}

function handleCancel() {
  if (saving.value || testing.value) return
  errorMessage.value = ''
  if (configView.value) {
    resetDraftFromView(configView.value)
  }
  emit('close')
}

function formatDateTime(raw: string): string {
  const d = new Date(raw)
  return Number.isNaN(d.getTime()) ? raw : d.toLocaleString()
}

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      loadConfig()
    } else {
      revokePanoramaPreview()
    }
  }
)

watch(
  () => draft.includePanorama,
  (on) => {
    if (on && props.show && !panoramaPreviewUrl.value) {
      loadPanoramaPreview()
    }
  }
)

onBeforeUnmount(() => {
  revokePanoramaPreview()
})
</script>
