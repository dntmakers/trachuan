<script setup lang="ts">
import { computed, inject, ref } from 'vue'
import { useResizeObserver } from '@vueuse/core'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import type { Language } from '../../i18n'
import { frameworkTextLook, isWholeUnit, markPieces, moreToRead } from '../utils/framework-text'
import CopyButton from './CopyButton.vue'

const props = defineProps<{ unit: components['schemas']['FrameworkReadUnit'], anchor?: string }>()
const language = useState<Language>('language', () => 'vi')
const labels = computed(() => frameworkMessages(language.value))
const look = computed(() => frameworkTextLook(props.unit))
const text = computed(() => props.unit.text || '')
const whole = computed(() => isWholeUnit(props.unit))
const more = inject(moreToRead, ref(false))
const continues = computed(() => !whole.value && more.value)
const frame = ref<HTMLElement>()
const lines = ref<HTMLElement>()
const wide = ref(false)
const scroller = computed(() => wide.value ? { 'tabindex': 0, 'role': 'region', 'aria-label': look.value === 'literal' ? labels.value.codeFrame : labels.value.tableFrame } : {})
useResizeObserver([frame, lines], () => { wide.value = !!frame.value && frame.value.scrollWidth > frame.value.clientWidth })
</script>
<template>
  <h2 v-if="look === 'title'" class="fw-text-title">{{ text }}</h2>
  <h3 v-else-if="look === 'label'" :id="anchor" class="fw-text-label">{{ text }}</h3>
  <div v-else-if="look === 'literal' || look === 'table'" class="fw-frame" :class="`fw-frame--${look}`">
    <div v-if="look === 'literal' && (whole || continues)" class="fw-frame-head"><CopyButton v-if="whole" :text="text" :label="labels.copyCode" /><p v-else>{{ labels.blockContinues }}</p></div>
    <pre ref="frame" v-bind="scroller"><component :is="look === 'literal' ? 'code' : 'span'" ref="lines" class="fw-frame-lines"><template v-for="(piece, index) in markPieces(text)" :key="index"><span v-if="piece.mark" class="fw-mark">{{ piece.text }}</span><template v-else>{{ piece.text }}</template></template></component></pre>
    <p v-if="look === 'table' && continues" class="fw-frame-foot">{{ labels.blockContinues }}</p>
  </div>
  <p v-else :class="look === 'text' ? 'fw-text-paragraph' : 'fw-text-line'">{{ text }}</p>
</template>
