import { api } from '@/api/client'
import type { ChildSickBalance, ChildSickRule } from '@/types/api'

export async function fetchMyChildSick(year?: number) {
  const { data } = await api.get<ChildSickBalance>('/me/child-sick', { params: year ? { year } : {} })
  return data
}

export async function fetchEmployeeChildSick(employeeId: number, year?: number) {
  const { data } = await api.get<ChildSickBalance>(`/employees/${employeeId}/child-sick`, {
    params: year ? { year } : {},
  })
  return data
}

export async function putEmployeeChildSickProfile(
  employeeId: number,
  body: { year: number; children: number; single_parent: boolean },
) {
  const { data } = await api.put<ChildSickBalance>(`/employees/${employeeId}/child-sick-profile`, body)
  return data
}

export async function deleteEmployeeChildSickProfile(employeeId: number, year: number) {
  await api.delete(`/employees/${employeeId}/child-sick-profile/${year}`)
}

export interface ChildSickRulesResponse {
  rules: ChildSickRule[]
  defaults: ChildSickRule[]
}

export async function fetchChildSickRules() {
  const { data } = await api.get<ChildSickRulesResponse>('/child-sick/rules')
  return data
}

export async function putChildSickRules(rules: ChildSickRule[]) {
  const { data } = await api.put<ChildSickRulesResponse>('/child-sick/rules', { rules })
  return data
}
