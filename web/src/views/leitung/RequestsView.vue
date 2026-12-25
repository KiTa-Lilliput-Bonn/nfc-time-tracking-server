<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Button from 'primevue/button'
import SelectButton from 'primevue/selectbutton'
import Tag from 'primevue/tag'
import Textarea from 'primevue/textarea'
import { useToast } from 'primevue/usetoast'

import { approveRequest, fetchRequests, rejectRequest } from '@/api/requests'
import { fetchEmployees } from '@/api/employees'
import { fetchGroups } from '@/api/groups'
import { fetchKibizWeek, fetchTeamAbsences, fetchTeamOverview, type TeamAbsence } from '@/api/management'
import { usePendingRequests } from '@/stores/pendingRequests'
import { useAuthStore } from '@/stores/auth'
import type { ChangeRequest, Employee, TeamOverviewRow, UserGroup } from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'
import {
  requestKindLabel,
  requestStatusLabel,
  requestStatusSeverity,
  requestSummary,
} from '@/utils/changeRequests'
import { balanceClass, formatDays, formatHoursHM } from '@/utils/hours'
import { addDays, formatGermanDateTime, formatGermanTime, isoWeekAndYear, parseISODate, toISODateLocal } from '@/utils/dates'
import { ABSENCE_LABEL } from '@/utils/absenceLabels'
import { shortDayLabel } from '@/utils/requestLabels'
import { KIBIZ_TOLERANCE_MIN, kibizShortfall } from '@/utils/kibiz'

/** Anträge freigeben: links die Liste, rechts der Antrag mit allem, was man zum Entscheiden braucht. */
const toast = useToast()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const pendingStore = usePendingRequests()

const view = ref<'pending' | 'decided'>('pending')
const viewOptions = [
  { label: 'Offen', value: 'pending' },
  { label: 'Erledigt', value: 'decided' },
]
const requests = ref<ChangeRequest[]>([])
const loading = ref(true)
const err = ref('')
const busy = ref(false)
const selectedId = ref<number | null>(null)
const comment = ref('')

const employees = ref<Employee[]>([])
const groups = ref<UserGroup[]>([])
const overview = ref<TeamOverviewRow[]>([])
const absences = ref<TeamAbsence[]>([])
const kibizNote = ref<{ tone: 'ok' | 'warn'; text: string } | null>(null)

const myId = computed(() => auth.user?.id ?? 0)
const selected = computed(() => requests.value.find((r) => r.id === selectedId.value) ?? null)
const empById = computed(() => new Map(employees.value.map((e) => [e.id, e])))
const groupName = computed(() => new Map(groups.value.map((g) => [g.id, g.name])))

function groupOf(userId: number): { id: number | null; name: string } {
  const gid = empById.value.get(userId)?.group_id ?? null
  return { id: gid, name: gid != null ? (groupName.value.get(gid) ?? '') : '' }
}

function listLine(r: ChangeRequest): string {
  if ((r.kind === 'vacation' || r.kind === 'child_sick') && r.date_from && r.date_to) {
    const a = shortDayLabel(r.date_from).slice(3)
    const b = shortDayLabel(r.date_to).slice(3)
    return `${requestKindLabel[r.kind]} · ${a === b ? a : `${a}–${b}`}`
  }
  return `${requestKindLabel[r.kind]} · ${r.work_date ? shortDayLabel(r.work_date) : ''}`
}

function ago(iso: string): string {
  const d = new Date(iso)
  const t = toISODateLocal(new Date())
  const ds = toISODateLocal(d)
  if (ds === t) return `heute ${formatGermanTime(iso)}`
  if (ds === toISODateLocal(addDays(new Date(), -1))) return `gestern ${formatGermanTime(iso)}`
  return formatGermanDateTime(iso)
}

const titleText = computed(() => {
  const r = selected.value
  if (!r) return ''
  const kind = r.kind === 'vacation' ? 'Urlaubsantrag' : r.kind === 'child_sick' ? 'Kind krank' : requestKindLabel[r.kind]
  const g = groupOf(r.user_id).name
  return `${kind} von ${r.user_display_name}${g ? ` · Gruppe ${g}` : ''}`
})

