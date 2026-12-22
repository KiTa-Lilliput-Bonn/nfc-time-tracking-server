<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import { useToast } from 'primevue/usetoast'

import { createCashBox, deleteCashBox, patchCashBox } from '@/api/groupCash'
import { fetchGroups } from '@/api/groups'
import type { CashBox, UserGroup } from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'

/** Kasse anlegen (box = null) oder Name, Gruppe und Sichtbarkeit ändern (nur Leitung). */
const props = defineProps<{ box: { id: number; name: string; group_id: number | null } | null }>()
const visible = defineModel<boolean>('visible', { required: true })
const emit = defineEmits<{ saved: [box: CashBox]; deleted: [] }>()

const toast = useToast()
const name = ref('')
const groupId = ref<number>(0)
const groups = ref<UserGroup[]>([])
const saving = ref(false)

const groupOptions = computed(() => [
  { label: 'Keine Gruppe', value: 0 },
  ...groups.value.map((g) => ({ label: g.name, value: g.id })),
])

watch(visible, async (open) => {
  if (!open) return
  name.value = props.box?.name ?? ''
  groupId.value = props.box?.group_id ?? 0
  try {
    groups.value = await fetchGroups()
  } catch {
    groups.value = []
  }
})

async function save() {
  if (!name.value.trim()) return
  saving.value = true
  try {
    const body = { name: name.value.trim(), group_id: groupId.value }
    const saved = props.box ? await patchCashBox(props.box.id, body) : await createCashBox(body)
    visible.value = false
    emit('saved', saved)
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Speichern fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    saving.value = false
  }
}

async function hide() {
  if (!props.box) return
  if (!confirm(`Kasse „${props.box.name}“ ausblenden? Buchungen und Belege bleiben gespeichert; unter „Kassen“ lässt sie sich wieder einblenden.`)) return
  saving.value = true
  try {
    const saved = await patchCashBox(props.box.id, { active: false })
    visible.value = false
    emit('saved', saved)
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Ausblenden fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    saving.value = false
  }
}

async function remove() {
  if (!props.box) return
  if (!confirm(`Kasse „${props.box.name}“ löschen? Das geht nur, solange sie keine Buchungen hat.`)) return
  saving.value = true
  try {
    await deleteCashBox(props.box.id)
    visible.value = false
    emit('deleted')
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Löschen fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:visible="visible" :header="box ? 'Kasse bearbeiten' : 'Neue Kasse'" modal :style="{ width: '420px' }">
    <div class="form">
      <label for="cash-box-name">Name</label>
      <InputText
        id="cash-box-name"
        v-model="name"
        class="w-full"
        autocomplete="off"
        placeholder="z. B. Vorschulkasse"
        data-testid="cash-box-name-input"
        @keyup.enter="save"
      />
      <label for="cash-box-group">Gruppe</label>
      <Select
        v-model="groupId"
        input-id="cash-box-group"
        :options="groupOptions"
        option-label="label"
        option-value="value"
        class="w-full"
        data-testid="cash-box-group"
      />
      <p class="hint">
        Die Gruppe ist nur eine Zuordnung. Wer die Kasse sieht und bucht, legen die Kassenwarte fest.
      </p>
    </div>
    <template #footer>
      <div class="footer">
        <div v-if="box" class="danger">
          <Button label="Ausblenden" icon="pi pi-eye-slash" severity="secondary" text :disabled="saving" data-testid="cash-box-hide" @click="hide" />
          <Button label="Löschen" icon="pi pi-trash" severity="danger" text :disabled="saving" data-testid="cash-box-delete" @click="remove" />
        </div>
        <div class="main">
          <Button label="Abbrechen" severity="secondary" text @click="visible = false" />
          <Button :label="box ? 'Speichern' : 'Anlegen'" :loading="saving" :disabled="!name.trim()" data-testid="cash-box-save" @click="save" />
        </div>
      </div>
    </template>
  </Dialog>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}
.form label {
  font-size: 0.8rem;
  color: #64748b;
}
.w-full {
  width: 100%;
}
.hint {
  font-size: 0.8rem;
  color: #64748b;
  margin: 0.25rem 0 0;
}
.footer {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0.5rem;
  width: 100%;
}
.danger,
.main {
  display: flex;
  gap: 0.25rem;
}
.main {
  margin-left: auto;
}
</style>
