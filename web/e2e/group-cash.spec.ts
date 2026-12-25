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

function monthsAgo(n: number): string {
  const d = new Date()
  d.setDate(1)
  d.setMonth(d.getMonth() - n)
  return d.toISOString().slice(0, 7)
}

const PDF = Buffer.from('%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n')

test('Kassenwart bucht Monatsbetrag, Ansparkonto und Ausgabe mit Beleg; Leitung liest nur', async ({ page, request }) => {
  const admin = await apiSession(request, E2E_ADMIN_USER, E2E_ADMIN_PASSWORD)
  // Leitung legt eine Kasse ohne eigene Gruppe an (z. B. Vorschulkasse).
  const boxName = uniqueLabel('Vorschulkasse')
  await useSession(page, admin, '/cash-boxes')
  await page.getByTestId('cash-box-new').click()
  await page.getByTestId('cash-box-name-input').fill(boxName)
  await page.getByTestId('cash-box-save').click()
  await expect(page).toHaveURL(/\/cash-boxes\/\d+$/)
  await expect(page.getByTestId('cash-box-name')).toHaveText(boxName)
  await expect(page.getByTestId('cash-box-group-line')).toHaveText('ohne Gruppe')
  const boxId = Number(page.url().split('/').pop())

  const username = `e2e.cash.${Date.now()}`
  const emp = await request.post('/api/v1/employees', {
    headers: authHeaders(admin.token),
    data: { username, display_name: uniqueLabel('Kassenwart'), role: 'user' },
  })
  expect(emp.ok()).toBeTruthy()
  const empBody = (await emp.json()) as { user: { id: number }; temporary_password: string }
  const keeper = await apiSession(request, username, empBody.temporary_password)

  // Ohne Zuweisung kein Zugriff.
  const denied = await request.get(`/api/v1/cash-boxes/${boxId}`, { headers: authHeaders(keeper.token) })
  expect(denied.status()).toBe(403)

  // Leitung weist den Kassenwart zu.
  await useSession(page, admin, `/cash-boxes/${boxId}`)
  await expect(page.getByTestId('cash-box-name')).toHaveText(boxName)
  await expect(page.getByTestId('cash-new-expense')).toHaveCount(0)
  await page.getByTestId('cash-keepers-edit').click()
  await page.getByTestId('cash-keepers-select').click()
  await page.getByRole('option', { name: keeper.user.display_name }).click()
  await page.keyboard.press('Escape')
  await page.getByTestId('cash-keepers-save').click()
  await expect(page.getByText(`Kassenwarte: ${keeper.user.display_name}`)).toBeVisible()

  // Kassenwart: 100 € pro Monat seit zwei Monaten → 200 € im Ansparkonto.
  await useSession(page, keeper, '/cash-boxes')
  await expect(page).toHaveURL(new RegExp(`/cash-boxes/${boxId}$`))
  await expect(page.getByTestId('nav-cash-boxes')).toBeVisible()
  await page.getByTestId('cash-settings').click()
  await page.locator('#al-from').fill(monthsAgo(2))
  await page.locator('#al-amount').fill('100,00')
  await page.getByTestId('cash-allowance-save').click()
  await expect(page.getByTestId('cash-allowance')).toHaveCount(1)
  await page.getByTestId('cash-settings-close').click()
  await expect(page.getByTestId('cash-savings')).toHaveText(/200,00\s€/)

  // Monatsbetrag des laufenden Monats.
  await page.getByTestId('cash-new-income').click()
  await expect(page.getByTestId('cash-entry-hint')).toContainText('100,00')
  await page.locator('#ce-amount').fill('100')
  await page.getByTestId('cash-entry-save').click()
  await expect(page.getByTestId('cash-entry')).toHaveCount(1)

  // Entnahme aus dem Ansparkonto: mehr als vorhanden geht nicht.
  await page.getByTestId('cash-new-income').click()
  await page.getByTestId('cash-entry-source').getByText('Aus Ansparkonto').click()
  await page.locator('#ce-amount').fill('250')
  await page.getByTestId('cash-entry-save').click()
  await expect(page.getByText('Im Ansparkonto sind nur 200,00 € verfügbar.')).toBeVisible()
  await page.locator('#ce-amount').fill('200')
  await page.getByTestId('cash-entry-save').click()
  await expect(page.getByTestId('cash-entry')).toHaveCount(2)
  await expect(page.getByTestId('cash-savings')).toHaveText(/0,00\s€/)

  // Ausgabe mit zwei Belegen.
  await page.getByTestId('cash-new-expense').click()
  await page.locator('#ce-amount').fill('250,50')
  await page.locator('#ce-desc').fill('Ausflug Zoo')
  await page.getByTestId('cash-file-input').setInputFiles([
    { name: 'Eintritt.pdf', mimeType: 'application/pdf', buffer: PDF },
    { name: 'Bus.pdf', mimeType: 'application/pdf', buffer: PDF },
  ])
  await expect(page.getByTestId('cash-pending-file')).toHaveCount(2)
  await page.getByTestId('cash-entry-save').click()
  const zoo = page.getByTestId('cash-entry').filter({ hasText: 'Ausflug Zoo' })
  await expect(zoo.getByTestId('cash-receipt')).toHaveCount(2)
  await expect(page.getByTestId('cash-balance')).toHaveText(/49,50\s€/)

  // Klick auf die Karte öffnet die Buchung, Klick auf einen Beleg nur den Beleg.
  await zoo.click()
  await expect(page.locator('#ce-desc')).toHaveValue('Ausflug Zoo')
  await page.keyboard.press('Escape')
  await expect(page.locator('#ce-desc')).toHaveCount(0)
  await zoo.getByTestId('cash-receipt').first().click()
  await expect(page.getByRole('dialog', { name: /\.pdf$/ })).toBeVisible()
  await expect(page.locator('#ce-desc')).toHaveCount(0)
  await page.keyboard.press('Escape')

  // Leitung sieht alles, kann Belege öffnen, aber nicht buchen.
  await useSession(page, admin, `/cash-boxes/${boxId}`)
  await expect(page.getByTestId('cash-balance')).toHaveText(/49,50\s€/)
  await expect(page.getByTestId('cash-entry-delete')).toHaveCount(0)
  await page.getByTestId('cash-entry').first().click()
  await expect(page.locator('#ce-desc')).toHaveCount(0)
  const receipts = (await (
    await request.get(`/api/v1/cash-boxes/${boxId}`, { headers: authHeaders(admin.token) })
  ).json()) as { entries: { receipts: { id: number }[] }[] }
  const rid = receipts.entries[0].receipts[0].id
  const file = await request.get(`/api/v1/cash-boxes/${boxId}/receipts/${rid}`, { headers: authHeaders(admin.token) })
  expect(file.headers()['content-type']).toBe('application/pdf')
  const write = await request.post(`/api/v1/cash-boxes/${boxId}/entries`, {
    headers: authHeaders(admin.token),
    data: { kind: 'expense', entry_date: new Date().toISOString().slice(0, 10), amount_cents: 100, description: 'x' },
  })
  expect(write.status()).toBe(403)
})

