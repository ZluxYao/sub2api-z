/**
 * sub2api-z: Admin Cost & Yield API client
 */

import { apiClient } from '../client'

export type CostYieldScope = 'all' | 'user' | 'api_key'
export type CostLedgerScopeType = 'global' | 'user' | 'api_key' | 'account'
export type CostCategory = 'account' | 'proxy_ip' | 'server' | 'channel' | 'other'
export type CostCurrency = 'CNY' | 'USD'

export interface CostYieldSettings {
  default_usd_to_cny: number
  default_discount_zhe: number
  updated_at?: string | null
}

export interface CostYieldTarget {
  type: 'user' | 'account' | 'api_key'
  id: number
  name: string
  subtitle?: string
  platform?: string
  account_type?: string
  plan_type?: string
  status?: string
  archived?: boolean
}

export interface CostYieldDailyPoint {
  date: string
  day: number
  weekday: number
  requests: number
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  total_tokens: number
  standard_cost_usd: number
  actual_cost_usd: number
  account_cost_usd: number
  cache_hit_rate: number
  cost_cny: number
  cost_usd: number
}

export interface CostLedgerItem {
  id: number
  entry_id: number
  category: CostCategory
  label: string
  input_currency: CostCurrency
  amount_cny: number
  amount_usd: number
  exchange_rate: number
  scope_type: CostLedgerScopeType
  scope_id?: number | null
  scope_name?: string
  note: string
  sort_order: number
  created_at: string
  updated_at: string
}

export interface CostLedgerEntry {
  id: number
  billing_month: string
  entry_date: string
  title: string
  default_category: CostCategory
  input_currency: CostCurrency
  amount_cny: number
  amount_usd: number
  exchange_rate: number
  scope_type: CostLedgerScopeType
  scope_id?: number | null
  scope_name?: string
  note: string
  items: CostLedgerItem[]
  allocated_cny: number
  allocated_usd: number
  unallocated_cny: number
  unallocated_usd: number
  created_at: string
  updated_at: string
}

export interface CostCategoryBreakdown {
  category: CostCategory
  amount_cny: number
  amount_usd: number
  share_percent: number
}

export interface CostYieldPeakDay {
  date: string
  total_tokens: number
  standard_cost_usd: number
}

export interface CostYieldSummary {
  total_requests: number
  active_days: number
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  total_tokens: number
  cache_hit_rate: number
  standard_cost_usd: number
  actual_cost_usd: number
  account_cost_usd: number
  avg_daily_tokens: number
  avg_daily_standard_usd: number
  peak_day?: CostYieldPeakDay | null
  recorded_cost_cny: number
  recorded_cost_usd: number
  global_cost_cny: number
  global_cost_usd: number
  all_time_cost_cny: number
  all_time_cost_usd: number
  all_time_entries_count: number
  scoped_entries_count: number
  cny_per_standard_usd: number | null
  usd_per_standard_usd: number | null
  cost_per_million_cny: number | null
  cost_per_million_usd: number | null
  cost_breakdown: CostCategoryBreakdown[]
}

export interface CostYieldOverview {
  month: string
  start_date: string
  end_date: string
  is_custom: boolean
  all_time: boolean
  days_in_month: number
  timezone: string
  queried_at: string
  latest_data_at: string
  scope: CostYieldScope
  target?: CostYieldTarget | null
  settings: CostYieldSettings
  summary: CostYieldSummary
  daily: CostYieldDailyPoint[]
  entries: CostLedgerEntry[]
}

export interface SaveCostLedgerItemPayload {
  category: CostCategory
  label: string
  input_currency: CostCurrency
  amount_cny?: number | null
  amount_usd?: number | null
  exchange_rate?: number | null
  scope_type: CostLedgerScopeType
  scope_id?: number | null
  scope_name?: string
  note: string
}

export interface SaveCostLedgerEntryPayload {
  billing_month: string
  entry_date: string
  title: string
  default_category: CostCategory
  input_currency: CostCurrency
  amount_cny?: number | null
  amount_usd?: number | null
  exchange_rate?: number | null
  scope_type: CostLedgerScopeType
  scope_id?: number | null
  scope_name?: string
  note: string
  items: SaveCostLedgerItemPayload[]
}

export async function getOverview(params: {
  month?: string
  start_date?: string
  end_date?: string
  all_time?: boolean
  scope: CostYieldScope
  target_id?: number
}): Promise<CostYieldOverview> {
  const { data } = await apiClient.get<CostYieldOverview>('/admin/cost-yield/overview', { params })
  return data
}

export async function searchTargets(params: {
  type: 'user' | 'account' | 'api_key'
  q?: string
  limit?: number
}): Promise<CostYieldTarget[]> {
  const { data } = await apiClient.get<{ items: CostYieldTarget[] }>('/admin/cost-yield/targets', {
    params
  })
  return data?.items ?? []
}

export async function updateSettings(payload: {
  default_usd_to_cny?: number
  default_discount_zhe?: number
}): Promise<CostYieldSettings> {
  const { data } = await apiClient.put<CostYieldSettings>('/admin/cost-yield/settings', payload)
  return data
}

export async function createEntry(payload: SaveCostLedgerEntryPayload): Promise<CostLedgerEntry> {
  const { data } = await apiClient.post<CostLedgerEntry>('/admin/cost-yield/entries', payload)
  return data
}

export async function updateEntry(
  id: number,
  payload: SaveCostLedgerEntryPayload
): Promise<CostLedgerEntry> {
  const { data } = await apiClient.put<CostLedgerEntry>(`/admin/cost-yield/entries/${id}`, payload)
  return data
}

export async function deleteEntry(id: number): Promise<{ deleted: boolean; id: number }> {
  const { data } = await apiClient.delete<{ deleted: boolean; id: number }>(
    `/admin/cost-yield/entries/${id}`
  )
  return data
}

export default {
  getOverview,
  searchTargets,
  updateSettings,
  createEntry,
  updateEntry,
  deleteEntry
}
