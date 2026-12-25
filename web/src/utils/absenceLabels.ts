import type { Absence } from '@/types/api'

export const ABSENCE_LABEL: Record<Absence['absence_type'], string> = {
  sick: 'krank',
  vacation: 'Urlaub',
  other: 'abwesend',
  compensation_day: 'Ausgleichstag',
  child_sick: 'Kind krank',
}