/** Tage im Zeitraum (nur Mo–Fr, höchstens 15) für die Übersicht „Wer fehlt sonst?“. */
const gridDays = computed((): string[] => {
  const r = selected.value
  if (!r || !r.date_from || !r.date_to) return []
  const out: string[] = []
  let d = parseISODate(r.date_from.slice(0, 10))
  const end = parseISODate(r.date_to.slice(0, 10))
  while (d <= end && out.length < 15) {
    if (d.getDay() !== 0 && d.getDay() !== 6) out.push(toISODateLocal(d))
    d = addDays(d, 1)
  }
  return out
})

interface GridRow {
  name: string
  self: boolean
  cells: { kind: 'req' | 'vacation' | 'other' | ''; label: string }[]
}

const gridRows = computed((): GridRow[] => {
  const r = selected.value
  if (!r || !gridDays.value.length) return []
  const days = gridDays.value
  const reqDays = new Set(r.vacation_dates?.length ? r.vacation_dates.map((x) => x.slice(0, 10)) : days)
  const rows: GridRow[] = [
    {
      name: r.user_display_name,
      self: true,
      cells: days.map((d) => (reqDays.has(d) ? { kind: 'req', label: '' } : { kind: '', label: '' })),
    },
  ]
  const myGroup = groupOf(r.user_id).id
  const byUser = new Map<number, TeamAbsence[]>()
  for (const a of absences.value) {
    if (a.user_id === r.user_id || a.absence_date < days[0] || a.absence_date > days[days.length - 1]) continue
    byUser.set(a.user_id, [...(byUser.get(a.user_id) ?? []), a])
  }
  const others = [...byUser.entries()].sort(([, a], [, b]) => {
    const ga = a[0].group_id === myGroup ? 0 : 1
    const gb = b[0].group_id === myGroup ? 0 : 1
    return ga - gb || a[0].display_name.localeCompare(b[0].display_name, 'de')
  })
  for (const [, list] of others) {
    const a0 = list[0]
    const g = a0.group_id != null && a0.group_id !== myGroup ? groupName.value.get(a0.group_id) : ''
    rows.push({
      name: `${a0.display_name}${g ? ` (${g})` : ''}`,
      self: false,
      cells: days.map((d) => {
        const a = list.find((x) => x.absence_date === d)
        if (!a) return { kind: '', label: '' }
        return { kind: a.absence_type === 'vacation' ? 'vacation' : 'other', label: ABSENCE_LABEL[a.absence_type] }
      }),
    })
  }
  return rows
})

const balanceRow = computed(() => (selected.value ? overview.value.find((o) => o.id === selected.value!.user_id) : undefined))

const vacationAfter = computed(() => {
  const r = selected.value
  const row = balanceRow.value
  if (!r || r.kind !== 'vacation' || !row || r.vacation_days == null || !r.date_from) return null
  const year = new Date().getFullYear()
  if (r.date_from.slice(0, 4) !== String(year)) return null
  const total = (row.vacation_opening_days ?? 0) + row.vacation_carryover + row.vacation_entitlement
  const free = r.status === 'pending' ? row.vacation_free - r.vacation_days : row.vacation_free
  return { year, free, total }
})

async function loadKibiz() {
  kibizNote.value = null
  const r = selected.value
  if (!r || !r.date_from || !r.date_to || !gridDays.value.length) return
  const gid = groupOf(r.user_id).id
  if (gid == null) return
  const weeks = new Map<string, { year: number; week: number }>()
  for (const d of gridDays.value) {
    const w = isoWeekAndYear(parseISODate(d))
    weeks.set(`${w.year}-${w.week}`, w)
  }
  const tight: string[] = []
  let unplanned = 0
  try {
    for (const w of [...weeks.values()].slice(0, 3)) {
      const kw = await fetchKibizWeek(w.year, w.week)
      const g = kw.groups.find((x) => x.group_id === gid)
      if (!g || !g.has_pattern) continue
      for (const day of g.days) {
        if (!day.open || !gridDays.value.includes(day.date)) continue
        if (day.planned_fachkraft_min === 0) {
          unplanned++
          continue
        }
        if (kibizShortfall(day).fachkraft > KIBIZ_TOLERANCE_MIN) {
          tight.push(
            `${shortDayLabel(day.date)} knapp: Fachkraft ${formatHoursHM(day.planned_fachkraft_min / 60)} / ${formatHoursHM(day.need_fachkraft_min / 60)}`,
          )
        }
      }
    }
  } catch {
    return
  }
  if (selected.value?.id !== r.id) return
  if (tight.length) kibizNote.value = { tone: 'warn', text: tight.slice(0, 2).join(' · ') }
  else if (unplanned) kibizNote.value = { tone: 'ok', text: 'Zeitraum noch nicht im Dienstplan geplant' }
  else kibizNote.value = { tone: 'ok', text: 'Fachkraft-Stunden reichen laut Plan' }
}

