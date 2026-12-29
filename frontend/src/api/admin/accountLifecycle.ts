/**
 * sub2api-z: Admin Account Lifecycle API client
 */

import { apiClient } from '../client'
import type { EndpointStat, ModelStat, PaginatedResponse } from '@/types'

export type AccountLifecycleStage = 'paid_active' | 'expired_free' | 'active' | 'archived' | 'all'
export type AccountLifecycleRange = 'today' | '7d' | '30d' | 'all' | 'custom'
export type AccountArchiveReason =
  | ''
  | 'banned_403'
  | 'auth_invalid'
  | 'degraded'
  | 'expired'
  | 'manual'
  | 'other'

export interface AccountLifecycleGroupSnapshot {
  id: number
  name: string
}

export interface AccountLifecyclePlanStage {
  plan: string
  at: string
  note?: string
  source?: 'auto' | 'manual' | string
}

export interface AccountLifecycleDegradationSegment {
  state: 'normal' | 'degraded' | string
  start: string
  end?: string | null
  last: string
  rounds: number
  wobble?: number
  failures_503?: number
  absorbed_jitters?: number
}

export interface AccountLifecycleDailyHealth {
  date: string
  label: string
  plan_type: string
  status: 'normal' | 'mixed' | 'degraded' | 'none' | string
  normal_seconds: number
  degraded_seconds: number
  standard_cost: number
  success_requests: number
  total_tokens: number
}

export interface AccountLifecyclePlanStageMetric {
  plan: string
  at: string
  end?: string | null
  note?: string
  source?: string
  duration_seconds: number
  standard_cost: number
  total_tokens: number
  success_requests: number
  normal_seconds: number
  degraded_seconds: number
}

export interface AccountLifecycleProfile {
  account_id: number
  account_name: string
  platform: string
  account_type: string
  account_email: string
  plan_type: string
  plan_history?: AccountLifecyclePlanStage[]
  lifecycle_stage: 'active' | 'archived' | string
  live_status: string
  live_schedulable: boolean
  live_error_message: string
  archive_reason: AccountArchiveReason | string
  archive_reason_auto: boolean
  review_notes: string
  registered_at: string | null
  upgrade_status: string
  source_batch: string
  monthly_cost: number | null
  monthly_cost_currency: string
  created_at: string
  first_used_at: string | null
  last_used_at: string | null
  expires_at: string | null
  archived_at: string | null
  survival_days: number
  snapshot_status: string
  snapshot_error_message: string
  snapshot_proxy_id: number | null
  snapshot_proxy_name: string
  snapshot_groups: AccountLifecycleGroupSnapshot[]
  external_meta: Record<string, any>
}

export interface AccountLifecycleMetrics {
  success_requests: number
  error_total: number
  error_401: number
  error_403: number
  error_429: number
  error_503: number
  error_5xx: number
  error_other: number
  non_429_errors: number
  total_attempts: number
  effective_attempts: number
  effective_success_rate: number | null
  total_success_rate: number | null
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  total_tokens: number
  cache_hit_rate: number | null
  standard_cost: number
  account_cost: number
  user_cost: number
  avg_duration_ms: number
  avg_first_token_ms: number
  model_mismatch_count: number
  active_days: number
  daily_avg_standard_cost: number
  roi_multiple: number | null
}

import type { AccountMonitorRun } from './accountMonitor'

export interface AccountLifecycleDegradationSummary {
  monitor_status: 'normal' | 'mild_degraded' | 'degraded' | 'unknown' | string
  last_round_result: string
  last_probe_at: string | null
  last_degraded_at: string | null
  normal_streak_days: number
  degraded_events: number
  total_probe_runs: number
  degraded_probe_runs: number
  wobble_probe_runs: number
  probe_pass_rate: number | null
  region: string
  stop_code: number
  timeline_segments?: AccountLifecycleDegradationSegment[]
  merged_timeline_segments?: AccountLifecycleDegradationSegment[]
  total_normal_seconds?: number
  total_degraded_seconds?: number
  normal_time_ratio?: number | null
  state_transitions?: number
  merged_transitions?: number
  recent_runs?: AccountMonitorRun[]
}

export interface AccountLifecycleListItem {
  profile: AccountLifecycleProfile
  metrics: AccountLifecycleMetrics
  degradation?: AccountLifecycleDegradationSummary
}

export interface AccountLifecycleOverview {
  total_accounts: number
  active_accounts: number
  paid_active_accounts?: number
  expired_free_accounts?: number
  archived_accounts: number
  all_accounts?: number
  normal_monitor_accounts?: number
  mild_degraded_accounts?: number
  degraded_accounts?: number
  avg_survival_days: number
  avg_standard_cost_per_account: number
  metrics: AccountLifecycleMetrics
  archive_reason_counts: Record<string, number>
}

