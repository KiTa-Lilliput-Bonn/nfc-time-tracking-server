import { test, expect, type APIRequestContext, type Page } from '@playwright/test'

import { authHeaders, tokenAfterRequiredPasswordChange } from './helpers/auth'
import { E2E_ADMIN_PASSWORD, E2E_ADMIN_USER } from './helpers/env'
import { uniqueLabel } from './helpers/ui'

interface Session {
  token: string
  user: { id: number; username: string; display_name: string; role: string; must_change_password: boolean }
}

async function apiSession(request: APIRequestContext, username: string, password: string): Promise<Session> {
  const res = await request.post('/api/v1/auth/login', { data: { username, password } })
  expect(res.ok(), await res.text()).toBeTruthy()
  const body = (await res.json()) as Session
  const token = await tokenAfterRequiredPasswordChange(request, body, password)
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

/** Erster Dienstag/Mittwoch im September des laufenden Jahres (in NRW ohne Feiertage). */
function septemberTueWed(year: number): [string, string] {
  const d = new Date(Date.UTC(year, 8, 1))
  while (d.getUTCDay() !== 2) d.setUTCDate(d.getUTCDate() + 1)
  const tue = d.toISOString().slice(0, 10)
  d.setUTCDate(d.getUTCDate() + 1)
  return [tue, d.toISOString().slice(0, 10)]
}

test('child sick days: Leitung sets children, employee reports, counter after approval', async ({ page, request }) => {
  const admin = await apiSession(request, E2E_ADMIN_USER, E2E_ADMIN_PASSWORD)
  const displayName = uniqueLabel('E2E Kindkrank')
  const username = `e2e.ck.${Date.now()}`
  const created = await request.post('/api/v1/employees', {
    headers: authHeaders(admin.token),
    data: { username, display_name: displayName, role: 'user' },
  })
  expect(created.ok()).toBeTruthy()
  const empBody = (await created.json()) as { id: number; temporary_password: string }
  const emp = await apiSession(request, username, empBody.temporary_password)
  const year = new Date().getFullYear()
  const [from, to] = septemberTueWed(year)

  // Leitung: 2 Kinder unter 12 eintragen.
  // Kinderkranktage stehen bei der Person unter „Einstellungen“.
  await useSession(page, admin, `/employees/${emp.user.id}?tab=settings`)
  const card = page.getByTestId('employee-child-sick')
  await expect(card).toContainText(`Kinderkrankentage ${year}`)
  await expect(card).toContainText('Noch keine Angaben zu Kindern')
  await card.locator('#cs-children').fill('2')
  await card.getByTestId('child-sick-save').click()
  await expect.poll(async () => {
    const r = await request.get(`/api/v1/employees/${emp.user.id}/child-sick`, { headers: authHeaders(admin.token) })
    return ((await r.json()) as { children: number }).children
  }).toBe(2)
  const ent = ((await (await request.get(`/api/v1/employees/${emp.user.id}/child-sick`, { headers: authHeaders(admin.token) })).json()) as { entitlement: number }).entitlement
  expect(ent).toBeGreaterThan(0)
  await expect(card).toContainText(`von ${ent} Tage genommen`)

  // Mitarbeitende: Kind krank melden.
  await useSession(page, emp, '/my/requests?type=child_sick')
  await page.locator('#rq-from').fill(from)
  await page.locator('#rq-to').fill(to)
  await expect(page.getByTestId('child-sick-request-count')).toContainText(`bisher 0 von ${ent} genommen`)
  await page.getByTestId('request-submit').click()
  await expect(page.getByTestId('my-request').first()).toContainText('Kind krank')

  // Leitung genehmigt.
  await useSession(page, admin, '/requests')
  await page.getByTestId('request-list-item').filter({ hasText: displayName }).click()
  const req = page.getByTestId('leitung-request').filter({ hasText: displayName })
  await expect(req).toContainText('Kind krank')
  await expect(req.getByTestId('request-child-sick')).toContainText(`bisher 0 von ${ent}`)
  await req.getByTestId('request-approve').click()
  await expect(req).toBeHidden()

  const abs = await request.get(`/api/v1/employees/${emp.user.id}/absences`, {
    headers: authHeaders(admin.token),
    params: { from, to },
  })
  const absences = ((await abs.json()) as { absences: { absence_type: string }[] | null }).absences ?? []
  expect(absences.map((a) => a.absence_type)).toEqual(['child_sick', 'child_sick'])

  // Mitarbeitende sehen den Zähler.
  await useSession(page, emp, '/my/vacation')
  const cs = page.getByTestId('child-sick-card')
  await expect(cs).toContainText(`Kinderkrankentage ${year}`)
  await expect(cs.getByTestId('child-sick-taken')).toHaveText('2')
  await expect(cs).toContainText(`von ${ent} Tage genommen`)
  await expect(cs.getByTestId('child-sick-remaining')).toContainText(`Noch ${ent - 2} Tage übrig`)
})
