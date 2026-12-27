<script setup lang="ts">
import { refDebounced } from '@vueuse/core'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import { errorMessage } from '../../i18n'
import { handleParts } from '../utils/framework-handles'
import { frameworkItemError } from '../utils/framework-read'
import { provide } from 'vue'
import { moreToRead } from '../utils/framework-text'

type Unit = components['schemas']['FrameworkReadUnit']
type Page = { status: number, data?: components['schemas']['FrameworkReadResult'], code?: string }
const props = defineProps<{ handle: string, kind: 'version' | 'control' }>()
const { api, language, notFound } = useFrameworkPage()
const labels = computed(() => frameworkMessages(language.value))
const units = ref<Unit[]>([])
const next = ref('')
provide(moreToRead, computed(() => next.value !== ''))
const release = ref('')
const notice = ref('')
const error = ref('')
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
  return { status: response.response.status, data: response.data, code: response.error?.error.code }
}
async function show(page: Page | undefined, mode: 'first' | 'more' | 'restart') {
  const item = page?.data?.items?.[0]
  const code = item ? item.error : page?.code || 'unavailable'
  const outcome = frameworkItemError(code)
  if (page?.status === 404 || outcome === 'not-found') { notFound(); return }
  if (mode === 'more' && outcome === 'restart') {
    if (code === 'invalid_next') { units.value = []; next.value = '' }
    await load('restart')
    return
  }
  error.value = code || ''
  if (code && !item?.units?.length) {
    if (outcome && outcome !== 'restart') next.value = ''
    return
  }
  notice.value = mode === 'restart' ? labels.value.reload : ''
  release.value = page?.data?.release || ''
  unavailable.value = page?.data?.access_unavailable === true
  units.value = mode === 'more' ? [...units.value, ...(item?.units || [])] : item?.units || []
  next.value = code ? '' : item?.next || ''
}
async function load(mode: 'more' | 'restart') {
  if (loading.value) return
  loading.value = true
  error.value = ''
  notice.value = ''
  const page = await fetchPage(mode === 'more' ? { next: next.value, release: release.value } : {})
  loading.value = false
  await show(page, mode)
}
const { data: first, clear } = await useAsyncData(`framework-read:${props.handle}`, () => fetchPage())
onBeforeUnmount(clear)
await show(first.value, 'first')
</script>
<template>
  <div>
    <p role="status" class="visually-hidden">{{ waiting ? labels.loading : notice }}</p>
    <header v-if="!named" class="reader-identity fw-identity"><div class="container reader-identity-inner"><h1><span class="num">{{ pageName }}</span></h1></div></header>
    <FrameworkUnits :units="units" :handle="handle"><template #notices><p v-if="unavailable" class="notice">{{ labels.accessUnavailable }}</p><p v-if="notice" aria-hidden="true">{{ notice }}</p></template></FrameworkUnits>
    <div class="container fw-content" :class="{ 'fw-continue': error || next || waiting }">
      <p v-if="error" class="notice" role="alert">{{ error === 'unit_too_large' || error === 'invalid_item' || error === 'text_unavailable' ? labels[error] : errorMessage(language, error) }}</p>
      <div class="fw-more"><button v-if="next" class="btn btn-secondary" :disabled="loading" type="button" @click="load('more')">{{ labels.next }}</button><div v-if="waiting" class="search-loading" aria-hidden="true"><span class="search-spinner" aria-hidden="true" />{{ labels.loading }}</div></div>
    </div>
  </div>
</template>
