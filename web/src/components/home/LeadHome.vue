<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import Textarea from 'primevue/textarea'
import { useToast } from 'primevue/usetoast'
import { fetchEmployees } from '@/api/employees'
import { fetchGroups } from '@/api/groups'
import {
  fetchDashboardToday,
  fetchKibizWeek,
  fetchSchedulesForWeek,
  fetchShiftAlerts,
  fetchTeamAbsences,
  fetchTeamOverview,
  type DashboardToday,
  type TeamAbsence,
} from '@/api/management'
import { approveRequest, fetchRequests, rejectRequest } from '@/api/requests'
import { usePendingRequests } from '@/stores/pendingRequests'
import { useQuickSick } from '@/stores/quickSick'
import { useAuthStore } from '@/stores/auth'
import { balanceClass, formatDays, formatHoursHM } from '@/utils/hours'
import { formatGermanTime, isoWeekAndYear, shiftISOWeek, toISODateLocal } from '@/utils/dates'
import { getApiErrorMessage } from '@/utils/apiError'
import { KIBIZ_TOLERANCE_MIN, kibizShortfall } from '@/utils/kibiz'
import { ABSENCE_LABEL } from '@/utils/absenceLabels'
import { shortDayLabel, shortRangeLabel } from '@/utils/requestLabels'
import { requestKindLabel } from '@/utils/changeRequests'
import type { ChangeRequest, Employee, TeamOverviewRow, UserGroup } from '@/types/api'

/** Startseite der Leitung: oben was zu tun ist, rechts wer heute da ist, unten das Team. */
const auth = useAuthStore()
const router = useRouter()
const toast = useToast()
const pendingStore = usePendingRequests()
const quickSick = useQuickSick()

const loading = ref(true)
const err = ref('')
const todayISO = toISODateLocal(new Date())

const today = ref<DashboardToday | null>(null)
const employees = ref<Employee[]>([])
const groups = ref<UserGroup[]>([])
const overview = ref<TeamOverviewRow[]>([])
const pending = ref<ChangeRequest[]>([])
const teamAbsences = ref<TeamAbsence[]>([])
const shiftAlertsCount = ref(0)
const kibizItems = ref<{ key: string; title: string; detail: string; to: string }[]>([])
const nextWeekEmpty = ref<{ week: number; year: number } | null>(null)

const groupName = computed(() => new Map(groups.value.map((g) => [g.id, g.name])))
const empById = computed(() => new Map(employees.value.map((e) => [e.id, e])))
const overviewById = computed(() => new Map(overview.value.map((r) => [r.id, r])))

function hhmm(min: number): string {
  return formatHoursHM(min / 60)
}

// --- Anträge im Posteingang ---

const busyId = ref<number | null>(null)
const rejectTarget = ref<ChangeRequest | null>(null)
const rejectComment = ref('')
const rejectVisible = computed({
  get: () => rejectTarget.value != null,
  set: (v: boolean) => {
    if (!v) rejectTarget.value = null
  },
})

function requestHeadline(r: ChangeRequest): string {
  if ((r.kind === 'vacation' || r.kind === 'child_sick') && r.date_from && r.date_to) {
    const days = r.vacation_days != null ? ` (${formatDays(r.vacation_days)} ${r.vacation_days === 1 ? 'Tag' : 'Tage'})` : ''
    const what = r.kind === 'vacation' ? 'möchte Urlaub' : 'meldet Kind krank'
    return `${r.user_display_name} ${what}, ${shortRangeLabel(r.date_from, r.date_to)}${r.half_day ? ' (halber Tag)' : ''}${days}`
  }
  return `${r.user_display_name}: ${requestKindLabel[r.kind]}, ${r.work_date ? shortDayLabel(r.work_date) : ''}`
}

