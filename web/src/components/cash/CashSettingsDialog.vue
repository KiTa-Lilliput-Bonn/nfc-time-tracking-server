<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import { useToast } from 'primevue/usetoast'

import { deleteCashAllowance, deleteCashOpening, putCashAllowance, putCashOpening } from '@/api/groupCash'
import type { CashBoxDetail } from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'
import { formatGermanDate, toISODateLocal } from '@/utils/dates'
import { centsToInput, formatEuro, monthLabel, parseEuroToCents } from '@/utils/money'

const props = defineProps<{
  visible: boolean
  box: CashBoxDetail
}>()

const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'saved'): void
}>()

const toast = useToast()
const today = toISODateLocal(new Date())

/* Anfangsbestand */
const openingDate = ref('')
const openingCash = ref('')
const openingSavings = ref('')
const openingSaving = ref(false)

function resetOpening() {
  const s = props.box.summary
  const firstEntry = props.box.entries.at(-1)?.entry_date
  openingDate.value = s.opening_date ?? firstEntry ?? today
  openingCash.value = s.opening_date ? centsToInput(s.opening_cash_cents) : ''
  openingSavings.value = s.opening_date ? centsToInput(s.opening_savings_cents) : ''
}

async function saveOpening() {
  const cash = parseEuroToCents(openingCash.value || '0')
  const savings = parseEuroToCents(openingSavings.value || '0')
  if (cash == null || savings == null) {
    toast.add({ severity: 'warn', summary: 'Bitte gültige Beträge eingeben, z. B. 42,50.', life: 8000 })
    return
  }
  if (!openingDate.value) {
    toast.add({ severity: 'warn', summary: 'Bitte den Stichtag angeben.', life: 8000 })
    return
  }
  openingSaving.value = true
  try {
    await putCashOpening(props.box.group_id, { date: openingDate.value, cash_cents: cash, savings_cents: savings })
    toast.add({ severity: 'success', summary: 'Anfangsbestand gespeichert', life: 3000 })
    emit('saved')
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Speichern nicht möglich', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    openingSaving.value = false
  }
}

async function removeOpening() {
  if (!confirm('Anfangsbestand löschen? Kassenstand und Ansparkonto werden ohne ihn neu berechnet.')) return
  try {
    await deleteCashOpening(props.box.group_id)
    openingCash.value = ''
    openingSavings.value = ''
    emit('saved')
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Löschen fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  }
}

/* Monatsanspruch */
const allowanceFrom = ref(today.slice(0, 7))
const allowanceAmount = ref('')
const allowanceSaving = ref(false)
const allowancesDesc = computed(() => [...props.box.allowances].reverse())

/* Felder bei jedem Öffnen aus dem aktuellen Stand füllen. */
watch(
  () => props.visible,
  (open) => {
    if (!open) return
    resetOpening()
    allowanceFrom.value = today.slice(0, 7)
    allowanceAmount.value = ''
  },
  { immediate: true },
)

async function saveAllowance() {
  const cents = parseEuroToCents(allowanceAmount.value)
  if (cents == null) {
    toast.add({ severity: 'warn', summary: 'Bitte einen gültigen Betrag eingeben, z. B. 100,00.', life: 8000 })
    return
  }
  if (!allowanceFrom.value) {
    toast.add({ severity: 'warn', summary: 'Bitte den Monat angeben, ab dem der Betrag gilt.', life: 8000 })
    return
  }
  allowanceSaving.value = true
  try {
    await putCashAllowance(props.box.group_id, allowanceFrom.value, cents)
    allowanceAmount.value = ''
    toast.add({ severity: 'success', summary: 'Monatsanspruch gespeichert', life: 3000 })
    emit('saved')
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Speichern fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    allowanceSaving.value = false
  }
}

async function removeAllowance(id: number, from: string) {
  if (!confirm(`Anspruch ab ${monthLabel(from)} löschen? Das Ansparkonto wird neu berechnet.`)) return
  try {
    await deleteCashAllowance(props.box.group_id, id)
    emit('saved')
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Löschen fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  }
}
</script>

