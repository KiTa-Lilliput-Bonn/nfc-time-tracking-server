<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { usePendingRequests } from '@/stores/pendingRequests'
import { useQuickSick } from '@/stores/quickSick'
import { fetchAttendanceAccess } from '@/api/attendance'
import { fetchCashBoxes } from '@/api/groupCash'
import { SSO_LOGOUT_URL } from '@/api/sso'
import { roleLabel } from '@/utils/roles'

/** „Mehr“ am Handy: alle Bereiche, die nicht in der unteren Leiste stehen. */
const auth = useAuthStore()
const router = useRouter()
const pending = usePendingRequests()
const quickSick = useQuickSick()

const isLeitung = computed(() => auth.role === 'leitung' || auth.role === 'superadmin')
const isSuper = computed(() => auth.role === 'superadmin')

const hasAttendance = ref(false)
const isCashKeeper = ref(false)
watch(
  () => auth.user?.id,
  async (uid) => {
    if (!uid || isLeitung.value) return
    const [acc, boxes] = await Promise.all([
      fetchAttendanceAccess().catch(() => ({ groups: [] as unknown[] })),
      fetchCashBoxes().catch(() => []),
    ])
    hasAttendance.value = acc.groups.length > 0
    isCashKeeper.value = boxes.length > 0
  },
  { immediate: true },
)

interface Tile {
  label: string
  sub: string
  icon: string
  to: string
  badge?: number
}

const tiles = computed((): Tile[] => {
  if (!isLeitung.value) return []
  const t: Tile[] = [
    { label: 'Team', sub: 'Mitarbeitende, Anträge, Abwesenheiten', icon: 'pi pi-users', to: '/employees', badge: pending.count },
    { label: 'Planung', sub: 'Dienstplan, Schließtage, Gruppen', icon: 'pi pi-calendar', to: '/schedule' },
    { label: 'Kinder', sub: 'Anwesenheit, Kinder verwalten', icon: 'pi pi-heart', to: '/attendance' },
    { label: 'Kassen', sub: 'Gruppen- und Sonderkassen', icon: 'pi pi-wallet', to: '/cash-boxes' },
    { label: 'Auswertung', sub: 'Berichte, fehlende Stempel', icon: 'pi pi-chart-bar', to: '/reports' },
  ]
  if (isSuper.value) t.push({ label: 'Admin', sub: 'Benutzer, Feiertage, Einstellungen', icon: 'pi pi-cog', to: '/admin/users' })
  return t
})

interface Row {
  label: string
  to: string
  icon: string
}

const rows = computed((): Row[] => {
  const r: Row[] = []
  if (isLeitung.value) {
    r.push(
      { label: 'Meine Zeiten und Stundenkonto', to: '/my/times', icon: 'pi pi-clock' },
      { label: 'Mein Urlaub', to: '/my/vacation', icon: 'pi pi-sun' },
      { label: 'Mein Dienstplan', to: '/my/schedule', icon: 'pi pi-calendar' },
      { label: 'Meine Anträge', to: '/my/requests', icon: 'pi pi-inbox' },
    )
  } else {
    r.push(
      { label: 'Stundenkonto', to: '/my/balance', icon: 'pi pi-chart-line' },
      { label: 'Meine Anträge', to: '/my/requests', icon: 'pi pi-inbox' },
    )
    if (hasAttendance.value) r.push({ label: 'Anwesenheit Kinder', to: '/attendance', icon: 'pi pi-heart' })
    if (isCashKeeper.value) r.push({ label: 'Kasse', to: '/cash-boxes', icon: 'pi pi-wallet' })
  }
  if (auth.via !== 'sso') r.push({ label: 'Passwort ändern', to: '/my/password', icon: 'pi pi-key' })
  return r
})

function logout() {
  if (auth.logout()) {
    window.location.href = SSO_LOGOUT_URL
    return
  }
  void router.push('/login')
}
</script>

<template>
  <div class="more">
    <button v-if="isLeitung" type="button" class="sick" data-testid="more-quick-sick" @click="quickSick.open()">
      <span class="pi pi-plus" aria-hidden="true" />
      Krankmeldung eintragen
    </button>

    <div v-if="tiles.length" class="tiles">
      <RouterLink v-for="t in tiles" :key="t.to" :to="t.to" class="tile">
        <span class="tile-icon" :class="t.icon" aria-hidden="true" />
        <span class="tile-label">
          {{ t.label }}
          <span v-if="t.badge" class="badge">{{ t.badge }}</span>
        </span>
        <span class="tile-sub">{{ t.sub }}</span>
      </RouterLink>
    </div>

    <h2 v-if="isLeitung" class="section">Ich</h2>
    <div class="list">
      <RouterLink v-for="r in rows" :key="r.to" :to="r.to" class="row">
        <span :class="r.icon" class="row-icon" aria-hidden="true" />
        <span class="row-label">{{ r.label }}</span>
        <span class="pi pi-chevron-right row-chev" aria-hidden="true" />
      </RouterLink>
      <button type="button" class="row row--logout" data-testid="more-logout" @click="logout">
        <span class="pi pi-sign-out row-icon" aria-hidden="true" />
        <span class="row-label">Abmelden</span>
      </button>
    </div>
    <p class="who">
      Angemeldet als {{ auth.user?.display_name }} · {{ roleLabel(auth.role) }}
    </p>
  </div>
</template>

<style scoped>
.more {
  display: flex;
  flex-direction: column;
  gap: 1rem;
  max-width: 560px;
}
.sick {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
  border: none;
  background: #b91c1c;
  color: #fff;
  font-weight: 600;
  font-size: 1rem;
  padding: 0.9rem 1rem;
  border-radius: 12px;
  cursor: pointer;
}
.tiles {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem;
}
.tile {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  padding: 0.9rem;
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  text-decoration: none;
  color: #0f172a;
}
.tile-icon {
  font-size: 1.2rem;
  color: #047857;
  margin-bottom: 0.2rem;
}
.tile-label {
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 0.4rem;
}
.tile-sub {
  font-size: 0.78rem;
  color: #64748b;
  line-height: 1.3;
}
.badge {
  min-width: 1.2rem;
  padding: 0 0.3rem;
  border-radius: 999px;
  background: #f59e0b;
  font-size: 0.72rem;
  line-height: 1.2rem;
  text-align: center;
}
.section {
  margin: 0.5rem 0 -0.5rem;
  font-size: 0.8rem;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: #64748b;
}
.list {
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  overflow: hidden;
}
.row {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  width: 100%;
  padding: 0.9rem 1rem;
  text-decoration: none;
  color: #0f172a;
  border: none;
  border-bottom: 1px solid #f1f5f9;
  background: none;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.row:last-child {
  border-bottom: none;
}
.row-icon {
  color: #64748b;
  width: 1.1rem;
}
.row-label {
  flex: 1;
}
.row-chev {
  color: #cbd5e1;
  font-size: 0.8rem;
}
.row--logout {
  color: #b91c1c;
}
.row--logout .row-icon {
  color: #b91c1c;
}
.who {
  margin: 0;
  font-size: 0.8rem;
  color: #94a3b8;
  text-align: center;
}
</style>
