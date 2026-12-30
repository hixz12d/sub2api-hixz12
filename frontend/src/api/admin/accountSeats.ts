/**
 * 固定分号（Account Seats）管理端接口
 */

import { apiClient } from '../client'

export type SeatMode = 'off' | 'preview' | 'on'
export type SeatAccountRole = '' | 'shared' | 'dedicated'

export interface SeatGroup {
  id: number
  name: string
  mode: SeatMode
  accounts: number
}

export interface SeatAccount {
  id: number
  name: string
  role: SeatAccountRole
  locked: boolean
  active: boolean
  schedulable: boolean
  limited_until?: string
  session_utilization: number
  weekly_utilization: number
  session_reset_at?: string
  weekly_reset_at?: string
  weekly_capacity: number
  /** 用过或名单上有它的客户数，永久累计 */
  people: number
}

export interface Seat {
  user_id: number
  account_id: number
  position: number
  locked: boolean
  created_at: string
  /** 在这个合用号上已用满本周份额，暂停新对话 */
  over_share: boolean
}

export interface SeatEvent {
  id: number
  user_id: number
  account_id: number
  action: string
  created_at: string
}

export interface SeatUserView {
  id: number
  email: string
  username: string
  heavy: boolean
  weekly_usage: number
  satisfaction: number
  last_used_at?: string
  seats: Seat[]
}

export interface SeatOverview {
  group: SeatGroup
  accounts: SeatAccount[]
  users: SeatUserView[]
  events: SeatEvent[]
  /** 变更记录里提到、但现在没有号的客户 */
  user_names: Record<number, string>
  /** 合用号最多能见的客户数 */
  shared_limit: number
}

const BASE = '/admin/account-seats'

/** 获取支持固定分号的分组列表 */
export async function listGroups(options?: { signal?: AbortSignal }): Promise<SeatGroup[]> {
  const { data } = await apiClient.get<SeatGroup[]>(BASE, {
    signal: options?.signal
  })
  return data ?? []
}

/** 获取指定分组的固定分号概览 */
export async function getOverview(
  groupId: number,
  options?: { signal?: AbortSignal }
): Promise<SeatOverview> {
  const { data } = await apiClient.get<SeatOverview>(`${BASE}/${groupId}`, {
    signal: options?.signal
  })
  return data
}

/** 切换分组的固定分号模式（返回最新概览） */
export async function setMode(groupId: number, mode: SeatMode): Promise<SeatOverview> {
  const { data } = await apiClient.put<SeatOverview>(`${BASE}/${groupId}/mode`, { mode })
  return data
}

/** 立即重新计算名单（返回最新概览） */
export async function replan(groupId: number): Promise<SeatOverview> {
  const { data } = await apiClient.post<SeatOverview>(`${BASE}/${groupId}/replan`)
  return data
}

/** 手动给客户指定账号（自动锁定，返回最新概览） */
export async function assignSeat(
  groupId: number,
  payload: { user_id: number; account_id: number }
): Promise<SeatOverview> {
  const { data } = await apiClient.post<SeatOverview>(`${BASE}/${groupId}/seats`, payload)
  return data
}

/** 从客户名单中移除账号（返回最新概览） */
export async function removeSeat(
  groupId: number,
  payload: { user_id: number; account_id: number }
): Promise<SeatOverview> {
  const { data } = await apiClient.post<SeatOverview>(`${BASE}/${groupId}/seats/remove`, payload)
  return data
}

/** 锁定或解锁客户名单中的账号（返回最新概览） */
export async function lockSeat(
  groupId: number,
  payload: { user_id: number; account_id: number; locked: boolean }
): Promise<SeatOverview> {
  const { data } = await apiClient.post<SeatOverview>(`${BASE}/${groupId}/seats/lock`, payload)
  return data
}

/** 修改账号类型或锁定状态（返回最新概览） */
export async function updateAccount(
  groupId: number,
  payload: { account_id: number; role: SeatAccountRole; locked: boolean }
): Promise<SeatOverview> {
  const { data } = await apiClient.post<SeatOverview>(`${BASE}/${groupId}/accounts`, payload)
  return data
}

export const accountSeatsAPI = {
  listGroups,
  getOverview,
  setMode,
  replan,
  assignSeat,
  removeSeat,
  lockSeat,
  updateAccount
}

export default accountSeatsAPI
