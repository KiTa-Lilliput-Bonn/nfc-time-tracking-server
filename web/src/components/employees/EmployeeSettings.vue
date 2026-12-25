<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Checkbox from 'primevue/checkbox'
import DatePicker from 'primevue/datepicker'
import Dialog from 'primevue/dialog'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import { useToast } from 'primevue/usetoast'

import {
  assignNFCTag,
  deleteEmployeeSsoLink,
  deleteFixedNonWorkWeekdays,
  deleteScheduleBound,
  deleteVacationEntitlement,
  deleteWeeklyHours,
  fetchFixedNonWorkWeekdays,
  fetchKibizPlanningBasis,
  fetchNFCTags,
  fetchScheduleBound,
  fetchVacationEntitlements,
  fetchWeeklyHours,
  patchEmployee,
  postEmployeeResetPassword,
  putFixedNonWorkWeekdays,
  putQualification,
  putScheduleBound,
  putVacationEntitlement,
  putWeeklyHours,
} from '@/api/management'
import { fetchGroups } from '@/api/groups'
import EmployeeChildSickCard from '@/components/EmployeeChildSickCard.vue'
import type {
  Employee,
  FixedNonWorkWeekdays,
  NFCTag,
  Qualification,
  ScheduleBoundSetting,
  UserGroup,
  VacationEntitlement,
  WeeklyHours,
} from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'
import { toastDetailAfterPasswordClipboard } from '@/utils/clipboard'
import { formatGermanDate, toISODateLocal } from '@/utils/dates'
import { scheduleBoundForDate } from '@/utils/timeTableModel'
import { canDeleteEntitlementEntry } from '@/utils/entryLock'
import { roleLabel } from '@/utils/roles'
import { QUALIFICATION_LABELS, effectiveQualification } from '@/utils/kibiz'
import { formatDays } from '@/utils/hours'
import { useAuthStore } from '@/stores/auth'

/**
 * Einstellungen einer Person: oben die Stammdaten mit einem Speichern-Knopf,
 * darunter je Thema der aktuelle Wert und „Ändern ab …“ statt vieler Formulare.
 */
const props = defineProps<{ employee: Employee; canManage: boolean }>()
const emit = defineEmits<{ (e: 'changed'): void }>()

const toast = useToast()
const auth = useAuthStore()
const todayISO = toISODateLocal(new Date())

const groups = ref<UserGroup[]>([])
const weeklyList = ref<WeeklyHours[]>([])
const fnwList = ref<FixedNonWorkWeekdays[]>([])
const scheduleBoundList = ref<ScheduleBoundSetting[]>([])
const vacationList = ref<VacationEntitlement[]>([])
const nfcTags = ref<NFCTag[]>([])
const qualification = ref<Qualification | ''>('')

// --- Person ---
const displayName = ref('')
const groupDraft = ref<number | null>(null)
const qualDraft = ref<Qualification | ''>('')
const roleDraft = ref('user')
const active = ref(true)
const teamMeeting = ref(true)
const scheduleBoundDraft = ref(false)
const scheduleBoundNow = computed(() => scheduleBoundForDate(scheduleBoundList.value, todayISO))
const saving = ref(false)

const groupOptions = computed(() =>
  [...groups.value]
    .sort((a, b) => a.sort_order - b.sort_order || a.id - b.id)
    .map((g) => ({ label: g.name, value: g.id as number | null })),
)
const qualOptions = computed(() => [
  { label: 'Nicht festgelegt', value: '' },
  ...(Object.keys(QUALIFICATION_LABELS) as Qualification[]).map((q) => ({ label: QUALIFICATION_LABELS[q], value: q })),
])

function resetPerson() {
  const e = props.employee
  displayName.value = e.display_name
  groupDraft.value = e.group_id ?? null
  roleDraft.value = e.role
  active.value = e.active
  teamMeeting.value = e.default_team_meeting_participant !== false
  scheduleBoundDraft.value = scheduleBoundNow.value
  qualDraft.value = qualification.value
}