function requestContext(r: ChangeRequest): string {
  const parts: string[] = []
  if (r.kind === 'vacation' && r.date_from && r.date_to) {
    const row = overviewById.value.get(r.user_id)
    if (row && r.vacation_days != null && r.date_from.slice(0, 4) === String(new Date().getFullYear())) {
      parts.push(`Danach ${formatDays(row.vacation_free - r.vacation_days)} Tage frei`)
    }
  }
  if ((r.kind === 'vacation' || r.kind === 'child_sick') && r.date_from && r.date_to) {
    const gid = empById.value.get(r.user_id)?.group_id ?? null
    const others = new Set(
      teamAbsences.value
        .filter(
          (a) =>
            a.user_id !== r.user_id &&
            a.absence_date >= r.date_from!.slice(0, 10) &&
            a.absence_date <= r.date_to!.slice(0, 10) &&
            (gid == null || a.group_id === gid),
        )
        .map((a) => a.display_name),
    )
    const gname = gid != null ? groupName.value.get(gid) : null
    if (others.size === 0) parts.push(`im Zeitraum fehlt sonst niemand${gname ? ` aus ${gname}` : ''}`)
    else parts.push(`im Zeitraum fehlen auch: ${[...others].join(', ')}`)
  }
  if (r.kind === 'time_correction') {
    const a = (x?: string | null) => (x ? formatGermanTime(x) : '—')
    if (r.original_in && r.punch_in && a(r.original_in) !== a(r.punch_in)) parts.push(`Kommen ${a(r.original_in)} → ${a(r.punch_in)}`)
    if (a(r.original_out) !== a(r.punch_out)) parts.push(`Gehen ${a(r.original_out)} → ${a(r.punch_out)}`)
  }
  if (r.kind === 'time_entry') parts.push(`${r.punch_in ? formatGermanTime(r.punch_in) : '—'}–${r.punch_out ? formatGermanTime(r.punch_out) : '—'} nachtragen`)
  if (r.reason) parts.push(`„${r.reason}“`)
  return parts.join(' · ')
}

const myId = computed(() => auth.user?.id ?? 0)

async function approve(r: ChangeRequest) {
  busyId.value = r.id
  try {
    await approveRequest(r.id)
    toast.add({ severity: 'success', summary: 'Genehmigt', detail: requestHeadline(r), life: 6000 })
    await loadRequests()
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Genehmigen nicht möglich', detail: getApiErrorMessage(e), life: 12000 })
  } finally {
    busyId.value = null
  }
}

function openReject(r: ChangeRequest) {
  rejectComment.value = ''
  rejectTarget.value = r
}

async function confirmReject() {
  const r = rejectTarget.value
  if (!r || !rejectComment.value.trim()) return
  busyId.value = r.id
  try {
    await rejectRequest(r.id, rejectComment.value.trim())
    rejectTarget.value = null
    toast.add({ severity: 'success', summary: 'Abgelehnt', life: 6000 })
    await loadRequests()
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Ablehnen fehlgeschlagen', detail: getApiErrorMessage(e), life: 12000 })
  } finally {
    busyId.value = null
  }
}

async function loadRequests() {
  pending.value = await fetchRequests('pending').catch((): ChangeRequest[] => [])
  void pendingStore.refresh()
  const ranges = pending.value.filter((r) => r.date_from && r.date_to)
  if (ranges.length) {
    const from = ranges.map((r) => r.date_from!.slice(0, 10)).sort()[0]
    const to = ranges.map((r) => r.date_to!.slice(0, 10)).sort().reverse()[0]
    teamAbsences.value = await fetchTeamAbsences(from, to).catch((): TeamAbsence[] => [])
  }
}

// --- Fehlende Stempel ---

const missing = computed(() => {
  const a = today.value?.attention
  if (!a) return null
  const n = a.gaps.length + a.open_punches.length
  if (n === 0) return null
  const names: string[] = []
  for (const g of a.gaps.slice(0, 3)) names.push(`${g.display_name} ${shortDayLabel(g.schedule_date)} geplant, aber nicht gestempelt`)
  for (const p of a.open_punches.slice(0, 3)) names.push(`${p.display_name} ${shortDayLabel(p.work_date)} ohne „Gehen“`)
  return { n, detail: names.slice(0, 3).join(' · ') + (n > 3 ? ' …' : '') }
})

// --- KiBiz und Dienstplan der nächsten Woche ---

