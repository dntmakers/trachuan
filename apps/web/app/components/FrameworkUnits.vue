<script setup lang="ts">
import { computed, ref } from 'vue'
import { Lock } from '@lucide/vue'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import type { Language } from '../../i18n'
import { controlPath, handleName, handleParts, lawProvisionPath, lineageLinks } from '../utils/framework-handles'
import FrameworkAccess from './FrameworkAccess.vue'
import FrameworkParts from './FrameworkParts.vue'
import FrameworkText from './FrameworkText.vue'
import { continuesUnit, frameworkParts, isFrameworkText } from '../utils/framework-text'
import { useHeaderClearance } from '../composables/useHeaderClearance'

type Unit = components['schemas']['FrameworkReadUnit']
type ResolvedEnd = components['schemas']['FrameworkMappingResolvedEnd']
type ControlEnd = components['schemas']['FrameworkMappingEnd']
type LawEnd = components['schemas']['FrameworkMappingLawEnd']
type End = ControlEnd | LawEnd
const props = defineProps<{ units: Unit[], handle: string, more?: boolean }>()
const language = useState<Language>('language', () => 'vi')
const labels = computed(() => frameworkMessages(language.value))
const units = computed(() => {
  const joined: Unit[] = []
  for (const unit of props.units) {
    const last = joined.at(-1)
    if (last && continuesUnit(last, unit)) {
      if (last.edge && unit.edge) last.edge = { ...last.edge, evidence: (last.edge.evidence || '') + (unit.edge.evidence || '') }
      else last.text = (last.text || '') + (unit.text || '')
      last.part = unit.part
    } else joined.push(unit.part && unit.part > 1 ? { ...unit, part: 0 } : { ...unit })
  }
  return joined
})
const root = ref<HTMLElement>()
useHeaderClearance(root)
const parts = computed(() => frameworkParts(units.value))
function isLawEnd(end: End): end is LawEnd { return 'country' in end }
function isResolvedEnd(end: ControlEnd): end is ResolvedEnd { return 'handle' in end }
function isCurrentEnd(end: End) { return !isLawEnd(end) && isResolvedEnd(end) && end.handle === props.handle }
function endPath(end: ControlEnd) { return isResolvedEnd(end) ? controlPath(end.handle, end.citation) : undefined }
function endName(end: ControlEnd) {
  return handleName({ ...(isResolvedEnd(end) ? handleParts(end.handle.split('#')[0]!) : end), citation: end.citation })
}
function lawPath(end: LawEnd) { return lawProvisionPath(end.country, end.key, end.anchor, end.release) }
</script>
<template>
  <div ref="root">
    <template v-for="(unit, index) in units" :key="index">
      <template v-if="unit.head">
        <header class="reader-identity fw-identity">
          <div class="container reader-identity-inner">
            <h1 v-if="unit.head.title"><span class="num fw-mono fw-identifier">{{ unit.head.citation }}</span> {{ unit.head.title }}</h1>
            <h1 v-else><span class="fw-mono">{{ unit.head.citation }}</span> · {{ unit.head.kind }}</h1>
            <p class="fw-meta"><span>{{ [unit.head.kind, unit.head.status].filter(Boolean).join(' · ') }} · </span><FrameworkAccess :access="unit.head.access" /><span> · {{ unit.head.text_withheld ? labels.unreadable : labels.readable }}</span></p>
            <nav v-if="unit.head.path?.length" class="fw-path" :aria-label="labels.location"><template v-for="(ancestor, position) in unit.head.path" :key="ancestor"><span v-if="position" aria-hidden="true">/</span><NuxtLink :to="controlPath(handle, ancestor)" aria-current-value="false" class="fw-link fw-mono">{{ ancestor }}</NuxtLink></template></nav>
            <p v-for="link in lineageLinks(unit.head.lineage)" :key="link.relation" class="fw-meta">{{ labels.lineage[link.relation] }}: <NuxtLink v-if="link.path" :to="link.path" aria-current-value="false" class="fw-link fw-mono">{{ link.text }}</NuxtLink><span v-else class="fw-mono">{{ link.text }}</span></p>
          </div>
        </header>
        <div class="container fw-content"><slot name="notices" /><p v-if="unit.head.text_withheld" class="notice fw-withheld"><Lock :size="18" aria-hidden="true" /><span>{{ labels.withheld }}</span></p></div>
        <div v-if="parts.size >= 3" class="container fw-content"><FrameworkParts :parts="parts" /></div>
      </template>
      <template v-else-if="unit.version"><header class="reader-identity fw-identity">
        <div class="container reader-identity-inner">
          <h1><span class="num fw-mono fw-identifier">{{ unit.version.code }} {{ unit.version.version }}</span> {{ unit.version.name }}</h1>
          <p class="fw-meta"><span v-if="unit.version.publisher">{{ unit.version.publisher }} · </span><FrameworkAccess :access="unit.version.access" /><span> · {{ unit.version.readable ? labels.readable : labels.unreadable }}</span></p>
          <p v-if="!unit.version.readable" class="fw-meta">{{ labels.account }}</p>
          <p v-for="link in lineageLinks(unit.version.lineage)" :key="link.relation" class="fw-meta">{{ labels.lineage[link.relation] }}: <NuxtLink v-if="link.path" :to="link.path" aria-current-value="false" class="fw-link fw-mono">{{ link.text }}</NuxtLink><span v-else class="fw-mono">{{ link.text }}</span></p>
        </div>
      </header><div class="container fw-content"><slot name="notices" /></div></template>
      <div v-else-if="isFrameworkText(unit)" class="container fw-content fw-text"><FrameworkText :unit="unit" :anchor="parts.get(unit)" :more="more && index === units.length - 1" /></div>
      <div v-else-if="unit.edge" class="container fw-content">
        <h2 v-if="index === 0 || units[index - 1]?.kind !== 'mapping'" class="fw-section-title">{{ labels.mappings }}</h2>
        <div class="fw-row">
          <template v-for="(end, endIndex) in ([unit.edge.from, unit.edge.to] as End[])" :key="endIndex">
            <p v-if="isLawEnd(end)" class="fw-meta">{{ labels.lawProvision }} · <NuxtLink v-if="lawPath(end)" :to="lawPath(end)" class="fw-link fw-mono">{{ end.key }}#{{ end.anchor }}</NuxtLink><span v-else class="fw-mono">{{ end.key }}#{{ end.anchor }}</span></p>
            <NuxtLink v-else-if="endPath(end) && !isCurrentEnd(end)" :to="endPath(end)" aria-current-value="false" class="fw-link"><span class="fw-mono">{{ endName(end) }}</span> <span v-if="isResolvedEnd(end) && end.title" class="fw-title">{{ end.title }}</span></NuxtLink>
            <template v-else><p class="fw-meta"><span class="fw-mono">{{ endName(end) }}</span><span v-if="isCurrentEnd(end)"> · {{ labels.thisControl }}</span></p><p v-if="isResolvedEnd(end) && end.title" class="fw-title">{{ end.title }}</p></template>
            <p v-if="endIndex === 0" class="fw-meta">{{ labels.relation[unit.edge.relation] }}</p>
          </template>
          <p class="fw-meta">{{ unit.edge.source }}</p>
          <p v-if="unit.edge.evidence" class="fw-source">{{ unit.edge.evidence }}</p>
        </div>
      </div>
      <div v-else-if="unit.outline" class="container fw-content">
        <h2 v-if="index === 0 || units[index - 1]?.kind !== 'outline'" class="fw-section-title">{{ labels.children }}</h2>
        <div class="fw-row"><NuxtLink :to="controlPath(handle, unit.outline.citation)" aria-current-value="false" class="fw-link"><span class="fw-mono">{{ unit.outline.citation }}</span> <span v-if="unit.outline.title" class="fw-title">{{ unit.outline.title }}</span></NuxtLink><p v-if="unit.outline.kind" class="fw-meta">{{ unit.outline.kind }}</p></div>
      </div>
    </template>
  </div>
</template>
<style scoped>
.fw-mono { font-family: var(--font-mono); overflow-wrap: anywhere; }
.fw-source { font-family: var(--font-serif); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
