import { api } from '@/api/client'
import type {
  CashAllowance,
  CashBox,
  CashBoxDetail,
  CashBoxListItem,
  CashEntry,
  CashEntryInput,
  CashPerson,
  CashReceipt,
} from '@/types/api'

export async function fetchCashBoxes() {
  const { data } = await api.get<{ cash_boxes: CashBoxListItem[] }>('/cash-boxes')
  return data.cash_boxes ?? []
}

export async function fetchCashBox(boxId: number) {
  const { data } = await api.get<CashBoxDetail>(`/cash-boxes/${boxId}`)
  return data
}

export async function putCashKeepers(boxId: number, userIds: number[]) {
  const { data } = await api.put<{ keepers: CashPerson[] }>(`/cash-boxes/${boxId}/keepers`, { user_ids: userIds })
  return data.keepers
}

export async function putCashAllowance(boxId: number, validFrom: string, amountCents: number) {
  const { data } = await api.put<CashAllowance>(`/cash-boxes/${boxId}/allowances`, {
    valid_from: validFrom,
    amount_cents: amountCents,
  })
  return data
}

export async function deleteCashAllowance(boxId: number, id: number) {
  await api.delete(`/cash-boxes/${boxId}/allowances/${id}`)
}

export async function createCashEntry(boxId: number, body: CashEntryInput) {
  const { data } = await api.post<CashEntry>(`/cash-boxes/${boxId}/entries`, body)
  return data
}

export async function updateCashEntry(boxId: number, entryId: number, body: CashEntryInput) {
  const { data } = await api.put<CashEntry>(`/cash-boxes/${boxId}/entries/${entryId}`, body)
  return data
}

export async function deleteCashEntry(boxId: number, entryId: number) {
  await api.delete(`/cash-boxes/${boxId}/entries/${entryId}`)
}

export async function uploadCashReceipts(boxId: number, entryId: number, files: File[]) {
  const form = new FormData()
  for (const f of files) form.append('file', f, f.name)
  const { data } = await api.post<{ receipts: CashReceipt[] }>(
    `/cash-boxes/${boxId}/entries/${entryId}/receipts`,
    form,
  )
  return data.receipts
}

/** Lädt einen Beleg als Blob (die API verlangt den Bearer-Token, ein direkter Link reicht daher nicht). */
export async function fetchCashReceipt(boxId: number, receiptId: number) {
  const { data } = await api.get<Blob>(`/cash-boxes/${boxId}/receipts/${receiptId}`, { responseType: 'blob' })
  return data
}

export async function deleteCashReceipt(boxId: number, receiptId: number) {
  await api.delete(`/cash-boxes/${boxId}/receipts/${receiptId}`)
}

export async function putCashOpening(boxId: number, body: { date: string; cash_cents: number; savings_cents: number }) {
  await api.put(`/cash-boxes/${boxId}/opening`, body)
}

export async function deleteCashOpening(boxId: number) {
  await api.delete(`/cash-boxes/${boxId}/opening`)
}

export type CashExportFormat = 'pdf' | 'csv' | 'zip'

/** Lädt das Kassenbuch eines Jahres herunter (PDF, CSV oder ZIP mit allen Belegen). */
export async function downloadCashExport(boxId: number, boxName: string, year: string, format: CashExportFormat) {
  const { data } = await api.get<Blob>(`/cash-boxes/${boxId}/export`, {
    params: { year, format },
    responseType: 'blob',
  })
  const url = URL.createObjectURL(data)
  const a = document.createElement('a')
  a.href = url
  a.download = `Kassenbuch_${boxName.replace(/[\\/:*?"<>|]/g, '_')}_${year}.${format}`
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

/** Kasse anlegen (Leitung). group_id ist optional. */
export async function createCashBox(body: { name: string; group_id?: number }) {
  const { data } = await api.post<CashBox>('/cash-boxes', body)
  return data
}

/** Kasse ändern (Leitung): Name, Gruppe (0 = keine Gruppe) oder sichtbar/ausgeblendet. */
export async function patchCashBox(boxId: number, body: { name?: string; group_id?: number; active?: boolean }) {
  const { data } = await api.patch<CashBox>(`/cash-boxes/${boxId}`, body)
  return data
}

/** Kasse löschen (Leitung); geht nur ohne Buchungen. */
export async function deleteCashBox(boxId: number) {
  await api.delete(`/cash-boxes/${boxId}`)
}
