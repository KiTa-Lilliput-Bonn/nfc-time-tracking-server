<script setup lang="ts">
import { ref, watch } from 'vue'
import Button from 'primevue/button'
import Card from 'primevue/card'
import Checkbox from 'primevue/checkbox'
import InputNumber from 'primevue/inputnumber'
import { useToast } from 'primevue/usetoast'

import ChildSickRulesDialog from '@/components/ChildSickRulesDialog.vue'
import ChildSickSummary from '@/components/ChildSickSummary.vue'
import { fetchEmployeeChildSick, putEmployeeChildSickProfile } from '@/api/childSick'
import type { ChildSickBalance } from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'

/** Leitung: Kinderkrankentage einer Person mit Angaben (Kinder unter 12, alleinerziehend) je Jahr. */
const props = defineProps<{
  employeeId: number
  canEdit: boolean
}>()

const toast = useToast()
const year = ref(new Date().getFullYear())
const balance = ref<ChildSickBalance | null>(null)
const loading = ref(false)
const children = ref(0)
const singleParent = ref(false)
const saving = ref(false)
const rulesVisible = ref(false)

async function load() {
  loading.value = true
  try {
    balance.value = await fetchEmployeeChildSick(props.employeeId, year.value)
    children.value = balance.value.children
    singleParent.value = balance.value.single_parent
  } catch {
    balance.value = null
  } finally {
    loading.value = false
  }
}

watch([() => props.employeeId, year], () => void load(), { immediate: true })

async function saveProfile() {
  saving.value = true
  try {
    balance.value = await putEmployeeChildSickProfile(props.employeeId, {
      year: year.value,
      children: children.value ?? 0,
      single_parent: singleParent.value,
    })
    toast.add({ severity: 'success', summary: 'Angaben gespeichert', life: 4000 })
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Speichern fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Card class="child-sick-card" data-testid="employee-child-sick">
    <template #title>
      <div class="title">
        <span>Kinderkrankentage {{ year }}</span>
        <span class="year-nav">
          <Button icon="pi pi-chevron-left" text rounded size="small" aria-label="Vorjahr" @click="year--" />
          <Button icon="pi pi-chevron-right" text rounded size="small" aria-label="Nächstes Jahr" @click="year++" />
        </span>
      </div>
    </template>
    <template #content>
      <div v-if="loading && !balance" class="muted">Laden…</div>
      <template v-else-if="balance">
        <ChildSickSummary :balance="balance" show-dates />
        <div v-if="canEdit" class="profile">
          <div class="field">
            <label for="cs-children">Kinder unter 12</label>
            <InputNumber
              v-model="children"
              input-id="cs-children"
              :min="0"
              :max="20"
              show-buttons
              :use-grouping="false"
              input-class="kids"
              data-testid="child-sick-children"
            />
          </div>
          <div class="check">
            <Checkbox v-model="singleParent" input-id="cs-single" binary data-testid="child-sick-single" />
            <label for="cs-single">alleinerziehend</label>
          </div>
          <Button
            :label="`Ab ${year} speichern`"
            size="small"
            :loading="saving"
            data-testid="child-sick-save"
            @click="saveProfile"
          />
        </div>
        <p v-if="canEdit" class="muted small">
          Die Angaben gelten ab dem gespeicherten Jahr, bis sie geändert werden<template
            v-if="balance.profile_year > 0 && balance.profile_year !== year"
          >
            (zurzeit Angaben von {{ balance.profile_year }})</template
          >. Bitte nur Kinder zählen, für die Anspruch besteht (unter 12 oder mit Behinderung).
          <button type="button" class="link" data-testid="child-sick-rules-open" @click="rulesVisible = true">
            Gesetzliche Werte …
          </button>
        </p>
      </template>
      <p v-else class="muted">Kinderkrankentage konnten nicht geladen werden.</p>
      <ChildSickRulesDialog v-model:visible="rulesVisible" @saved="load" />
    </template>
  </Card>
</template>

<style scoped>
.title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
}
.year-nav {
  display: inline-flex;
}
.profile {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 0.75rem 1.25rem;
  margin-top: 0.85rem;
  padding-top: 0.75rem;
  border-top: 1px solid #e2e8f0;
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
.field :deep(.kids) {
  width: 3.5rem;
}
.check {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding-bottom: 0.5rem;
}
.muted {
  color: #64748b;
  margin: 0.5rem 0 0;
}
.small {
  font-size: 0.85rem;
}
.link {
  background: none;
  border: none;
  padding: 0;
  color: #4f46e5;
  cursor: pointer;
  font: inherit;
  text-decoration: underline;
}
</style>
