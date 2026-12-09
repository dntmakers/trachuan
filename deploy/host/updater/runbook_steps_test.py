import ast
import re
import unittest
from pathlib import Path

from updater.closing_class_test import CLOSERS, ROLLED_BACK, TOKENS
from updater.deploy_ingress_closing import RECORD_UNREMOVABLE, RECORD_UNWRITABLE


RUNBOOKS = Path(__file__).parents[3] / 'docs/runbooks'
UPDATER = Path(__file__).parent
NO_STEP = ''
UNREMOVABLE = str(RECORD_UNREMOVABLE)
BARE_AFTER_A_CLOSE = CLOSERS - {str(RECORD_UNWRITABLE), UNREMOVABLE}
STEP_FORMS = {
    'holds': {'led', 'bare'},
    'activate': {'led', 'bare', 'stays', 'stays-suffix', 'reopened'},
    'recovery': {'led', 'bare', 'stays-suffix'},
    'secrets': {'led'},
    'ingress': {'led', 'stays', 'stays-suffix', 'reopen-failed'},
    'verify': {'led', 'skipped', 'dropin'},
    'finalize': {'bare'},
    'configuration': {'led'},
    'hold': {'hold-command'},
}
STEP_BARE = {
    'holds': BARE_AFTER_A_CLOSE | {UNREMOVABLE},
    'activate': BARE_AFTER_A_CLOSE,
    'recovery': BARE_AFTER_A_CLOSE,
    'finalize': frozenset((UNREMOVABLE,)),
}
SECTION_STEPS = {
    'deploy-holds.md': {'A deploy hold found at enablement': NO_STEP, 'Failures at step `holds`': 'holds',
                        'Failures at step `activate`': 'activate', 'Reopen failures at step `ingress`': 'ingress',
                        'A run that ends with an unclean close': 'ingress', 'An unsafe ingress runtime directory': 'ingress'},
    'bootstrap-start.md': {'A skipped bootstrap start': 'verify', 'A Caddy drop-in at a held bootstrap': 'verify'},
}
FILE_STEPS = {'hold-commands.md': 'hold'}
UNCLEAN = ('deploy-holds.md', 'A run that ends with an unclean close')
UNMAPPED = object()
LINK = re.compile(r'\[([^\]]*)\]\([^)]*\)')
SPAN = re.compile(r'`([^`\n]+)`')
STEP = re.compile(r'step `(\w+)`')
ALONE = re.compile(r"\bbare\b|closer's own|\b(?:it|message) (?:is|reads)\b|whole message")


def form(span, sentence=''):
    if span in TOKENS and span in CLOSERS and not ALONE.search(sentence):
        return None
    if span.startswith('ingress close failed: '):
        return 'led'
    if span.startswith('caddy start skipped: '):
        return 'skipped'
    if span.startswith('caddy drop-in '):
        return 'dropin'
    if span.startswith('deploy: hold '):
        return 'hold-command'
    if span.startswith('ingress reopen failed; '):
        return 'reopen-failed'
    if span.startswith('ingress stays closed: '):
        return 'stays'
    if '; ingress stays closed: ' in span:
        return 'stays-suffix'
    if span == ROLLED_BACK:
        return 'reopened'
    if span in CLOSERS or span == UNREMOVABLE:
        return 'bare'
    return None


def problem(span, steps, sentence=''):
    kind = form(span, sentence)
    if kind is None or kind == 'hold-command':
        return None
    if not steps:
        return 'a section with no step quotes a result message'
    for step in steps:
        if kind not in STEP_FORMS[step]:
            return 'step %s never writes a %s message' % (step, kind)
        if kind == 'bare' and span not in STEP_BARE[step]:
            return 'step %s never writes %r alone' % (step, span)
    return None


def sentences(paragraph):
    spans = []
    hidden = SPAN.sub(lambda match: spans.append(match.group(0)) or '\0%d\0' % (len(spans) - 1), paragraph)
    for part in re.split(r'(?<=\.)\s+(?=[A-Z\0\[(])', hidden):
        yield re.sub(r'\0(\d+)\0', lambda match: spans[int(match.group(1))], part)


def paragraphs(text):
    text = re.sub(r'```.*?```', '', text, flags=re.S)
    for chunk in re.split(r'\n\s*\n', text):
        for item in re.split(r'\n(?=- )', chunk):
            if item.strip() and not item.lstrip().startswith(('#', '|')):
                yield ' '.join(line.strip() for line in item.splitlines())


def sections(name, text):
    if name in FILE_STEPS:
        yield None, FILE_STEPS[name], text
        return
    headings = SECTION_STEPS[name]
    heading, current, body = None, NO_STEP, []
    for line in text.splitlines():
        found = re.match(r'(#+) (.*)', line)
        if found:
            yield heading, current, '\n'.join(body)
            body = []
            if len(found.group(1)) == 2:
                heading = found.group(2)
                current = headings.get(heading, UNMAPPED)
            continue
        body.append(line)
    yield heading, current, '\n'.join(body)


def unclean_step():
    tree = ast.parse((UPDATER / 'deploy_ready.py').read_text())
    function = next(node for node in ast.walk(tree) if isinstance(node, ast.FunctionDef) and node.name == 'unclean_exit')
    return next(call.args[1].value for call in ast.walk(function)
                if isinstance(call, ast.Call) and isinstance(call.func, ast.Attribute) and call.func.attr == 'write'
                and len(call.args) > 1 and isinstance(call.args[0], ast.Constant) and call.args[0].value == 'failed')


