<script setup lang="ts">
import { refDebounced } from '@vueuse/core'
import type { components } from '@trachuan/schema/gen/openapi'
import { frameworkMessages } from '../../../i18n/frameworks'
import { searchMessages } from '../../../i18n/search'
import { errorMessage } from '../../../i18n'
import { ApiError, type Action } from '../../api/client'
import { controlPath } from '../../utils/framework-handles'
import FrameworkAccess from '../../components/FrameworkAccess.vue'

definePageMeta({ signedIn: true })
type Result = components['schemas']['FrameworkSearchResult']
const { api, language, notFound } = useFrameworkPage()
const labels = computed(() => frameworkMessages(language.value))
const evidence = computed(() => searchMessages(language.value))
const query = ref('')
const filter = ref('')
const submitted = ref('')
const selected = ref('')
const result = ref<Result>()
const error = ref('')
const notice = ref('')
const loading = ref(false)
const slow = refDebounced(loading, 200)
const waiting = computed(() => loading.value && slow.value)
let action: Action | undefined
const { data: status, clear } = await useAsyncData('framework-search-status', async () => {
  const response = await api.client.GET('/api/v1/frameworks')
  if (response.response.status === 404) notFound()
  if (!response.data) error.value = response.error?.error.code || 'unavailable'
  return response.data || null
})
onBeforeUnmount(clear)
const codes = computed(() => [...new Set(Object.keys(status.value?.versions || {}).map(handle => handle.split(':')[1]).filter((code): code is string => !!code))])
function accountChanged() {
  result.value = undefined
  clear()
  notFound()
}
async function search(more = false, restart: false | 'release' | 'cursor' = false) {
  if (loading.value) return
  if (!more && !restart) { if (!query.value.trim()) return; submitted.value = query.value; selected.value = filter.value; result.value = undefined; action = api.captureAction() }
  if (!action) return
  loading.value = true
  error.value = ''
  notice.value = ''
  let response
  try {
    response = await api.forAction(action).POST('/api/v1/frameworks/search', { params: { header: { 'X-CSRF-Token': action.csrfToken || '' } }, body: { corpus: 'frameworks', query: submitted.value, ...(selected.value ? { frameworks: [selected.value] } : {}), ...(more && result.value ? { cursor: result.value.next_cursor, release: result.value.release } : {}) } })
  } catch (cause) {
    loading.value = false
    error.value = cause instanceof ApiError ? cause.code : 'unavailable'
    if (error.value === 'account_changed') accountChanged()
    return
  }
  loading.value = false
  if (response.response.status === 404) { notFound(); return }
  if (!response.data) {
    const code: string = response.error?.error.code || 'unavailable'
    if (more && code === 'cursor_expired') { result.value = undefined; await search(false, 'cursor'); return }
    if (more && code === 'release_expired') { await search(false, 'release'); return }
    error.value = code
    if (restart === 'release' && code === 'invalid_request' && result.value) result.value = { ...result.value, next_cursor: undefined }
    if (code === 'account_changed') accountChanged()
    return
  }
  notice.value = restart ? labels.value.restarted : ''
  result.value = more && result.value ? { ...response.data, hits: [...(result.value.hits || []), ...(response.data.hits || [])] } : response.data
}
</script>
<template>
  <div class="page-content fw-page">
    <h1>{{ labels.frameworks }}</h1>
    <form class="fw-form" @submit.prevent="search()"><CorpusControl current="frameworks" /><label class="fw-query">{{ labels.search }} <input v-model="query" class="input" autocomplete="off"></label><label>{{ labels.filter }} <select v-model="filter" class="input"><option value="">{{ labels.all }}</option><option v-for="code in codes" :key="code" :value="code">{{ code }}</option></select></label><button class="btn btn-primary" type="submit" :disabled="loading">{{ labels.search }}</button></form>
    <p v-if="(submitted ? result : status)?.access_unavailable" class="notice">{{ labels.accessUnavailable }}</p>
    <div role="status"><p v-if="notice">{{ notice }}</p><div v-if="waiting" class="search-loading" :class="{ 'visually-hidden': result }"><span class="search-spinner" aria-hidden="true" />{{ labels.loading }}</div></div>
    <p v-if="error" role="alert">{{ errorMessage(language, error) }}</p>
    <p v-if="result && !result.hits?.length" class="notice">{{ labels.nothingFound }}</p>
    <div v-else-if="result?.abstain" class="notice notice--warn search-state"><strong>{{ evidence.weak }}</strong><p>{{ evidence.weakDetail }}</p></div>
    <article v-for="hit in result?.hits" :key="hit.handle" class="fw-row">
      <h2 class="fw-hit-identifier"><NuxtLink :to="controlPath(hit.handle, hit.citation)" class="fw-link"><span class="fw-mono">{{ hit.citation }}</span> <span v-if="hit.title" class="fw-title">{{ hit.title }}</span></NuxtLink></h2>
      <p class="fw-meta">{{ [hit.kind, result?.frameworks?.[hit.handle.split('#')[0]!]?.name, hit.lookup ? labels.lookup : '', `${hit.mappings} ${labels.mappings}`].filter(Boolean).join(' · ') }}<template v-if="hit.text_withheld && result?.frameworks?.[hit.handle.split('#')[0]!]"><span> · </span><FrameworkAccess :access="result.frameworks[hit.handle.split('#')[0]!]!.access" /></template></p>
      <p v-if="hit.snippet" class="fw-source">{{ hit.snippet }}</p>
    </article>
    <div v-if="result?.next_cursor" class="fw-more"><button class="btn btn-secondary" type="button" :disabled="loading" @click="search(true)">{{ labels.more }}</button><div v-if="waiting" class="search-loading" aria-hidden="true"><span class="search-spinner" aria-hidden="true" />{{ labels.loading }}</div></div>
  </div>
</template>
<style scoped>
.fw-hit-identifier { margin: 0; font-size: 16px; }
.fw-mono { font-family: var(--font-mono); overflow-wrap: anywhere; }
.fw-source { font-family: var(--font-serif); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
