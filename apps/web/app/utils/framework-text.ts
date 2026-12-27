import type { components } from '@trachuan/schema/gen/openapi'

type Unit = components['schemas']['FrameworkReadUnit']
export type TextLook = 'title' | 'label' | 'text' | 'literal' | 'table' | 'line'

export function isFrameworkText(unit: Unit): boolean {
  return ['title_original', 'body', 'note', 'table'].includes(unit.kind)
}

export function frameworkTextLook(unit: Unit): TextLook {
  if (unit.kind === 'title_original') return 'title'
  if (unit.kind === 'note') return 'text'
  if (unit.kind === 'table') return 'table'
  return unit.format ?? 'line'
}

export function frameworkParts(units: Unit[]): Map<Unit, string> {
  return new Map(units.filter(unit => frameworkTextLook(unit) === 'label').map((unit, index) => [unit, `phan-${index + 1}`]))
}

export function continuesUnit(last: Unit | undefined, unit: Unit | undefined): boolean {
  return !!unit?.part && unit.part > 1 && last?.part === unit.part - 1 && last.parts === unit.parts && last.kind === unit.kind && last.format === unit.format
}

export function isWholeUnit(unit: Unit): boolean {
  return unit.part === unit.parts
}

export function markPieces(text: string): { text: string, mark: boolean }[] {
  return text.split(/(\u25CF)/).map((piece, index) => ({ text: piece, mark: index % 2 === 1 })).filter(piece => piece.text)
}
