import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const router = createRouter({
  history: createWebHistory(),
  scrollBehavior(to, _from, savedPosition) {
    if (to.hash) {
      return { el: to.hash, behavior: 'smooth' }
    }
    if (savedPosition) return savedPosition
    return { top: 0 }
  },
  routes: [
    {
      path: '/login',
      component: () => import('@/layouts/AuthLayout.vue'),
      children: [
        {
          path: '',
          name: 'login',
          component: () => import('@/views/LoginView.vue'),
        },
        {
          path: 'sso',
          name: 'login-sso',
          component: () => import('@/views/SsoCallbackView.vue'),
          meta: { public: true },
        },
      ],
    },
    {
      path: '/',
      component: () => import('@/layouts/AppLayout.vue'),
      children: [
        {
          path: '',
          redirect: '/dashboard',
        },
        {
          path: 'dashboard',
          name: 'dashboard',
          component: () => import('@/views/DashboardView.vue'),
          meta: { title: 'Start' },
        },
        {
          path: 'more',
          name: 'more',
          component: () => import('@/views/MoreView.vue'),
          meta: { title: 'Mehr' },
        },
        {
          path: 'my/times',
          name: 'my-times',
          component: () => import('@/views/my/MyTimesView.vue'),
          meta: { title: 'Meine Zeiten' },
        },
        {
          path: 'my/balance',
          name: 'my-balance',
          component: () => import('@/views/my/MyBalanceView.vue'),
          meta: { title: 'Stundenkonto' },
        },
        {
          path: 'my/vacation',
          name: 'my-vacation',
          component: () => import('@/views/my/MyVacationView.vue'),
          meta: { title: 'Mein Urlaub' },
        },
        {
          path: 'my/schedule',
          name: 'my-schedule',
          component: () => import('@/views/my/MyScheduleView.vue'),
          meta: { title: 'Mein Dienstplan' },
        },
        {
          path: 'my/requests',
          name: 'my-requests',
          component: () => import('@/views/my/MyRequestsView.vue'),
          meta: { title: 'Meine Anträge' },
        },
        {
          path: 'attendance',
          name: 'attendance',
          component: () => import('@/views/attendance/AttendanceView.vue'),
          meta: { title: 'Anwesenheit' },
        },
        {
          path: 'attendance/evacuation',
          name: 'attendance-evacuation',
          component: () => import('@/views/attendance/EvacuationView.vue'),
          meta: { title: 'Evakuierung' },
        },
        {
          path: 'attendance/manage',
          name: 'attendance-manage',
          component: () => import('@/views/attendance/AttendanceManageView.vue'),
          meta: { title: 'Kinder verwalten', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'cash-boxes',
          name: 'cash-boxes',
          component: () => import('@/views/cash/CashBoxListView.vue'),
          meta: { title: 'Kassen' },
        },
        {
          path: 'cash-boxes/:boxId',
          name: 'cash-box',
          component: () => import('@/views/cash/CashBoxView.vue'),
          meta: { title: 'Kasse' },
        },
        {
          path: 'my/password',
          name: 'change-password',
          component: () => import('@/views/my/ChangePasswordView.vue'),
          meta: { title: 'Passwort ändern' },
        },
        {
          path: 'employees',
          name: 'employees',
          component: () => import('@/views/employees/EmployeeListView.vue'),
          meta: { title: 'Mitarbeitende', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'employees/:id',
          name: 'employee-detail',
          component: () => import('@/views/employees/EmployeeDetailView.vue'),
          meta: { title: 'Mitarbeitende', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'employees/:id/edit',
          name: 'employee-edit',
          // Bearbeiten ist jetzt der Reiter „Einstellungen“ der Personenseite.
          redirect: (to) => ({ name: 'employee-detail', params: { id: to.params.id }, query: { tab: 'settings' } }),
        },
        {
          path: 'groups',
          name: 'groups',
          component: () => import('@/views/groups/GroupsView.vue'),
          meta: { title: 'Gruppen', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'schedule',
          name: 'schedule',
          component: () => import('@/views/schedule/ScheduleView.vue'),
          meta: { title: 'Dienstplan', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'schedule/basis',
          name: 'schedule-basis',
          component: () => import('@/views/schedule/PlanningBasisView.vue'),
          meta: { title: 'Planungsgrundlagen', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'absences',
          name: 'absences',
          component: () => import('@/views/absences/AbsencesView.vue'),
          meta: { title: 'Abwesenheiten', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'corrections',
          name: 'corrections',
          component: () => import('@/views/corrections/CorrectionsView.vue'),
          meta: { title: 'Korrekturen', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'requests',
          name: 'requests',
          component: () => import('@/views/leitung/RequestsView.vue'),
          meta: { title: 'Anträge', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'closure-days',
          name: 'closure-days',
          component: () => import('@/views/closuredays/ClosureDaysView.vue'),
          meta: { title: 'Schließtage & Feiertage', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'reports',
          name: 'reports',
          component: () => import('@/views/reports/ReportsView.vue'),
          meta: { title: 'Berichte', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'import-status',
          name: 'import-status',
          component: () => import('@/views/leitung/ImportStatusView.vue'),
          meta: { title: 'Importstatus', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'schedule-gaps',
          name: 'schedule-gaps',
          component: () => import('@/views/leitung/ScheduleGapsView.vue'),
          meta: { title: 'Fehlende Stempel', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'shift-alerts',
          name: 'shift-alerts',
          component: () => import('@/views/leitung/ShiftAlertsView.vue'),
          meta: { title: 'Auffällige Arbeitszeiten', roles: ['leitung', 'superadmin'] },
        },
        {
          path: 'admin/users',
          name: 'admin-users',
          component: () => import('@/views/admin/UsersView.vue'),
          meta: { title: 'Benutzer', roles: ['superadmin'] },
        },
        {
          path: 'admin/holidays',
          name: 'admin-holidays',
          component: () => import('@/views/admin/HolidaysView.vue'),
          meta: { title: 'Feiertage', roles: ['superadmin'] },
        },
        {
          path: 'admin/settings',
          name: 'admin-settings',
          component: () => import('@/views/admin/SettingsView.vue'),
          meta: { title: 'Einstellungen', roles: ['superadmin'] },
        },
      ],
    },
  ],
})

router.beforeEach((to) => {
  const auth = useAuthStore()
  if (to.meta.public) return true
  if (to.name === 'login') {
    if (auth.isAuthenticated) return { name: auth.role === 'gruppe' ? 'attendance' : 'dashboard' }
    return true
  }
  if (!auth.isAuthenticated) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  // Gruppenaccounts (Gerät im Flur) sehen nur die Anwesenheitsliste.
  if (auth.role === 'gruppe') {
    return to.name === 'attendance' || to.name === 'attendance-evacuation' ? true : { name: 'attendance' }
  }
  // Startpasswort muss erst geändert werden (der Server lässt vorher nichts anderes zu).
  if (auth.user?.must_change_password && auth.via === 'password' && to.name !== 'change-password') {
    return { name: 'change-password' }
  }
  const allowed = to.meta.roles as string[] | undefined
  if (allowed?.length && auth.role && !allowed.includes(auth.role)) {
    return { name: 'dashboard' }
  }
  return true
})

export default router
