<script setup lang="ts">
import { computed } from 'vue'
import type { Language } from '../../i18n'
import { frameworkMessages } from '../../i18n/frameworks'
defineProps<{ current: 'law' | 'frameworks' }>()
const language = useState<Language>('language', () => 'vi')
const labels = computed(() => frameworkMessages(language.value))
</script>
<template>
  <nav class="fw-corpus" :aria-label="labels.collection">
    <NuxtLink to="/vn/search" :aria-current="current === 'law' ? 'page' : undefined">{{ labels.law }}</NuxtLink>
    <NuxtLink to="/frameworks/search" :aria-current="current === 'frameworks' ? 'page' : undefined">{{ labels.frameworks }}</NuxtLink>
  </nav>
</template>
