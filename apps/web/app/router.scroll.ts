import type { RouterConfig } from '@nuxt/schema'
import { isChangingPage } from '#app/components/utils'
import nuxt from '#app/../pages/runtime/router.options'

export default {
  scrollBehavior(to, from, savedPosition) {
    if (!to.path.startsWith('/frameworks/')) return nuxt.scrollBehavior!(to, from, savedPosition)
    if (!from.matched.length) return savedPosition ?? false
    if (isChangingPage(to, from)) return nuxt.scrollBehavior!(to, { ...from, path: '' }, savedPosition)
    return (to !== from && savedPosition) || nuxt.scrollBehavior!(to, from, null)
  },
} satisfies RouterConfig