async function loadContext() {
  const r = selected.value
  if (!r) return
  if (r.date_from && r.date_to) {
    absences.value = await fetchTeamAbsences(r.date_from.slice(0, 10), r.date_to.slice(0, 10)).catch(() => [])
  } else {
    absences.value = []
  }
  void loadKibiz()
}

async function load() {
  loading.value = true
  err.value = ''
  try {
    requests.value = await fetchRequests(view.value)
  } catch {
    err.value = 'Anträge konnten nicht geladen werden.'
    requests.value = []
  } finally {
    loading.value = false
  }
  void pendingStore.refresh()
  const wanted = Number(route.query.id)
  if (wanted && requests.value.some((r) => r.id === wanted)) selectedId.value = wanted
  else if (!requests.value.some((r) => r.id === selectedId.value)) selectedId.value = requests.value[0]?.id ?? null
}

watch(view, () => {
  selectedId.value = null
  void load()
})
watch(selectedId, () => {
  comment.value = ''
  void loadContext()
})

function select(id: number) {
  selectedId.value = id
  void router.replace({ query: { ...route.query, id: String(id) } })
  showDetailOnPhone.value = true
}

const showDetailOnPhone = ref(false)

async function approve() {
  const r = selected.value
  if (!r) return
  busy.value = true
  try {
    await approveRequest(r.id, comment.value.trim())
    toast.add({ severity: 'success', summary: 'Genehmigt', detail: `${requestKindLabel[r.kind]} für ${r.user_display_name} ist jetzt wirksam.`, life: 6000 })
    selectedId.value = null
    showDetailOnPhone.value = false
    await load()
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Genehmigen nicht möglich', detail: getApiErrorMessage(e), life: 12000 })
  } finally {
    busy.value = false
  }
}

async function reject() {
  const r = selected.value
  if (!r || !comment.value.trim()) return
  busy.value = true
  try {
    await rejectRequest(r.id, comment.value.trim())
    toast.add({ severity: 'success', summary: 'Abgelehnt', life: 6000 })
    selectedId.value = null
    showDetailOnPhone.value = false
    await load()
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Ablehnen fehlgeschlagen', detail: getApiErrorMessage(e), life: 12000 })
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  const [emps, grps, ov] = await Promise.all([
    fetchEmployees().catch((): Employee[] => []),
    fetchGroups().catch((): UserGroup[] => []),
    fetchTeamOverview(new Date().getFullYear()).catch(() => ({ rows: [] as TeamOverviewRow[] })),
    load(),
  ])
  employees.value = emps
  groups.value = grps
  overview.value = ov.rows ?? []
  void loadContext()
})
</script>