const personDirty = computed(() => {
  const e = props.employee
  return (
    displayName.value.trim() !== e.display_name ||
    groupDraft.value !== (e.group_id ?? null) ||
    roleDraft.value !== e.role ||
    active.value !== e.active ||
    teamMeeting.value !== (e.default_team_meeting_participant !== false) ||
    scheduleBoundDraft.value !== scheduleBoundNow.value ||
    qualDraft.value !== qualification.value
  )
})

async function savePerson() {
  const e = props.employee
  saving.value = true
  try {
    const body: Parameters<typeof patchEmployee>[1] = {}
    if (displayName.value.trim() !== e.display_name) body.display_name = displayName.value.trim()
    if (active.value !== e.active) body.active = active.value
    if (teamMeeting.value !== (e.default_team_meeting_participant !== false)) {
      body.default_team_meeting_participant = teamMeeting.value
    }
    if (groupDraft.value !== (e.group_id ?? null)) body.group_id = groupDraft.value
    if (auth.role === 'superadmin' && roleDraft.value !== e.role) body.role = roleDraft.value
    if (Object.keys(body).length) await patchEmployee(e.id, body)
    if (qualDraft.value !== qualification.value) {
      await putQualification(e.id, qualDraft.value)
      qualification.value = qualDraft.value
    }
    if (scheduleBoundDraft.value !== scheduleBoundNow.value) {
      await putScheduleBound(e.id, { schedule_bound: scheduleBoundDraft.value, valid_from: todayISO })
      scheduleBoundList.value = await fetchScheduleBound(e.id)
    }
    toast.add({ severity: 'success', summary: 'Gespeichert', life: 6000 })
    emit('changed')
  } catch (err) {
    const detail = getApiErrorMessage(err)
    toast.add({ severity: 'error', summary: 'Speichern fehlgeschlagen', ...(detail ? { detail } : {}), life: 10000 })
  } finally {
    saving.value = false
  }
}

// --- Passwort / SSO ---
const pwDialog = ref(false)
const pwStep = ref<'confirm' | 'result'>('confirm')
const pwBusy = ref(false)
const pwTemp = ref('')
function openPw() {
  pwStep.value = 'confirm'
  pwTemp.value = ''
  pwDialog.value = true
}
async function submitPw() {
  pwBusy.value = true
  try {
    const res = await postEmployeeResetPassword(props.employee.id)
    pwTemp.value = res.temporary_password
    pwStep.value = 'result'
    toast.add({
      severity: 'success',
      summary: 'Passwort zurückgesetzt',
      detail: await toastDetailAfterPasswordClipboard(res.temporary_password),
      life: 10000,
    })
    emit('changed')
  } catch {
    toast.add({ severity: 'error', summary: 'Zurücksetzen fehlgeschlagen', life: 10000 })
  } finally {
    pwBusy.value = false
  }
}
const unlinking = ref(false)
async function unlinkSso() {
  unlinking.value = true
  try {
    await deleteEmployeeSsoLink(props.employee.id)
    toast.add({ severity: 'success', summary: 'SSO-Verknüpfung gelöst', life: 8000 })
    emit('changed')
  } catch {
    toast.add({ severity: 'error', summary: 'Lösen fehlgeschlagen', life: 10000 })
  } finally {
    unlinking.value = false
  }
}

// --- Gültig-ab-Listen ---
function currentOf<T extends { valid_from: string }>(list: T[]): T | null {
  const sorted = [...list].sort((a, b) => b.valid_from.localeCompare(a.valid_from))
  return sorted.find((x) => x.valid_from.slice(0, 10) <= todayISO) ?? null
}
function upcomingOf<T extends { valid_from: string }>(list: T[]): T[] {
  return list.filter((x) => x.valid_from.slice(0, 10) > todayISO).sort((a, b) => a.valid_from.localeCompare(b.valid_from))
}

const createdDay = computed<Date | null>(() => {
  const c = props.employee.created_at
  if (!c) return null
  const d = new Date(c)
  return Number.isNaN(d.getTime()) ? null : new Date(d.getFullYear(), d.getMonth(), d.getDate())
})
const createdLabel = computed(() => (createdDay.value ? formatGermanDate(toISODateLocal(createdDay.value)) : ''))