test('Anfangsbestand und Kassenbuch-Export', async ({ page, request }) => {
  const admin = await apiSession(request, E2E_ADMIN_USER, E2E_ADMIN_PASSWORD)
  const groupName = uniqueLabel('Kasse Export')
  const grp = await request.post('/api/v1/groups', { headers: authHeaders(admin.token), data: { name: groupName } })
  const groupId = ((await grp.json()) as { id: number }).id
  const created = await request.post('/api/v1/cash-boxes', {
    headers: authHeaders(admin.token),
    data: { name: groupName, group_id: groupId },
  })
  expect(created.status()).toBe(201)
  const boxId = ((await created.json()) as { id: number }).id
  const username = `e2e.cashx.${Date.now()}`
  const emp = await request.post('/api/v1/employees', {
    headers: authHeaders(admin.token),
    data: { username, display_name: uniqueLabel('Kassenwartin'), role: 'user' },
  })
  const empBody = (await emp.json()) as { user: { id: number }; temporary_password: string }
  await request.put(`/api/v1/cash-boxes/${boxId}/keepers`, {
    headers: authHeaders(admin.token),
    data: { user_ids: [empBody.user.id] },
  })
  const keeper = await apiSession(request, username, empBody.temporary_password)

  const today = new Date().toISOString().slice(0, 10)
  await useSession(page, keeper, `/cash-boxes/${boxId}`)
  await expect(page.getByTestId('cash-box-group-line')).toHaveText(`Gruppe ${groupName}`)
  await page.getByTestId('cash-settings').click()
  await page.locator('#op-date').fill(today)
  await page.locator('#op-cash').fill('42,50')
  await page.locator('#op-savings').fill('300')
  await page.getByTestId('cash-opening-save').click()
  await expect(page.getByTestId('cash-settings-opening')).toContainText('42,50')
  await page.getByTestId('cash-settings-close').click()
  await expect(page.getByTestId('cash-balance')).toHaveText(/42,50\s€/)
  await expect(page.getByTestId('cash-savings')).toHaveText(/300,00\s€/)
  await expect(page.getByTestId('cash-opening-row')).toContainText('42,50')

  // Ausgabe direkt aus dem Ansparkonto: Kassenstand bleibt.
  await page.getByTestId('cash-new-expense').click()
  await page.getByTestId('cash-entry-paid-from').getByText('Direkt aus Ansparkonto').click()
  await expect(page.getByTestId('cash-entry-hint')).toContainText('300,00')
  await page.locator('#ce-amount').fill('120')
  await page.locator('#ce-desc').fill('Bus für Ausflug')
  await page.getByTestId('cash-entry-save').click()
  await expect(page.getByTestId('cash-savings')).toHaveText(/180,00\s€/)
  await expect(page.getByTestId('cash-balance')).toHaveText(/42,50\s€/)
  await expect(page.getByTestId('cash-entry').first()).toContainText('aus Ansparkonto')

  const download = page.waitForEvent('download')
  await page.getByTestId('cash-export-csv').click()
  const file = await download
  expect(file.suggestedFilename()).toBe(`Kassenbuch_${groupName}_${today.slice(0, 4)}.csv`)
  const csv = await (await file.createReadStream()).toArray()
  expect(Buffer.concat(csv).toString('utf-8')).toContain('Anfangsbestand;;;;;42,50')

  // Leitung darf exportieren.
  const pdf = await request.get(`/api/v1/cash-boxes/${boxId}/export`, {
    headers: authHeaders(admin.token),
    params: { year: today.slice(0, 4), format: 'pdf' },
  })
  expect(pdf.headers()['content-type']).toBe('application/pdf')
})
