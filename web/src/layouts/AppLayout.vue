<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { usePendingRequests } from '@/stores/pendingRequests'
import { useQuickSick } from '@/stores/quickSick'
import { fetchCashBoxes } from '@/api/groupCash'
import { fetchAttendanceAccess } from '@/api/attendance'
import { SSO_LOGOUT_URL } from '@/api/sso'
import QuickSickDialog from '@/components/QuickSickDialog.vue'
import { roleLabel } from '@/utils/roles'
import { areaForPath, buildAreas, tabMatches } from '@/layouts/navAreas'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const quickSick = useQuickSick()

const isLeitung = computed(() => auth.role === 'leitung' || auth.role === 'superadmin')
const isSuper = computed(() => auth.role === 'superadmin')
/** Gruppenaccount (Tablet im Flur): Vollbild ohne Navigation. */
const isGroup = computed(() => auth.role === 'gruppe')

const pageTitle = computed(() => {
  if (route.name === 'dashboard') return isLeitung.value ? 'Heute' : 'Start'
  return (route.meta.title as string) || 'NFC Zeiterfassung'
})

const todayLabel = computed(() =>
  new Date().toLocaleDateString('de-DE', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }),
)

/** Referenz auf die Topbar, um deren Höhe als CSS-Variable bereitzustellen. */
const topbarRef = ref<HTMLElement | null>(null)
let topbarResizeObserver: ResizeObserver | null = null

function updateLayoutTopInset() {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  const el = topbarRef.value
  if (!el) {
    root.style.setProperty('--layout-top-inset', '0px')
    return
  }
  const cs = getComputedStyle(el)
  if (cs.position !== 'sticky' && cs.position !== 'fixed') {
    root.style.setProperty('--layout-top-inset', '0px')
    return
  }
  root.style.setProperty('--layout-top-inset', `${Math.round(el.getBoundingClientRect().height)}px`)
}

onMounted(() => {
  window.addEventListener('resize', updateLayoutTopInset)
  updateLayoutTopInset()
  if (typeof ResizeObserver !== 'undefined' && topbarRef.value) {
    topbarResizeObserver = new ResizeObserver(() => updateLayoutTopInset())
    topbarResizeObserver.observe(topbarRef.value)
  }
})

onUnmounted(() => {
  window.removeEventListener('resize', updateLayoutTopInset)
  topbarResizeObserver?.disconnect()
  topbarResizeObserver = null
  if (typeof document !== 'undefined') {
    document.documentElement.style.setProperty('--layout-top-inset', '0px')
  }
})

function logout() {
  if (auth.logout()) {
    // Auch beim SSO-Provider abmelden, sonst wäre man beim nächsten Klick sofort wieder drin.
    window.location.href = SSO_LOGOUT_URL
    return
  }
  router.push('/login')
}

/** Anwesenheitsliste: Leitung und pädagogisches Personal (Prüfung im Backend). */
const hasAttendance = ref(false)
watch(
  [() => auth.user?.id, () => auth.role],
  async ([uid, role]) => {
    hasAttendance.value = role === 'gruppe' || role === 'leitung' || role === 'superadmin'
    if (!uid || hasAttendance.value) return
    try {
      hasAttendance.value = (await fetchAttendanceAccess()).groups.length > 0
    } catch {
      hasAttendance.value = false
    }
  },
  { immediate: true },
)

// Gruppengeräte bleiben angemeldet: Token bei jedem Start erneuern (gilt 30 Tage).
onMounted(() => {
  if (isGroup.value) void auth.refreshToken().catch(() => undefined)
})

const pendingRequests = usePendingRequests()
watch(
  [isLeitung, () => route.fullPath],
  ([lead]) => {
    if (lead) void pendingRequests.refresh()
  },
  { immediate: true },
)

/** Mitarbeitende sehen die Kasse nur, wenn sie Kassenwart sind; die Leitung immer. */
const isCashKeeper = ref(false)
watch(
  [isLeitung, () => auth.user?.id],
  async ([lead, uid]) => {
    isCashKeeper.value = false
    if (lead || !uid || auth.role === 'gruppe') return
    try {
      isCashKeeper.value = (await fetchCashBoxes()).length > 0
    } catch {
      isCashKeeper.value = false
    }
  },
  { immediate: true },
)

