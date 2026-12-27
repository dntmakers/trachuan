import { safeNext } from '../api/next'
import { isDocumentKey } from './document-key'

const codePattern = /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/
const versionPattern = /^[0-9a-z]+([.+-][0-9a-z]+)*$/
const citationPattern = /^[!-~]+(?: [!-~]+)*$/
const lawAnchorPattern = /^[a-z]+-[^/\s\p{C}~#?%\\]+(?:\/[a-z]+-[^/\s\p{C}~#?%\\]+)*$/u

export function versionHandle(code: string, version: string): string | undefined {
  return codePattern.test(code) && versionPattern.test(version) ? `fw:${code}:${version}` : undefined
}

export function controlHandle(code: string, version: string, citation: string): string | undefined {
  const versionId = versionHandle(code, version)
  if (!versionId || citation.length > 64 || !citationPattern.test(citation)) return undefined
  const encoded = Array.from(citation, char => /[A-Za-z0-9.()_~-]/.test(char) ? char : `%${char.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0')}`).join('')
  return `${versionId}#${encoded}`
}

export function handleParts(handle: string): { code: string, version: string, citation?: string } | undefined {
  const [, code, version, fragment] = /^fw:([^:#]+):([^:#]+)(?:#(.*))?$/.exec(handle) || []
  if (!code || !version || !versionHandle(code, version)) return undefined
  if (fragment === undefined) return { code, version }
  try {
    const citation = decodeURIComponent(fragment)
    return controlHandle(code, version, citation) === handle ? { code, version, citation } : undefined
  } catch { return undefined }
}

export function handleName({ code, version, citation }: { code?: string, version?: string, citation?: string }): string {
  return [[code, version].filter(Boolean).join(' '), citation].filter(Boolean).join(' · ')
}

export function lineageLinks(lineage: { supersedes?: string, amends?: string } | undefined): { relation: 'supersedes' | 'amends', text: string, path?: string }[] {
  return (['supersedes', 'amends'] as const).flatMap((relation) => {
    const handle = lineage?.[relation]
    if (!handle) return []
    const parts = handleParts(handle)
    if (!parts) return [{ relation, text: handle }]
    return [{ relation, text: handleName(parts), path: parts.citation === undefined ? versionPath(handle) : controlPath(handle, parts.citation) }]
  })
}

export function versionPath(handle: string): string | undefined {
  const match = /^fw:([^:#]+):([^:#]+)(?:#.*)?$/.exec(handle)
  return match && versionHandle(match[1]!, match[2]!) ? `/frameworks/${match[1]}/${match[2]}` : undefined
}

export function controlPath(handle: string, citation: string): string | undefined {
  const path = versionPath(handle)
  if (!path) return undefined
  return `${path}/control?${new URLSearchParams({ citation })}`
}

export function lawProvisionPath(country: string, key: string, anchor: string, release: string): string | undefined {
  if (country !== 'vn' || !isDocumentKey(key) || !/^[0-9]{8}(?:_[0-9]{1,2})?$/.test(release)) return undefined
  if (typeof anchor !== 'string' || anchor.includes('..') || anchor !== anchor.toLowerCase() || !lawAnchorPattern.test(anchor)) return undefined
  return `/vn/documents/${key}?release=${encodeURIComponent(release)}#${encodeURI(anchor)}`
}

export function frameworkNext(path: string): string {
  const version = /^(\/frameworks\/[^/]+\/[^/?]+)\/control(?:\?|$)/.exec(path)?.[1]
  const separator = path.indexOf('?')
  const citation = version && separator >= 0 ? new URLSearchParams(path.slice(separator + 1)).get('citation') : null
  const control = version && citation !== null ? `${version}/control?${new URLSearchParams({ citation })}` : path
  for (const candidate of [control, version, '/frameworks']) {
    if (candidate && safeNext(candidate) === candidate) return candidate
  }
  return '/frameworks'
}
