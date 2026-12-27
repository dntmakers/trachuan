<script setup lang="ts">
import { nextTick } from 'vue'
import { refDebounced } from '@vueuse/core'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import { errorMessage, messagesFor } from '../../i18n'
import { handleParts } from '../utils/framework-handles'
import { frameworkCallError, frameworkItemError } from '../utils/framework-read'
import { continuesUnit } from '../utils/framework-text'
import { focusPlace } from '../utils/focus-place'

type Unit = components['schemas']['FrameworkReadUnit']
type Page = { status: number, data?: components['schemas']['FrameworkReadResult'], code?: string, retryAfter?: string }
type Mode = 'first' | 'more' | 'restart'
const props = defineProps<{ handle: string, kind: 'version' | 'control' }>()
const { api, language, notFound } = useFrameworkPage()
const labels = computed(() => frameworkMessages(language.value))
const messages = computed(() => messagesFor(language.value))
const root = ref<HTMLElement>()
const list = ref<{ $el: HTMLElement }>()
const units = ref<Unit[]>([])
const next = ref('')
const release = ref('')
const notice = ref('')
const error = ref('')
const failed = ref<Mode | ''>('')
const retryAfter = ref('')
const unavailable = ref(false)
const loading = ref(false)
const slow = refDebounced(loading, 200)
const waiting = computed(() => loading.value && slow.value)
const named = computed(() => units.value.some(unit => unit.head || unit.version))
const pageName = computed(() => {
  const parts = handleParts(props.handle)
  return parts ? parts.citation ?? `${parts.code} ${parts.version}` : props.handle
})
async function fetchPage(query: { next?: string, release?: string } = {}): Promise<Page> {
  const params = { path: { handle: props.handle }, query }
  const response = props.kind === 'version'
    ? await api.client.GET('/api/v1/frameworks/versions/{handle}', { params })
    : await api.client.GET('/api/v1/frameworks/controls/{handle}', { params })
  return { status: response.response.status, data: response.data, code: response.error?.error.code, retryAfter: response.response.status === 429 ? response.response.headers.get('Retry-After') || '' : '' }
}
async function show(page: Page | undefined, mode: Mode) {
  const item = page?.data?.items?.[0]
  const code = item ? item.error : page?.code || 'unavailable'
  const outcome = item ? frameworkItemError(code) : frameworkCallError(code)
  if (page?.status === 404 || outcome === 'not-found') { notFound(); return }
  if (mode === 'more' && outcome === 'restart') {
    if (code === 'invalid_next') { units.value = []; next.value = '' }
    await load('restart')
    return
  }
  error.value = outcome === 'text_unavailable' ? outcome : code || ''
  retryAfter.value = page?.retryAfter || ''
  failed.value = code && (!outcome || outcome === 'restart') ? mode : ''
  if (code && !item?.units?.length) {
    if (!failed.value) next.value = ''
    return
  }
  notice.value = mode === 'restart' ? labels.value.reload : ''
  release.value = page?.data?.release || ''
  unavailable.value = page?.data?.access_unavailable === true
  units.value = mode === 'more' ? [...units.value, ...(item?.units || [])] : item?.units || []
  next.value = code ? '' : item?.next || ''
}
async function load(mode: Mode) {
  if (loading.value) return
  loading.value = true
  notice.value = ''
  const page = await fetchPage(mode === 'more' ? { next: next.value, release: release.value } : {})
  loading.value = false
  await show(page, mode)
}
async function proceed(event: MouseEvent) {
  if (loading.value) return
  const button = event.currentTarget as HTMLElement
  const retried = failed.value !== ''
  const shown = units.value
  const last = list.value?.$el.lastElementChild
  await load(failed.value || 'more')
  await nextTick()
  if (document.activeElement !== button && document.activeElement !== document.body) return
  const reloaded = units.value[0] !== shown[0]
  if (button.isConnected && !retried && !reloaded) return
  const added = units.value[shown.length]
  if (reloaded && units.value.length) focusPlace(root.value?.querySelector('h1'))
  else if (error.value && !added) focusPlace(root.value?.querySelector('[role="alert"]'))
  else {
    const place = continuesUnit(shown.at(-1), added) ? last : last?.nextElementSibling
    focusPlace(place?.querySelector('.fw-row') ?? place?.firstElementChild, { preventScroll: true })
  }
}
const { data: first, clear } = await useAsyncData(`framework-read:${props.handle}`, () => fetchPage())
onBeforeUnmount(clear)
await show(first.value, 'first')
</script>
<template>
  <div ref="root">
    <p role="status" class="visually-hidden">{{ waiting ? labels.loading : notice }}</p>
    <header v-if="!named" class="reader-identity fw-identity"><div class="container reader-identity-inner"><h1><span class="num">{{ pageName }}</span></h1></div></header>
    <FrameworkUnits ref="list" :units="units" :handle="handle" :more="next !== '' && !failed"><template #notices><p v-if="unavailable" class="notice">{{ labels.accessUnavailable }}</p><p v-if="notice" aria-hidden="true">{{ notice }}</p></template></FrameworkUnits>
    <div class="container fw-content" :class="{ 'fw-continue': error || next || waiting }">
      <p v-if="error" class="notice" role="alert">{{ error === 'unit_too_large' || error === 'invalid_item' || error === 'text_unavailable' ? labels[error] : errorMessage(language, error) }}{{ retryAfter && ` ${messages.searchRetry} ${retryAfter} ${messages.searchSeconds}` }}</p>
      <div class="fw-more"><button v-if="next || failed" class="btn btn-secondary" :aria-disabled="loading" type="button" @click="proceed">{{ failed ? messages.retry : labels.next }}</button><div v-if="waiting" class="search-loading" aria-hidden="true"><span class="search-spinner" aria-hidden="true" />{{ labels.loading }}</div></div>
    </div>
  </div>
</template>