const WEEKDAYS = [
  { value: 1, label: 'Mo' },
  { value: 2, label: 'Di' },
  { value: 3, label: 'Mi' },
  { value: 4, label: 'Do' },
  { value: 5, label: 'Fr' },
]
function fnwText(days: number[]): string {
  if (!days.length) return 'keine festen freien Tage'
  return `frei: ${[...days].sort().map((d) => WEEKDAYS.find((w) => w.value === d)?.label ?? d).join(', ')}`
}

const weeklyNow = computed(() => currentOf(weeklyList.value))
const fnwNow = computed(() => currentOf(fnwList.value))
const weeklyNext = computed(() => upcomingOf(weeklyList.value))
const vacNow = computed(() => currentOf(vacationList.value))
const vacNext = computed(() => upcomingOf(vacationList.value))

// Arbeitszeit ändern
const whEdit = ref(false)
const whHours = ref(39)
const whFrom = ref<Date>(new Date())
const whFnw = ref<number[]>([])
function openWh() {
  whHours.value = weeklyNow.value?.hours_per_week ?? 39
  whFrom.value = new Date()
  whFnw.value = [...(fnwNow.value?.weekdays ?? [])]
  whEdit.value = true
}
function toggleFnw(d: number) {
  whFnw.value = whFnw.value.includes(d) ? whFnw.value.filter((x) => x !== d) : [...whFnw.value, d].sort()
}
async function saveWh() {
  const id = props.employee.id
  const from = toISODateLocal(whFrom.value)
  saving.value = true
  try {
    if (!weeklyNow.value || weeklyNow.value.hours_per_week !== whHours.value) {
      await putWeeklyHours(id, { hours_per_week: whHours.value, valid_from: from })
    }
    const before = [...(fnwNow.value?.weekdays ?? [])].sort().join(',')
    if (before !== [...whFnw.value].sort().join(',')) {
      await putFixedNonWorkWeekdays(id, { weekdays: [...whFnw.value], valid_from: from })
    }
    toast.add({ severity: 'success', summary: 'Arbeitszeit übernommen', detail: `gilt ab ${formatGermanDate(from)}`, life: 8000 })
    whEdit.value = false
    await loadLists()
    emit('changed')
  } catch (err) {
    const detail = getApiErrorMessage(err)
    toast.add({ severity: 'error', summary: 'Arbeitszeit nicht gespeichert', ...(detail ? { detail } : {}), life: 10000 })
  } finally {
    saving.value = false
  }
}

// Urlaubsanspruch ändern
const vacEdit = ref(false)
const vacDays = ref(30)
const vacFrom = ref<Date>(new Date(new Date().getFullYear() + 1, 0, 1))
function openVacEdit() {
  vacDays.value = vacNow.value?.days_per_year ?? 30
  vacFrom.value = new Date(new Date().getFullYear() + 1, 0, 1)
  vacEdit.value = true
}
async function saveVac() {
  saving.value = true
  try {
    await putVacationEntitlement(props.employee.id, { days_per_year: vacDays.value, valid_from: toISODateLocal(vacFrom.value) })
    toast.add({ severity: 'success', summary: 'Urlaubsanspruch übernommen', life: 8000 })
    vacEdit.value = false
    await loadLists()
    emit('changed')
  } catch (err) {
    const detail = getApiErrorMessage(err)
    toast.add({ severity: 'error', summary: 'Urlaubsanspruch nicht gespeichert', ...(detail ? { detail } : {}), life: 10000 })
  } finally {
    saving.value = false
  }
}

// Verlauf löschen (nur wo erlaubt)
const historyOpen = ref(false)
async function removeEntry(kind: 'weekly' | 'fnw' | 'vac' | 'bound', id: number, hint: string) {
  if (!confirm(`Eintrag löschen (${hint})?`)) return
  const uid = props.employee.id
  saving.value = true
  try {
    if (kind === 'weekly') await deleteWeeklyHours(uid, id)
    if (kind === 'fnw') await deleteFixedNonWorkWeekdays(uid, id)
    if (kind === 'vac') await deleteVacationEntitlement(uid, id)
    if (kind === 'bound') await deleteScheduleBound(uid, id)
    await loadLists()
    toast.add({ severity: 'success', summary: 'Eintrag gelöscht', life: 6000 })
    emit('changed')
  } catch {
    toast.add({ severity: 'error', summary: 'Löschen fehlgeschlagen', life: 10000 })
  } finally {
    saving.value = false
  }
}
function canDelete(row: { mutable?: boolean; created_at: string }) {
  return canDeleteEntitlementEntry(auth.role, row)
}