const areas = computed(() =>
  buildAreas({
    isLeitung: isLeitung.value,
    isSuper: isSuper.value,
    hasAttendance: hasAttendance.value,
    isCashKeeper: isCashKeeper.value,
    sso: auth.via === 'sso',
  }),
)
const activeArea = computed(() => areaForPath(areas.value, route.path))
const areaTabs = computed(() => (activeArea.value && activeArea.value.tabs.length > 1 ? activeArea.value.tabs : []))

function badgeCount(kind: 'pending' | undefined): number {
  return kind === 'pending' ? pendingRequests.count : 0
}

interface BottomItem {
  key: string
  label: string
  icon: string
  to: string
  active: boolean
  badge?: number
  testid: string
}

/** Untere Leiste am Handy: die vier häufigsten Ziele + „Mehr“. */
const bottomItems = computed((): BottomItem[] => {
  const p = route.path
  const area = activeArea.value?.key
  const items: Omit<BottomItem, 'testid'>[] = isLeitung.value
    ? [
        { key: 'heute', label: 'Heute', icon: 'pi pi-home', to: '/dashboard', active: p === '/dashboard' },
        {
          key: 'antraege',
          label: 'Anträge',
          icon: 'pi pi-inbox',
          to: '/requests',
          active: p === '/requests',
          badge: pendingRequests.count,
        },
        { key: 'dienstplan', label: 'Dienstplan', icon: 'pi pi-calendar', to: '/schedule', active: p === '/schedule' },
        { key: 'kinder', label: 'Kinder', icon: 'pi pi-heart', to: '/attendance', active: area === 'kinder' },
      ]
    : [
        { key: 'start', label: 'Start', icon: 'pi pi-home', to: '/dashboard', active: p === '/dashboard' },
        { key: 'zeiten', label: 'Zeiten', icon: 'pi pi-clock', to: '/my/times', active: area === 'zeiten' },
        { key: 'urlaub', label: 'Urlaub', icon: 'pi pi-sun', to: '/my/vacation', active: area === 'urlaub' },
        { key: 'dienstplan', label: 'Dienstplan', icon: 'pi pi-calendar', to: '/my/schedule', active: area === 'dienstplan' },
      ]
  const anyActive = items.some((i) => i.active)
  items.push({ key: 'mehr', label: 'Mehr', icon: 'pi pi-bars', to: '/more', active: !anyActive })
  return items.map((i) => ({ ...i, testid: `bottom-nav-${i.key}` }))
})
</script>

