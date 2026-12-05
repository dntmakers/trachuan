import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { expect, it } from 'vitest'
import { en } from '../i18n/en'
import { vi } from '../i18n/vi'

it('provides both messages for every OpenAPI error code', () => {
  const yaml = createRequire(import.meta.url)('yaml')
  const schema = yaml.parse(readFileSync('../../packages/schema/openapi.yaml', 'utf8'))
  const codes = schema.components.schemas.Error.properties.error.properties.code.enum as string[]
  expect(codes.length).toBeGreaterThan(0)
  for (const code of codes) {
    expect(en.errors[code as keyof typeof en.errors]).toBeTruthy()
    expect(vi.errors[code as keyof typeof vi.errors]).toBeTruthy()
  }
})

it('uses the generic message for an unknown error', async () => {
  const { errorMessage } = await import('../i18n')
  expect(errorMessage('en', 'unknown_code')).toBe(en.errors.generic)
  expect(errorMessage('vi', 'csrf_rejected')).toBe(vi.errors.csrf_rejected)
})
