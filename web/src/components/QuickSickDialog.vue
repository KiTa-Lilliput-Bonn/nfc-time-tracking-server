<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import DatePicker from 'primevue/datepicker'
import Dialog from 'primevue/dialog'
import InputSwitch from 'primevue/inputswitch'
import Select from 'primevue/select'
import { useToast } from 'primevue/usetoast'
import { fetchEmployees } from '@/api/employees'
import {
  createEmployeeAbsence,
  fetchClosureDays,
  fetchFixedNonWorkWeekdays,
  fetchHolidays,
} from '@/api/management'
import { useQuickSick } from '@/stores/quickSick'
import { formatGermanDate, toISODateLocal } from '@/utils/dates'
import { getApiErrorMessage } from '@/utils/apiError'
import { friendlyAbsenceCreateError } from '@/utils/absenceErrors'
import {
  countSkippedNonWorkdays,
  enumerateInclusiveCalendarISO,
  enumerateWorkdayISO,
  holidayDateSetForRange,
  normalizeISODate,
} from '@/utils/workdays'
import { focusSelectFilterOnShow, openSelectDropdown } from '@/utils/selectFilterFocus'
import type { ClosureDay, Employee, FixedNonWorkWeekdays } from '@/types/api'

/** Krankmeldung durch die Leitung: von überall erreichbar (Kopfzeile, „Mehr“, Startseite). */
const quick = useQuickSick()
const toast = useToast()

const employees = ref<Employee[]>([])
const closures = ref<ClosureDay[]>([])
const closureDateSet = computed(() => new Set(closures.value.map((c) => normalizeISODate(c.closure_date))))
const empId = ref<number | null>(null)
const fnwRows = ref<FixedNonWorkWeekdays[]>([])
const from = ref<Date>(new Date())
const to = ref<Date>(new Date())
const halfDay = ref(false)
const saving = ref(false)
const empSelect = ref<any>(null)
const loadErr = ref('')

const employeeOptions = computed(() =>
  employees.value
    .filter((e) => e.role !== 'superadmin' && e.role !== 'gruppe' && e.active)
    .sort((a, b) => a.display_name.localeCompare(b.display_name, 'de'))
    .map((e) => ({ label: e.display_name, value: e.id })),
)

async function loadFnw() {
  if (empId.value == null) {
    fnwRows.value = []
    return
  }
  try {
    fnwRows.value = await fetchFixedNonWorkWeekdays(empId.value)
  } catch {
    fnwRows.value = []
  }
}
watch(empId, () => void loadFnw())

watch(
  () => quick.visible,
  async (open) => {
    if (!open) return
    loadErr.value = ''
    const today = new Date()
    from.value = new Date(today)
    to.value = new Date(today)
    halfDay.value = false
    try {
      const [emps, cls] = await Promise.all([fetchEmployees(), fetchClosureDays().catch((): ClosureDay[] => [])])
      employees.value = emps
      closures.value = cls
    } catch {
      loadErr.value = 'Mitarbeitende konnten nicht geladen werden.'
    }
    empId.value = quick.presetEmployeeId ?? null
    void loadFnw()
    if (empId.value == null) setTimeout(() => openSelectDropdown(empSelect.value), 50)
  },
)

const isSingleDay = computed(() => toISODateLocal(from.value) === toISODateLocal(to.value))
watch(
  () => toISODateLocal(from.value),
  () => {
    const d = from.value
    if (to.value < d) to.value = new Date(d.getFullYear(), d.getMonth(), d.getDate())
  },
)
watch([from, to], () => {
  if (!isSingleDay.value) halfDay.value = false
})

function normalizedRange(): [Date, Date] {
  const a = new Date(from.value.getFullYear(), from.value.getMonth(), from.value.getDate())
  const b = new Date(to.value.getFullYear(), to.value.getMonth(), to.value.getDate())
  return a.getTime() <= b.getTime() ? [a, b] : [b, a]
}

