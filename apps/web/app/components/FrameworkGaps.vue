<script setup lang="ts">
import { refDebounced } from '@vueuse/core'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../i18n/frameworks'
import { errorMessage } from '../../i18n'
type Page = { status: number, data?: components['schemas']['FrameworkGapsResult'], code?: string }
const props = defineProps<{ handle: string }>()
const { api, language, notFound } = useFrameworkPage()
const labels = computed(() => frameworkMessages(language.value))
const gaps = ref<components['schemas']['FrameworkGap'][]>([])
const cursor = ref('')
const release = ref('')
const error = ref('')
const notice = ref('')
const unavailable = ref(false)
const loading = ref(false)
const slow = refDebounced(loading, 200)
const waiting = computed(() => loading.value && slow.value)
async function fetchPage(more = false): Promise<Page> {
  const response = await api.client.GET('/api/v1/frameworks/gaps', { params: { query: { versions: [props.handle], ...(more ? { cursor: cursor.value, release: release.value } : {}) } } })
  return { status: response.response.status, data: response.data, code: response.error?.error.code }
}
async function show(page: Page | undefined, more = false, restart: false | 'release' | 'cursor' = false) {
  if (page?.status === 404) { notFound(); return }
  if (!page?.data) {
    const code = page?.code || 'unavailable'
    if (more && code === 'cursor_expired') { gaps.value = []; cursor.value = ''; unavailable.value = false; await load(false, 'cursor'); return }
    if (more && code === 'release_expired') { await load(false, 'release'); return }
    if (restart === 'release' && code === 'invalid_request') { notFound(); return }
    error.value = code
    return
  }
  notice.value = restart ? labels.value.restarted : ''
  unavailable.value = page.data.access_unavailable === true
  release.value = page.data.release
  gaps.value = more ? [...gaps.value, ...(page.data.gaps || [])] : page.data.gaps || []
  cursor.value = page.data.next_cursor || ''
}
async function load(more = false, restart: false | 'release' | 'cursor' = false) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  notice.value = ''
  const page = await fetchPage(more)
  loading.value = false
  await show(page, more, restart)
}
function gapLabel(kind: string) { return labels.value.gap[kind as keyof typeof labels.value.gap] || kind }
const { data: first, clear } = await useAsyncData(`framework-gaps:${props.handle}`, () => fetchPage())
onBeforeUnmount(clear)
await show(first.value)
</script>
<template>
  <section v-if="gaps.length || error || loading || notice" class="container fw-content">
    <h2 class="fw-section-title">{{ labels.gaps }}</h2>
    <p v-if="unavailable" class="notice">{{ labels.accessUnavailable }}</p>
    <div role="status"><p v-if="notice">{{ notice }}</p><div v-if="waiting" class="search-loading" :class="{ 'visually-hidden': gaps.length }"><span class="search-spinner" aria-hidden="true" />{{ labels.loading }}</div></div>
    <div v-for="(gap, index) in gaps" :key="index" class="fw-row"><span v-if="gap.subject" class="num">{{ gap.subject }}</span><p class="fw-title">{{ gapLabel(gap.kind) }}</p><p class="fw-meta">{{ gap.detail }}</p></div>
    <p v-if="error" role="alert">{{ errorMessage(language, error) }}</p>
    <div v-if="cursor" class="fw-more"><button type="button" class="btn btn-secondary" :disabled="loading" @click="load(true)">{{ labels.more }}</button><div v-if="waiting" class="search-loading" aria-hidden="true"><span class="search-spinner" aria-hidden="true" />{{ labels.loading }}</div></div>
  </section>
</template>