<template>
  <Dialog
    :visible="visible"
    modal
    header="Kasseneinstellungen"
    :style="{ width: 'min(560px, 96vw)' }"
    :breakpoints="{ '600px': '100vw' }"
    @update:visible="emit('update:visible', $event)"
  >
    <section class="section" data-testid="cash-settings-opening">
      <h3 class="sub">Anfangsbestand</h3>
      <p v-if="box.summary.opening_date" class="text">
        Am {{ formatGermanDate(box.summary.opening_date) }} lagen
        <strong>{{ formatEuro(box.summary.opening_cash_cents) }}</strong> in der Kasse und
        <strong>{{ formatEuro(box.summary.opening_savings_cents) }}</strong> im Ansparkonto.
      </p>
      <p v-else class="muted small text">
        Wenn die Kasse schon vor der Erfassung hier Geld hatte, tragen Sie den Bestand von Kasse und Ansparkonto zum
        Stichtag ein. Buchungen beginnen dann am Stichtag. Monatsbeträge ab dem Monat des Stichtags laufen weiter ins
        Ansparkonto.
      </p>
      <div v-if="box.can_edit" class="form">
        <div class="field full">
          <label for="op-date">Stichtag</label>
          <input id="op-date" v-model="openingDate" type="date" :max="today" class="p-inputtext p-component w" />
        </div>
        <div class="field">
          <label for="op-cash">Bargeld in der Kasse (€)</label>
          <InputText id="op-cash" v-model="openingCash" inputmode="decimal" placeholder="0,00" class="w" />
        </div>
        <div class="field">
          <label for="op-savings">Guthaben im Ansparkonto (€)</label>
          <InputText id="op-savings" v-model="openingSavings" inputmode="decimal" placeholder="0,00" class="w" />
        </div>
        <div class="buttons full">
          <Button v-if="box.summary.opening_date" label="Löschen" severity="danger" text @click="removeOpening" />
          <Button
            :label="box.summary.opening_date ? 'Anfangsbestand ändern' : 'Anfangsbestand speichern'"
            :loading="openingSaving"
            data-testid="cash-opening-save"
            @click="saveOpening"
          />
        </div>
      </div>
    </section>

    <section class="section">
      <h3 class="sub">Monatsanspruch</h3>
      <p class="muted small text">
        Was der Kasse in einem Monat zusteht, aber nicht als Monatsbetrag ausgezahlt wird, geht am Monatsende ins
        Ansparkonto.
      </p>
      <p v-if="!allowancesDesc.length" class="muted small">Noch kein Monatsanspruch eingetragen.</p>
      <ul v-else class="allowances">
        <li v-for="a in allowancesDesc" :key="a.id" data-testid="cash-allowance">
          <span>ab {{ monthLabel(a.valid_from) }}: <strong>{{ formatEuro(a.amount_cents) }}</strong></span>
          <Button
            v-if="box.can_edit"
            icon="pi pi-trash"
            text
            rounded
            size="small"
            severity="secondary"
            :aria-label="`Anspruch ab ${monthLabel(a.valid_from)} löschen`"
            @click="removeAllowance(a.id, a.valid_from)"
          />
        </li>
      </ul>
      <div v-if="box.can_edit" class="form">
        <div class="field">
          <label for="al-from">Gültig ab</label>
          <input id="al-from" v-model="allowanceFrom" type="month" class="p-inputtext p-component w" />
        </div>
        <div class="field">
          <label for="al-amount">Betrag pro Monat (€)</label>
          <InputText id="al-amount" v-model="allowanceAmount" inputmode="decimal" placeholder="100,00" class="w" />
        </div>
        <div class="buttons full">
          <Button label="Anspruch speichern" :loading="allowanceSaving" data-testid="cash-allowance-save" @click="saveAllowance" />
        </div>
      </div>
    </section>

    <template #footer>
      <Button label="Schließen" severity="secondary" text data-testid="cash-settings-close" @click="emit('update:visible', false)" />
    </template>
  </Dialog>
</template>

<style scoped>
.section + .section {
  border-top: 1px solid #e2e8f0;
  margin-top: 1rem;
  padding-top: 0.25rem;
}
.sub {
  font-size: 0.95rem;
  margin: 0.75rem 0 0.5rem;
  color: #0f172a;
}
.text {
  margin-top: 0;
}
.form {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem;
  margin-top: 0.5rem;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 0.3rem;
}
.field label {
  font-size: 0.85rem;
  color: #64748b;
}
.full {
  grid-column: span 2;
}
.buttons {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
}
.allowances {
  list-style: none;
  margin: 0;
  padding: 0;
}
.allowances li {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.w {
  width: 100%;
}
.muted {
  color: #64748b;
}
.small {
  font-size: 0.85rem;
}
@media (max-width: 480px) {
  .form {
    grid-template-columns: 1fr;
  }
  .full {
    grid-column: auto;
  }
}
</style>
