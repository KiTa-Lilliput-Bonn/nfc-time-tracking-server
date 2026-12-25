import { test, expect, type APIRequestContext, type Page } from '@playwright/test'

import { apiLogin, authHeaders, loginAsAdmin, tokenAfterRequiredPasswordChange } from './helpers/auth'
import { E2E_GAP_DATE, E2E_GAP_WEEKS_BACK } from './helpers/dates'
import { seedEmployee, seedScheduleShift, seedWeeklyHours } from './helpers/seed'
import { selectPrimeOption, uniqueLabel } from './helpers/ui'

interface Session {
  token: string
  user: { id: number; username: string; display_name: string; role: string; must_change_password: boolean }
}

async function employeeSession(request: APIRequestContext, adminToken: string, displayName: string): Promise<Session> {
  const username = `e2e.nav.${Date.now()}`
  const res = await request.post('/api/v1/employees', {
    headers: authHeaders(adminToken),
    data: { username, display_name: displayName, role: 'user' },
  })
  expect(res.ok()).toBeTruthy()
  const { temporary_password } = (await res.json()) as { temporary_password: string }
  const login = await request.post('/api/v1/auth/login', { data: { username, password: temporary_password } })
  const body = (await login.json()) as Session
  const token = await tokenAfterRequiredPasswordChange(request, body, temporary_password)
  return { token, user: { ...body.user, must_change_password: false } }
}

async function useSession(page: Page, s: Session, path: string) {
  await page.goto('/login')
  await page.evaluate((sess) => {
    localStorage.setItem('nfc_token', sess.token)
    localStorage.setItem('nfc_user', JSON.stringify(sess.user))
  }, s)
  await page.goto(path)
}

test('Leitung trägt über den Knopf im Kopf eine Krankmeldung ein', async ({ page, request }) => {
  const token = await apiLogin(request)
  const name = uniqueLabel('E2E Krankknopf')
  const emp = await seedEmployee(request, token, { username: `e2e.qs.${Date.now()}`, display_name: name })

  // Fester Werktag ohne Feiertag: der Dialog schlägt „heute“ vor, und an Wochenenden/Feiertagen
  // (z. B. Heiligabend) gäbe es nichts einzutragen.
  const day = '2026-12-01'
  await page.clock.install({ time: new Date(`${day}T09:00:00`) })
  await loginAsAdmin(page)
  await page.goto('/reports')
  await page.getByTestId('quick-sick-open').click()
  const dialog = page.getByTestId('quick-sick-dialog')
  await expect(dialog).toBeVisible()
  await selectPrimeOption(page, name)
  await dialog.getByTestId('quick-sick-save').click()
  await expect(dialog).toBeHidden()

  const res = await request.get(`/api/v1/employees/${emp.id}/absences`, {
    headers: authHeaders(token),
    params: { from: day, to: day },
  })
  const absences = ((await res.json()) as { absences: { absence_type: string }[] | null }).absences ?? []
  expect(absences.map((a) => a.absence_type)).toEqual(['sick'])
})

test('Leitung: Bereiche mit Reitern statt langer Liste', async ({ page }) => {
  await loginAsAdmin(page)
  await expect(page.getByRole('heading', { name: 'Heute' })).toBeVisible()
  await expect(page.getByTestId('lead-todo')).toBeVisible()
  await page.getByTestId('nav-team').click()
  await expect(page).toHaveURL(/\/employees$/)
  await page.getByRole('navigation', { name: 'Seiten im Bereich' }).getByRole('link', { name: 'Abwesenheiten' }).click()
  await expect(page).toHaveURL(/\/absences$/)
  await expect(page.getByTestId('nav-team')).toHaveClass(/nav-item--active/)
})

test.describe('am Handy', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })

  test('Leitung: untere Leiste und Krankmeldung unter „Mehr“', async ({ page }) => {
    await loginAsAdmin(page)
    await expect(page.getByTestId('bottom-nav-heute')).toBeVisible()
    await expect(page.getByTestId('quick-sick-open')).toBeHidden()
    await page.getByTestId('bottom-nav-mehr').click()
    await expect(page).toHaveURL(/\/more$/)
    await page.getByTestId('more-quick-sick').click()
    await expect(page.getByTestId('quick-sick-dialog')).toBeVisible()
  })

  test('Mitarbeitende: Startseite zeigt geplanten Tag ohne Stempel', async ({ page, request }) => {
    const adminToken = await apiLogin(request)
    const s = await employeeSession(request, adminToken, uniqueLabel('E2E Start'))
    await seedWeeklyHours(request, adminToken, s.user.id, 39)
    await seedScheduleShift(request, adminToken, s.user.id, E2E_GAP_DATE, '08:00', '15:00')

    await useSession(page, s, '/dashboard')
    await expect(page.getByTestId('bottom-nav-start')).toHaveClass(/bottom-item--active/)
    const hint = page.getByTestId(`hint-gap-${E2E_GAP_DATE}`)
    await expect(hint).toContainText('keine Zeit erfasst')
    await hint.getByRole('link', { name: 'Zeit nachtragen' }).click()
    await expect(page).toHaveURL(new RegExp(`/my/requests\\?type=time_entry&date=${E2E_GAP_DATE}`))

    await page.getByTestId('bottom-nav-dienstplan').click()
    await expect(page.getByTestId('my-schedule')).toBeVisible()
    // Der Tag kann in einer früheren Woche liegen (montags, nach Feiertagen).
    for (let i = 0; i < E2E_GAP_WEEKS_BACK; i++) {
      await page.getByRole('button', { name: 'Vorherige Woche' }).click()
    }
    await expect(page.getByTestId(`my-schedule-day-${E2E_GAP_DATE}`)).toContainText('08:00–15:00')
  })
})
