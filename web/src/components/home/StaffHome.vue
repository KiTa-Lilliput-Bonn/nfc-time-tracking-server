<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import {
  fetchMeAttention,
  fetchMeDays,
  fetchMeHoursAccount,
  fetchMeSchedule,
  fetchMeTimes,
  fetchMeVacation,
  type AttentionResult,
} from '@/api/me'
import { fetchMyRequests } from '@/api/requests'
import { balanceClass, formatDays, formatHoursHM } from '@/utils/hours'
import { addDays, formatGermanTime, toISODateLocal } from '@/utils/dates'
import { coveredByPendingRequest, requestTitle, shortDayLabel } from '@/utils/requestLabels'
import type { ChangeRequest, HoursAccount, Schedule, VacationBalance } from '@/types/api'

/** Startseite für Mitarbeitende: erst was zu tun ist, dann die drei Zahlen, dann Schnellaktionen. */
const auth = useAuthStore()

const loading = ref(true)
const err = ref('')
const todayISO = toISODateLocal(new Date())

const todayNetHours = ref(0)
const todayOpenSince = ref<string | null>(null)
const todayHasStamps = ref(false)
const todayShift = ref<Schedule | null>(null)
const nextShift = ref<Schedule | null>(null)
const nextShiftMates = ref<string[]>([])
const hoursAccount = ref<HoursAccount | null>(null)
const vacation = ref<VacationBalance | null>(null)
const attention = ref<AttentionResult | null>(null)
const requests = ref<ChangeRequest[]>([])

const firstName = computed(() => (auth.user?.display_name || '').split(' ')[0])

// --- Hinweise ---

const DISMISS_KEY = 'home.dismissedDecisions'
const dismissed = ref<Set<number>>(new Set(JSON.parse(localStorage.getItem(DISMISS_KEY) || '[]') as number[]))
function dismissDecision(id: number) {
  dismissed.value = new Set([...dismissed.value, id])
  localStorage.setItem(DISMISS_KEY, JSON.stringify([...dismissed.value].slice(-50)))
}

interface Hint {
  key: string
  tone: 'warn' | 'ok' | 'bad'
  title: string
  detail: string
  action?: { label: string; to: string }
  dismissId?: number
}

const hints = computed((): Hint[] => {
  const out: Hint[] = []
  const a = attention.value
  if (a) {
    for (const p of a.open_punches) {
      if (coveredByPendingRequest(requests.value, p.work_date)) continue
      const yesterday = toISODateLocal(addDays(new Date(), -1))
      out.push({
        key: `open-${p.work_date}`,
        tone: 'warn',
        title: p.work_date === yesterday ? 'Gestern fehlt dein „Gehen“' : `Am ${shortDayLabel(p.work_date)} fehlt dein „Gehen“`,
        detail: `${shortDayLabel(p.work_date)} · gekommen ${formatGermanTime(p.punch_in)}, gegangen fehlt`,
        action: { label: 'Jetzt nachtragen', to: `/my/requests?type=time_correction&date=${p.work_date}` },
      })
    }
    for (const g of a.gaps) {
      if (coveredByPendingRequest(requests.value, g.schedule_date)) continue
      out.push({
        key: `gap-${g.schedule_date}`,
        tone: 'warn',
        title: `${shortDayLabel(g.schedule_date)}: keine Zeit erfasst`,
        detail: `Geplant war ${g.shift_start}–${g.shift_end}. Bitte Zeit nachtragen oder Abwesenheit beantragen.`,
        action: { label: 'Zeit nachtragen', to: `/my/requests?type=time_entry&date=${g.schedule_date}` },
      })
    }
  }
  const since = toISODateLocal(addDays(new Date(), -14))
  for (const r of requests.value) {
    if (r.status !== 'approved' && r.status !== 'rejected') continue
    if (!r.decided_at || r.decided_at.slice(0, 10) < since || dismissed.value.has(r.id)) continue
    const ok = r.status === 'approved'
    out.push({
      key: `dec-${r.id}`,
      tone: ok ? 'ok' : 'bad',
      title: `${requestTitle(r)} ${ok ? 'genehmigt' : 'abgelehnt'}`,
      detail: r.decision_comment ? `„${r.decision_comment}“${r.decided_by_name ? ` · ${r.decided_by_name}` : ''}` : '',
      dismissId: r.id,
      action: ok ? undefined : { label: 'Ansehen', to: '/my/requests' },
    })
  }
  return out
})

const todayLine = computed(() => {
  const sh = todayShift.value
  if (todayOpenSince.value) {
    return `Eingestempelt seit ${formatGermanTime(todayOpenSince.value)}${sh ? ` · bis ${sh.shift_end} geplant` : ''}`
  }
  if (todayHasStamps.value) return 'Nach Pausenabzug · zählt ab morgen im Stundenkonto'
  if (sh) return `Noch nicht gestempelt · geplant ${sh.shift_start}–${sh.shift_end}`
  return 'Heute noch nicht gestempelt'
})

