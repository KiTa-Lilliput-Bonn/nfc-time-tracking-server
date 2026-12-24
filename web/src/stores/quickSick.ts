import { defineStore } from 'pinia'
import { ref } from 'vue'

/**
 * Krankmeldung durch die Leitung: ein Dialog im Layout, der von überall geöffnet werden kann
 * (Knopf im Kopf am PC, „Mehr“-Seite am Handy, Startseite).
 */
export const useQuickSick = defineStore('quickSick', () => {
  const visible = ref(false)
  /** Erhöht sich nach jeder gespeicherten Krankmeldung, damit Seiten neu laden können. */
  const savedTick = ref(0)
  const presetEmployeeId = ref<number | null>(null)

  function open(employeeId: number | null = null) {
    presetEmployeeId.value = employeeId
    visible.value = true
  }

  return { visible, savedTick, presetEmployeeId, open }
})
