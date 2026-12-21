<script setup lang="ts">
import { ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputNumber from 'primevue/inputnumber'
import { useToast } from 'primevue/usetoast'

import { fetchChildSickRules, putChildSickRules } from '@/api/childSick'
import type { ChildSickRule } from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'

/** Gesetzliche Werte für Kinderkrankentage je Jahr bearbeiten (gelten bis zur nächsten Zeile). */
const visible = defineModel<boolean>('visible', { required: true })
const emit = defineEmits<{ saved: [] }>()

const toast = useToast()
const rules = ref<ChildSickRule[]>([])
const defaults = ref<ChildSickRule[]>([])
const loading = ref(false)
const saving = ref(false)

async function load() {
  loading.value = true
  try {
    const r = await fetchChildSickRules()
    rules.value = r.rules.map((x) => ({ ...x }))
    defaults.value = r.defaults
  } catch {
    toast.add({ severity: 'error', summary: 'Werte konnten nicht geladen werden', life: 8000 })
  } finally {
    loading.value = false
  }
}

watch(visible, (v) => {
  if (v) void load()
})

function addRow() {
  const last = rules.value[rules.value.length - 1]
  const year = Math.max(new Date().getFullYear() + 1, (last?.from_year ?? 0) + 1)
  rules.value.push({ ...(last ?? defaults.value[0]!), from_year: year })
}

function removeRow(i: number) {
  rules.value.splice(i, 1)
}

function resetDefaults() {
  rules.value = defaults.value.map((x) => ({ ...x }))
}

async function save() {
  saving.value = true
  try {
    const r = await putChildSickRules(rules.value)
    rules.value = r.rules.map((x) => ({ ...x }))
    toast.add({ severity: 'success', summary: 'Gesetzliche Werte gespeichert', life: 5000 })
    emit('saved')
    visible.value = false
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Speichern fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog
    v-model:visible="visible"
    header="Kinderkrankentage: gesetzliche Werte"
    modal
    :style="{ width: '44rem', maxWidth: '96vw' }"
  >
    <p class="hint">
      Tage je Kind und Obergrenze pro Kalenderjahr (§ 45 SGB V), je Elternteil. Eine Zeile gilt ab ihrem Jahr bis
      zur nächsten. Vorbelegt: 2024–2026 15 Tage je Kind, höchstens 35 (alleinerziehend 30 / 70); ab 2027 die
      Dauerregel 10 / 25 (alleinerziehend 20 / 50). Ändert der Gesetzgeber die Werte, hier anpassen.
    </p>
    <div v-if="loading" class="muted">Laden…</div>
    <div v-else class="tbl-wrap">
      <table class="tbl" data-testid="child-sick-rules">
        <thead>
          <tr>
            <th>ab Jahr</th>
            <th>Tage je Kind</th>
            <th>höchstens</th>
            <th>allein­erziehend je Kind</th>
            <th>allein­erziehend höchstens</th>
            <th />
          </tr>
        </thead>
        <tbody>
          <tr v-for="(r, i) in rules" :key="i">
            <td><InputNumber v-model="r.from_year" :use-grouping="false" :min="2000" :max="2100" input-class="num" /></td>
            <td><InputNumber v-model="r.days_per_child" :min="0" :max="366" :max-fraction-digits="1" input-class="num" /></td>
            <td><InputNumber v-model="r.max_days" :min="0" :max="366" :max-fraction-digits="1" input-class="num" /></td>
            <td>
              <InputNumber v-model="r.days_per_child_single" :min="0" :max="366" :max-fraction-digits="1" input-class="num" />
            </td>
            <td><InputNumber v-model="r.max_days_single" :min="0" :max="366" :max-fraction-digits="1" input-class="num" /></td>
            <td>
              <Button
                icon="pi pi-trash"
                text
                rounded
                severity="danger"
                aria-label="Zeile löschen"
                :disabled="rules.length <= 1"
                @click="removeRow(i)"
              />
            </td>
          </tr>
        </tbody>
      </table>
      <div class="row-actions">
        <Button label="Jahr hinzufügen" icon="pi pi-plus" text size="small" @click="addRow" />
        <Button label="Vorbelegung wiederherstellen" text size="small" severity="secondary" @click="resetDefaults" />
      </div>
    </div>
    <template #footer>
      <Button label="Abbrechen" severity="secondary" text @click="visible = false" />
      <Button label="Speichern" :loading="saving" data-testid="child-sick-rules-save" @click="save" />
    </template>
  </Dialog>
</template>

<style scoped>
.hint {
  margin: 0 0 0.75rem;
  color: #475569;
  font-size: 0.9rem;
}
.tbl-wrap {
  overflow-x: auto;
}
.tbl {
  border-collapse: collapse;
  width: 100%;
}
.tbl th {
  text-align: left;
  font-size: 0.8rem;
  font-weight: 600;
  color: #64748b;
  padding: 0.25rem;
}
.tbl td {
  padding: 0.25rem;
}
.tbl :deep(.num) {
  width: 5.5rem;
}
.row-actions {
  display: flex;
  gap: 0.5rem;
  margin-top: 0.5rem;
}
.muted {
  color: #64748b;
}
</style>