const pendingCount = computed(() => requests.value.filter((r) => r.status === 'pending').length)

async function load() {
  loading.value = true
  err.value = ''
  const now = new Date()
  try {
    const [times, days, acc, vac, sch, att, reqs] = await Promise.all([
      fetchMeTimes(todayISO, todayISO),
      fetchMeDays(todayISO, todayISO).catch(() => ({ days: [], counted_through: '' })),
      fetchMeHoursAccount().catch((): HoursAccount | null => null),
      fetchMeVacation().catch((): VacationBalance | null => null),
      fetchMeSchedule(todayISO, toISODateLocal(addDays(now, 21))).catch(() => null),
      fetchMeAttention().catch((): AttentionResult | null => null),
      fetchMyRequests().catch((): ChangeRequest[] => []),
    ])
    const work = times.work_periods.filter((p) => !p.is_break)
    todayHasStamps.value = work.length > 0
    let net = (days.days?.[0]?.net_minutes ?? 0) / 60
    const open = work.find((p) => !p.punch_out)
    todayOpenSince.value = open ? open.punch_in : null
    if (open) net += Math.max(0, (now.getTime() - new Date(open.punch_in).getTime()) / 3_600_000)
    todayNetHours.value = net
    hoursAccount.value = acc
    vacation.value = vac
    attention.value = att
    requests.value = reqs
    if (sch) {
      const upcoming = [...sch.schedules].sort(
        (a, b) => a.schedule_date.localeCompare(b.schedule_date) || a.shift_start.localeCompare(b.shift_start),
      )
      todayShift.value = upcoming.find((s) => s.schedule_date === todayISO) ?? null
      nextShift.value = upcoming.find((s) => s.schedule_date > todayISO) ?? null
      const ns = nextShift.value
      nextShiftMates.value = ns
        ? sch.colleagues.filter((c) => c.schedule_date === ns.schedule_date).map((c) => c.display_name.split(' ')[0])
        : []
    }
  } catch {
    err.value = 'Die Startseite konnte nicht geladen werden.'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="home">
    <p class="hello">Hallo {{ firstName }}</p>
    <p v-if="err" class="err">{{ err }}</p>
    <p v-if="loading" class="muted">Laden…</p>
    <template v-else>
      <div v-if="hints.length" class="hints" data-testid="home-hints">
        <div v-for="h in hints" :key="h.key" class="hint" :class="`hint--${h.tone}`" :data-testid="`hint-${h.key}`">
          <span
            class="hint-icon pi"
            :class="h.tone === 'ok' ? 'pi-check-circle' : h.tone === 'bad' ? 'pi-times-circle' : 'pi-exclamation-triangle'"
            aria-hidden="true"
          />
          <div class="hint-body">
            <strong>{{ h.title }}</strong>
            <span v-if="h.detail" class="hint-detail">{{ h.detail }}</span>
          </div>
          <RouterLink v-if="h.action" :to="h.action.to" class="hint-action">{{ h.action.label }}</RouterLink>
          <button
            v-if="h.dismissId"
            type="button"
            class="hint-close"
            aria-label="Hinweis ausblenden"
            @click="dismissDecision(h.dismissId)"
          >
            ×
          </button>
        </div>
      </div>

      <section class="card today" data-testid="home-today">
        <div class="today-head">
          <span class="label">Heute</span>
          <span v-if="todayOpenSince" class="pill pill--in">im Haus</span>
        </div>
        <p class="big" data-testid="dashboard-today">{{ formatHoursHM(todayNetHours) }}</p>
        <p class="sub">{{ todayLine }}</p>
      </section>

      <div class="tiles">
        <RouterLink to="/my/balance" class="card tile" data-testid="home-balance">
          <span class="label">Stundenkonto</span>
          <span
            v-if="hoursAccount"
            class="tile-value"
            :class="balanceClass(hoursAccount.balance_hours)"
            data-testid="dashboard-hours-account"
            >{{ formatHoursHM(hoursAccount.balance_hours, { signed: true }) }}</span
          >
          <span v-else class="tile-value">—</span>
          <span class="sub">bis gestern</span>
        </RouterLink>
        <RouterLink to="/my/vacation" class="card tile" data-testid="home-vacation">
          <span class="label">Urlaub {{ vacation?.year ?? '' }}</span>
          <span class="tile-value">{{ vacation ? `${formatDays(vacation.free)} ${vacation.free === 1 ? 'Tag' : 'Tage'} frei` : '—' }}</span>
          <span v-if="vacation" class="sub">von {{ formatDays(vacation.total) }} · {{ formatDays(vacation.planned) }} geplant</span>
        </RouterLink>
      </div>

      <section>
        <h2 class="section">Schnell erledigen</h2>
        <div class="actions">
          <RouterLink to="/my/requests?type=vacation" class="action" data-testid="home-action-vacation">
            <span class="pi pi-sun" aria-hidden="true" /> Urlaub beantragen <span class="pi pi-chevron-right chev" />
          </RouterLink>
          <RouterLink to="/my/requests?type=time_correction" class="action" data-testid="home-action-correction">
            <span class="pi pi-clock" aria-hidden="true" /> Zeit korrigieren <span class="pi pi-chevron-right chev" />
          </RouterLink>
          <RouterLink to="/my/requests?type=child_sick" class="action" data-testid="home-action-child-sick">
            <span class="pi pi-heart" aria-hidden="true" /> Kind krank melden <span class="pi pi-chevron-right chev" />
          </RouterLink>
        </div>
        <p v-if="pendingCount" class="sub pending-note">
          {{ pendingCount === 1 ? '1 Antrag wartet' : `${pendingCount} Anträge warten` }} auf die Leitung ·
          <RouterLink to="/my/requests">ansehen</RouterLink>
        </p>
      </section>

      <RouterLink to="/my/schedule" class="card next" data-testid="home-next-shift">
        <span class="label">Nächster Dienst</span>
        <span v-if="nextShift" class="next-value">
          {{ shortDayLabel(nextShift.schedule_date) }} · {{ nextShift.shift_start }}–{{ nextShift.shift_end }}
        </span>
        <span v-else class="sub">Kein Eintrag in den nächsten drei Wochen</span>
        <span v-if="nextShiftMates.length" class="sub">Mit dir: {{ nextShiftMates.join(', ') }}</span>
      </RouterLink>
    </template>
  </div>
</template>

<style scoped>
.home {
  display: flex;
  flex-direction: column;
  gap: 1rem;
  max-width: 560px;
}
.hello {
  margin: 0;
  font-size: 1.3rem;
  font-weight: 700;
  color: #0f172a;
}
.card {
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 1rem;
  text-decoration: none;
  color: #0f172a;
}
.label {
  font-size: 0.8rem;
  color: #64748b;
  font-weight: 600;
}
.sub {
  margin: 0;
  font-size: 0.82rem;
  color: #64748b;
}
.big {
  margin: 0.2rem 0 0.15rem;
  font-size: 2rem;
  font-weight: 700;
  letter-spacing: -0.01em;
}
.today-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.pill {
  font-size: 0.75rem;
  padding: 0.15rem 0.55rem;
  border-radius: 999px;
  white-space: nowrap;
}
.pill--in {
  background: #d1fae5;
  color: #065f46;
  font-weight: 600;
}
.tiles {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem;
}
.tile {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
}
.tile-value {
  font-size: 1.25rem;
  font-weight: 700;
}
.pos {
  color: #047857;
}
.neg {
  color: #b91c1c;
}
.section {
  margin: 0.25rem 0 0.5rem;
  font-size: 0.8rem;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: #64748b;
}
.actions {
  display: flex;
  flex-direction: column;
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  overflow: hidden;
}
.action {
  display: flex;
  align-items: center;
  gap: 0.7rem;
  padding: 0.85rem 1rem;
  text-decoration: none;
  color: #0f172a;
  border-bottom: 1px solid #f1f5f9;
  font-weight: 500;
}
.action:last-child {
  border-bottom: none;
}
.action .pi:first-child {
  color: #047857;
}
.chev {
  margin-left: auto;
  color: #cbd5e1;
  font-size: 0.8rem;
}
.pending-note {
  margin-top: 0.5rem;
}
.next {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
}
.next-value {
  font-weight: 600;
}
.hints {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}
.hint {
  display: flex;
  align-items: flex-start;
  gap: 0.65rem;
  padding: 0.8rem 0.9rem;
  border-radius: 12px;
  border: 1px solid;
}
.hint--warn {
  background: #fffbeb;
  border-color: #f59e0b;
  color: #92400e;
}
.hint--ok {
  background: #ecfdf5;
  border-color: #6ee7b7;
  color: #065f46;
}
.hint--bad {
  background: #fef2f2;
  border-color: #fca5a5;
  color: #991b1b;
}
.hint-icon {
  margin-top: 0.15rem;
}
.hint-body {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 0.15rem;
  min-width: 0;
}
.hint-detail {
  font-size: 0.82rem;
  opacity: 0.9;
}
.hint-action {
  align-self: center;
  white-space: nowrap;
  font-weight: 600;
  font-size: 0.85rem;
  color: inherit;
  background: #fff;
  border: 1px solid currentColor;
  border-radius: 8px;
  padding: 0.35rem 0.65rem;
  text-decoration: none;
}
.hint-close {
  border: none;
  background: none;
  font-size: 1.2rem;
  line-height: 1;
  color: inherit;
  cursor: pointer;
  padding: 0 0.2rem;
}
.err {
  color: #b91c1c;
  margin: 0;
}
.muted {
  color: #64748b;
}
@media (max-width: 480px) {
  .hint {
    flex-wrap: wrap;
  }
  .hint-body {
    flex-basis: calc(100% - 3.5rem);
  }
  .hint-action {
    margin-left: 1.65rem;
  }
}
</style>
