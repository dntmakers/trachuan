const body = (format, text, rest = {}) => ({ kind: 'body', format, text, ...rest })
const command = '#!/usr/bin/env invented\n\ninvented --first \\\n    --second "<value> & more" \\\n    --third\n\n# done'
const long = `invented --path=${'/a-long-directory-name'.repeat(14)}`.slice(0, 300)
const split = ['invented-policy:\n  first: 1\n', '\n  second: 2 \\\n', '  third: 3']
const table = [
  'Controls Version   Control                                   IG 1   IG 2   IG 3',
  'v8                 4.1 Keep an invented process              \u25CF      \u25CF      \u25CF',
  'v8                 4.2 Name an invented owner                       \u25CF      \u25CF',
  'v7                 5.1 Write an invented rule                \u25CF      -      \u25CF',
].join('\n')

const marked = [
  { kind: 'title_original', text: 'Ensure the invented service keeps its records' },
  body('label', 'Profile Applicability:'),
  body('text', '\u2022 Level 1 - Invented server'),
  body('text', '\u2022 Level 2 - Invented workstation'),
  body('label', 'Description:'),
  body('text', 'The invented service writes one record for each request. A record names the time, the account and the outcome, and the service keeps it for the period that the owner sets.'),
  body('text', 'Run the next command only after the invented owner agrees.'),
  body('label', 'Audit:'),
  body('text', 'Run this and read the last line:'),
  body('literal', command),
  body('text', 'The output holds one long line:'),
  body('literal', long),
  body('label', 'Remediation:'),
  body('text', 'Set the invented policy:'),
  body('literal', split[0], { part: 1, parts: 3 }),
]
const later = {
  'text-2': { units: [body('literal', split[1], { part: 2, parts: 3 })], next: 'text-3' },
  'text-3': {
    units: [
      body('literal', split[2], { part: 3, parts: 3 }),
      body('label', 'CIS Controls:'),
      body('table', table),
      { kind: 'note', text: 'Invented note under the text.' },
      { kind: 'table', text: 'Name    Value\nalpha   1' },
    ],
  },
}
const plain = ['Description:', 'The invented service writes one record for each request, and the owner reads the records once a week.', '# invented --flag \\', '    --other', `Name    Value    ${'x'.repeat(300)}`].map(text => ({ kind: 'body', text }))

export function frameworkTextFixture(handle, version, next) {
  const citation = handle.split('#')[1]
  if (!version || !['Marked', 'Plain'].includes(citation)) return undefined
  if (next) return { handle, complete: !later[next].next, ...later[next] }
  const head = { kind: 'head', head: { handle, citation, kind: 'control', title: 'Synthetic title', access: version.access, text_withheld: !version.readable } }
  if (!version.readable) return { handle, complete: true, units: [head] }
  if (citation === 'Plain') return { handle, complete: true, units: [head, ...plain] }
  return { handle, complete: false, units: [head, ...marked], next: 'text-2' }
}