<template>
  <div class="page" :class="{ 'page--detail': showDetailOnPhone }">
    <aside class="list-pane">
      <SelectButton v-model="view" :options="viewOptions" option-label="label" option-value="value" :allow-empty="false" />
      <p v-if="err" class="err">{{ err }}</p>
      <p v-else-if="loading" class="muted">Laden…</p>
      <p v-else-if="!requests.length" class="muted empty">
        {{ view === 'pending' ? 'Keine offenen Anträge. Alles erledigt.' : 'Noch keine entschiedenen Anträge.' }}
      </p>
      <button
        v-for="r in requests"
        :key="r.id"
        type="button"
        class="item"
        :class="{ 'item--active': r.id === selectedId }"
        data-testid="request-list-item"
        @click="select(r.id)"
      >
        <span class="item-top">
          <strong>{{ r.user_display_name }}</strong>
          <span class="item-when">{{ ago(r.created_at) }}</span>
        </span>
        <span class="item-sub">{{ listLine(r) }}</span>
        <Tag
          v-if="r.status !== 'pending'"
          :value="requestStatusLabel[r.status]"
          :severity="requestStatusSeverity[r.status]"
          class="item-tag"
        />
      </button>
    </aside>

    <section v-if="selected" class="detail" data-testid="leitung-request">
      <button type="button" class="back" @click="showDetailOnPhone = false">‹ Alle Anträge</button>
      <h2 class="d-title">{{ titleText }}</h2>
      <p class="d-sub">{{ requestSummary(selected) }}</p>
      <p class="d-reason" :class="{ muted: !selected.reason }">
        {{ selected.reason ? `„${selected.reason}“` : 'Keine Begründung angegeben' }}
      </p>

      <div class="tiles">
        <div v-if="vacationAfter" class="tile">
          <span class="t-label">Urlaub {{ vacationAfter.year }} danach</span>
          <span class="t-value" :class="{ neg: vacationAfter.free < 0 }"
            >{{ formatDays(vacationAfter.free) }} von {{ formatDays(vacationAfter.total) }} frei</span
          >
        </div>
        <div v-if="selected.child_sick" class="tile" data-testid="request-child-sick">
          <span class="t-label">Kinderkrankentage {{ selected.child_sick.year }}</span>
          <span class="t-value">
            bisher {{ formatDays(selected.child_sick.taken) }}
            <template v-if="selected.child_sick.profile_year > 0">von {{ formatDays(selected.child_sick.entitlement) }}</template>
            genommen
          </span>
          <span v-if="selected.child_sick.profile_year === 0" class="t-note">keine Angaben zu Kindern hinterlegt</span>
        </div>
        <div v-if="balanceRow" class="tile">
          <span class="t-label">Stundenkonto</span>
          <span class="t-value" :class="balanceClass(balanceRow.hours_balance)">{{
            formatHoursHM(balanceRow.hours_balance, { signed: true })
          }}</span>
        </div>
        <div v-if="kibizNote" class="tile" :class="{ 'tile--warn': kibizNote.tone === 'warn' }">
          <span class="t-label">KiBiz {{ groupOf(selected.user_id).name }} im Zeitraum</span>
          <span class="t-value t-small">{{ kibizNote.text }}</span>
        </div>
      </div>

      <template v-if="gridRows.length">
        <h3 class="h3">Wer fehlt sonst im Zeitraum?</h3>
        <div class="grid-wrap">
          <table class="grid">
            <thead>
              <tr>
                <th />
                <th v-for="d in gridDays" :key="d">{{ shortDayLabel(d).slice(0, 6) }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in gridRows" :key="row.name">
                <th :class="{ self: row.self }">{{ row.name }}</th>
                <td v-for="(c, i) in row.cells" :key="i">
                  <span v-if="c.kind" class="cell" :class="`cell--${c.kind}`">{{ c.label }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="legend">
          <span class="cell cell--req sw" /> dieser Antrag · <span class="cell cell--vacation sw" /> schon genehmigter Urlaub ·
          <span class="cell cell--other sw" /> andere Abwesenheit
        </p>
        <p v-if="gridRows.length === 1" class="muted small">Im Zeitraum fehlt sonst niemand.</p>
      </template>

      <template v-if="selected.status === 'pending'">
        <p v-if="selected.user_id === myId" class="muted small">
          Eigener Antrag, muss von einer anderen Leitung entschieden werden.
        </p>
        <template v-else>
          <label for="reject-comment" class="lbl">Kommentar an {{ selected.user_display_name.split(' ')[0] }} (bei Ablehnung Pflicht)</label>
          <Textarea id="reject-comment" v-model="comment" rows="2" auto-resize class="w" data-testid="reject-comment" />
          <div class="actions">
            <Button
              label="Ablehnen"
              severity="danger"
              outlined
              :disabled="busy || !comment.trim()"
              data-testid="request-reject"
              @click="reject"
            />
            <Button label="Genehmigen" :loading="busy" data-testid="request-approve" @click="approve" />
          </div>
        </template>
      </template>
      <div v-else class="decided muted small">
        {{ requestStatusLabel[selected.status] }}
        <template v-if="selected.decided_by_name"> von {{ selected.decided_by_name }}</template>
        <template v-if="selected.decided_at"> am {{ formatGermanDateTime(selected.decided_at) }}</template>
        <div v-if="selected.decision_comment" class="comment">„{{ selected.decision_comment }}“</div>
      </div>
      <p class="muted small">Gestellt {{ ago(selected.created_at) }}</p>
    </section>
    <section v-else-if="!loading && requests.length" class="detail detail--empty muted">Antrag links auswählen.</section>
  </div>
</template>

<style scoped>
.page {
  display: grid;
  grid-template-columns: 300px minmax(0, 1fr);
  gap: 1.25rem;
  align-items: start;
  max-width: 1200px;
}
.list-pane {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}
.item {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 0.2rem;
  width: 100%;
  text-align: left;
  font: inherit;
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 0.7rem 0.85rem;
  cursor: pointer;
}
.item--active {
  border-color: #047857;
  box-shadow: inset 3px 0 0 #047857;
}
.item-top {
  display: flex;
  justify-content: space-between;
  width: 100%;
  gap: 0.5rem;
}
.item-when {
  font-size: 0.75rem;
  color: #94a3b8;
  white-space: nowrap;
}
.item-sub {
  font-size: 0.84rem;
  color: #475569;
}
.item-tag {
  margin-top: 0.2rem;
}
.detail {
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 1.15rem 1.25rem;
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}
.detail--empty {
  align-items: center;
  justify-content: center;
  min-height: 10rem;
}
.back {
  display: none;
  align-self: flex-start;
  border: none;
  background: none;
  color: #047857;
  font-weight: 600;
  padding: 0;
  cursor: pointer;
}
.d-title {
  margin: 0;
  font-size: 1.15rem;
  color: #0f172a;
}
.d-sub {
  margin: 0;
  font-size: 1rem;
  color: #334155;
}
.d-reason {
  margin: 0;
  color: #334155;
}
.tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 0.6rem;
  margin: 0.25rem 0;
}
.tile {
  display: flex;
  flex-direction: column;
  gap: 0.15rem;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 0.6rem 0.75rem;
}
.tile--warn {
  background: #fffbeb;
  border-color: #f59e0b;
}
.t-label {
  font-size: 0.75rem;
  color: #64748b;
  font-weight: 600;
}
.t-value {
  font-weight: 700;
  color: #0f172a;
}
.t-small {
  font-size: 0.85rem;
  font-weight: 600;
}
.t-note {
  font-size: 0.75rem;
  color: #64748b;
}
.h3 {
  margin: 0.4rem 0 0;
  font-size: 0.9rem;
  color: #0f172a;
}
.grid-wrap {
  overflow-x: auto;
}
.grid {
  border-collapse: collapse;
  font-size: 0.8rem;
}
.grid th,
.grid td {
  padding: 0.3rem 0.4rem;
  text-align: center;
  border-bottom: 1px solid #f1f5f9;
  white-space: nowrap;
}
.grid tbody th {
  text-align: left;
  font-weight: 500;
  color: #334155;
  padding-right: 0.8rem;
}
.grid th.self {
  font-weight: 700;
}
.grid thead th {
  color: #64748b;
  font-weight: 600;
}
.cell {
  display: inline-block;
  min-width: 2.6rem;
  height: 1.3rem;
  line-height: 1.3rem;
  border-radius: 4px;
  font-size: 0.68rem;
}
.cell--req {
  background: #fde68a;
}
.cell--vacation {
  background: #bfdbfe;
  color: #1e3a8a;
}
.cell--other {
  background: #e2e8f0;
  color: #334155;
}
.sw {
  min-width: 0.9rem;
  width: 0.9rem;
  height: 0.7rem;
  vertical-align: middle;
}
.legend {
  margin: 0;
  font-size: 0.75rem;
  color: #64748b;
}
.lbl {
  display: block;
  font-size: 0.82rem;
  color: #64748b;
  margin-top: 0.5rem;
}
.w {
  width: 100%;
}
.actions {
  display: flex;
  gap: 0.5rem;
  justify-content: flex-end;
  flex-wrap: wrap;
}
.comment {
  font-style: italic;
  color: #334155;
}
.muted {
  color: #64748b;
}
.small {
  font-size: 0.85rem;
  margin: 0;
}
.neg {
  color: #b91c1c;
}
.pos {
  color: #047857;
}
.err {
  color: #b91c1c;
}
.empty {
  padding: 0.5rem 0;
}
@media (max-width: 900px) {
  .page {
    grid-template-columns: 1fr;
  }
  .detail {
    display: none;
  }
  .page--detail .detail {
    display: flex;
  }
  .page--detail .list-pane {
    display: none;
  }
  .back {
    display: inline-block;
  }
}
</style>
