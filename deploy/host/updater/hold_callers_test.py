from functools import lru_cache
from pathlib import Path
import re
import unittest

from .hold_callers_registry import DEFINITIONS, EDGE_STOP_LINES, READ_ONLY_TEXT, REASON, REGISTRY, ROLES, TRACKED
from .hold_callers_scan import SCANNER, production_vocabulary, scan_sources, sources_under
from .hold_callers_text import STARTING, STOPPING


HOST = Path(__file__).resolve().parents[1]
TESTS = re.compile(r'(_test\.py|_test\.sh|-test\.sh)$')
EDGE_LINE = re.compile(r'\b(caddy|cloudflared)\b')
STOP_WORD = re.compile(r'\b(stop|kill|restart|disable|rm)\b')
GROUPS = ('hold', 'edge', 'tracked', 'state-removal')


@lru_cache(maxsize=None)
def scan_package():
    return frozenset(scan_sources(sources_under(HOST), TRACKED, production_vocabulary(HOST)))


def mentions(found):
    return {entry for entry in found if entry[2] in GROUPS}


def roles(value):
    return {value} if isinstance(value, str) else set(value)


def allowed(group):
    if group not in DEFINITIONS:
        return REASON
    return 'one or more of: ' + '; '.join('%s = %s' % item for item in sorted(DEFINITIONS[group].items()))


def missing_entry(found, file, function, group):
    key = (file, function, group)
    if group == 'state-removal':
        return "add %r: '<reason>' to REGISTRY, with %s, or remove the removal" % (key, REASON)
    if group == 'tracked':
        need = tuple(sorted(details(found, 'role:').get((file, function), ())))
        return 'add %r: %r to REGISTRY (the roles of the names it references; %s), or remove the reference' % (
            key, need[0] if len(need) == 1 else need, allowed(group))
    return 'add %r: <roles> to REGISTRY, %s; or remove the mention' % (key, allowed(group))


def details(found, prefix):
    seen = {}
    for file, function, kind in found:
        if kind.startswith(prefix):
            seen.setdefault((file, function), set()).add(kind[len(prefix):])
    return seen


def tracked_violations(found, registry):
    referenced = details(found, 'role:')
    return [(file, function, sorted(roles(value)), sorted(referenced.get((file, function), set())))
            for (file, function, group), value in sorted(registry.items())
            if group == 'tracked' and referenced.get((file, function), set()) != roles(value)]


def needed(verbs):
    return {'stop' for verb in verbs if verb in STOPPING} | {'start' for verb in verbs if verb in STARTING}


def edge_violations(found, registry):
    tokens = details(found, 'token:')
    problems = []
    for (file, function, group), value in sorted(registry.items()):
        if group != 'edge':
            continue
        declared, seen = roles(value), tokens.get((file, function), set())
        wrong = set()
        if 'stop' not in declared:
            wrong |= seen & STOPPING
            if 'restart' in seen and not declared & {'stop', 'start'}:
                wrong.add('restart')
        if 'start' not in declared:
            wrong |= seen & STARTING
        if wrong:
            problems.append((file, function, sorted(declared), sorted(wrong)))
    return problems


def read_violations(found, registry):
    removing = {(file, function) for file, function, kind in found if kind in ('remove', 'clear')}
    return sorted((file, function) for (file, function, group), role in registry.items()
                  if group == 'hold' and roles(role) == {'read'} and (file, function) in removing)


def unscanned_files():
    scanned = set(sources_under(HOST))
    for path in sorted(HOST.rglob('*')):
        name = str(path.relative_to(HOST))
        if (path.is_file() and '__pycache__' not in path.parts and name not in scanned and not TESTS.search(name)
                and path.name not in SCANNER):
            yield name, path.read_text(errors='replace').splitlines()