// --- NFC ---
const nfcNow = computed(() => {
  const sorted = [...nfcTags.value].sort((a, b) => b.assigned_from.localeCompare(a.assigned_from))
  return sorted.find((t) => t.assigned_from.slice(0, 10) <= todayISO) ?? sorted[0] ?? null
})
const nfcEdit = ref(false)
const tagUid = ref('')
const tagFrom = ref<Date>(new Date())
const TAG_UID_PATTERN = /^[0-9A-F]{2}(:[0-9A-F]{2}){3,}$/
const tagUidValid = computed(() => TAG_UID_PATTERN.test(tagUid.value))
function onTagUidInput(e: Event) {
  const hex = (e.target as HTMLInputElement).value.toUpperCase().replace(/[^0-9A-F]/g, '')
  tagUid.value = (hex.match(/.{1,2}/g) ?? []).join(':')
}
async function assignTag() {
  if (!tagUidValid.value) return
  saving.value = true
  try {
    await assignNFCTag(props.employee.id, { tag_uid: tagUid.value, assigned_from: toISODateLocal(tagFrom.value) })
    tagUid.value = ''
    nfcEdit.value = false
    nfcTags.value = await fetchNFCTags(props.employee.id)
    toast.add({ severity: 'success', summary: 'NFC-Karte zugewiesen', life: 8000 })
  } catch (err) {
    const detail = getApiErrorMessage(err)
    toast.add({ severity: 'error', summary: 'NFC-Zuweisung fehlgeschlagen', ...(detail ? { detail } : {}), life: 10000 })
  } finally {
    saving.value = false
  }
}

// --- Startsaldo ---
const openHours = ref(0)
const openVac = ref(0)
async function saveOpening() {
  saving.value = true
  try {
    await patchEmployee(props.employee.id, { opening_hours_balance: openHours.value, opening_vacation_days: openVac.value })
    toast.add({ severity: 'success', summary: 'Startsaldo gespeichert', life: 8000 })
    emit('changed')
  } catch {
    toast.add({ severity: 'error', summary: 'Speichern fehlgeschlagen', life: 10000 })
  } finally {
    saving.value = false
  }
}
const startsBeforeCreation = computed(() => {
  const c = createdDay.value ? toISODateLocal(createdDay.value) : ''
  if (!c) return [] as string[]
  const out: string[] = []
  if (weeklyList.value.some((w) => w.valid_from.slice(0, 10) < c)) out.push('Wochenstunden')
  if (vacationList.value.some((v) => v.valid_from.slice(0, 10) < c)) out.push('Urlaubsanspruch')
  return out
})

async function loadLists() {
  const id = props.employee.id
  const [wh, fnw, sb, vac, tags] = await Promise.all([
    fetchWeeklyHours(id),
    fetchFixedNonWorkWeekdays(id),
    fetchScheduleBound(id),
    fetchVacationEntitlements(id),
    fetchNFCTags(id),
  ])
  weeklyList.value = wh
  fnwList.value = fnw
  scheduleBoundList.value = sb
  vacationList.value = vac
  nfcTags.value = tags
}

async function load() {
  const [grp, basis] = await Promise.all([
    fetchGroups().catch((): UserGroup[] => []),
    fetchKibizPlanningBasis().catch(() => null),
    loadLists(),
  ])
  groups.value = grp
  const q = basis ? Object.fromEntries(basis.qualifications.map((x) => [x.user_id, x.qualification])) : {}
  qualification.value = effectiveQualification(props.employee, q) ?? ''
  openHours.value = props.employee.opening_hours_balance ?? 0
  openVac.value = props.employee.opening_vacation_days ?? 0
  resetPerson()
}