async function loadPlanning() {
  const now = new Date()
  const { year, week } = isoWeekAndYear(now)
  const next = shiftISOWeek(year, week, 1)
  const items: typeof kibizItems.value = []
  try {
    const kw = await fetchKibizWeek(year, week)
    for (const g of kw.groups) {
      if (!g.has_pattern) continue
      for (const d of g.days) {
        if (!d.open || d.date < todayISO) continue
        const s = kibizShortfall(d)
        // Tage ohne geplante Fachkraft-Stunden sind noch nicht geplant, nicht „knapp“.
        if (d.planned_fachkraft_min > 0 && s.fachkraft > KIBIZ_TOLERANCE_MIN) {
          items.push({
            key: `kibiz-${g.group_id}-${d.date}`,
            title: `${shortDayLabel(d.date)}: ${g.name} ${hhmm(s.fachkraft)} zu wenig Fachkraft`,
            detail: `geplant ${hhmm(d.planned_fachkraft_min)}, nötig laut KiBiz ${hhmm(d.need_fachkraft_min)}`,
            to: `/schedule?year=${year}&week=${week}`,
          })
        }
      }
    }
  } catch {
    // KiBiz ist optional (z. B. keine Sätze hinterlegt).
  }
  if (items.length > 3) {
    const rest = items.length - 2
    items.splice(2, items.length - 2, {
      key: 'kibiz-more',
      title: `${rest} weitere Tage mit zu wenig Fachkraft-Stunden`,
      detail: 'diese Woche laut KiBiz-Rechnung',
      to: `/schedule?year=${year}&week=${week}`,
    })
  }
  kibizItems.value = items
  try {
    const nw = await fetchSchedulesForWeek(next.year, next.week)
    nextWeekEmpty.value = (nw.schedules ?? []).length === 0 ? next : null
  } catch {
    nextWeekEmpty.value = null
  }
}

const todoCount = computed(
  () =>
    pending.value.length +
    (missing.value ? 1 : 0) +
    (shiftAlertsCount.value ? 1 : 0) +
    kibizItems.value.length +
    (nextWeekEmpty.value ? 1 : 0),
)

// --- Heute im Haus ---

const childrenTotals = computed(() => {
  const g = today.value?.groups ?? []
  return {
    present: g.reduce((s, x) => s + x.children_present, 0),
    total: g.reduce((s, x) => s + x.children_total, 0),
  }
})

function untilLabel(until: string): string {
  if (!until || until === todayISO) return ''
  return ` bis ${shortDayLabel(until).slice(3)}`
}

// --- Team-Tabelle ---

const groupFilter = ref<number | 'all'>('all')
const showCalcHelp = ref(false)

const sortedGroups = computed(() => [...groups.value].sort((a, b) => a.sort_order - b.sort_order || a.id - b.id))

interface TeamRow {
  id: number
  name: string
  group: string
  balance: number
  vacFree: number
  vacTotal: number
  vacTaken: number
  vacPlanned: number
  status: string
  statusTone: 'in' | 'away' | 'none'
}

const teamRows = computed((): TeamRow[] => {
  const present = new Map((today.value?.present ?? []).map((p) => [p.user_id, p]))
  const absent = new Map((today.value?.absent ?? []).map((a) => [a.user_id, a]))
  return overview.value
    .filter((r) => {
      if (groupFilter.value === 'all') return true
      return empById.value.get(r.id)?.group_id === groupFilter.value
    })
    .map((r) => {
      const e = empById.value.get(r.id)
      const p = present.get(r.id)
      const a = absent.get(r.id)
      const vacTotal = (r.vacation_opening_days ?? 0) + r.vacation_carryover + r.vacation_entitlement
      let status = '—'
      let statusTone: TeamRow['statusTone'] = 'none'
      if (p) {
        status = p.since ? `da seit ${formatGermanTime(p.since)}` : 'da'
        statusTone = 'in'
      } else if (a) {
        status = ABSENCE_LABEL[a.absence_type] + (a.half_day ? ' (½)' : '')
        statusTone = 'away'
      }
      return {
        id: r.id,
        name: r.display_name,
        group: e?.group_id != null ? (groupName.value.get(e.group_id) ?? '') : '',
        balance: r.hours_balance,
        vacFree: r.vacation_free,
        vacTotal,
        vacTaken: r.vacation_taken,
        vacPlanned: r.vacation_planned,
        status,
        statusTone,
      }
    })
    .sort((a, b) => a.name.localeCompare(b.name, 'de'))
})

