from pathlib import Path
import re
import unittest

from .deploy_ingress_exec_services import ALIASES, PRODUCTION_ALIASES, AliasPath, aliases


DOC = Path(__file__).resolve().parents[3] / 'docs/design/ingress-recovery-executor.md'
HEADER = ['Alias', 'Path', 'Owner, mode', 'Owning design']
CODE = re.compile(r'`([^`]+)`')
OWNER = re.compile(r'root:root `(0[0-7]{3})`')


def rows(section):
    found = []
    for line in section.splitlines():
        line = line.strip()
        if line.startswith('|') and line.endswith('|'):
            found.append([cell.strip() for cell in line[1:-1].split('|')])
    return found


def documented(text=None):
    text = DOC.read_text() if text is None else text
    section = text[text.index('## File effect aliases'):text.index('## Outcomes when live state disagrees')]
    table = rows(section)
    if len(table) < 2 or table[0] != HEADER or not all(set(cell) <= set('-: ') for cell in table[1]):
        raise AssertionError('alias table header changed')
    found = {}
    for cells in table[2:]:
        if len(cells) != len(HEADER):
            raise AssertionError('malformed alias row: %r' % cells)
        alias, path, owner = (CODE.fullmatch(cells[0]), CODE.fullmatch(cells[1]), OWNER.fullmatch(cells[2]))
        if not (alias and path and owner) or alias.group(1) in found:
            raise AssertionError('malformed alias row: %r' % cells)
        found[alias.group(1)] = (path.group(1), int(owner.group(1), 8))
    return found


class ProductionAliasTest(unittest.TestCase):
    def test_every_alias_resolves_to_the_documented_path_and_mode(self):
        table = documented()
        self.assertEqual(set(table), set(ALIASES))
        found = {name: ('/' + '/'.join(path.directory + (path.name,)), path.mode) for name, path in PRODUCTION_ALIASES.items()}
        self.assertEqual(found, table)
        self.assertEqual(aliases(PRODUCTION_ALIASES), PRODUCTION_ALIASES)

    def test_table_parse_ignores_padding_and_sees_a_missing_row(self):
        text = DOC.read_text()
        start, end = text.index('## File effect aliases'), text.index('## Outcomes when live state disagrees')
        lines = text[start:end].splitlines()
        compact = '\n'.join('|' + '|'.join(cell.strip() for cell in line.strip()[1:-1].split('|')) + '|'
                            if line.startswith('|') else line for line in lines)
        rebuilt = text[:start] + compact + '\n' + text[end:]
        self.assertEqual(documented(rebuilt), documented())
        dropped = text[:start] + '\n'.join(line for line in lines if '`state`' not in line) + '\n' + text[end:]
        self.assertEqual(set(documented(dropped)), set(ALIASES) - {'state'})

    def test_alias_table_must_be_complete_and_closed(self):
        partial = dict(PRODUCTION_ALIASES)
        partial.pop('state')
        with self.assertRaises(ValueError):
            aliases(partial)
        with self.assertRaises(ValueError):
            aliases(dict(PRODUCTION_ALIASES, state=AliasPath(('var',), 'state.json', 0o666, 1)))