export interface AccountLifecycleListResponse {
  items: AccountLifecycleListItem[]
  total: number
  page: number
  page_size: number
  range: AccountLifecycleRange
  start_date: string
  end_date: string
  overview: AccountLifecycleOverview
  last_synced_at: string | null
}

export interface AccountLifecycleDailyPoint {
  date: string
  label: string
  success_requests: number
  error_total: number
  error_401: number
  error_403: number
  error_429: number
  error_503: number
  error_5xx: number
  error_other: number
  effective_success_rate: number | null
  total_success_rate: number | null
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  total_tokens: number
  standard_cost: number
  account_cost: number
  user_cost: number
  avg_duration_ms: number
  avg_first_token_ms: number
}

export interface AccountLifecycleEvent {
  id: number
  account_id: number
  event_type: string
  severity: 'info' | 'success' | 'warning' | 'error' | string
  source: string
  title: string
  detail: string
  metadata: Record<string, any>
  occurred_at: string
}

export interface AccountLifecycleRelatedAccount {
  account_id: number
  account_name: string
  platform: string
  plan_type: string
  lifecycle_stage: string
  archive_reason: string
  created_at: string
  archived_at: string | null
  survival_days: number
  standard_cost: number
  total_tokens: number
}

export interface AccountLifecycleDetailResponse {
  profile: AccountLifecycleProfile
  degradation?: AccountLifecycleDegradationSummary
  range: AccountLifecycleRange
  start_date: string
  end_date: string
  summary: AccountLifecycleMetrics
  lifetime: AccountLifecycleMetrics
  daily_trend: AccountLifecycleDailyPoint[]
  daily_health?: AccountLifecycleDailyHealth[]
  plan_stage_metrics?: AccountLifecyclePlanStageMetric[]
  models: ModelStat[]
  endpoints: EndpointStat[]
  upstream_endpoints: EndpointStat[]
  events: AccountLifecycleEvent[]
  events_total: number
  related_accounts: AccountLifecycleRelatedAccount[]
  last_synced_at: string | null
}

export interface AccountLifecycleListQuery {
  stage?: AccountLifecycleStage
  range?: AccountLifecycleRange
  start_date?: string
  end_date?: string
  platform?: string
  type?: string
  status?: string
  monitor_status?: string
  archive_reason?: string
  source_batch?: string
  search?: string
  sort_by?: string
  sort_order?: 'asc' | 'desc'
  page?: number
  page_size?: number
}

export interface UpdateAccountLifecycleProfilePayload {
  archive_reason?: string
  review_notes?: string
  registered_at?: string
  clear_registered_at?: boolean
  upgrade_status?: string
  source_batch?: string
  monthly_cost?: number | null
  clear_monthly_cost?: boolean
  monthly_cost_currency?: string
  account_email?: string
  plan_history?: AccountLifecyclePlanStage[]
}

export interface AccountLifecycleSyncResult {
  full_backfill: boolean
  synced_at: string | null
  duration_ms: number
}

export interface WeComDailyReportStatus {
  last_sent_date: string
  last_sent_at: string | null
  last_error: string
}

export interface WeComTemplateVarMeta {
  key: string
  label: string
  category: 'output' | 'pool' | 'quota' | 'alerts' | string
}

export type WeComReportMode = 'standard_brief' | 'executive' | 'ops_detail' | 'custom'

export interface WeComDailyReportConfigView {
  enabled: boolean
  has_webhook: boolean
  masked_webhook_url: string
  send_time: string
  expiring_days: number
  upgrade_streak_days: number
  include_panorama?: boolean
  report_mode?: WeComReportMode
  custom_template?: string
  status: WeComDailyReportStatus
  preview_markdown: string
  preview_date: string
  template_vars?: Record<string, string>
  template_presets?: Record<string, string>
  available_vars?: WeComTemplateVarMeta[]
}

export interface UpdateWeComDailyReportPayload {
  enabled?: boolean
  webhook_url?: string
  clear_webhook?: boolean
  send_time?: string
  expiring_days?: number
  upgrade_streak_days?: number
  include_panorama?: boolean
  report_mode?: WeComReportMode
  custom_template?: string
}

export interface AccountLifecyclePanoramaAccount {
  account_id: number
  account_name: string
  plan_type: string
  region: string
  monitor_status: string
  normal_ratio: number
  standard_cost: number
  first_monitor_at?: string | null
  segments: AccountLifecycleDegradationSegment[]
}

