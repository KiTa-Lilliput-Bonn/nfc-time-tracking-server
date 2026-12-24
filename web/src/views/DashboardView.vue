<script setup lang="ts">
import { computed } from 'vue'
import { useAuthStore } from '@/stores/auth'
import LeadHome from '@/components/home/LeadHome.vue'
import StaffHome from '@/components/home/StaffHome.vue'

/** Startseite: Leitung sieht „Heute“ (Zu erledigen, Heute im Haus, Team), alle anderen ihre eigene Übersicht. */
const auth = useAuthStore()
const isLeitung = computed(() => auth.role === 'leitung' || auth.role === 'superadmin')
</script>

<template>
  <LeadHome v-if="isLeitung" />
  <StaffHome v-else />
</template>