<template>
  <div v-if="isGroup" class="layout-group">
    <router-view />
  </div>
  <div v-else class="layout">
    <aside class="sidebar" aria-label="Hauptnavigation">
      <div class="sidebar-head">
        <div class="brand">NFC Zeiterfassung</div>
      </div>
      <nav id="app-sidebar-nav" class="nav">
        <template v-for="a in areas" :key="a.key">
          <hr v-if="a.dividerBefore" class="nav-divider" />
          <RouterLink
            class="nav-item"
            active-class=""
            :class="{ 'nav-item--active': activeArea?.key === a.key }"
            :to="a.to"
            :data-testid="a.testid"
          >
            <span :class="a.icon" class="nav-icon" aria-hidden="true" />
            <span class="nav-label">{{ a.label }}</span>
            <span
              v-if="badgeCount(a.badge) > 0"
              class="nav-badge"
              :data-testid="a.badge === 'pending' ? 'pending-requests-badge' : undefined"
              >{{ badgeCount(a.badge) }}</span
            >
          </RouterLink>
        </template>
      </nav>
    </aside>
    <div class="main">
      <header ref="topbarRef" class="topbar">
        <div class="topbar-left">
          <div class="title-wrap">
            <h1 class="title">{{ pageTitle }}</h1>
            <span v-if="route.name === 'dashboard'" class="title-date">{{ todayLabel }}</span>
          </div>
        </div>
        <div class="topbar-right">
          <button
            v-if="isLeitung"
            type="button"
            class="btn-sick"
            data-testid="quick-sick-open"
            @click="quickSick.open()"
          >
            <span class="pi pi-plus" aria-hidden="true" /> Krankmeldung eintragen
          </button>
          <div class="user user--desktop">
            <span class="name">{{ auth.user?.display_name || '—' }}</span>
            <span class="role-pill">{{ roleLabel(auth.role) }}</span>
            <button type="button" class="btn-logout" @click="logout">Abmelden</button>
          </div>
        </div>
      </header>
      <nav v-if="areaTabs.length" class="area-tabs" aria-label="Seiten im Bereich">
        <RouterLink
          v-for="t in areaTabs"
          :key="t.to"
          class="area-tab"
          active-class=""
          :class="{ 'area-tab--active': tabMatches(t, route.path) }"
          :to="t.to"
          :data-testid="t.testid"
        >
          {{ t.label }}
          <span v-if="badgeCount(t.badge) > 0" class="tab-badge">{{ badgeCount(t.badge) }}</span>
        </RouterLink>
      </nav>
      <main class="content">
        <router-view />
      </main>
    </div>
    <nav class="bottom-nav" aria-label="Navigation">
      <RouterLink
        v-for="b in bottomItems"
        :key="b.key"
        class="bottom-item"
        active-class=""
        :class="{ 'bottom-item--active': b.active }"
        :to="b.to"
        :data-testid="b.testid"
      >
        <span class="bottom-icon-wrap">
          <span :class="b.icon" aria-hidden="true" />
          <span v-if="b.badge" class="bottom-badge">{{ b.badge }}</span>
        </span>
        <span class="bottom-label">{{ b.label }}</span>
      </RouterLink>
    </nav>
    <QuickSickDialog v-if="isLeitung" />
  </div>
</template>

