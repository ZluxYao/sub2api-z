/**
 * sub2api-z: Admin Credential Pool & Team Auto-Replenish API client
 */

import { apiClient } from '../client'

export type CredentialPoolKickAction = 'pause' | 'move_group' | 'delete'
export type CredentialPoolLoginEngine = 'local_worker' | 'session_studio'
export type CredentialPoolProxyMode = 'auto_pool' | 'fixed' | 'none'
export type CredentialItemStatus =
  | 'candidate'
  | 'logging_in'
  | 'verifying'
  | 'active'
  | 'kicked'
  | 'failed'
  | 'disabled'

export interface CredentialPoolSettings {
  enabled: boolean
  target_group_ids: number[]
  min_online_count: number
  kick_on_dead: boolean
  kick_on_degraded: boolean
  kick_on_quota_exhausted: boolean
  kick_action: CredentialPoolKickAction
  kick_target_group_id: number
  verify_before_online: boolean
  login_engine: CredentialPoolLoginEngine
  session_studio_url: string
  has_session_studio_headers: boolean
  proxy_mode: CredentialPoolProxyMode
  fixed_proxy_id: number
  require_proxy: boolean
  max_replenish_per_hour: number
  max_consecutive_failures: number
  default_concurrency: number
  default_priority: number
  check_interval_seconds: number
  worker_concurrency: number
  consecutive_failures: number
  auto_paused_reason: string
  updated_at?: string | null
}

export interface CredentialVaultStatus {
  ready: boolean
  source: string
}

export interface CredentialRuntimeStatus {
  mode: string
  state: string
  reason?: string
  message?: string
  runtime_dir?: string
  version?: string
  concurrency?: number
  started_at?: number
}

export interface CredentialPoolOverview {
  settings: CredentialPoolSettings
  vault: CredentialVaultStatus
  runtime: CredentialRuntimeStatus
  worker_online: boolean
  worker_last_heartbeat_at?: string | null
  online_healthy_count: number
  online_dead_count: number
  online_degraded_count: number
  online_total_in_targets: number
  in_flight_count: number
  candidate_count: number
  candidate_2fa_count: number
  candidate_oauth_count: number
  active_item_count: number
  failed_item_count: number
  kicked_item_count: number
  replenished_last_hour: number
  replenished_today: number
  kicked_today: number
}

export interface CredentialPoolItem {
  id: number
  email: string
  label: string
  plan_hint: string
  source_kind: 'password_2fa' | 'oauth_account'
  has_password: boolean
  has_totp: boolean
  bound_account_id: number
  proxy_id: number
  status: CredentialItemStatus
  sort_order: number
  fail_count: number
  last_error: string
  kicked_reason: string
  promoted_at?: string | null
  kicked_at?: string | null
  created_at: string
  updated_at: string
  account_name?: string
  account_status?: string
  account_schedulable?: boolean | null
  monitor_status?: string
}

export interface CredentialPoolJob {
  id: number
  item_id: number
  item_email?: string
  trigger_type: string
  engine: string
  status: string
  stage: string
  worker_id: string
  proxy_id: number
  error_code: string
  error_message: string
  created_at: string
  started_at?: string | null
  finished_at?: string | null
  updated_at: string
}

export interface CredentialPoolEvent {
  id: number
  event_type: string
  item_id: number
  account_id: number
  summary: string
  detail?: Record<string, unknown>
  created_at: string
}

export interface BatchImportCredentialsResult {
  imported: number
  updated: number
  skipped: number
  queued: number
  errors?: string[]
}

export interface CredentialPoolCycleSummary {
  online_healthy_before: number
  kicked_count: number
  promoted_count: number
  queued_login_count: number
  auto_paused: boolean
  auto_paused_reason?: string
}

const credentialPoolAPI = {
  async getOverview(): Promise<CredentialPoolOverview> {
    const { data } = await apiClient.get<CredentialPoolOverview>('/admin/credential-pool/overview')
    return data
  },
  async updateSettings(payload: Partial<CredentialPoolSettings> & {
    session_studio_headers?: Record<string, string>
    clear_studio_headers?: boolean
  }): Promise<CredentialPoolSettings> {
    const { data } = await apiClient.put<CredentialPoolSettings>('/admin/credential-pool/settings', payload)
    return data
  },
  async resumeAutoReplenish(): Promise<CredentialPoolSettings> {
    const { data } = await apiClient.post<CredentialPoolSettings>('/admin/credential-pool/resume', {})
    return data
  },
  async runCycle(): Promise<CredentialPoolCycleSummary> {
    const { data } = await apiClient.post<CredentialPoolCycleSummary>('/admin/credential-pool/run-cycle', {})
    return data
  },
  async ensureWorker(): Promise<CredentialRuntimeStatus> {
    const { data } = await apiClient.post<CredentialRuntimeStatus>('/admin/credential-pool/worker/ensure', {})
    return data
  },
  async listItems(params: { status?: string; search?: string; limit?: number } = {}): Promise<{ items: CredentialPoolItem[] }> {
    const { data } = await apiClient.get<{ items: CredentialPoolItem[] }>('/admin/credential-pool/items', { params })
    return data
  },
  async batchImport(payload: {
    lines: string
    label?: string
    plan_hint?: string
    proxy_id?: number
    auto_login_now?: boolean
  }): Promise<BatchImportCredentialsResult> {
    const { data } = await apiClient.post<BatchImportCredentialsResult>('/admin/credential-pool/items/batch-import', payload)
    return data
  },
  async bindStandbyAccounts(payload: {
    account_ids: number[]
    label?: string
    plan_hint?: string
  }): Promise<BatchImportCredentialsResult> {
    const { data } = await apiClient.post<BatchImportCredentialsResult>('/admin/credential-pool/items/bind-accounts', payload)
    return data
  },
  async updateItem(id: number, payload: {
    label?: string
    plan_hint?: string
    sort_order?: number
    proxy_id?: number
    status?: string
    password?: string
    totp_secret?: string
  }): Promise<CredentialPoolItem> {
    const { data } = await apiClient.put<CredentialPoolItem>(`/admin/credential-pool/items/${id}`, payload)
    return data
  },
  async deleteItem(id: number): Promise<void> {
    await apiClient.delete(`/admin/credential-pool/items/${id}`)
  },
  async promoteItem(id: number): Promise<CredentialPoolItem> {
    const { data } = await apiClient.post<CredentialPoolItem>(`/admin/credential-pool/items/${id}/promote`, {})
    return data
  },
  async kickItem(id: number, replaceNow = true): Promise<CredentialPoolCycleSummary> {
    const { data } = await apiClient.post<CredentialPoolCycleSummary>(`/admin/credential-pool/items/${id}/kick`, {
      replace_now: replaceNow
    })
    return data
  },
  async listJobs(limit = 50): Promise<{ items: CredentialPoolJob[] }> {
    const { data } = await apiClient.get<{ items: CredentialPoolJob[] }>('/admin/credential-pool/jobs', { params: { limit } })
    return data
  },
  async listEvents(limit = 80): Promise<{ items: CredentialPoolEvent[] }> {
    const { data } = await apiClient.get<{ items: CredentialPoolEvent[] }>('/admin/credential-pool/events', { params: { limit } })
    return data
  }
}

export default credentialPoolAPI
