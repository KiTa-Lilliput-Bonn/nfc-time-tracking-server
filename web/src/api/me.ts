import { api } from '@/api/client'
import type {
  Absence,
  AbsenceCredit,
  ClosureDay,
  HolidayCredit,
  MonthBalance,
  Schedule,
  TeamMeeting,
  TimeCorrection,
  ScheduleBoundSetting,
  HoursAccount,
  SaldoDay,
  VacationBalance,
  WorkPeriod,
} from '@/types/api'

export interface MeTimesResponse {
  from: string
  to: string
  work_periods: WorkPeriod[] | null
  worked_hours: number
  holidays?: HolidayCredit[] | null
  absence_credits?: AbsenceCredit[] | null
}

export interface MeScheduleResponse {
  from: string
  to: string
  schedules: Schedule[] | null
  team_meetings?: TeamMeeting[] | null
  /** Schichten der Kolleg*innen aus der eigenen Gruppe (ohne Abwesende). */
  colleagues?: ColleagueShift[] | null
  holidays?: NamedDay[] | null
  closures?: NamedDay[] | null
}

export interface ColleagueShift {
  user_id: number
  display_name: string
  schedule_date: string
  shift_start: string
  shift_end: string
}

export interface NamedDay {
  date: string
  name: string
}

export interface ScheduleGapItem {
  user_id: number
  display_name: string
  schedule_date: string
  shift_start: string
  shift_end: string
  iso_week_year: number
  iso_week: number
}

export interface OpenPunch {
  user_id: number
  display_name: string
  work_date: string
  punch_in: string
}

/** Hinweise: geplante Tage ohne Stempel und fehlendes „Gehen“ (letzte 14 Tage bis gestern). */
export interface AttentionResult {
  from: string
  through: string
  gaps: ScheduleGapItem[]
  open_punches: OpenPunch[]
}

export async function fetchMeAttention() {
  const { data } = await api.get<AttentionResult>('/me/attention')
  return { ...data, gaps: data.gaps ?? [], open_punches: data.open_punches ?? [] }
}

export interface MeAbsencesResponse {
  from: string
  to: string
  absences: Absence[] | null
}

export interface MeCorrectionsResponse {
  from: string
  to: string
  corrections: TimeCorrection[] | null
}

export async function fetchMeTimes(from: string, to: string) {
  const { data } = await api.get<MeTimesResponse>('/me/times', { params: { from, to } })
  return {
    ...data,
    work_periods: data.work_periods ?? [],
    holidays: data.holidays ?? [],
    absence_credits: data.absence_credits ?? [],
  }
}

export async function fetchMeBalance(month: number, year: number) {
  const { data } = await api.get<MonthBalance>('/me/balance', { params: { month, year } })
  return data
}

export async function fetchMeHoursAccount() {
  const { data } = await api.get<HoursAccount>('/me/hours-account')
  return data
}

export async function fetchMeDays(from: string, to: string) {
  const { data } = await api.get<{ days: SaldoDay[] | null; counted_through: string }>('/me/days', {
    params: { from, to },
  })
  return { days: data.days ?? [], counted_through: data.counted_through }
}

export async function fetchMeVacation() {
  const { data } = await api.get<VacationBalance>('/me/vacation')
  return data
}

export async function fetchMeProfile() {
  const { data } = await api.get<{ fixed_non_work_weekdays?: number[] }>('/me/profile')
  return data
}

export async function fetchMeScheduleBound() {
  const { data } = await api.get<{ schedule_bound: ScheduleBoundSetting[] | null }>('/me/schedule-bound')
  return data.schedule_bound ?? []
}

/** Schließtage (GET erlaubt für alle eingeloggten Nutzer). */
export async function fetchClosureDaysForMe() {
  const { data } = await api.get<{ closure_days: ClosureDay[] | null }>('/closure-days')
  return data.closure_days ?? []
}

export async function fetchMeSchedule(from: string, to: string) {
  const { data } = await api.get<MeScheduleResponse>('/me/schedule', { params: { from, to } })
  return {
    ...data,
    schedules: data.schedules ?? [],
    team_meetings: data.team_meetings ?? [],
    colleagues: data.colleagues ?? [],
    holidays: data.holidays ?? [],
    closures: data.closures ?? [],
  }
}

export async function fetchMeAbsences(from: string, to: string) {
  const { data } = await api.get<MeAbsencesResponse>('/me/absences', { params: { from, to } })
  return {
    ...data,
    absences: data.absences ?? [],
  }
}

export async function fetchMeCorrections(from: string, to: string) {
  const { data } = await api.get<MeCorrectionsResponse>('/me/corrections', { params: { from, to } })
  return {
    ...data,
    corrections: data.corrections ?? [],
  }
}