<style scoped>
.layout {
  display: flex;
  min-height: 100vh;
  background: #f8fafc;
  /* Höhe der unteren Leiste am Handy; schwebende Hinweise der Seiten rücken darüber. */
  --bottom-nav-h: 0px;
}
.layout-group {
  min-height: 100vh;
  background: #f8fafc;
}
.sidebar {
  width: 220px;
  background: #0f172a;
  color: #e2e8f0;
  padding: 1.25rem 0;
  flex-shrink: 0;
  position: sticky;
  top: 0;
  align-self: flex-start;
  height: 100vh;
  height: 100dvh;
  overflow-y: auto;
}
.sidebar-head {
  padding: 0 1rem 1rem;
  margin-bottom: 0.5rem;
}
.brand {
  font-weight: 700;
  font-size: 0.95rem;
  color: #f8fafc;
}
.nav {
  display: flex;
  flex-direction: column;
  gap: 0.15rem;
  padding: 0 0.6rem;
}
.nav-divider {
  border: none;
  border-top: 1px solid #1e293b;
  margin: 0.6rem 0.4rem;
}
.nav-item {
  display: flex;
  align-items: center;
  gap: 0.65rem;
  text-decoration: none;
  color: #cbd5e1;
  padding: 0.55rem 0.75rem;
  border-radius: 8px;
  font-size: 0.92rem;
}
.nav-item:hover {
  background: #1e293b;
  color: #f8fafc;
}
.nav-item--active {
  background: #1e293b;
  color: #fff;
  font-weight: 600;
  box-shadow: inset 3px 0 0 #34d399;
}
.nav-icon {
  font-size: 0.95rem;
  width: 1.1rem;
  text-align: center;
  color: #94a3b8;
}
.nav-item--active .nav-icon {
  color: #34d399;
}
.nav-label {
  flex: 1;
}
.nav-badge,
.tab-badge {
  display: inline-block;
  min-width: 1.3rem;
  padding: 0 0.35rem;
  border-radius: 999px;
  background: #f59e0b;
  color: #0f172a;
  font-size: 0.75rem;
  font-weight: 700;
  text-align: center;
  line-height: 1.3rem;
}
.tab-badge {
  margin-left: 0.35rem;
  min-width: 1.15rem;
  line-height: 1.15rem;
  font-size: 0.7rem;
}
.main {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0.9rem 1.5rem;
  background: #fff;
  border-bottom: 1px solid #e2e8f0;
  /* Seiten mit eigenen sticky-Köpfen (z. B. Dienstplan) verwenden --layout-top-inset. */
  position: sticky;
  top: 0;
  z-index: 100;
}
.topbar-left {
  display: flex;
  align-items: center;
  min-width: 0;
  flex: 1;
}
.title-wrap {
  display: flex;
  align-items: baseline;
  gap: 0.75rem;
  min-width: 0;
  flex-wrap: wrap;
}
.title {
  margin: 0;
  font-size: 1.3rem;
  font-weight: 700;
  color: #0f172a;
}
.title-date {
  color: #64748b;
  font-size: 0.9rem;
}
.topbar-right {
  display: flex;
  align-items: center;
  gap: 1rem;
  min-width: 0;
}
.btn-sick {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  border: none;
  background: #b91c1c;
  color: #fff;
  font-weight: 600;
  font-size: 0.88rem;
  padding: 0.5rem 0.9rem;
  border-radius: 8px;
  cursor: pointer;
  white-space: nowrap;
}
.btn-sick:hover {
  background: #991b1b;
}
.user {
  display: flex;
  align-items: center;
  gap: 0.75rem;
}
.name {
  color: #475569;
  font-size: 0.9rem;
  white-space: nowrap;
}
.role-pill {
  font-size: 0.75rem;
  background: #f1f5f9;
  color: #334155;
  padding: 0.2rem 0.55rem;
  border-radius: 999px;
  white-space: nowrap;
}
.btn-logout {
  border: 1px solid #cbd5e1;
  background: #fff;
  padding: 0.35rem 0.75rem;
  border-radius: 6px;
  cursor: pointer;
  font-size: 0.85rem;
}
.btn-logout:hover {
  background: #f1f5f9;
}
.area-tabs {
  display: flex;
  gap: 0.25rem;
  padding: 0 1.5rem;
  background: #fff;
  border-bottom: 1px solid #e2e8f0;
  overflow-x: auto;
  scrollbar-width: none;
}
.area-tab {
  padding: 0.7rem 0.85rem;
  text-decoration: none;
  color: #475569;
  font-size: 0.9rem;
  border-bottom: 2px solid transparent;
  white-space: nowrap;
}
.area-tab:hover {
  color: #0f172a;
}
.area-tab--active {
  color: #047857;
  border-bottom-color: #047857;
  font-weight: 600;
}
.content {
  flex: 1;
  padding: 1.5rem;
}
.bottom-nav {
  display: none;
}
@media (max-width: 1024px) {
  .user--desktop .name {
    display: none;
  }
}
@media (max-width: 768px) {
  .layout {
    --bottom-nav-h: 3.6rem;
  }
  .sidebar {
    display: none;
  }
  .user--desktop,
  .btn-sick {
    display: none;
  }
  .topbar {
    padding: 0.75rem 1rem;
  }
  .title {
    font-size: 1.15rem;
  }
  .area-tabs {
    padding: 0 0.5rem;
  }
  .content {
    padding: 1rem;
    padding-bottom: calc(5rem + env(safe-area-inset-bottom));
  }
  .bottom-nav {
    display: flex;
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 200;
    background: #fff;
    border-top: 1px solid #e2e8f0;
    padding: 0.3rem 0.25rem calc(0.3rem + env(safe-area-inset-bottom));
  }
  .bottom-item {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.15rem;
    padding: 0.35rem 0;
    text-decoration: none;
    color: #64748b;
    font-size: 0.7rem;
    border-radius: 8px;
  }
  .bottom-item--active {
    color: #047857;
    font-weight: 600;
  }
  .bottom-icon-wrap {
    position: relative;
    font-size: 1.15rem;
    line-height: 1;
  }
  .bottom-badge {
    position: absolute;
    top: -0.45rem;
    right: -0.8rem;
    min-width: 1.1rem;
    padding: 0 0.25rem;
    border-radius: 999px;
    background: #f59e0b;
    color: #0f172a;
    font-size: 0.65rem;
    font-weight: 700;
    line-height: 1.1rem;
    text-align: center;
  }
}
</style>
