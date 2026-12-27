<script setup lang="ts">
import { computed } from 'vue'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import type { Language } from '../../i18n'
import { focusPlace } from '../utils/focus-place'

defineProps<{ parts: Map<components['schemas']['FrameworkReadUnit'], string> }>()
const language = useState<Language>('language', () => 'vi')
const labels = computed(() => frameworkMessages(language.value))
function show(anchor: string) { focusPlace(document.getElementById(anchor), { preventScroll: true }) }
</script>
<template>
  <nav class="fw-parts" :aria-label="labels.parts">
    <ul class="fw-parts-row"><li v-for="[unit, anchor] in parts" :key="anchor"><a :href="`#${anchor}`" @click.exact.prevent="$router.push({ query: $route.query, hash: `#${anchor}` }).then(() => show(anchor))">{{ unit.text }}</a></li></ul>
    <details class="fw-parts-fold"><summary>{{ labels.parts }}</summary><ul><li v-for="[unit, anchor] in parts" :key="anchor"><a :href="`#${anchor}`" @click.exact.prevent="$router.push({ query: $route.query, hash: `#${anchor}` }).then(() => show(anchor))">{{ unit.text }}</a></li></ul></details>
  </nav>
</template>
