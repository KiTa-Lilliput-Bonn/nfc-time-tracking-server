<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import Button from 'primevue/button'
import Card from 'primevue/card'
import { useToast } from 'primevue/usetoast'

import CashBoxEditDialog from '@/components/cash/CashBoxEditDialog.vue'
import { fetchCashBoxes, patchCashBox } from '@/api/groupCash'
import type { CashBox, CashBoxListItem } from '@/types/api'
import { getApiErrorMessage } from '@/utils/apiError'
import { useAuthStore } from '@/stores/auth'
import { formatEuro } from '@/utils/money'

const router = useRouter()
const auth = useAuthStore()
const toast = useToast()
const boxes = ref<CashBoxListItem[]>([])
const loading = ref(true)
const err = ref('')

const isLeitung = computed(() => auth.role === 'leitung' || auth.role === 'superadmin')
const activeBoxes = computed(() => boxes.value.filter((b) => b.active))
const hiddenBoxes = computed(() => boxes.value.filter((b) => !b.active))
const showNew = ref(false)

async function load() {
  boxes.value = await fetchCashBoxes()
}

onMounted(async () => {
  try {
    await load()
    // Kassenwarte mit genau einer Kasse landen direkt in ihrer Kasse.
    if (!isLeitung.value && boxes.value.length === 1) {
      await router.replace({ name: 'cash-box', params: { boxId: boxes.value[0].id } })
    }
  } catch {
    err.value = 'Kassen konnten nicht geladen werden.'
  } finally {
    loading.value = false
  }
})

async function onCreated(b: CashBox) {
  toast.add({ severity: 'success', summary: 'Kasse angelegt', detail: 'Jetzt noch die Kassenwarte eintragen.', life: 10000 })
  await router.push({ name: 'cash-box', params: { boxId: b.id } })
}

async function show(b: CashBoxListItem) {
  try {
    await patchCashBox(b.id, { active: true })
    toast.add({ severity: 'success', summary: 'Kasse eingeblendet', life: 10000 })
    await load()
  } catch (e) {
    toast.add({ severity: 'error', summary: 'Einblenden fehlgeschlagen', detail: getApiErrorMessage(e), life: 10000 })
  }
}
</script>

<template>
  <div class="page">
    <div v-if="isLeitung" class="toolbar">
      <Button label="Neue Kasse" icon="pi pi-plus" data-testid="cash-box-new" @click="showNew = true" />
    </div>
    <p v-if="err" class="err">{{ err }}</p>
    <p v-else-if="loading" class="muted">Laden…</p>
    <p v-else-if="!activeBoxes.length" class="muted">
      <template v-if="isLeitung">Es gibt noch keine Kasse. Mit „Neue Kasse“ legen Sie eine an, mit oder ohne Gruppe.</template>
      <template v-else>Sie sind für keine Kasse als Kassenwart eingetragen.</template>
    </p>
    <div v-if="!loading && activeBoxes.length" class="grid">
      <RouterLink
        v-for="b in activeBoxes"
        :key="b.id"
        :to="{ name: 'cash-box', params: { boxId: b.id } }"
        class="box-link"
        data-testid="cash-box-card"
      >
        <Card class="box">
          <template #title>{{ b.name }}</template>
          <template #subtitle>
            <span v-if="b.group_name">Gruppe {{ b.group_name }}</span>
            <span v-else>ohne Gruppe</span>
          </template>
          <template #content>
            <dl v-if="b.summary" class="figures">
              <div>
                <dt>Kassenstand</dt>
                <dd :class="{ neg: b.summary.balance_cents < 0 }">{{ formatEuro(b.summary.balance_cents) }}</dd>
              </div>
              <div>
                <dt>Ansparkonto</dt>
                <dd>{{ formatEuro(b.summary.savings_cents) }}</dd>
              </div>
            </dl>
            <p class="muted small">
              Kassenwarte:
              <template v-if="b.keepers.length">{{ b.keepers.map((k) => k.display_name).join(', ') }}</template>
              <template v-else>noch keine</template>
            </p>
          </template>
        </Card>
      </RouterLink>
    </div>
    <section v-if="isLeitung && hiddenBoxes.length" class="hidden-boxes">
      <h3>Ausgeblendet</h3>
      <p class="muted small">Ausgeblendete Kassen sieht niemand; Buchungen und Belege bleiben gespeichert.</p>
      <ul>
        <li v-for="b in hiddenBoxes" :key="b.id" data-testid="cash-box-hidden">
          <span>{{ b.name }}<span v-if="b.group_name" class="muted"> · Gruppe {{ b.group_name }}</span></span>
          <Button label="Einblenden" icon="pi pi-eye" size="small" text data-testid="cash-box-show" @click="show(b)" />
        </li>
      </ul>
    </section>
    <CashBoxEditDialog v-model:visible="showNew" :box="null" @saved="onCreated" />
  </div>
</template>

<style scoped>
.page {
  max-width: 960px;
}
.toolbar {
  margin-bottom: 1rem;
}
.hidden-boxes {
  margin-top: 2rem;
}
.hidden-boxes h3 {
  font-size: 1rem;
  margin: 0 0 0.25rem;
}
.hidden-boxes ul {
  list-style: none;
  padding: 0;
  margin: 0.5rem 0 0;
}
.hidden-boxes li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.25rem 0;
  border-bottom: 1px solid #e2e8f0;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 1rem;
}
.box-link {
  text-decoration: none;
  color: inherit;
}
.box {
  height: 100%;
  transition: box-shadow 0.15s ease;
}
.box-link:hover .box {
  box-shadow: 0 4px 16px rgba(15, 23, 42, 0.12);
}
.figures {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.5rem;
  margin: 0 0 0.75rem;
}
.figures dt {
  font-size: 0.8rem;
  color: #64748b;
}
.figures dd {
  margin: 0;
  font-size: 1.2rem;
  font-weight: 600;
  color: #0f172a;
}
.figures dd.neg {
  color: #b91c1c;
}
.muted {
  color: #64748b;
}
.small {
  font-size: 0.85rem;
  margin: 0;
}
.err {
  color: #b91c1c;
}
</style>
