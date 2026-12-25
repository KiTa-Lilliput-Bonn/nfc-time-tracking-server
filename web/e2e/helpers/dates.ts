/**
 * Rolling anchors for the current ISO week (Playwright: timezoneId UTC, TZ=UTC).
 * Schedule UI shows Mon–Fri only; E2E_SCHEDULE_DATE is clamped to that range.
 */
function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

function toIsoDateLocal(d: Date): string {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}

function startOfISOWeek(d: Date): Date {
  const x = new Date(d)
  const day = x.getDay()
  const diff = day === 0 ? -6 : 1 - day
  x.setDate(x.getDate() + diff)
  x.setHours(0, 0, 0, 0)
  return x
}

/** Schedule grid is Mo–Fr; Sat/Sun → previous Friday. */
function clampToScheduleWeekday(d: Date): Date {
  const x = new Date(d)
  const day = x.getDay()
  if (day === 0) x.setDate(x.getDate() - 2)
  else if (day === 6) x.setDate(x.getDate() - 1)
  return x
}

function isoWeekAndYear(d: Date): { year: number; week: number } {
  const x = new Date(d.getFullYear(), d.getMonth(), d.getDate())
  const day = (x.getDay() + 6) % 7
  x.setDate(x.getDate() - day + 3)
  const isoYear = x.getFullYear()
  const jan4 = new Date(isoYear, 0, 4)
  const jan4Day = (jan4.getDay() + 6) % 7
  const week1Mon = new Date(jan4)
  week1Mon.setDate(jan4.getDate() - jan4Day)
  const diff = Math.round((x.getTime() - week1Mon.getTime()) / 86400000)
  const week = 1 + Math.floor(diff / 7)
  return { year: isoYear, week }
}

const today = new Date()
today.setHours(0, 0, 0, 0)
const weekMonday = startOfISOWeek(today)
/** Latest day in the current ISO week that is not after today (API rejects future work_date). */
const anchor = today.getTime() < weekMonday.getTime() ? weekMonday : today
const { year: isoYear, week: isoWeek } = isoWeekAndYear(anchor)

export const E2E_YEAR = anchor.getFullYear()
export const E2E_MONTH = anchor.getMonth() + 1
export const E2E_WORK_DATE = toIsoDateLocal(anchor)
export const E2E_ABSENCE_DATE = E2E_WORK_DATE
/** Ostersonntag (gregorianisch), wie timecalc.easterDate im Server. */
function easterSunday(year: number): Date {
  const a = year % 19
  const b = Math.floor(year / 100)
  const c = year % 100
  const d = Math.floor(b / 4)
  const e = b % 4
  const f = Math.floor((b + 8) / 25)
  const g = Math.floor((b - f + 1) / 3)
  const h = (19 * a + b - d - g + 15) % 30
  const i = Math.floor(c / 4)
  const k = c % 4
  const l = (32 + 2 * e + 2 * i - h - k) % 7
  const m = Math.floor((a + 11 * h + 22 * l) / 451)
  const month = Math.floor((h + l - 7 * m + 114) / 31)
  const day = ((h + l - 7 * m + 114) % 31) + 1
  return new Date(year, month - 1, day)
}

/**
 * NRW-Feiertage und Brauchtumstage wie timecalc.GenerateNRWHolidays. Im Dienstplan sind diese Tage
 * gesperrt, daher darf E2E_SCHEDULE_DATE keiner davon sein (z. B. Heiligabend).
 */
function isNrwHoliday(d: Date): boolean {
  const y = d.getFullYear()
  const md = `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
  if (['01-01', '05-01', '10-03', '11-01', '12-24', '12-25', '12-26', '12-31'].includes(md)) return true
  const easter = easterSunday(y)
  const iso = toIsoDateLocal(d)
  return [-48, -2, 1, 39, 50, 60].some((offset) => {
    const x = new Date(easter)
    x.setDate(x.getDate() + offset)
    return toIsoDateLocal(x) === iso
  })
}

/** Letzter Mo–Fr-Tag ≤ heute in dieser Woche, der kein Feiertag ist (Dienstplan-Raster hat kein Wochenende). */
function scheduleDate(): Date {
  const x = clampToScheduleWeekday(anchor)
  const candidate = new Date(x)
  while (candidate.getTime() >= weekMonday.getTime()) {
    if (!isNrwHoliday(candidate)) return candidate
    candidate.setDate(candidate.getDate() - 1)
  }
  // Ganze Woche bis heute Feiertage: auf den nächsten freien Werktag dieser Woche ausweichen.
  const next = new Date(x)
  for (let n = 0; n < 5 && (isNrwHoliday(next) || next.getDay() === 0 || next.getDay() === 6); n++) {
    next.setDate(next.getDate() + 1)
  }
  return next
}

export const E2E_SCHEDULE_DATE = toIsoDateLocal(scheduleDate())

/**
 * Letzter Werktag (Mo–Fr) vor heute, der kein NRW-Feiertag oder Brauchtumstag ist. An Feiertagen
 * gibt es keine Dienstplan-Lücken; „gestern“ ist z. B. am 25.12. Heiligabend und am Montag Sonntag.
 */
function lastWorkdayBeforeAnchor(): Date {
  const x = new Date(anchor)
  do {
    x.setDate(x.getDate() - 1)
  } while (x.getDay() === 0 || x.getDay() === 6 || isNrwHoliday(x))
  return x
}

const gapDay = lastWorkdayBeforeAnchor()
/** Letzter Werktag vor heute ohne Feiertag (UTC): für Dienstplan-Lücken und Schicht-Warnungen. */
export const E2E_GAP_DATE = toIsoDateLocal(gapDay)
export const E2E_ALERT_DATE = E2E_GAP_DATE
/** Wie viele Wochen E2E_GAP_DATE vor der aktuellen Woche liegt (0 = diese Woche). */
export const E2E_GAP_WEEKS_BACK = Math.round(
  (weekMonday.getTime() - startOfISOWeek(gapDay).getTime()) / (7 * 86400000),
)
export const E2E_WEEK_YEAR = isoYear
export const E2E_WEEK = isoWeek

export function germanDateFromIso(iso: string): string {
  const [y, m, d] = iso.split('-')
  return `${d}.${m}.${y}`
}