function pct(part: number, total: number): string {
  if (total <= 0) return '0%'
  return `${Math.max(0, Math.min(100, (100 * part) / total))}%`
}

async function loadToday() {
  today.value = await fetchDashboardToday()
}

async function load() {
  loading.value = true
  err.value = ''
  try {
    const [emps, grps, ov, sa] = await Promise.all([
      fetchEmployees().catch((): Employee[] => []),
      fetchGroups().catch((): UserGroup[] => []),
      fetchTeamOverview(new Date().getFullYear()).catch(() => ({ rows: [] as TeamOverviewRow[], as_of: '' })),
      fetchShiftAlerts().catch(() => ({ count: 0 })),
      loadToday().catch(() => {
        err.value = '„Heute im Haus“ konnte nicht geladen werden.'
      }),
      loadRequests(),
    ])
    employees.value = emps
    groups.value = grps
    overview.value = ov.rows
    shiftAlertsCount.value = sa.count
  } finally {
    loading.value = false
  }
  void loadPlanning()
}

watch(
  () => quickSick.savedTick,
  () => void loadToday().catch(() => undefined),
)

function openEmployee(id: number) {
  void router.push({ name: 'employee-detail', params: { id: String(id) } })
}

onMounted(load)
</script>

<template>
  <div class="lead">
    <p v-if="err" class="err">{{ err }}</p>
    <p v-if="loading" class="muted">Laden…</p>
    <template v-else>
      <div class="top">
        <section class="card todo" data-testid="lead-todo">
          <header class="card-head">
            <h2>Zu erledigen</h2>
            <span v-if="todoCount" class="count">{{ todoCount }}</span>
          </header>
          <p v-if="!todoCount" class="empty">Alles erledigt. Keine offenen Anträge, keine fehlenden Stempel.</p>
          <ul v-else class="todo-list">
            <li v-for="r in pending" :key="`req-${r.id}`" class="todo-item" data-testid="lead-todo-request">
              <span class="dot dot--req" aria-hidden="true" />
              <div class="todo-text">
                <strong>{{ requestHeadline(r) }}</strong>
                <span class="todo-detail">{{ requestContext(r) }}</span>
              </div>
              <div v-if="r.user_id !== myId" class="todo-actions">
                <Button
                  label="Ablehnen"
                  size="small"
                  severity="secondary"
                  outlined
                  :disabled="busyId === r.id"
                  @click="openReject(r)"
                />
                <Button
                  label="Genehmigen"
                  size="small"
                  :loading="busyId === r.id"
                  data-testid="lead-todo-approve"
                  @click="approve(r)"
                />
              </div>
              <RouterLink v-else to="/requests" class="todo-link">Eigener Antrag</RouterLink>
            </li>
            <li v-if="missing" class="todo-item" data-testid="dashboard-schedule-gaps-warn">
              <span class="dot dot--warn" aria-hidden="true" />
              <div class="todo-text">
                <strong>{{ missing.n === 1 ? '1 fehlender Stempel' : `${missing.n} fehlende Stempel` }}</strong>
                <span class="todo-detail">{{ missing.detail }}</span>
              </div>
              <RouterLink :to="{ name: 'schedule-gaps' }" class="todo-link">Ansehen</RouterLink>
            </li>
            <li v-if="shiftAlertsCount" class="todo-item" data-testid="dashboard-shift-alerts-warn">
              <span class="dot dot--warn" aria-hidden="true" />
              <div class="todo-text">
                <strong>{{ shiftAlertsCount === 1 ? '1 Tag' : `${shiftAlertsCount} Tage` }} mit auffälligen Arbeitszeiten</strong>
                <span class="todo-detail">Ungewöhnlich lange oder späte Arbeitstage prüfen</span>
              </div>
              <RouterLink :to="{ name: 'shift-alerts' }" class="todo-link">Ansehen</RouterLink>
            </li>
            <li v-for="k in kibizItems" :key="k.key" class="todo-item" data-testid="lead-todo-kibiz">
              <span class="dot dot--warn" aria-hidden="true" />
              <div class="todo-text">
                <strong>{{ k.title }}</strong>
                <span class="todo-detail">{{ k.detail }}</span>
              </div>
              <RouterLink :to="k.to" class="todo-link">Im Dienstplan öffnen</RouterLink>
            </li>
            <li v-if="nextWeekEmpty" class="todo-item" data-testid="lead-todo-next-week">
              <span class="dot dot--info" aria-hidden="true" />
              <div class="todo-text">
                <strong>Dienstplan KW {{ nextWeekEmpty.week }} ist noch leer</strong>
                <span class="todo-detail">Vorwoche kopieren oder neu planen</span>
              </div>
              <RouterLink :to="`/schedule?year=${nextWeekEmpty.year}&week=${nextWeekEmpty.week}`" class="todo-link">
                Planen
              </RouterLink>
            </li>
          </ul>
        </section>

        <section class="card house" data-testid="lead-today">
          <header class="card-head">
            <h2>Heute im Haus</h2>
          </header>
          <div class="house-stats">
            <div>
              <span class="house-num">{{ today?.present.length ?? 0 }}</span>
              <span class="house-label">Mitarbeitende da</span>
            </div>
            <div>
              <span class="house-num">{{ childrenTotals.present }}</span>
              <span class="house-label">von {{ childrenTotals.total }} Kindern da</span>
            </div>
          </div>
          <ul v-if="today?.absent.length" class="absent">
            <li v-for="a in today.absent" :key="a.user_id">
              <span>{{ a.display_name }}</span>
              <span class="absent-type" :class="`absent-type--${a.absence_type}`"
                >{{ ABSENCE_LABEL[a.absence_type] }}{{ a.half_day ? ' (½)' : '' }}{{ untilLabel(a.until) }}</span
              >
            </li>
          </ul>
          <p v-else class="sub">Niemand fehlt heute.</p>
          <ul v-if="today?.groups.length" class="groups">
            <li v-for="g in today.groups" :key="g.id">
              <span>{{ g.name }}</span>
              <span class="sub">
                {{ g.children_present }} von {{ g.children_total }} Kindern<template v-if="g.children_reported">
                  · {{ g.children_reported }} gemeldet</template
                >
              </span>
            </li>
          </ul>
          <button type="button" class="link-btn" data-testid="lead-quick-sick" @click="quickSick.open()">
            + Krankmeldung eintragen
          </button>
        </section>
      </div>

      <section class="card team" data-testid="lead-team">
        <header class="card-head">
          <h2>Team</h2>
          <div class="chips">
            <button
              type="button"
              class="chip"
              :class="{ 'chip--active': groupFilter === 'all' }"
              @click="groupFilter = 'all'"
            >
              Alle
            </button>
            <button
              v-for="g in sortedGroups"
              :key="g.id"
              type="button"
              class="chip"
              :class="{ 'chip--active': groupFilter === g.id }"
              @click="groupFilter = g.id"
            >
              {{ g.name }}
            </button>
          </div>
        </header>
        <div class="table-wrap">
          <table class="team-table">
            <thead>
              <tr>
                <th>Name</th>
                <th>Gruppe</th>
                <th class="num">Stundenkonto</th>
                <th>Urlaub</th>
                <th>Heute</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in teamRows" :key="r.id" @click="openEmployee(r.id)">
                <td>
                  <RouterLink :to="{ name: 'employee-detail', params: { id: String(r.id) } }" class="name-link" @click.stop>{{
                    r.name
                  }}</RouterLink>
                </td>
                <td class="sub">{{ r.group || '—' }}</td>
                <td class="num" :class="balanceClass(r.balance)">{{ formatHoursHM(r.balance, { signed: true }) }}</td>
                <td>
                  <div class="vac">
                    <div class="vac-bar" :title="`genommen ${formatDays(r.vacTaken)} · geplant ${formatDays(r.vacPlanned)} · frei ${formatDays(r.vacFree)} von ${formatDays(r.vacTotal)}`">
                      <span class="seg seg--taken" :style="{ width: pct(r.vacTaken, r.vacTotal) }" />
                      <span class="seg seg--planned" :style="{ width: pct(r.vacPlanned, r.vacTotal) }" />
                    </div>
                    <span class="vac-free">{{ formatDays(r.vacFree) }} frei</span>
                  </div>
                </td>
                <td>
                  <span class="status" :class="`status--${r.statusTone}`">{{ r.status }}</span>
                </td>
              </tr>
              <tr v-if="!teamRows.length">
                <td colspan="5" class="muted">Keine Mitarbeitenden in dieser Auswahl.</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="sub foot">
          Stundenkonto bis gestern. Urlaub: blau genommen, orange geplant, grau frei.
          <button type="button" class="link-btn" @click="showCalcHelp = !showCalcHelp">Wie wird gerechnet?</button>
        </p>
        <p v-if="showCalcHelp" class="sub help">
          Das Stundenkonto zählt ab dem Startsaldo bzw. dem ersten Wochenstunden-Eintrag alle Tage bis gestern:
          gearbeitete Zeit nach Pausenabzug minus Soll; Urlaub, Krankheit, Feiertage und Schließtage zählen mit ihrem
          Tagessoll. Urlaub frei = Startsaldo + Übertrag + Anspruch des Jahres − genommen − geplant.
        </p>
      </section>
    </template>

    <Dialog v-model:visible="rejectVisible" header="Antrag ablehnen" modal :style="{ width: '440px', maxWidth: '94vw' }">
      <p class="sub">{{ rejectTarget ? requestHeadline(rejectTarget) : '' }}</p>
      <label class="field-label" for="lead-reject-comment">Kommentar an {{ rejectTarget?.user_display_name }} (Pflicht)</label>
      <Textarea id="lead-reject-comment" v-model="rejectComment" rows="3" auto-resize class="w" />
      <template #footer>
        <Button label="Abbrechen" text severity="secondary" @click="rejectTarget = null" />
        <Button
          label="Ablehnen"
          severity="danger"
          :disabled="!rejectComment.trim()"
          :loading="busyId === rejectTarget?.id"
          @click="confirmReject"
        />
      </template>
    </Dialog>
  </div>
