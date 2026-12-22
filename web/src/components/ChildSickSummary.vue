<script setup lang="ts">
import { computed } from 'vue'

import type { ChildSickBalance } from '@/types/api'
import { formatGermanDate } from '@/utils/dates'
import { formatDays } from '@/utils/hours'

/** Kinderkrankentage eines Jahres: genommen / Anspruch, Rest, Grundlage der Rechnung. */
const props = defineProps<{
  balance: ChildSickBalance
  /** Eingetragene Tage auflisten. */
  showDates?: boolean
}>()

const over = computed(() => props.balance.profile_year > 0 && props.balance.remaining < 0)

const pct = computed(() => {
  const b = props.balance
  if (b.entitlement <= 0) return b.taken > 0 ? 100 : 0
  return Math.min(100, (100 * b.taken) / b.entitlement)
})

function daysWord(n: number): string {
  return n === 1 ? 'Tag' : 'Tage'
}

const basis = computed(() => {
  const b = props.balance
  if (b.profile_year === 0) return ''
  if (b.children === 0) return 'Keine Kinder unter 12 eingetragen.'
  const kids = b.children === 1 ? '1 Kind unter 12' : `${b.children} Kinder unter 12`
  const r = b.rule
  const per = b.single_parent ? r.days_per_child_single : r.days_per_child
  const max = b.single_parent ? r.max_days_single : r.max_days
  return `${kids}${b.single_parent ? ', alleinerziehend' : ''} · ${formatDays(per)} Tage je Kind, höchstens ${formatDays(max)}`
})

const dates = computed(() => (props.balance.dates ?? []).map((d) => formatGermanDate(d)).join(', '))
</script>

<template>
  <div class="cs" data-testid="child-sick-summary">
    <p class="headline">
      <strong data-testid="child-sick-taken">{{ formatDays(balance.taken) }}</strong>
      <template v-if="balance.profile_year > 0">
        von {{ formatDays(balance.entitlement) }} {{ daysWord(balance.entitlement) }} genommen
      </template>
      <template v-else> {{ daysWord(balance.taken) }} genommen</template>
    </p>
    <div v-if="balance.profile_year > 0 && balance.entitlement > 0" class="bar" :class="{ 'bar--over': over }">
      <div class="bar-fill" :style="{ width: `${pct}%` }" />
    </div>
    <p v-if="over" class="over" data-testid="child-sick-over">
      {{ formatDays(-balance.remaining) }} {{ daysWord(-balance.remaining) }} über dem gesetzlichen Anspruch.
    </p>
    <p v-else-if="balance.profile_year > 0 && balance.entitlement > 0" class="rest" data-testid="child-sick-remaining">
      Noch {{ formatDays(balance.remaining) }} {{ daysWord(balance.remaining) }} übrig.
    </p>
    <p v-if="basis" class="muted small">{{ basis }}</p>
    <p v-else class="muted small">
      Noch keine Angaben zu Kindern hinterlegt, deshalb ist kein Anspruch berechnet. Die Leitung trägt sie ein.
    </p>
    <p v-if="showDates && dates" class="muted small">Eingetragen: {{ dates }}</p>
  </div>
</template>

<style scoped>
.cs {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}
.headline {
  margin: 0;
  font-size: 1.05rem;
}
.bar {
  height: 0.6rem;
  border-radius: 999px;
  background: #e2e8f0;
  overflow: hidden;
}
.bar-fill {
  height: 100%;
  background: #f59e0b;
}
.bar--over .bar-fill {
  background: #dc2626;
}
.rest {
  margin: 0;
  color: #334155;
}
.over {
  margin: 0;
  color: #b91c1c;
  font-weight: 600;
}
.muted {
  color: #64748b;
  margin: 0;
}
.small {
  font-size: 0.85rem;
}
</style>
