/**
 * sub2api-z: Native Account Monitor & Healthy-Group 3-Rule Dispatcher API
 */

import { apiClient } from '../client'

export type MonitorDispatchMode = 'off' | 'shadow' | 'active'
export type MonitorStatus = 'unknown' | 'normal' | 'mild_degraded' | 'degraded'
export type MonitorMatchMode = 'contains' | 'number' | 'exact' | 'regex'
export type MonitorQuestionRole = 'judge' | 'observe'

export interface MonitorGroupOption {
  id: number
  name: string
  platform: string
  status: string
}

export interface MonitorGroupSnapshot {
  id: number
  name: string
}

export interface AccountMonitorConfig {
  platform: string
  dispatch_mode: MonitorDispatchMode
  mild_degraded_group_id: number | null
  degraded_group_id: number | null
  default_policy_id: number | null
  status_policy_normal_id: number | null
  status_policy_mild_id: number | null
  status_policy_degraded_id: number | null
  degrade_rounds: number
  recover_rounds: number
  mild_review_interval_minutes: number
  degraded_cooldown_hours: number
  streak_ignore_hours: number
  upgrade_days: number
  expiry_days: number
  obs_503_enabled: boolean
  obs_503_window_minutes: number
  obs_503_threshold: number
  obs_503_count_retry: boolean
  stop_codes: number[]
  min_normal_reserve: number
  max_concurrent_probes: number
  updated_at?: string
}

export interface AccountMonitorQuestion {
  id: number
  name: string
  prompt: string
  expected_answer: string
  match_mode: MonitorMatchMode
  role: MonitorQuestionRole
  enabled: boolean
  sort_order: number
  used_by_policies?: string[]
  created_at?: string
  updated_at?: string
}

export interface AccountMonitorPolicy {
  id: number
  name: string
  model: string
  reasoning_effort: string
  timeout_seconds: number
  schedule_enabled: boolean
  interval_minutes: number
  jitter_percent: number
  question_ids: number[]
  is_default: boolean
  used_by_accounts?: number
  used_by_slots?: string[]
  created_at?: string
  updated_at?: string
}

export interface AccountMonitorAccountState {
  account_id: number
  healthy_group_ids: number[]
  policy_id: number | null
  policy_disabled: boolean
  auto_dispatch_enabled: boolean
  monitor_status: MonitorStatus
  consecutive_fail_rounds: number
  consecutive_pass_rounds: number
  consecutive_503_rounds: number
  cooldown_until: string | null
  next_check_at: string | null
  last_checked_at: string | null
  last_round_result: string
  streak_since: string | null
  region: string
  renewal_off: boolean
  stop_code: number
  stop_reason: string
  stopped_at: string | null
  updated_at?: string
}

export interface AccountMonitorQuestionResult {
  question_id: number
  question_name: string
  role: string
  match_mode: string
  expected_answer: string
  passed: boolean
  answer_text: string
  http_status: number
  duration_ms: number
  error?: string
  response_preview?: string
}

export interface AccountMonitorRun {
  id: number
  account_id: number
  policy_id: number | null
  trigger_source: string
  model: string
  round_result: 'normal' | 'wobble' | 'degraded' | 'error' | 'skipped' | string
  duration_ms: number
  http_status: number
  error_message?: string
  question_results: AccountMonitorQuestionResult[]
  created_at: string
}

export interface AccountMonitorDispatchLog {
  id: number
  account_id: number
  account_name?: string
  action: string
  dry_run: boolean
  from_status: string
  to_status: string
  from_group_ids: number[]
  to_group_ids: number[]
  reason: string
  created_at: string
}

export interface AccountMonitorAccountRow {
  account_id: number
  account_name: string
  platform: string
  account_type: string
  plan_type: string
  live_status: string
  schedulable: boolean
  error_message: string
  proxy_name: string
  expires_at: string | null
  last_used_at: string | null
  current_groups: MonitorGroupSnapshot[]
  healthy_groups: MonitorGroupSnapshot[]
  can_auto_move: boolean
  healthy_groups_bound: boolean
  effective_policy_id: number | null
  effective_policy_name: string
  effective_policy_source: 'account' | 'status' | 'default' | 'disabled' | 'none' | string
  effective_model: string
  streak_days: number
  upgrade_ready: boolean
  expiring_soon: boolean
  state: AccountMonitorAccountState
  recent_runs: AccountMonitorRun[]
}

export interface AccountMonitorRegionStat {
  region: string
  total: number
  normal: number
  mild_degraded: number
  degraded: number
  unknown: number
  upgrade_ready: number
  normal_rate: number
  survival_rate: number
}

export interface AccountMonitorSummary {
  total_accounts: number
  oauth_count: number
  apikey_count: number
  normal_count: number
  mild_degraded_count: number
  degraded_count: number
  unknown_count: number
  bound_healthy_count: number
  unbound_healthy_count: number
  stopped_count: number
  paid_total: number
  paid_normal: number
  paid_normal_rate: number | null
  region_stats: AccountMonitorRegionStat[]
}

export interface AccountMonitorDashboardResponse {
  config: AccountMonitorConfig
  summary: AccountMonitorSummary
  accounts: AccountMonitorAccountRow[]
  questions: AccountMonitorQuestion[]
  policies: AccountMonitorPolicy[]
  groups: MonitorGroupOption[]
  dispatch_logs: AccountMonitorDispatchLog[]
}

export async function getDashboard(platform = 'openai'): Promise<AccountMonitorDashboardResponse> {
  const { data } = await apiClient.get('/admin/account-monitor/dashboard', { params: { platform } })
  return data
}

export async function saveConfig(cfg: AccountMonitorConfig): Promise<AccountMonitorConfig> {
  const { data } = await apiClient.put('/admin/account-monitor/config', cfg)
  return data
}