</template>

<style scoped>
.lead {
  display: flex;
  flex-direction: column;
  gap: 1.25rem;
  max-width: 1200px;
}
.top {
  display: grid;
  grid-template-columns: minmax(0, 1.7fr) minmax(280px, 1fr);
  gap: 1.25rem;
  align-items: start;
}
.card {
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 1rem 1.15rem;
}
.card-head {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  margin-bottom: 0.75rem;
  flex-wrap: wrap;
}
.card-head h2 {
  margin: 0;
  font-size: 1rem;
  font-weight: 700;
  color: #0f172a;
}
.count {
  background: #f59e0b;
  color: #0f172a;
  border-radius: 999px;
  font-size: 0.75rem;
  font-weight: 700;
  padding: 0 0.45rem;
  line-height: 1.3rem;
}
.empty {
  margin: 0;
  color: #047857;
}
.todo-list {
  list-style: none;
  margin: 0;
  padding: 0;
}
.todo-item {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 0.75rem 0;
  border-top: 1px solid #f1f5f9;
}
.todo-item:first-child {
  border-top: none;
  padding-top: 0.25rem;
}
.dot {
  width: 0.55rem;
  height: 0.55rem;
  border-radius: 999px;
  flex-shrink: 0;
  align-self: flex-start;
  margin-top: 0.4rem;
}
.dot--req {
  background: #047857;
}
.dot--warn {
  background: #f59e0b;
}
.dot--info {
  background: #6366f1;
}
.todo-text {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 0.15rem;
}
.todo-text strong {
  font-weight: 600;
  color: #0f172a;
  font-size: 0.92rem;
}
.todo-detail {
  font-size: 0.8rem;
  color: #64748b;
}
.todo-actions {
  display: flex;
  gap: 0.4rem;
  flex-shrink: 0;
}
.todo-link {
  flex-shrink: 0;
  font-size: 0.85rem;
  font-weight: 600;
  color: #047857;
  text-decoration: none;
  border: 1px solid #a7f3d0;
  border-radius: 8px;
  padding: 0.3rem 0.65rem;
  white-space: nowrap;
}
.todo-link:hover {
  background: #ecfdf5;
}
.house-stats {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem;
  margin-bottom: 0.75rem;
}
.house-stats > div {
  display: flex;
  flex-direction: column;
  background: #f8fafc;
  border-radius: 10px;
  padding: 0.6rem 0.75rem;
}
.house-num {
  font-size: 1.6rem;
  font-weight: 700;
  color: #0f172a;
}
.house-label {
  font-size: 0.78rem;
  color: #64748b;
}
.absent,
.groups {
  list-style: none;
  margin: 0 0 0.75rem;
  padding: 0;
}
.absent li,
.groups li {
  display: flex;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.35rem 0;
  font-size: 0.88rem;
  border-bottom: 1px solid #f1f5f9;
}
.absent-type {
  font-size: 0.78rem;
  padding: 0.1rem 0.5rem;
  border-radius: 999px;
  background: #f1f5f9;
  color: #334155;
  white-space: nowrap;
}
.absent-type--sick,
.absent-type--child_sick {
  background: #fef2f2;
  color: #b91c1c;
}
.absent-type--vacation {
  background: #eff6ff;
  color: #1d4ed8;
}
.link-btn {
  border: none;
  background: none;
  padding: 0;
  color: #047857;
  font: inherit;
  font-weight: 600;
  font-size: 0.85rem;
  cursor: pointer;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 0.35rem;
  margin-left: auto;
}
.chip {
  border: 1px solid #e2e8f0;
  background: #fff;
  border-radius: 999px;
  padding: 0.2rem 0.7rem;
  font-size: 0.8rem;
  cursor: pointer;
  color: #334155;
}
.chip--active {
  background: #0f172a;
  border-color: #0f172a;
  color: #fff;
}
.table-wrap {
  overflow-x: auto;
}
.team-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.88rem;
}
.team-table th {
  text-align: left;
  font-size: 0.75rem;
  font-weight: 600;
  color: #64748b;
  padding: 0.45rem 0.6rem;
  border-bottom: 1px solid #e2e8f0;
  white-space: nowrap;
}
.team-table td {
  padding: 0.55rem 0.6rem;
  border-bottom: 1px solid #f1f5f9;
  white-space: nowrap;
}
.team-table tbody tr {
  cursor: pointer;
}
.team-table tbody tr:hover {
  background: #f8fafc;
}
.team-table th.num,
.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.name-link {
  color: #0f172a;
  font-weight: 600;
  text-decoration: none;
}
.name-link:hover {
  text-decoration: underline;
}
.vac {
  display: flex;
  align-items: center;
  gap: 0.6rem;
}
.vac-bar {
  width: 7rem;
  height: 0.5rem;
  background: #e2e8f0;
  border-radius: 999px;
  overflow: hidden;
  display: flex;
}
.seg--taken {
  background: #3b82f6;
}
.seg--planned {
  background: #f59e0b;
}
.vac-free {
  font-size: 0.8rem;
  color: #334155;
}
.status {
  font-size: 0.8rem;
  padding: 0.1rem 0.5rem;
  border-radius: 999px;
}
.status--in {
  background: #d1fae5;
  color: #065f46;
}
.status--away {
  background: #f1f5f9;
  color: #475569;
}
.status--none {
  color: #94a3b8;
}
.pos {
  color: #047857;
}
.neg {
  color: #b91c1c;
}
.sub {
  margin: 0;
  font-size: 0.82rem;
  color: #64748b;
}
.foot {
  margin-top: 0.6rem;
}
.help {
  margin-top: 0.4rem;
  max-width: 52rem;
}
.field-label {
  display: block;
  margin: 0.75rem 0 0.25rem;
  font-size: 0.8rem;
  color: #64748b;
}
.w {
  width: 100%;
}
.err {
  color: #b91c1c;
  margin: 0;
}
.muted {
  color: #64748b;
}
@media (max-width: 1024px) {
  .top {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 640px) {
  .todo-item {
    flex-wrap: wrap;
  }
  .todo-text {
    flex-basis: calc(100% - 1.5rem);
  }
  .todo-actions,
  .todo-link {
    margin-left: 1.3rem;
  }
  .chips {
    margin-left: 0;
  }
}
</style>