class HoldCallersTest(unittest.TestCase):
    def test_every_mention_is_in_the_registry(self):
        everything = scan_package()
        found = mentions(everything)
        problems = ['function %s in file %s now mentions %s; %s' % (function, file, group, missing_entry(
            everything, file, function, group)) for file, function, group in sorted(found - set(REGISTRY))]
        problems += ['function %s in file %s no longer mentions %s; remove %r from REGISTRY'
                     % (function, file, group, (file, function, group))
                     for file, function, group in sorted(set(REGISTRY) - found)]
        if problems:
            self.fail('\n'.join(problems))

    def test_every_role_has_a_one_line_definition(self):
        for group, definitions in DEFINITIONS.items():
            for role, definition in definitions.items():
                self.assertTrue(definition.strip() and '\n' not in definition, (group, role))
        self.assertIn('read = reads or tests a hold', missing_entry(set(), 'a.py', 'go', 'hold'))
        self.assertIn('stop = stops, kills', missing_entry(set(), 'a.py', 'go', 'edge'))
        self.assertIn(REASON, missing_entry(set(), 'a.py', 'go', 'state-removal'))

    def test_every_registry_entry_has_a_valid_role(self):
        problems = []
        for (file, function, group), role in sorted(REGISTRY.items()):
            if group == 'state-removal':
                valid = isinstance(role, str) and role.strip() != '' and '\n' not in role
            else:
                valid = bool(roles(role)) and roles(role) <= ROLES.get(group, set())
            if not valid:
                problems.append('entry %r has role %r; use %s' % ((file, function, group), role, allowed(group)))
        if problems:
            self.fail('\n'.join(problems))

    def test_hold_readers_never_remove_or_rewrite_a_hold(self):
        problems = ['function %s in file %s is declared read for holds but removes or rewrites a hold; declare its role '
                    'or remove the call' % (function, file) for file, function in read_violations(scan_package(), REGISTRY)]
        if problems:
            self.fail('\n'.join(problems))

    def test_tracked_roles_cover_the_names_each_function_references(self):
        problems = ['entry %r declares %s but references names of %s; set its roles to exactly those'
                    % ((file, function, 'tracked'), declared, referenced)
                    for file, function, declared, referenced in tracked_violations(scan_package(), REGISTRY)]
        if problems:
            self.fail('\n'.join(problems))

    def test_edge_roles_cover_the_verbs_in_each_function(self):
        problems = ['entry %r declares %s but contains %s; declare %r, or remove the verb (%s)' % (
            (file, function, 'edge'), declared, wrong, tuple(sorted({*declared, *needed(wrong)})), allowed('edge'))
            for file, function, declared, wrong in edge_violations(scan_package(), REGISTRY)]
        if problems:
            self.fail('\n'.join(problems))

    def test_the_scan_covers_every_python_file_under_the_host_directory(self):
        scanned = set(sources_under(HOST))
        every = {str(path.relative_to(HOST)) for path in HOST.rglob('*.py') if '__pycache__' not in path.parts}
        self.assertEqual(every - scanned, {name for name in every if TESTS.search(name) or Path(name).name in SCANNER})
        self.assertIn('ingress-hold.py', scanned)
        self.assertIn('updater/deploy_ready.py', scanned)

    def test_no_unscanned_file_names_the_deploy_hold_outside_its_read_only_uses(self):
        found = {(name, line.strip()) for name, lines in unscanned_files() for line in lines if 'deploy-hold' in line}
        problems = ['file %s line %r names the deploy hold; add it to READ_ONLY_TEXT or remove it' % entry
                    for entry in sorted(found - READ_ONLY_TEXT)]
        if problems:
            self.fail('\n'.join(problems))

    def test_no_unscanned_file_stops_an_edge_outside_the_listed_lines(self):
        found = {(name, line.strip()) for name, lines in unscanned_files() for line in lines
                 if EDGE_LINE.search(line) and STOP_WORD.search(line)}
        problems = ['file %s line %r stops or removes an edge unit; add it to EDGE_STOP_LINES or remove it' % entry
                    for entry in sorted(found - EDGE_STOP_LINES)]
        problems += ['file %s no longer has line %r; remove it from EDGE_STOP_LINES' % entry
                     for entry in sorted(EDGE_STOP_LINES - found)]
        if problems:
            self.fail('\n'.join(problems))


if __name__ == '__main__':
    unittest.main()