export async function createQuestion(q: Partial<AccountMonitorQuestion>): Promise<AccountMonitorQuestion> {
  const { data } = await apiClient.post('/admin/account-monitor/questions', q)
  return data
}

export async function updateQuestion(id: number, q: Partial<AccountMonitorQuestion>): Promise<AccountMonitorQuestion> {
  const { data } = await apiClient.put(`/admin/account-monitor/questions/${id}`, q)
  return data
}

export async function deleteQuestion(id: number, forceUnbind = false): Promise<{ deleted: boolean }> {
  const { data } = await apiClient.delete(`/admin/account-monitor/questions/${id}`, {
    params: forceUnbind ? { force_unbind: 'true' } : undefined
  })
  return data
}

export async function reorderQuestions(ids: number[]): Promise<{ reordered: boolean }> {
  const { data } = await apiClient.post('/admin/account-monitor/questions/reorder', { ids })
  return data
}

export async function importQuestions(
  questions: Partial<AccountMonitorQuestion>[],
  replaceAll = false
): Promise<{ imported: number; questions: AccountMonitorQuestion[] }> {
  const { data } = await apiClient.post('/admin/account-monitor/questions/import', {
    questions,
    replace_all: replaceAll
  })
  return data
}

export async function createPolicy(p: Partial<AccountMonitorPolicy>): Promise<AccountMonitorPolicy> {
  const { data } = await apiClient.post('/admin/account-monitor/policies', p)
  return data
}

export async function updatePolicy(id: number, p: Partial<AccountMonitorPolicy>): Promise<AccountMonitorPolicy> {
  const { data } = await apiClient.put(`/admin/account-monitor/policies/${id}`, p)
  return data
}

export async function deletePolicy(id: number, forceUnbind = false): Promise<{ deleted: boolean }> {
  const { data } = await apiClient.delete(`/admin/account-monitor/policies/${id}`, {
    params: forceUnbind ? { force_unbind: 'true' } : undefined
  })
  return data
}

export async function updateAccount(
  accountId: number,
  payload: {
    healthy_group_ids?: number[]
    policy_id?: number | null
    clear_policy_id?: boolean
    policy_disabled?: boolean
    auto_dispatch_enabled?: boolean
    monitor_status?: MonitorStatus
    region?: string
    renewal_off?: boolean
  }
): Promise<AccountMonitorAccountState> {
  const { data } = await apiClient.patch(`/admin/account-monitor/accounts/${accountId}`, payload)
  return data
}

export async function batchHealthyGroups(payload: {
  account_ids: number[]
  mode: 'set' | 'from_current' | 'clear'
  healthy_group_ids?: number[]
}): Promise<{ updated: number; skipped: number; ids: number[] }> {
  const { data } = await apiClient.post('/admin/account-monitor/accounts/batch-healthy-groups', payload)
  return data
}

export async function probeAccount(accountId: number, policyId?: number): Promise<AccountMonitorRun> {
  const { data } = await apiClient.post(`/admin/account-monitor/accounts/${accountId}/probe`, {
    policy_id: policyId
  })
  return data
}

export async function batchProbe(accountIds: number[]): Promise<{ results: Record<number, string> }> {
  const { data } = await apiClient.post('/admin/account-monitor/accounts/batch-probe', {
    account_ids: accountIds
  })
  return data
}

export async function resumeAccount(accountId: number): Promise<AccountMonitorAccountState> {
  const { data } = await apiClient.post(`/admin/account-monitor/accounts/${accountId}/resume`)
  return data
}

export interface LegacyPluginImportPreview {
  plugin_found: boolean
  plugin_key: string
  plugin_version: string
  plugin_state: string
  questions_count: number
  policies_count: number
  account_regions_count: number
  renewal_off_count: number
  account_policies_count: number
  dispatch_state_count: number
  stopped_accounts_count: number
  history_accounts_count: number
  estimated_runs_count: number
  timeline_accounts_count: number
  dispatch_events_count: number
  detected_healthy_group_ids: number[]
  detected_mild_group_id: number | null
  detected_degraded_group_id: number | null
  warnings: string[]
}

export interface LegacyPluginImportRequest {
  import_config?: boolean
  import_questions?: boolean
  import_policies?: boolean
  import_account_states?: boolean
  import_healthy_groups?: boolean
  import_history?: boolean
  import_dispatch_logs?: boolean
}

export interface LegacyPluginImportResult {
  config_updated: boolean
  questions_imported: number
  questions_matched: number
  policies_imported: number
  policies_matched: number
  account_states_imported: number
  healthy_groups_bound: number
  runs_imported: number
  runs_skipped: number
  dispatch_logs_imported: number
  dispatch_logs_skipped: number
  lifecycle_events_added: number
  warnings: string[]
}

export async function previewLegacyImport(): Promise<LegacyPluginImportPreview> {
  const { data } = await apiClient.get('/admin/account-monitor/legacy-plugin/preview')
  return data
}

export async function importFromLegacyPlugin(
  payload: LegacyPluginImportRequest
): Promise<LegacyPluginImportResult> {
  const { data } = await apiClient.post('/admin/account-monitor/legacy-plugin/import', payload)
  return data
}

export const accountMonitorAPI = {
  getDashboard,
  saveConfig,
  createQuestion,
  updateQuestion,
  deleteQuestion,
  reorderQuestions,
  importQuestions,
  createPolicy,
  updatePolicy,
  deletePolicy,
  updateAccount,
  batchHealthyGroups,
  probeAccount,
  batchProbe,
  resumeAccount,
  previewLegacyImport,
  importFromLegacyPlugin
}

export default accountMonitorAPI
