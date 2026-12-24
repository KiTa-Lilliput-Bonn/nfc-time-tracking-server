<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { fetchMeAbsences, fetchMeDays, fetchMeSchedule, type ColleagueShift, type NamedDay } from '@/api/me'
import { addDays, isoWeekAndYear, startOfISOWeek, toISODateLocal } from '@/utils/dates'
import { formatHoursHM } from '@/utils/hours'
import { ABSENCE_LABEL } from '@/utils/absenceLabels'
import { teamMeetingBarTag } from '@/utils/teamMeetingLabel'
import { shortDayLabel, shortRangeLabel } from '@/utils/requestLabels'
import type { Absence, Schedule, TeamMeeting } from '@/types/api'

/** Mein Dienstplan: eine Karte je Tag, mit wem ich arbeite, Feiertage, Teamsitzungen und Wochensumme. */
const weekStart = ref(startOfISOWeek(new Date()))
const todayISO = toISODateLocal(new Date())
const loading = ref(false)
const err = ref('')

const schedules = ref<Schedule[]>([])
const colleagues = ref<ColleagueShift[]>([])
const holidays = ref<NamedDay[]>([])
const closures = ref<NamedDay[]>([])
const meetings = ref<TeamMeeting[]>([])
const absences = ref<Absence[]>([])
const targetHours = ref<number | null>(null)

const next = ref<{ schedules: Schedule[]; holidays: NamedDay[]; closures: NamedDay[] } | null>(null)

const week = computed(() => isoWeekAndYear(weekStart.value))
const nextWeekNo = computed(() => isoWeekAndYear(addDays(weekStart.value, 7)).week)
const rangeLabel = computed(() =>
  shortRangeLabel(toISODateLocal(weekStart.value), toISODateLocal(addDays(weekStart.value, 4))),
)

function minutes(a: string, b: string): number {
  const [h1, m1] = a.split(':').map(Number)
  const [h2, m2] = b.split(':').map(Number)
  return Math.max(0, h2 * 60 + m2 - (h1 * 60 + m1))
}

function firstName(n: string): string {
  return n.split(' ')[0]
}

interface DayCard {
  date: string
  label: string
  isToday: boolean
  shift: Schedule | null
  holiday: string
  closure: string
  absence: string
  mates: string[]
  meetings: string[]
}

const days = computed((): DayCard[] => {
  const out: DayCard[] = []
  for (let i = 0; i < 7; i++) {
    const ds = toISODateLocal(addDays(weekStart.value, i))
    const shift = schedules.value.find((s) => s.schedule_date.slice(0, 10) === ds) ?? null
    if (i >= 5 && !shift) continue
    const abs = absences.value.find((a) => a.absence_date.slice(0, 10) === ds)
    out.push({
      date: ds,
      label: shortDayLabel(ds),
      isToday: ds === todayISO,
      shift,
      holiday: holidays.value.find((h) => h.date === ds)?.name ?? '',
      closure: closures.value.find((c) => c.date === ds)?.name ?? '',
      absence: abs ? ABSENCE_LABEL[abs.absence_type] + (abs.half_day ? ' (½ Tag)' : '') : '',
      mates: colleagues.value
        .filter((c) => c.schedule_date === ds)
        .sort((a, b) => a.shift_start.localeCompare(b.shift_start))
        .map((c) => `${firstName(c.display_name)} ${c.shift_start}–${c.shift_end}`),
      meetings: meetings.value
        .filter((m) => m.meeting_date.slice(0, 10) === ds)
        .map((m) => `${m.kind === 'other' ? teamMeetingBarTag(m) : 'Teamsitzung'} ${m.time_start}–${m.time_end}`),
    })
  }
  return out
})

const plannedMinutes = computed(() => schedules.value.reduce((s, x) => s + minutes(x.shift_start, x.shift_end), 0))

const nextSummary = computed(() => {
  const n = next.value
  if (!n) return ''
  const parts: string[] = []
  if (n.closures.length) {
    const ds = n.closures.map((c) => c.date).sort()
    parts.push(`Schließzeit ${shortRangeLabel(ds[0], ds[ds.length - 1])}`)
  }
  const sh = [...n.schedules].sort((a, b) => a.schedule_date.localeCompare(b.schedule_date))
  if (sh.length) {
    const f = sh[0]
    parts.push(`${sh.length} ${sh.length === 1 ? 'Dienst' : 'Dienste'}, ab ${shortDayLabel(f.schedule_date)} ${f.shift_start}–${f.shift_end}`)
  } else if (!n.closures.length) {
    parts.push('noch nichts geplant')
  }
  return parts.join(' · ')
})

async function load() {
  loading.value = true
  err.value = ''
  const from = toISODateLocal(weekStart.value)
  const to = toISODateLocal(addDays(weekStart.value, 6))
  const nFrom = toISODateLocal(addDays(weekStart.value, 7))
  const nTo = toISODateLocal(addDays(weekStart.value, 13))
  try {
    const [sch, abs, dd, nx] = await Promise.all([
      fetchMeSchedule(from, to),
      fetchMeAbsences(from, to).catch(() => ({ absences: [] as Absence[] })),
      fetchMeDays(from, to).catch(() => null),
      fetchMeSchedule(nFrom, nTo).catch(() => null),
    ])
    schedules.value = sch.schedules
    colleagues.value = sch.colleagues
    holidays.value = sch.holidays
    closures.value = sch.closures
    meetings.value = sch.team_meetings
    absences.value = abs.absences ?? []
    // Soll ohne Tage, die schon gutgeschrieben sind (Feiertag, Urlaub, Schließtag): das bleibt zu arbeiten.
    targetHours.value = dd
      ? (dd.days ?? []).reduce((s, d) => s + Math.max(0, (d.target_hours || 0) - (d.credit_hours || 0)), 0)
      : null
    next.value = nx ? { schedules: nx.schedules, holidays: nx.holidays, closures: nx.closures } : null
  } catch {
    err.value = 'Dienstplan konnte nicht geladen werden.'
  } finally {
    loading.value = false
  }
}