onMounted(load)
watch(
  () => props.employee,
  () => {
    resetPerson()
    openHours.value = props.employee.opening_hours_balance ?? 0
    openVac.value = props.employee.opening_vacation_days ?? 0
  },
)

const scheduleBoundHelp =
  'Ja: Erfasste Zeit zählt erst ab dem geplanten Dienstbeginn (früheres Kommen zählt nicht). Die Änderung gilt ab heute.'
</script>

<template>
  <div class="settings">
    <section class="block" data-testid="emp-person">
      <h3>Person</h3>
      <div class="grid2">
        <div class="field">
          <label for="emp-name">Anzeigename</label>
          <InputText id="emp-name" v-model="displayName" :disabled="!canManage" data-testid="emp-display-name" />
        </div>
        <div class="field">
          <label>Gruppe</label>
          <Select
            v-model="groupDraft"
            :options="groupOptions"
            option-label="label"
            option-value="value"
            placeholder="Keine Gruppe"
            show-clear
            :disabled="!canManage"
          />
        </div>
        <div class="field">
          <label>Kraft (für KiBiz)</label>
          <Select
            v-model="qualDraft"
            :options="qualOptions"
            option-label="label"
            option-value="value"
            :disabled="!canManage"
            data-testid="emp-qualification"
          />
        </div>
        <div class="field">
          <label>Zugang</label>
          <select v-if="auth.role === 'superadmin' && employee.role !== 'superadmin'" v-model="roleDraft" class="sel">
            <option value="user">Mitarbeiter*in</option>
            <option value="leitung">Leitung</option>
          </select>
          <span v-else class="static">{{ roleLabel(employee.role) }}</span>
          <span class="hint">
            Benutzername {{ employee.username }}<template v-if="employee.sso_linked">
              · mit SSO verknüpft
              <button v-if="canManage" type="button" class="linkish" :disabled="unlinking" @click="unlinkSso">lösen</button></template
            >
          </span>
        </div>
      </div>
      <div class="checks">
        <label class="check"><Checkbox v-model="active" binary :disabled="!canManage" /> Aktiv</label>
        <label class="check"><Checkbox v-model="teamMeeting" binary :disabled="!canManage" /> Nimmt an Teamsitzungen teil</label>
        <label class="check">
          <Checkbox v-model="scheduleBoundDraft" binary :disabled="!canManage" />
          Zeit zählt erst ab Dienstbeginn
          <i v-tooltip.bottom="scheduleBoundHelp" class="pi pi-question-circle help" tabindex="0" aria-label="Hilfe" />
        </label>
      </div>
      <div v-if="canManage" class="row-actions">
        <Button label="Passwort zurücksetzen" icon="pi pi-key" severity="secondary" outlined size="small" @click="openPw" />
        <span v-if="personDirty" class="dirty">Nicht gespeicherte Änderungen</span>
        <Button label="Speichern" :disabled="!personDirty" :loading="saving" data-testid="emp-save" @click="savePerson" />
      </div>
    </section>

    <section class="block" data-testid="emp-worktime">
      <div class="block-head">
        <h3>Arbeitszeit</h3>
        <Button v-if="canManage && !whEdit" label="Ändern" size="small" outlined @click="openWh" />
      </div>
      <p class="big">{{ weeklyNow ? `${formatDays(weeklyNow.hours_per_week)} h` : '—' }}</p>
      <p class="sub">
        <template v-if="weeklyNow">pro Woche seit {{ formatGermanDate(weeklyNow.valid_from) }}</template>
        <template v-else>Noch keine Wochenstunden hinterlegt</template>
        · {{ fnwText(fnwNow?.weekdays ?? []) }}
      </p>
      <p v-for="w in weeklyNext" :key="w.id" class="sub upcoming">
        Ab {{ formatGermanDate(w.valid_from) }}: {{ formatDays(w.hours_per_week) }} h
      </p>
      <div v-if="whEdit" class="edit">
        <div class="grid3">
          <div class="field">
            <label>Neue Stunden pro Woche</label>
            <InputNumber v-model="whHours" :min="0" :max="80" :step="0.5" :max-fraction-digits="2" suffix=" h" />
          </div>
          <div class="field">
            <label>gilt ab</label>
            <DatePicker v-model="whFrom" date-format="dd.mm.yy" show-icon :min-date="createdDay ?? undefined" />
          </div>
        </div>
        <div class="field">
          <label>Feste freie Tage</label>
          <div class="chips">
            <button
              v-for="d in WEEKDAYS"
              :key="d.value"
              type="button"
              class="chip"
              :class="{ 'chip--on': whFnw.includes(d.value) }"
              @click="toggleFnw(d.value)"
            >
              {{ d.label }}
            </button>
          </div>
        </div>
        <div class="row-actions">
          <Button label="Abbrechen" text severity="secondary" @click="whEdit = false" />
          <Button label="Übernehmen" :loading="saving" data-testid="emp-worktime-save" @click="saveWh" />
        </div>
      </div>
    </section>

    <section class="block" data-testid="emp-vacation">
      <div class="block-head">
        <h3>Urlaubsanspruch</h3>
        <Button v-if="canManage && !vacEdit" label="Ändern ab …" size="small" outlined @click="openVacEdit" />
      </div>
      <p class="big">{{ vacNow ? `${formatDays(vacNow.days_per_year)} Tage` : '—' }}</p>
      <p class="sub">
        <template v-if="vacNow">pro Jahr seit {{ formatGermanDate(vacNow.valid_from) }}</template>
        <template v-else>Noch kein Anspruch hinterlegt</template>
      </p>
      <p v-for="v in vacNext" :key="v.id" class="sub upcoming">
        Ab {{ formatGermanDate(v.valid_from) }}: {{ formatDays(v.days_per_year) }} Tage
      </p>
      <div v-if="vacEdit" class="edit">
        <div class="grid3">
          <div class="field">
            <label>Tage pro Jahr</label>
            <InputNumber v-model="vacDays" :min="0" :max="60" :step="0.5" :max-fraction-digits="1" />
          </div>
          <div class="field">
            <label>gilt ab</label>
            <DatePicker v-model="vacFrom" date-format="dd.mm.yy" show-icon :min-date="createdDay ?? undefined" />
          </div>
        </div>
        <p class="sub">Beginnt der Anspruch im laufenden Jahr, wird er anteilig nach Monaten berechnet.</p>
        <div class="row-actions">
          <Button label="Abbrechen" text severity="secondary" @click="vacEdit = false" />
          <Button label="Übernehmen" :loading="saving" @click="saveVac" />
        </div>
      </div>
    </section>

    <EmployeeChildSickCard :employee-id="employee.id" :can-edit="canManage" />

    <section class="block" data-testid="emp-nfc">
      <div class="block-head">
        <h3>NFC-Karte</h3>
        <Button v-if="canManage && !nfcEdit" label="Neue Karte zuweisen" size="small" outlined @click="nfcEdit = true" />
      </div>
      <p v-if="nfcNow" class="sub">
        <code>{{ nfcNow.tag_uid }}</code> · seit {{ formatGermanDate(nfcNow.assigned_from) }}
      </p>
      <p v-else class="sub">Keine Karte zugewiesen.</p>
      <div v-if="nfcEdit" class="edit">
        <div class="grid3">
          <div class="field">
            <label>Karten-Nummer (UID)</label>
            <InputText
              :model-value="tagUid"
              placeholder="z. B. A1:B2:C3:D4"
              autocomplete="off"
              spellcheck="false"
              @input="onTagUidInput"
              @keydown.enter.prevent="assignTag"
            />
          </div>
          <div class="field">
            <label>gilt ab</label>
            <DatePicker v-model="tagFrom" date-format="dd.mm.yy" show-icon />
          </div>
        </div>
        <p class="sub">Die alte Karte gilt ab diesem Tag nicht mehr. Eine Karte kann nur einer Person gehören.</p>
        <div class="row-actions">
          <Button label="Abbrechen" text severity="secondary" @click="nfcEdit = false" />
          <Button label="Zuweisen" :disabled="!tagUidValid" :loading="saving" @click="assignTag" />
        </div>
      </div>
    </section>

    <details class="block details" :open="historyOpen" @toggle="historyOpen = ($event.target as HTMLDetailsElement).open">
      <summary>Verlauf aller Einträge</summary>
      <ul class="history">
        <li v-for="w in weeklyList" :key="`w${w.id}`">
          <span>{{ formatDays(w.hours_per_week) }} h pro Woche ab {{ formatGermanDate(w.valid_from) }}</span>
          <Button
            v-if="canManage && canDelete(w)"
            icon="pi pi-trash"
            text
            rounded
            severity="danger"
            size="small"
            aria-label="Löschen"
            @click="removeEntry('weekly', w.id, `${w.hours_per_week} h ab ${formatGermanDate(w.valid_from)}`)"
          />
        </li>
        <li v-for="f in fnwList" :key="`f${f.id}`">
          <span>{{ fnwText(f.weekdays) }} ab {{ formatGermanDate(f.valid_from) }}</span>
          <Button
            v-if="canManage && canDelete(f)"
            icon="pi pi-trash"
            text
            rounded
            severity="danger"
            size="small"
            aria-label="Löschen"
            @click="removeEntry('fnw', f.id, `freie Tage ab ${formatGermanDate(f.valid_from)}`)"
          />
        </li>
        <li v-for="v in vacationList" :key="`v${v.id}`">
          <span>{{ formatDays(v.days_per_year) }} Urlaubstage ab {{ formatGermanDate(v.valid_from) }}</span>
          <Button
            v-if="canManage && canDelete(v)"
            icon="pi pi-trash"
            text
            rounded
            severity="danger"
            size="small"
            aria-label="Löschen"
            @click="removeEntry('vac', v.id, `${v.days_per_year} Tage ab ${formatGermanDate(v.valid_from)}`)"
          />
        </li>
        <li v-for="b in scheduleBoundList" :key="`b${b.id}`">
          <span>Zeit ab Dienstbeginn: {{ b.schedule_bound ? 'ja' : 'nein' }} ab {{ formatGermanDate(b.valid_from) }}</span>
          <Button
            v-if="canManage && canDelete(b)"
            icon="pi pi-trash"
            text
            rounded
            severity="danger"
            size="small"
            aria-label="Löschen"
            @click="removeEntry('bound', b.id, `ab ${formatGermanDate(b.valid_from)}`)"
          />
        </li>
        <li v-for="t in nfcTags" :key="`t${t.id}`">
          <span>NFC-Karte {{ t.tag_uid }} ab {{ formatGermanDate(t.assigned_from) }}</span>
        </li>
      </ul>
    </details>

    <details class="block details" id="startsaldo">
      <summary>Startsaldo aus dem alten System</summary>
      <p class="sub">
        Übernommener Stand<template v-if="createdLabel">
          per Anlagedatum <strong data-testid="opening-as-of">{{ createdLabel }}</strong></template
        >. Stunden: Anfangsstand des Stundenkontos. Urlaub: wird zum Anspruch addiert.
      </p>
      <p v-if="startsBeforeCreation.length" class="warn-box" data-testid="starts-before-creation">
        Achtung: {{ startsBeforeCreation.join(' und ') }}
        {{ startsBeforeCreation.length > 1 ? 'beginnen' : 'beginnt' }} vor dem Anlagedatum ({{ createdLabel }}). Die Tage
        dazwischen zählen zusätzlich zum Startsaldo.
      </p>
      <div class="grid3">
        <div class="field">
          <label>Stundensaldo (h)</label>
          <InputNumber v-model="openHours" :min="-500" :max="2000" :step="0.25" :max-fraction-digits="2" :disabled="!canManage" />
        </div>
        <div class="field">
          <label>Urlaub (Tage)</label>
          <InputNumber v-model="openVac" :min="-30" :max="200" :step="0.5" :max-fraction-digits="1" :disabled="!canManage" />
        </div>
      </div>
      <div v-if="canManage" class="row-actions">
        <Button label="Startsaldo speichern" size="small" :loading="saving" @click="saveOpening" />
      </div>
    </details>

    <Dialog
      v-model:visible="pwDialog"
      :header="pwStep === 'confirm' ? 'Passwort zurücksetzen' : 'Neues Einmalpasswort'"
      modal
      :style="{ width: '440px', maxWidth: '94vw' }"
    >
      <p v-if="pwStep === 'confirm'">
        Das bisherige Passwort von <strong>{{ employee.display_name }}</strong> funktioniert danach nicht mehr. Die Person
        muss bei der nächsten Anmeldung ein neues Passwort wählen.
      </p>
      <div v-else class="pw-result">
        <p>Bitte sicher übermitteln:</p>
        <p>Benutzername <strong>{{ employee.username }}</strong></p>
        <p class="pw-box">{{ pwTemp }}</p>
      </div>
      <template #footer>
        <template v-if="pwStep === 'confirm'">
          <Button label="Abbrechen" severity="secondary" text @click="pwDialog = false" />
          <Button label="Zurücksetzen" :loading="pwBusy" @click="submitPw" />
        </template>
        <Button v-else label="Schließen" @click="pwDialog = false" />
      </template>
    </Dialog>
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: 1rem;
  max-width: 820px;
}
.block {
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 1rem 1.15rem;
}
.block h3 {
  margin: 0 0 0.75rem;
  font-size: 1rem;
  color: #0f172a;
}
.block-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 0.5rem;
}
.block-head h3 {
  margin: 0;
}
.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem 1rem;
}
.grid3 {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem 1rem;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  min-width: 0;
}
.field label {
  font-size: 0.8rem;
  color: #64748b;
}
.static {
  padding: 0.5rem 0;
  font-weight: 600;
}
.sel {
  padding: 0.5rem;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  font: inherit;
}
.hint {
  font-size: 0.75rem;
  color: #94a3b8;
}
.linkish {
  border: none;
  background: none;
  color: #047857;
  cursor: pointer;
  padding: 0;
  font: inherit;
  text-decoration: underline;
}
.checks {
  display: flex;
  flex-wrap: wrap;
  gap: 0.6rem 1.5rem;
  margin-top: 1rem;
}
.check {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  font-size: 0.9rem;
}
.help {
  color: #94a3b8;
  cursor: help;
}
.row-actions {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 0.6rem;
  margin-top: 1rem;
  flex-wrap: wrap;
}
.row-actions > :first-child:not(:only-child) {
  margin-right: auto;
}
.dirty {
  font-size: 0.8rem;
  color: #b45309;
}
.big {
  margin: 0.4rem 0 0;
  font-size: 1.6rem;
  font-weight: 700;
  color: #0f172a;
}
.sub {
  margin: 0.15rem 0 0;
  font-size: 0.85rem;
  color: #64748b;
}
.upcoming {
  color: #1d4ed8;
}
.edit {
  margin-top: 0.85rem;
  padding: 0.85rem;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}
.chips {
  display: flex;
  gap: 0.35rem;
}
.chip {
  border: 1px solid #cbd5e1;
  background: #fff;
  border-radius: 999px;
  padding: 0.25rem 0.75rem;
  cursor: pointer;
  font: inherit;
  font-size: 0.85rem;
}
.chip--on {
  background: #047857;
  border-color: #047857;
  color: #fff;
}
.details summary {
  cursor: pointer;
  font-weight: 600;
  color: #0f172a;
}
.history {
  list-style: none;
  margin: 0.6rem 0 0;
  padding: 0;
}
.history li {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 0.85rem;
  border-bottom: 1px solid #f1f5f9;
  min-height: 2.2rem;
}
.warn-box {
  background: #fffbeb;
  border: 1px solid #f59e0b;
  color: #92400e;
  border-radius: 8px;
  padding: 0.5rem 0.75rem;
  font-size: 0.85rem;
}
.pw-box {
  font-family: ui-monospace, monospace;
  font-size: 1.2rem;
  background: #f1f5f9;
  padding: 0.5rem 0.75rem;
  border-radius: 8px;
}
@media (max-width: 640px) {
  .grid2 {
    grid-template-columns: 1fr;
  }
}
</style>
