<template>
  <BaseDialog
    :show="show"
    :title="isEditing ? t('admin.costYield.modal.editTitle') : t('admin.costYield.modal.createTitle')"
    width="extra-wide"
    @close="emit('close')"
  >
    <div class="space-y-5">
      <!-- Inline Error Banner -->
      <div
        v-if="errorMessage"
        class="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300"
      >
        {{ errorMessage }}
      </div>

      <!-- Level 1: Primary Entry -->
      <div class="rounded-xl border border-gray-200 bg-gray-50/70 p-4 dark:border-dark-700 dark:bg-dark-800/50">
        <div class="mb-3 flex items-center justify-between">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.costYield.modal.sectionPrimary') }}
          </h4>
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.costYield.modal.convertedPreview', { rate: formattedRate, value: convertedPrimaryLabel }) }}
          </span>
        </div>

        <div class="grid grid-cols-1 gap-3.5 md:grid-cols-12">
          <!-- Title -->
          <div class="md:col-span-6">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.titleLabel') }} <span class="text-red-500">*</span>
            </label>
            <input
              v-model="draft.title"
              type="text"
              class="input h-9 w-full text-sm"
              :placeholder="t('admin.costYield.modal.titlePlaceholder')"
            />
          </div>

          <!-- Entry Date -->
          <div class="md:col-span-3">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.entryDateLabel') }}
            </label>
            <input
              v-model="draft.entry_date"
              type="date"
              class="input h-9 w-full text-sm"
              @change="syncBillingMonthFromDate"
            />
          </div>

          <!-- Billing Month -->
          <div class="md:col-span-3">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.billingMonthLabel') }}
            </label>
            <input v-model="draft.billing_month" type="month" class="input h-9 w-full text-sm" />
          </div>

          <!-- Currency Toggle -->
          <div class="md:col-span-3">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.currencyLabel') }}
            </label>
            <div class="inline-flex h-9 w-full rounded-lg bg-gray-200/70 p-0.5 dark:bg-dark-700">
              <button
                type="button"
                class="flex-1 rounded-md text-xs font-semibold transition"
                :class="
                  draft.input_currency === 'CNY'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-600 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
                "
                @click="switchPrimaryCurrency('CNY')"
              >
                ¥ CNY
              </button>
              <button
                type="button"
                class="flex-1 rounded-md text-xs font-semibold transition"
                :class="
                  draft.input_currency === 'USD'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-600 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
                "
                @click="switchPrimaryCurrency('USD')"
              >
                $ USD
              </button>
            </div>
          </div>

          <!-- Amount -->
          <div class="md:col-span-4">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.amountLabel', { currency: draft.input_currency }) }}
              <span class="text-red-500">*</span>
            </label>
            <div class="relative">
              <span
                class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-xs font-semibold text-gray-400"
              >
                {{ draft.input_currency === 'USD' ? '$' : '¥' }}
              </span>
              <input
                v-model.number="draft.amount"
                type="number"
                min="0"
                step="0.01"
                class="input h-9 w-full pl-7 text-sm font-medium tabular-nums"
                placeholder="0.00"
              />
            </div>
          </div>

          <!-- Exchange Rate -->
          <div class="md:col-span-2">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.exchangeRateLabel') }}
            </label>
            <input
              v-model.number="draft.exchange_rate"
              type="number"
              min="0.01"
              max="1000"
              step="0.01"
              class="input h-9 w-full text-sm tabular-nums"
            />
          </div>

          <!-- Default remainder category -->
          <div class="md:col-span-3">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.defaultCategoryLabel') }}
            </label>
            <select v-model="draft.default_category" class="input h-9 w-full text-sm">
              <option v-for="cat in categoryOptions" :key="cat" :value="cat">
                {{ t(`admin.costYield.categories.${cat}`) }}
              </option>
            </select>
          </div>

          <!-- Note -->
          <div class="md:col-span-12">
            <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.costYield.modal.noteLabel') }}
            </label>
            <input
              v-model="draft.note"
              type="text"
              class="input h-9 w-full text-sm"
              :placeholder="t('admin.costYield.modal.notePlaceholder')"
            />
          </div>
        </div>
      </div>

      <!-- Level 2: Split Details -->
      <div class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.costYield.modal.sectionSplits') }}
            </h4>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{
                t('admin.costYield.modal.splitsHint', {
                  category: t(`admin.costYield.categories.${draft.default_category}`)
                })
              }}
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.costYield.modal.quickAddPrefix') }}
            </span>
            <button
              v-for="cat in quickSplitCategories"
              :key="cat"
              type="button"
              class="rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:border-primary-500 dark:hover:text-primary-400"
              @click="addSplitItem(cat)"
            >
              + {{ t(`admin.costYield.categories.${cat}`) }}
            </button>
          </div>
        </div>

        <!-- Allocation Progress Strip -->
        <div
          class="mb-3 rounded-lg px-3.5 py-2.5 text-xs"
          :class="
            isOverflow
              ? 'border border-red-200 bg-red-50 text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300'
              : 'border border-gray-200/80 bg-gray-50 text-gray-700 dark:border-dark-700 dark:bg-dark-800/70 dark:text-gray-300'
          "
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-3">
              <span class="font-medium">
                {{
                  t('admin.costYield.modal.allocatedSummary', {
                    cny: formatCNY(allocatedTotals.cny),
                    usd: formatUSD(allocatedTotals.usd)
                  })
                }}
              </span>
              <span v-if="!isOverflow" class="font-medium text-emerald-700 dark:text-emerald-400">
                {{
                  t('admin.costYield.modal.unallocatedSummary', {
                    category: t(`admin.costYield.categories.${draft.default_category}`),
                    cny: formatCNY(unallocatedTotals.cny),
                    usd: formatUSD(unallocatedTotals.usd)
                  })
                }}
              </span>
              <span v-else class="font-semibold">
                {{
                  t('admin.costYield.modal.overflowWarning', {
                    diff: formatCNY(allocatedTotals.cny - primaryTotals.cny)
                  })
                }}
              </span>
            </div>
            <button
              v-if="isOverflow"
              type="button"
              class="rounded-md bg-red-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-red-700"
              @click="syncPrimaryTotalToSplits"
            >
              {{ t('admin.costYield.modal.syncTotalToSplits') }}
            </button>
          </div>
          <!-- Visual ratio bar -->
          <div
            v-if="primaryTotals.cny > 0"
            class="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600"
          >
            <div
              class="h-full rounded-full transition-all duration-200"
              :class="isOverflow ? 'bg-red-500' : 'bg-primary-500'"
              :style="{ width: `${Math.min(100, (allocatedTotals.cny / primaryTotals.cny) * 100)}%` }"
            />
          </div>
        </div>

        <!-- Compact Single-Row Split Items -->
        <div v-if="draft.items.length > 0" class="space-y-2.5">
          <div
            v-for="(item, idx) in draft.items"
            :key="item._uid"
            class="rounded-xl border border-gray-200/90 bg-white p-3 dark:border-dark-700 dark:bg-dark-900/50"
          >
            <div class="grid grid-cols-1 gap-2.5 md:grid-cols-12">
              <!-- Category -->
              <div class="md:col-span-2">
                <label class="mb-1 block text-[11px] font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.modal.itemCategory') }}
                </label>
                <select v-model="item.category" class="input h-8 w-full text-xs">
                  <option v-for="cat in categoryOptions" :key="cat" :value="cat">
                    {{ t(`admin.costYield.categories.${cat}`) }}
                  </option>
                </select>
              </div>

              <!-- Label -->
              <div class="md:col-span-3">
                <label class="mb-1 block text-[11px] font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.modal.itemLabel') }}
                </label>
                <input
                  v-model="item.label"
                  type="text"
                  class="input h-8 w-full text-xs"
                  :placeholder="t('admin.costYield.modal.itemLabelPlaceholder')"
                />
              </div>

              <!-- Currency + Amount -->
              <div class="md:col-span-3">
                <label class="mb-1 flex items-center justify-between text-[11px] font-medium text-gray-500 dark:text-gray-400">
                  <span>{{ t('admin.costYield.modal.itemAmount') }}</span>
                  <span class="tabular-nums text-[10px] text-gray-400">
                    {{ itemConvertedLabel(item) }}
                  </span>
                </label>
                <div class="flex gap-1">
                  <button
                    type="button"
                    class="h-8 w-11 shrink-0 rounded-lg border border-gray-200 bg-gray-50 text-xs font-semibold text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
                    @click="toggleItemCurrency(item)"
                  >
                    {{ item.input_currency === 'USD' ? '$' : '¥' }}
                  </button>
                  <input
                    v-model.number="item.amount"
                    type="number"
                    min="0"
                    step="0.01"
                    class="input h-8 min-w-0 flex-1 text-xs tabular-nums"
                    placeholder="0.00"
                  />
                </div>
              </div>

              <!-- Note -->
              <div class="md:col-span-3">
                <label class="mb-1 block text-[11px] font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.costYield.modal.itemNote') }}
                </label>
                <input
                  v-model="item.note"
                  type="text"
                  class="input h-8 w-full text-xs"
                  :placeholder="t('admin.costYield.modal.itemNotePlaceholder')"
                />
              </div>

              <!-- Remove -->
              <div class="flex items-end justify-end md:col-span-1">
                <button
                  type="button"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-gray-400 transition hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                  :title="t('admin.costYield.modal.removeItem')"
                  @click="removeSplitItem(idx)"
                >
                  <Icon name="trash" size="sm" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex items-center justify-end gap-2.5">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="saving || isOverflow"
          @click="handleSubmit"
        >
          {{ saving ? t('common.saving') : t('admin.costYield.modal.saveAndFinish') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import type {
  CostCategory,
  CostCurrency,
  CostLedgerEntry,
  SaveCostLedgerEntryPayload
} from '@/api/admin/costYield'

interface SplitDraftItem {
  _uid: number
  category: CostCategory
  label: string
  input_currency: CostCurrency
  amount: number | null
  note: string
}

interface Props {
  show: boolean
  entry: CostLedgerEntry | null
  defaultMonth: string
  defaultRate: number
  saving: boolean
  serverError: string
}

interface Emits {
  (e: 'close'): void
  (e: 'submit', payload: SaveCostLedgerEntryPayload, entryId: number | null): void
}

const props = withDefaults(defineProps<Props>(), {
  serverError: ''
})
const emit = defineEmits<Emits>()
const { t } = useI18n()

const categoryOptions: CostCategory[] = ['account', 'proxy_ip', 'server', 'channel', 'other']
const quickSplitCategories: CostCategory[] = ['proxy_ip', 'server', 'account', 'channel', 'other']

let uidSeq = 1
const localError = ref('')

const draft = reactive({
  title: '',
  billing_month: '',
  entry_date: '',
  default_category: 'account' as CostCategory,
  input_currency: 'CNY' as CostCurrency,
  amount: null as number | null,
  exchange_rate: 7.25,
  note: '',
  items: [] as SplitDraftItem[]
})

const isEditing = computed(() => props.entry !== null)
const errorMessage = computed(() => localError.value || props.serverError)
const effectiveRate = computed(() => (draft.exchange_rate > 0 ? draft.exchange_rate : props.defaultRate || 7.25))
const formattedRate = computed(() => effectiveRate.value.toFixed(2))

function toCNYAndUSD(currency: CostCurrency, amount: number | null, rate: number) {
  const num = Number(amount || 0)
  if (!Number.isFinite(num) || num <= 0) return { cny: 0, usd: 0 }
  if (currency === 'USD') {
    return { cny: num * rate, usd: num }
  }
  return { cny: num, usd: num / rate }
}

const primaryTotals = computed(() => toCNYAndUSD(draft.input_currency, draft.amount, effectiveRate.value))

const allocatedTotals = computed(() => {
  let cny = 0
  let usd = 0
  for (const item of draft.items) {
    const pair = toCNYAndUSD(item.input_currency, item.amount, effectiveRate.value)
    cny += pair.cny
    usd += pair.usd
  }
  return { cny, usd }
})

const unallocatedTotals = computed(() => ({
  cny: Math.max(0, primaryTotals.value.cny - allocatedTotals.value.cny),
  usd: Math.max(0, primaryTotals.value.usd - allocatedTotals.value.usd)
}))

const isOverflow = computed(() => allocatedTotals.value.cny > primaryTotals.value.cny + 0.02)

const convertedPrimaryLabel = computed(() => {
  if (draft.input_currency === 'USD') {
    return formatCNY(primaryTotals.value.cny)
  }
  return formatUSD(primaryTotals.value.usd)
})

function itemConvertedLabel(item: SplitDraftItem): string {
  const pair = toCNYAndUSD(item.input_currency, item.amount, effectiveRate.value)
  return item.input_currency === 'USD' ? `≈ ${formatCNY(pair.cny)}` : `≈ ${formatUSD(pair.usd)}`
}

function defaultDateForMonth(month: string): string {
  const now = new Date()
  const ym = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
  if (month === ym) {
    return `${ym}-${String(now.getDate()).padStart(2, '0')}`
  }
  return `${month}-01`
}

function resetDraft() {
  localError.value = ''
  if (props.entry) {
    draft.title = props.entry.title
    draft.billing_month = props.entry.billing_month
    draft.entry_date = props.entry.entry_date
    draft.default_category = props.entry.default_category || 'account'
    draft.input_currency = props.entry.input_currency || 'CNY'
    draft.amount =
      draft.input_currency === 'USD'
        ? Number(props.entry.amount_usd.toFixed(2))
        : Number(props.entry.amount_cny.toFixed(2))
    draft.exchange_rate = props.entry.exchange_rate || props.defaultRate || 7.25
    draft.note = props.entry.note || ''
    draft.items = (props.entry.items || []).map((item) => ({
      _uid: uidSeq++,
      category: item.category,
      label: item.label,
      input_currency: item.input_currency || 'CNY',
      amount:
        item.input_currency === 'USD'
          ? Number(item.amount_usd.toFixed(2))
          : Number(item.amount_cny.toFixed(2)),
      note: item.note || ''
    }))
    return
  }

  const m = props.defaultMonth || new Date().toISOString().slice(0, 7)
  draft.title = ''
  draft.billing_month = m
  draft.entry_date = defaultDateForMonth(m)
  draft.default_category = 'account'
  draft.input_currency = 'CNY'
  draft.amount = null
  draft.exchange_rate = props.defaultRate || 7.25
  draft.note = ''
  draft.items = []
}

watch(
  () => [props.show, props.entry],
  ([visible]) => {
    if (visible) {
      resetDraft()
    }
  },
  { immediate: true }
)

function syncBillingMonthFromDate() {
  if (draft.entry_date && draft.entry_date.length >= 7) {
    draft.billing_month = draft.entry_date.slice(0, 7)
  }
}

function switchPrimaryCurrency(nextCurr: CostCurrency) {
  if (draft.input_currency === nextCurr) return
  const pair = primaryTotals.value
  draft.input_currency = nextCurr
  if (pair.cny > 0 || pair.usd > 0) {
    draft.amount = Number((nextCurr === 'USD' ? pair.usd : pair.cny).toFixed(2))
  }
}

function toggleItemCurrency(item: SplitDraftItem) {
  const pair = toCNYAndUSD(item.input_currency, item.amount, effectiveRate.value)
  item.input_currency = item.input_currency === 'CNY' ? 'USD' : 'CNY'
  if (pair.cny > 0 || pair.usd > 0) {
    item.amount = Number((item.input_currency === 'USD' ? pair.usd : pair.cny).toFixed(2))
  }
}

function addSplitItem(category: CostCategory) {
  draft.items.push({
    _uid: uidSeq++,
    category,
    label: '',
    input_currency: draft.input_currency,
    amount: null,
    note: ''
  })
}

function removeSplitItem(index: number) {
  draft.items.splice(index, 1)
}

function syncPrimaryTotalToSplits() {
  const val = draft.input_currency === 'USD' ? allocatedTotals.value.usd : allocatedTotals.value.cny
  draft.amount = Number(val.toFixed(2))
}

function handleSubmit() {
  localError.value = ''
  if (!draft.title.trim()) {
    localError.value = t('admin.costYield.modal.validationTitleRequired')
    return
  }
  if (!draft.amount || draft.amount <= 0) {
    localError.value = t('admin.costYield.modal.validationAmountRequired')
    return
  }

  for (let i = 0; i < draft.items.length; i++) {
    const it = draft.items[i]
    if (!it.amount || it.amount <= 0) {
      localError.value = t('admin.costYield.modal.validationItemAmountRequired', { index: i + 1 })
      return
    }
  }

  if (isOverflow.value) {
    localError.value = t('admin.costYield.modal.overflowWarning', {
      diff: formatCNY(allocatedTotals.value.cny - primaryTotals.value.cny)
    })
    return
  }

  const rate = effectiveRate.value
  const payload: SaveCostLedgerEntryPayload = {
    billing_month: draft.billing_month || draft.entry_date.slice(0, 7),
    entry_date: draft.entry_date,
    title: draft.title.trim(),
    default_category: draft.default_category,
    input_currency: draft.input_currency,
    amount_cny: draft.input_currency === 'CNY' ? Number(draft.amount) : null,
    amount_usd: draft.input_currency === 'USD' ? Number(draft.amount) : null,
    exchange_rate: rate,
    scope_type: 'global',
    scope_id: null,
    scope_name: '',
    note: draft.note.trim(),
    items: draft.items.map((it) => ({
      category: it.category,
      label: it.label.trim(),
      input_currency: it.input_currency,
      amount_cny: it.input_currency === 'CNY' ? Number(it.amount) : null,
      amount_usd: it.input_currency === 'USD' ? Number(it.amount) : null,
      exchange_rate: rate,
      scope_type: 'global',
      scope_id: null,
      scope_name: '',
      note: it.note.trim()
    }))
  }

  emit('submit', payload, props.entry?.id ?? null)
}

function formatCNY(v: number): string {
  return `¥${Number(v || 0).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

function formatUSD(v: number): string {
  return `$${Number(v || 0).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}
</script>