async function submit() {
  if (empId.value == null) return
  saving.value = true
  try {
    const [df, dt] = normalizedRange()
    const allCal = enumerateInclusiveCalendarISO(df, dt)
    let holidaySet: Set<string>
    try {
      holidaySet = await holidayDateSetForRange(df, dt, fetchHolidays)
    } catch {
      toast.add({
        severity: 'error',
        summary: 'Feiertage',
        detail: 'Die Feiertagsliste konnte nicht geladen werden. Bitte erneut versuchen.',
        life: 10000,
      })
      return
    }
    const dates = enumerateWorkdayISO(df, dt, holidaySet, closureDateSet.value, fnwRows.value)
    const skipped = countSkippedNonWorkdays(allCal, holidaySet, closureDateSet.value, fnwRows.value)
    if (dates.length === 0) {
      toast.add({
        severity: 'info',
        summary: 'Keine Arbeitstage',
        detail: 'Im gewählten Zeitraum gibt es keinen Arbeitstag (nur Wochenende/Feiertag/Schließtag/fix frei).',
        life: 10000,
      })
      return
    }
    if (halfDay.value && dates.length !== 1) {
      toast.add({
        severity: 'error',
        summary: 'Halbtag nicht möglich',
        detail: 'Halbtags-Krankmeldung ist nur an einem einzelnen Arbeitstag möglich.',
        life: 10000,
      })
      return
    }
    let ok = 0
    const failed: { iso: string; msg: string }[] = []
    for (const iso of dates) {
      try {
        await createEmployeeAbsence(empId.value, { absence_date: iso, absence_type: 'sick', half_day: halfDay.value })
        ok++
      } catch (e) {
        failed.push({
          iso,
          msg:
            friendlyAbsenceCreateError({
              apiMessage: getApiErrorMessage(e),
              isoDate: iso,
              absenceLabel: 'Krankmeldung',
            }) ?? 'Die Krankmeldung konnte nicht gespeichert werden. Bitte Eingabe prüfen und erneut versuchen.',
        })
      }
    }
    if (ok > 0) {
      const name = employees.value.find((e) => e.id === empId.value)?.display_name ?? ''
      const summary = ok === 1 ? 'Krankmeldung eingetragen' : `${ok} Kranktage eingetragen`
      toast.add({ severity: 'success', summary, detail: name, life: 8000 })
      quick.savedTick++
    }
    if (skipped > 0) {
      toast.add({
        severity: 'info',
        summary: 'Übersprungen',
        detail: `${skipped} Kalendertag(e) waren Wochenende, Feiertag, Schließtag oder fix frei und wurden nicht eingetragen.`,
        life: 10000,
      })
    }
    if (failed.length > 0) {
      toast.add({
        severity: ok > 0 ? 'warn' : 'error',
        summary: 'Teilweise fehlgeschlagen',
        detail:
          failed.length === 1
            ? `${formatGermanDate(failed[0].iso)}: ${failed[0].msg}`
            : `${failed.length} Tag(e) konnten nicht eingetragen werden (z. B. bereits vorhanden).`,
        life: 10000,
      })
    }
    quick.visible = false
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog
    v-model:visible="quick.visible"
    header="Krankmeldung eintragen"
    modal
    :style="{ width: '460px', maxWidth: '94vw' }"
    data-testid="quick-sick-dialog"
  >
    <div class="form">
      <p v-if="loadErr" class="err">{{ loadErr }}</p>
      <label class="field-label">Wer ist krank?</label>
      <Select
        ref="empSelect"
        v-model="empId"
        :options="employeeOptions"
        option-label="label"
        option-value="value"
        placeholder="Person wählen"
        class="w"
        filter
        data-testid="quick-sick-employee"
        @show="focusSelectFilterOnShow"
      />
      <div class="dates">
        <div>
          <label class="field-label">Von</label>
          <DatePicker v-model="from" date-format="dd.mm.yy" show-icon class="w" />
        </div>
        <div>
          <label class="field-label">Bis</label>
          <DatePicker v-model="to" date-format="dd.mm.yy" show-icon class="w" :min-date="from" />
        </div>
      </div>
      <p class="sub">Wochenenden, Feiertage, Schließtage und feste freie Tage werden übersprungen.</p>
      <label class="row">
        <span>Halber Tag</span>
        <InputSwitch v-model="halfDay" :disabled="!isSingleDay" />
      </label>
    </div>
    <template #footer>
      <Button label="Abbrechen" severity="secondary" text @click="quick.visible = false" />
      <Button
        label="Eintragen"
        severity="danger"
        :loading="saving"
        :disabled="empId == null"
        data-testid="quick-sick-save"
        @click="submit"
      />
    </template>
  </Dialog>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}
.dates {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem;
  margin-top: 0.35rem;
}
.w {
  width: 100%;
}
.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  margin-top: 0.5rem;
}
.field-label {
  display: block;
  margin: 0.35rem 0 0.15rem;
  font-size: 0.8rem;
  color: #64748b;
}
.sub {
  margin: 0.25rem 0 0;
  font-size: 0.8rem;
  color: #64748b;
}
.err {
  color: #b91c1c;
  margin: 0;
}
</style>
