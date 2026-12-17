import { apiClient } from './client'

export interface UpstreamWindow {
  utilization: number | null
  utilization_unknown?: boolean
  resets_at: string | null
}

interface UpstreamAccount {
  active: boolean
  schedulable: boolean
  quota: {
    five_hour: UpstreamWindow | null
    seven_day: UpstreamWindow | null
    updated_at: string | null
  } | null
  today: {
    requests: number
    tokens: number
    updated_at: string | null
  } | null
}

export interface UpstreamUsage {
  group: string
  accounts: UpstreamAccount[]
  fetched_at: string
}

export async function getUpstreamUsage(group: string, signal: AbortSignal) {
  const { data } = await apiClient.get<UpstreamUsage>('/usage/upstream', { params: { group }, signal })
  return data
}