export interface AccountLifecyclePanoramaGroup {
  key: string
  plan_type: string
  plan_label: string
  region: string
  total_count: number
  normal_count: number
  normal_rate: number
  accounts: AccountLifecyclePanoramaAccount[]
}

export interface AccountLifecyclePanoramaRatePoint {
  at: string
  normal_rate: number
  normal_count: number
  monitored_count: number
}

export interface AccountLifecyclePanoramaDailyCost {
  date: string
  label: string
  standard_cost: number
}

export interface AccountLifecyclePanoramaData {
  window_start: string
  window_end: string
  days: number
  total_accounts: number
  current_normal_rate: number
  peak_normal_rate: number
  peak_at?: string | null
  groups: AccountLifecyclePanoramaGroup[]
  rate_series: AccountLifecyclePanoramaRatePoint[]
  daily_costs: AccountLifecyclePanoramaDailyCost[]
}

export async function list(params: AccountLifecycleListQuery): Promise<AccountLifecycleListResponse> {
  const { data } = await apiClient.get('/admin/account-lifecycle', { params })
  return data
}

export async function getDetail(
  accountId: number,
  params?: {
    range?: AccountLifecycleRange
    start_date?: string
    end_date?: string
    event_limit?: number
  }
): Promise<AccountLifecycleDetailResponse> {
  const { data } = await apiClient.get(`/admin/account-lifecycle/${accountId}`, { params })
  return data
}

export async function listEvents(
  accountId: number,
  params?: { event_type?: string; page?: number; page_size?: number }
): Promise<PaginatedResponse<AccountLifecycleEvent>> {
  const { data } = await apiClient.get(`/admin/account-lifecycle/${accountId}/events`, { params })
  return data
}

export async function updateProfile(
  accountId: number,
  payload: UpdateAccountLifecycleProfilePayload
): Promise<AccountLifecycleProfile> {
  const { data } = await apiClient.patch(`/admin/account-lifecycle/${accountId}/profile`, payload)
  return data
}

export async function triggerSync(fullBackfill = false): Promise<AccountLifecycleSyncResult> {
  const { data } = await apiClient.post('/admin/account-lifecycle/sync', {
    full_backfill: fullBackfill
  })
  return data
}

export async function getWeComReportConfig(): Promise<WeComDailyReportConfigView> {
  const { data } = await apiClient.get('/admin/account-lifecycle/wecom-report')
  return data
}

export async function updateWeComReportConfig(
  payload: UpdateWeComDailyReportPayload
): Promise<WeComDailyReportConfigView> {
  const { data } = await apiClient.put('/admin/account-lifecycle/wecom-report', payload)
  return data
}

export async function testWeComReport(payload?: {
  webhook_url?: string
  expiring_days?: number
  upgrade_streak_days?: number
  include_panorama?: boolean
  report_mode?: WeComReportMode
  custom_template?: string
}): Promise<{ sent: boolean; markdown: string }> {
  const { data } = await apiClient.post('/admin/account-lifecycle/wecom-report/test', payload || {})
  return data
}

export async function getPanorama(days = 30): Promise<AccountLifecyclePanoramaData> {
  const { data } = await apiClient.get('/admin/account-lifecycle/panorama', { params: { days } })
  return data
}

export async function getPanoramaPngBlob(days = 30): Promise<Blob> {
  const resp = await apiClient.get('/admin/account-lifecycle/panorama.png', {
    params: { days },
    responseType: 'blob'
  })
  return resp.data as Blob
}

export interface LifecycleMigrationExportParams {
  scope?: AccountLifecycleStage
  platform?: string
}

export async function exportMigrationBundle(
  params?: LifecycleMigrationExportParams
): Promise<{ blob: Blob; filename: string }> {
  const resp = await apiClient.get('/admin/account-lifecycle/export-migration', {
    params: {
      scope: params?.scope || 'all',
      platform: params?.platform || 'openai'
    },
    responseType: 'blob'
  })
  const disposition = String(resp.headers?.['content-disposition'] || '')
  const match = disposition.match(/filename="([^"]+)"/)
  const fallbackName = `sub2api-lifecycle-migration-${params?.scope || 'all'}.json`
  return {
    blob: resp.data as Blob,
    filename: match?.[1] || fallbackName
  }
}

export const accountLifecycleAPI = {
  list,
  getDetail,
  listEvents,
  updateProfile,
  triggerSync,
  getWeComReportConfig,
  updateWeComReportConfig,
  testWeComReport,
  getPanorama,
  getPanoramaPngBlob,
  exportMigrationBundle
}

export default accountLifecycleAPI
