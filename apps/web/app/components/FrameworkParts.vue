<script setup lang="ts">
import { computed } from 'vue'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import type { Language } from '../../i18n'

const props = defineProps<{ parts: Map<components['schemas']['FrameworkReadUnit'], string> }>()
const language = useState<Language>('language', () => 'vi')
const labels = computed(() => frameworkMessages(language.value))
const links = computed(() => Array.from(props.parts, ([unit, anchor]) => ({ anchor, text: unit.text })))
</script>
<template>
  <nav class="fw-parts" :aria-label="labels.parts">
    <ul class="fw-parts-row"><li v-for="link in links" :key="link.anchor"><a :href="`#${link.anchor}`">{{ link.text }}</a></li></ul>
    <details class="fw-parts-fold"><summary>{{ labels.parts }}</summary><ul><li v-for="link in links" :key="link.anchor"><a :href="`#${link.anchor}`">{{ link.text }}</a></li></ul></details>
  </nav>
</template>
