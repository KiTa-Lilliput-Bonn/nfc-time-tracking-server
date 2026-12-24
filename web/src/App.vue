<script setup lang="ts">
import Toast from 'primevue/toast'
</script>

<template>
  <Toast position="top-center" />
  <router-view />
</template>

<style>
/* Verhindert seitliches „Springen“ der Seite, wenn Modals den Body-Scroll sperren (Scrollbar verschwindet). */
html {
  scrollbar-gutter: stable;
}
html,
body,
#app {
  margin: 0;
  min-height: 100vh;
}
/* Ohne eigene Schrift zeigen Browser Times (Serifen). Systemschrift ist ruhiger und gut lesbar. */
body {
  font-family: Inter, system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
  color: #0f172a;
  -webkit-font-smoothing: antialiased;
}
button,
input,
select,
textarea {
  font-family: inherit;
}
</style>