function shiftWeek(n: number) {
  weekStart.value = addDays(weekStart.value, 7 * n)
}

onMounted(load)
watch(weekStart, load)
</script>

<template>
  <div class="sched" data-testid="my-schedule">
    <header class="head">
      <button type="button" class="nav-btn" aria-label="Vorherige Woche" @click="shiftWeek(-1)">‹</button>
      <div class="head-mid">
        <strong>KW {{ week.week }}</strong>
        <span class="sub">{{ rangeLabel }}</span>
      </div>
      <button type="button" class="nav-btn" aria-label="Nächste Woche" @click="shiftWeek(1)">›</button>
    </header>
    <button
      v-if="toISODateLocal(weekStart) !== toISODateLocal(startOfISOWeek(new Date()))"
      type="button"
      class="this-week"
      @click="weekStart = startOfISOWeek(new Date())"
    >
      Zur aktuellen Woche
    </button>
    <p v-if="err" class="err">{{ err }}</p>
    <p v-if="loading && !days.length" class="muted">Laden…</p>

    <div class="days">
      <article
        v-for="d in days"
        :key="d.date"
        class="day"
        :class="{ 'day--today': d.isToday, 'day--holiday': d.holiday || d.closure, 'day--off': !d.shift && !d.holiday && !d.closure }"
        :data-testid="`my-schedule-day-${d.date}`"
      >
        <div class="day-head">
          <span class="day-label">{{ d.label }}</span>
          <span v-if="d.isToday" class="today-pill">Heute</span>
        </div>
        <template v-if="d.holiday">
          <p class="day-special">Feiertag · {{ d.holiday }}</p>
        </template>
        <template v-else-if="d.closure">
          <p class="day-special">Schließtag · {{ d.closure }}</p>
        </template>
        <template v-else>
          <p v-if="d.shift" class="day-time">{{ d.shift.shift_start }}–{{ d.shift.shift_end }}</p>
          <p v-else-if="!d.absence" class="day-free">frei</p>
          <p v-if="d.absence" class="day-absence">{{ d.absence }}</p>
          <p v-if="d.shift && d.mates.length" class="day-line">Mit dir: {{ d.mates.join(', ') }}</p>
          <p v-else-if="d.shift" class="day-line muted">Niemand sonst aus deiner Gruppe eingeplant</p>
          <p v-for="m in d.meetings" :key="m" class="day-line day-meeting">{{ m }}</p>
        </template>
      </article>
    </div>

    <section class="sum">
      <span class="label">Diese Woche geplant</span>
      <strong class="sum-value">
        {{ formatHoursHM(plannedMinutes / 60) }}
        <template v-if="targetHours != null"> von {{ formatHoursHM(targetHours) }} Soll</template>
      </strong>
    </section>

    <button type="button" class="next" data-testid="my-schedule-next" @click="shiftWeek(1)">
      <span class="label">Nächste Woche (KW {{ nextWeekNo }})</span>
      <span class="sub">{{ nextSummary }}</span>
    </button>
  </div>
</template>

<style scoped>
.sched {
  display: flex;
  flex-direction: column;
  gap: 0.85rem;
  max-width: 1100px;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 0.5rem;
}
.head-mid {
  display: flex;
  flex-direction: column;
  align-items: center;
}
.nav-btn {
  width: 2.5rem;
  height: 2.5rem;
  border: none;
  border-radius: 8px;
  background: #f1f5f9;
  font-size: 1.4rem;
  line-height: 1;
  cursor: pointer;
  color: #0f172a;
}
.this-week {
  align-self: center;
  border: none;
  background: none;
  color: #047857;
  font-weight: 600;
  cursor: pointer;
}
.days {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
  gap: 0.75rem;
}
.day {
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 0.8rem 0.9rem;
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
}
.day--today {
  border: 2px solid #047857;
}
.day--holiday {
  background: #eef2ff;
  border-color: #c7d2fe;
}
.day--off {
  background: #f8fafc;
}
.day-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.day-label {
  font-weight: 600;
  color: #334155;
  font-size: 0.9rem;
}
.today-pill {
  font-size: 0.72rem;
  font-weight: 700;
  color: #fff;
  background: #047857;
  border-radius: 999px;
  padding: 0.1rem 0.5rem;
}
.day p {
  margin: 0;
}
.day-time {
  font-size: 1.25rem;
  font-weight: 700;
  color: #0f172a;
}
.day-free {
  color: #94a3b8;
}
.day-special {
  color: #3730a3;
  font-weight: 600;
}
.day-absence {
  color: #1d4ed8;
  font-weight: 600;
}
.day-line {
  font-size: 0.82rem;
  color: #475569;
}
.day-meeting {
  color: #92400e;
}
.sum {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.25rem 1rem;
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 0.85rem 1rem;
}
.sum-value {
  white-space: nowrap;
}
.next {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 0.2rem;
  border: 1px dashed #cbd5e1;
  background: transparent;
  border-radius: 12px;
  padding: 0.85rem 1rem;
  text-align: left;
  font: inherit;
  cursor: pointer;
}
.label {
  font-size: 0.82rem;
  color: #64748b;
  font-weight: 600;
}
.sub {
  font-size: 0.82rem;
  color: #64748b;
}
.muted {
  color: #94a3b8;
}
.err {
  color: #b91c1c;
  margin: 0;
}
@media (max-width: 768px) {
  .days {
    grid-template-columns: 1fr;
  }
}
</style>
