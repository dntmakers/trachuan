import withNuxt from './.nuxt/eslint.config.mjs'

const playwright = '@playwright/test'
const message = "Import test from './test': it gives each test its own client address and fails a test at once on a 429 page load."

export default withNuxt({
  rules: { 'vue/no-v-html': 'error' },
}, {
  files: ['e2e/**/*.spec.ts'],
  rules: {
    'no-restricted-imports': ['error', { paths: [{ name: playwright, importNames: ['test', 'default'], message }] }],
    'no-restricted-syntax': ['error',
      { selector: `CallExpression[callee.name='require'][arguments.0.value='${playwright}']`, message },
      { selector: `ImportExpression[source.value='${playwright}']`, message },
    ],
  },
})
