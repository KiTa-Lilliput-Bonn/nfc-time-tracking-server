import type { ChangeRequest } from '@/types/api'
import { requestKindLabel } from '@/utils/changeRequests'

const WEEKDAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']

/** „Mo 21.12.“ */
export function shortDayLabel(iso: string): string {
  const [y, m, d] = iso.slice(0, 10).split('-').map(Number)
  const dt = new Date(y, m - 1, d)
  return `${WEEKDAYS[dt.getDay()]} ${String(d).padStart(2, '0')}.${String(m).padStart(2, '0')}.`
}

/** „11.–15.01.“ bzw. „28.12.–02.01.“ bzw. „11.01.“ */
export function shortRangeLabel(from: string, to: string): string {
  const [, m1, d1] = from.slice(0, 10).split('-')
  const [, m2, d2] = to.slice(0, 10).split('-')
  if (from.slice(0, 10) === to.slice(0, 10)) return `${d1}.${m1}.`
  if (m1 === m2) return `${d1}.–${d2}.${m2}.`
  return `${d1}.${m1}.–${d2}.${m2}.`
}

/** Kurzbeschreibung eines Antrags: „Urlaub 11.–15.01.“ / „Zeit korrigieren, Mo 21.12.“ */
export function requestTitle(r: ChangeRequest): string {
  if ((r.kind === 'vacation' || r.kind === 'child_sick') && r.date_from && r.date_to) {
    return `${requestKindLabel[r.kind]} ${shortRangeLabel(r.date_from, r.date_to)}`
  }
  if (r.work_date) return `${requestKindLabel[r.kind]}, ${shortDayLabel(r.work_date)}`
  return requestKindLabel[r.kind]
}

/** Liegt das Datum in einem offenen Antrag (dann keinen Hinweis mehr zeigen)? */
export function coveredByPendingRequest(requests: ChangeRequest[], iso: string): boolean {
  return requests.some((r) => {
    if (r.status !== 'pending') return false
    if (r.work_date && r.work_date.slice(0, 10) === iso) return true
    if (r.date_from && r.date_to) return r.date_from.slice(0, 10) <= iso && iso <= r.date_to.slice(0, 10)
    return false
  })
}


