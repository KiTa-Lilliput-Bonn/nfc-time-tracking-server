/**
 * Navigation nach Bereichen (statt einer langen Liste): Die Seitenleiste zeigt Bereiche,
 * oben im Inhalt stehen die Seiten des aktiven Bereichs als Reiter.
 */

export interface NavTab {
  label: string
  to: string
  /** Weitere Pfad-Präfixe, die diesen Reiter aktiv machen. */
  prefixes?: string[]
  testid?: string
  badge?: 'pending'
}

export interface NavArea {
  key: string
  label: string
  icon: string
  to: string
  tabs: NavTab[]
  testid?: string
  badge?: 'pending'
  /** Trennlinie davor in der Seitenleiste. */
  dividerBefore?: boolean
}

export interface NavContext {
  isLeitung: boolean
  isSuper: boolean
  hasAttendance: boolean
  isCashKeeper: boolean
  sso: boolean
}

export function buildAreas(ctx: NavContext): NavArea[] {
  const myTimes: NavTab[] = [
    { label: 'Zeiten', to: '/my/times' },
    { label: 'Stundenkonto', to: '/my/balance' },
  ]
  const kinder: NavTab[] = [
    { label: 'Anwesenheit', to: '/attendance' },
    { label: 'Evakuierung', to: '/attendance/evacuation' },
  ]
  if (ctx.isLeitung) {
    const areas: NavArea[] = [
      { key: 'heute', label: 'Heute', icon: 'pi pi-home', to: '/dashboard', tabs: [{ label: 'Heute', to: '/dashboard' }] },
      {
        key: 'team',
        label: 'Team',
        icon: 'pi pi-users',
        to: '/employees',
        badge: 'pending',
        testid: 'nav-team',
        tabs: [
          { label: 'Mitarbeitende', to: '/employees', prefixes: ['/employees/'] },
          { label: 'Anträge', to: '/requests', badge: 'pending', testid: 'tab-requests' },
          { label: 'Abwesenheiten', to: '/absences' },
          { label: 'Korrekturen', to: '/corrections' },
        ],
      },
      {
        key: 'planung',
        label: 'Planung',
        icon: 'pi pi-calendar',
        to: '/schedule',
        testid: 'nav-planning',
        tabs: [
          { label: 'Dienstplan', to: '/schedule' },
          { label: 'Planungsgrundlagen', to: '/schedule/basis' },
          { label: 'Schließtage', to: '/closure-days' },
          { label: 'Gruppen', to: '/groups', prefixes: ['/groups/'] },
        ],
      },
      {
        key: 'kinder',
        label: 'Kinder',
        icon: 'pi pi-heart',
        to: '/attendance',
        testid: 'nav-attendance',
        tabs: [...kinder, { label: 'Kinder verwalten', to: '/attendance/manage' }],
      },
      {
        key: 'kassen',
        label: 'Kassen',
        icon: 'pi pi-wallet',
        to: '/cash-boxes',
        testid: 'nav-cash-boxes',
        tabs: [{ label: 'Kassen', to: '/cash-boxes', prefixes: ['/cash-boxes/'] }],
      },
      {
        key: 'auswertung',
        label: 'Auswertung',
        icon: 'pi pi-chart-bar',
        to: '/reports',
        tabs: [
          { label: 'Berichte', to: '/reports' },
          { label: 'Fehlende Stempel', to: '/schedule-gaps' },
          { label: 'Auffällige Zeiten', to: '/shift-alerts' },
          { label: 'Importstatus', to: '/import-status' },
        ],
      },
      {
        key: 'ich',
        label: 'Ich',
        icon: 'pi pi-user',
        to: '/my/times',
        dividerBefore: true,
        tabs: [
          ...myTimes,
          { label: 'Urlaub', to: '/my/vacation' },
          { label: 'Dienstplan', to: '/my/schedule' },
          { label: 'Anträge', to: '/my/requests' },
          ...(ctx.sso ? [] : [{ label: 'Passwort', to: '/my/password' }]),
        ],
      },
    ]
    if (ctx.isSuper) {
      areas.push({
        key: 'admin',
        label: 'Admin',
        icon: 'pi pi-cog',
        to: '/admin/users',
        tabs: [
          { label: 'Benutzer', to: '/admin/users' },
          { label: 'Feiertage', to: '/admin/holidays' },
          { label: 'Einstellungen', to: '/admin/settings' },
        ],
      })
    }
    return areas
  }

  const areas: NavArea[] = [
    { key: 'start', label: 'Start', icon: 'pi pi-home', to: '/dashboard', tabs: [{ label: 'Start', to: '/dashboard' }] },
    { key: 'zeiten', label: 'Meine Zeiten', icon: 'pi pi-clock', to: '/my/times', tabs: myTimes },
    { key: 'urlaub', label: 'Urlaub', icon: 'pi pi-sun', to: '/my/vacation', tabs: [{ label: 'Urlaub', to: '/my/vacation' }] },
    {
      key: 'dienstplan',
      label: 'Dienstplan',
      icon: 'pi pi-calendar',
      to: '/my/schedule',
      tabs: [{ label: 'Dienstplan', to: '/my/schedule' }],
    },
    {
      key: 'antraege',
      label: 'Anträge',
      icon: 'pi pi-inbox',
      to: '/my/requests',
      tabs: [{ label: 'Anträge', to: '/my/requests' }],
    },
  ]
  if (ctx.hasAttendance) {
    areas.push({ key: 'kinder', label: 'Kinder', icon: 'pi pi-heart', to: '/attendance', testid: 'nav-attendance', tabs: kinder })
  }
  if (ctx.isCashKeeper) {
    areas.push({
      key: 'kasse',
      label: 'Kasse',
      icon: 'pi pi-wallet',
      to: '/cash-boxes',
      testid: 'nav-cash-boxes',
      tabs: [{ label: 'Kasse', to: '/cash-boxes', prefixes: ['/cash-boxes/'] }],
    })
  }
  if (!ctx.sso) {
    areas.push({
      key: 'passwort',
      label: 'Passwort ändern',
      icon: 'pi pi-key',
      to: '/my/password',
      dividerBefore: true,
      tabs: [{ label: 'Passwort', to: '/my/password' }],
    })
  }
  return areas
}

export function tabMatches(tab: NavTab, path: string): boolean {
  if (path === tab.to) return true
  return (tab.prefixes ?? []).some((p) => path.startsWith(p))
}

/** Bereich, zu dem der Pfad gehört (genauester Reiter gewinnt). */
export function areaForPath(areas: NavArea[], path: string): NavArea | null {
  for (const a of areas) {
    if (a.tabs.some((t) => tabMatches(t, path))) return a
  }
  return null
}