def problems(texts):
    found = []
    for name, text in sorted(texts.items()):
        for heading, default, body in sections(name, text):
            if default is UNMAPPED:
                found.append('%s: section %r has no step in SECTION_STEPS (use NO_STEP if it quotes no result)'
                             % (name, heading))
                continue
            if (name, heading) == UNCLEAN:
                claimed = re.findall(r'becomes `failed` at step `(\w+)`', ' '.join(body.split()))
                if set(claimed) != {unclean_step()} or default != unclean_step():
                    found.append('%s: the unclean close says step %s, the code writes step %s'
                                 % (name, claimed or default, unclean_step()))
            for paragraph in paragraphs(body):
                steps = [default] if default else []
                for sentence in sentences(paragraph):
                    plain = LINK.sub('', sentence)
                    named = [step for step in STEP.findall(plain) if step in STEP_FORMS]
                    steps = named or steps
                    for span in SPAN.findall(plain):
                        issue = problem(span, steps, plain)
                        if issue:
                            found.append('%s: %r: %s' % (name, span, issue))
    return found


def runbook_texts():
    return {name: (RUNBOOKS / name).read_text() for name in (*SECTION_STEPS, *FILE_STEPS)}


class RunbookStepFormsTest(unittest.TestCase):
    def test_every_quoted_message_is_a_form_its_step_writes(self):
        self.assertEqual(problems(runbook_texts()), [])

    def test_the_step_of_a_section_or_a_sentence_decides(self):
        for text, expected in (
                ('## Failures at step `holds`\n\nThe message is `reopen record unwritable`.\n', False),
                ('## Failures at step `holds`\n\nThe message is `deploy hold unavailable` when no words remain.\n', True),
                ('## Failures at step `activate`\n\nAt step `secrets` it is `reopen record unwritable`.\n', False),
                ('## Failures at step `activate`\n\nIn the activation or at step `recovery`. It ends with '
                 '`ingress stays closed: <reason>`.\n', False),
                ('## Failures at step `activate`\n\nIt ends with `ingress stays closed: <reason>`.\n', True),
                ('## Failures at step `holds`\n\nIt reads `caddy start skipped: deploy hold; next: trachuan-deploy run`.\n',
                 False),
                ('## An unsafe ingress runtime directory\n\nIt reads `edge stop failed`.\n', False),
                ('## Failures at step `holds`\n\nThe outcome ends `reopen record unwritable` here.\n', True),
                ('## Failures at step `holds`\n\nThe bare text `reopen record unwritable` can appear.\n', False),
                ('## Failures at step `holds`\n\nSee [step `activate`](#x) for `ingress reopened by the rollback`.\n', False)):
            with self.subTest(text):
                self.assertEqual(problems({'deploy-holds.md': text}) == [], expected)

    def test_a_mutated_section_map_step_or_drop_in_fails(self):
        texts = runbook_texts()
        holds, start = texts['deploy-holds.md'], texts['bootstrap-start.md']
        cases = {
            'unmapped section': ('deploy-holds.md', holds + '\n## A new section\n\nIt reads `deploy hold unavailable`.\n'),
            'renamed section': ('deploy-holds.md', holds.replace('## A run that ends with an unclean close',
                                                                 '## A run that ends unclean')),
            'result message in a section with no step': (
                'deploy-holds.md', holds.replace('## Failures at step `holds`',
                                                 'The hold reads `ingress close failed: ingress hold failed`.\n\n'
                                                 '## Failures at step `holds`')),
            'unclean close at another step': ('deploy-holds.md', re.sub(r'becomes `failed` at step(\s+)`ingress`',
                                                                       r'becomes `failed` at step\1`verify`', holds)),
            'drop-in message at another step': ('bootstrap-start.md', start.replace(
                'A held bootstrap fails at step `verify` with', 'A held bootstrap fails at step `holds` with')),
        }
        for label, (name, text) in cases.items():
            with self.subTest(label):
                self.assertNotEqual(text, texts[name])
                self.assertNotEqual(problems(dict(texts, **{name: text})), [])

    def test_the_unclean_close_step_is_read_from_the_code(self):
        self.assertEqual(unclean_step(), 'ingress')

    def test_the_sentences_a_review_found_false_fail(self):
        stale = {
            'bare unwritable record at holds': (
                '## Failures at step `holds`\n\n### `reopen record unwritable`\n\nIt appears at step `holds`, at step '
                '`secrets` and at step `activate`. The bare text `reopen record unwritable` appears only when no close of '
                'this run can be worded.\n'),
            'bare unwritable record at activate': (
                '## Failures at step `activate`\n\nAn activation that cannot close ingress fails with the closer\'s own '
                'text: `deploy hold unavailable` or `reopen record unwritable`.\n'),
            'whole stays message at run start': (
                '## Failures at step `activate`\n\nA rollback that fails, in the activation or at the next run start '
                '(step `recovery`), ends `stopped`. A rollback whose reopen the gate refused ends `rolled_back` with '
                '`ingress stays closed: <reason>`.\n'),
        }
        for label, text in stale.items():
            with self.subTest(label):
                self.assertNotEqual(problems({'deploy-holds.md': text}), [])


if __name__ == '__main__':
    unittest.main()
