from pathlib import Path
import re
import unittest


HOST = Path(__file__).resolve().parent
ACQUIRE = "acquire_deploy_lock || fail 'cannot acquire deploy lock'"
CLOSE = '{deploy_lock_fd}<&-'
FUNCTION = re.compile(r'([a-z_]+)\(\) \{')
INLINE = re.compile(r'([a-z_]+)\(\) \{ (.*) \}')
ASSIGNMENT = re.compile(r'[A-Za-z_][A-Za-z0-9_]*\+?=')
REDIRECTION = re.compile(r'(?:\{[a-z_]+\}|\d+)?[<>]&(?:-|\d+|\x00)?|&>>?')
VARIABLE = re.compile(r'\$(?:[A-Za-z_][A-Za-z0-9_]*|[0-9@*#?$!-])')
LITERAL = re.compile(r'[A-Za-z0-9_./-]')
DYNAMIC, STATIC, ESCAPE = '\x00', '\x01', '\x02'
COMMAND_START = re.compile(r'(?:^|&&|\|\||[;|])\s*(?:(?:!|if|while|until|then|do|else|elif)\s+)*$')
TRAP = re.compile(r"trap '([^']*)'(?: [A-Z]+)+")
PREFIXES = {'if', 'while', 'until', 'then', 'do', 'else', 'elif', '!'}
ENDINGS = {'fi', 'done'}
DECLARATIONS = {'local', 'declare', 'export', 'readonly'}
UNMODELED = {'eval': 'eval', 'source': 'source', '.': 'source', 'function': 'function keyword', 'coproc': 'coproc',
             '{': 'brace group', '}': 'brace group', **{word: word for word in ('time', 'trap', 'command', 'builtin', 'xargs',
                                                                                'exec')}}


def unmodeled(construct, line):
    raise ValueError('unmodeled shell construct (%s): %s' % (construct, line))


def skip_to(text, line, index, closing, construct, missing=None):
    end = text.find(closing, index)
    if end < 0:
        unmodeled(missing or construct, line)
    if '$(' in text[index:end] or '`' in text[index:end]:
        unmodeled('command substitution in ' + construct, line)
    return end + len(closing)


def literal(text):
    return ''.join(char if LITERAL.fullmatch(char) else STATIC for char in text)


def expansion(text, line, index, substitutions):
    if text.startswith('$((', index):
        return skip_to(text, line, index, '))', 'arithmetic')
    if text.startswith('$(', index):
        body, inner, index = strip(text, line, index + 2, True)
        substitutions.extend([body, *inner])
        return index
    if text.startswith('${', index):
        return skip_to(text, line, index, '}', 'parameter expansion')
    match = VARIABLE.match(text, index)
    return match.end() if match else None


def strip(text, line, index=0, inner=False):
    code, substitutions = [], []
    while index < len(text):
        char = text[index]
        after = expansion(text, line, index, substitutions)
        if after is not None:
            code.append(DYNAMIC)
            index = after
        elif char == '`':
            unmodeled('backticks', line)
        elif char == '\\':
            code.append(ESCAPE)
            index += 2
        elif char == "'":
            end = skip_to(text, line, index + 1, "'", 'single quote', 'multi-line quote')
            code.append(literal(text[index + 1:end - 1]))
            index = end
        elif char == '"':
            index = quoted(text, line, index + 1, substitutions, code)
        elif char == ')' and inner:
            return ''.join(code), substitutions, index + 1
        elif char == '#' and not inner and (index == 0 or text[index - 1] in ' \t;&|'):
            break
        else:
            code.append(char)
            index += 1
    if inner:
        unmodeled('unclosed command substitution', line)
    return ''.join(code), substitutions, index


def quoted(text, line, index, substitutions, code):
    while index < len(text):
        after = expansion(text, line, index, substitutions)
        if after is not None:
            code.append(DYNAMIC)
            index = after
        elif text[index] == '`':
            unmodeled('backticks', line)
        elif text[index] == '\\':
            code.append(ESCAPE)
            index += 2
        elif text[index] == '"':
            return index + 1
        else:
            code.append(literal(text[index]))
            index += 1
    unmodeled('multi-line quote', line)


def erase_tests(code, line):
    done = ''
    while True:
        match = re.search(r'\[\[|\(\(', code)
        if not match:
            return done + code
        if not COMMAND_START.search(done + code[:match.start()]):
            unmodeled('test outside command position', line)
        end = code.find(']]' if match.group() == '[[' else '))', match.end())
        if end < 0:
            unmodeled('unclosed test', line)
        done += code[:match.start()] + ' test '
        code = code[end + 2:]


def calls(code, line):
    if '<<' in code:
        unmodeled('here-document', line)
    code = erase_tests(code, line)
    code = re.sub(r'(' + ASSIGNMENT.pattern + r')\([^()]*\)', r'\1' + STATIC, code)
    code = REDIRECTION.sub(' ', code)
    if re.search(r'(?:^|[\s;&|])(?:case|esac)(?:\s|;|$)', code):
        unmodeled('case', line)
    if ';;' in code or re.match(r'\s*[^\s()]+\)', code):
        unmodeled('case arm', line)
    if '(' in code or ')' in code:
        unmodeled('subshell', line)
    if '&' in code.replace('&&', ''):
        unmodeled('background', line)
    names = []
    for part in re.split(r'&&|\|\||[;|]', code):
        words = part.split()
        while words and words[0] in PREFIXES:
            words.pop(0)
        if not words or words[0] in ENDINGS or words[0] == 'for' or words[0] in DECLARATIONS:
            continue
        if words[0] in UNMODELED:
            unmodeled(UNMODELED[words[0]], line)
        assigned = bool(ASSIGNMENT.match(words[0]))
        while words and ASSIGNMENT.match(words[0]):
            words.pop(0)
        if assigned and words:
            unmodeled('env-prefix call', line)
        if words and ESCAPE in words[0]:
            unmodeled('escaped command word', line)
        if words and (DYNAMIC in words[0] or '$' in words[0]) and '/' not in words[0]:
            unmodeled('dynamic command word', line)
        if words:
            names.append(words[0])
    return names


class Script:
    def __init__(self, text, close=CLOSE):
        self.close = close
        self.lines, stack, self.closed, self.functions, self.inline = text.splitlines(), [], [], {}, {}
        for index, line in enumerate(self.lines):
            body, indent = line.strip(), len(line) - len(line.lstrip(' '))
            match, inline = FUNCTION.fullmatch(body), INLINE.fullmatch(body)
            if inline:
                self.inline[inline.group(1)] = (index, inline.group(2))
            elif body == '{' or match:
                stack.append((index, indent, match.group(1) if match else None))
            elif body.startswith('}'):
                if not stack or stack[-1][1] != indent:
                    unmodeled('unmatched brace', line)
                start, _, name = stack.pop()
                if name:
                    self.functions[name] = (start, index)
                elif body == '} ' + close:
                    self.closed.append((start, index))
        if stack:
            raise ValueError('unbalanced shell blocks')

    def statements(self, start, end, calling):
        skipped = [(first, last) for first, last in self.closed + list(self.functions.values()) if first >= start]
        skipped += [(index, index) for index, _ in self.inline.values()]
        found = []
        for index in range(start, end):
            body = self.lines[index].strip()
            if body not in ('', '{', '}') and not any(first <= index <= last for first, last in skipped):
                found.extend(self.statement(body, calling))
        return found

    def traps(self):
        found = []
        for line in self.lines:
            body = line.strip()
            if body.split()[:1] == ['trap']:
                match = TRAP.fullmatch(body)
                if not match:
                    unmodeled('trap', body)
                found.extend(self.statement(match.group(1), frozenset()))
        return found

    def statement(self, body, calling):
        if TRAP.fullmatch(body):
            return []
        if body.rstrip().endswith('\\'):
            unmodeled('line continuation', body)
        code, substitutions, _ = strip(body, body)
        code = code.rstrip()
        if code.endswith(' ' + self.close):
            if re.search(r'&&|\|\||[;|]', code[:-len(self.close)]):
                unmodeled('list with an inline close', body)
            if substitutions:
                unmodeled('substitution in a closed command', body)
            return []
        names = calls(code, body)
        for substitution in substitutions:
            names.extend(calls(substitution, body))
        found = [body] if names else []
        for name in dict.fromkeys(names):
            if name in calling:
                continue
            if name in self.functions:
                first, last = self.functions[name]
                found.extend(self.statements(first + 1, last, calling | {name}))
            elif name in self.inline:
                found.extend(self.statement(self.inline[name][1], calling | {name}))
        return found


def commands_with_the_lock(text):
    script = Script(text + '\n' + (HOST / 'install-steps.sh').read_text())
    start = [line.strip() for line in script.lines].index(ACQUIRE) + 1
    return script.statements(start, len(text.splitlines()), frozenset()) + script.traps()


def updater_commands_with_the_lock():
    script = Script((HOST / 'updater/install-updater.sh').read_text(), '{lock_fd}<&-')
    start = next(index for index, line in enumerate(script.lines) if line.startswith('[[ $lock_fd =~ ')) + 1
    return script.statements(start, len(script.lines), frozenset()) + script.traps()


class LockScanTest(unittest.TestCase):
    def test_installers_close_the_deploy_lock_for_every_command_that_does_not_take_it(self):
        self.assertEqual(commands_with_the_lock((HOST / 'install.sh').read_text()), [
            'python3 -I "$bundle/updater/publish.py" support-check',
            'bash "$bundle/updater/install-updater.sh" "$bundle/updater" /usr/local/libexec/trachuan',
            'install_admin_runtime',
            '/usr/local/libexec/trachuan/trachuan-deploy hold reconcile'])
        self.assertEqual(commands_with_the_lock((HOST / 'install-closed.sh').read_text()), [])

    def test_the_lock_scan_follows_helpers_called_outside_a_closed_block(self):
        script = ACQUIRE + '\nleaky() {\n local name\n leak one\n {\n  closed\n } ' + CLOSE + '\n}\nleaky\nrender_host_units\n'
        self.assertEqual(commands_with_the_lock(script), [
            'leaky', 'leak one', 'render_host_units',
            'as_user bash /srv/trachuan/host/render-units.sh /srv/trachuan/host/images.env '
            '/home/trachuan/.config/containers/systemd /home/trachuan/.config/systemd/user'])

    def test_the_lock_scan_follows_helpers_in_every_command_position(self):
        helper = ACQUIRE + '\nleaky() {\n leak one\n}\n'
        for form in ('value=$(leaky)', 'value="$(leaky)"', 'if leaky; then :; fi', 'while leaky; do break; done',
                     'until leaky; do :; done', '! leaky', 'if ! leaky; then :; fi', 'true || leaky', 'true && leaky',
                     'true; leaky', 'true | leaky', '[[ -n $(leaky) ]]'):
            with self.subTest(form=form):
                self.assertEqual(commands_with_the_lock(helper + form + '\n'), [form, 'leak one'])
        self.assertEqual(commands_with_the_lock(helper + 'echo leaky\n'), ['echo leaky'])

    def test_unmodeled_constructs_with_the_lock_fail_closed(self):
        helper = ACQUIRE + '\nleaky() {\n leak one\n}\n'
        for form, construct in (('`leaky`', 'backticks'), ('value=`leaky`', 'backticks'), ('( leaky )', 'subshell'),
                                ('true & leaky', 'background'), ('x=1 leaky', 'env-prefix call'),
                                ('case $x in a) leaky ;; esac', 'case'), ('a) leaky ;;', 'case arm'),
                                ('{ leaky; }', 'brace group'), ("printf 'one\ntwo'", 'multi-line quote'),
                                ('echo "$(leaky)" ' + CLOSE, 'substitution in a closed command')):
            with self.subTest(form=form), self.assertRaisesRegex(ValueError, construct):
                commands_with_the_lock(helper + form + '\n')

    def test_declarations_follow_their_command_substitutions(self):
        helper = ACQUIRE + '\nleaky() {\n leak one\n}\n'
        for form in ('local v=$(leaky)', 'declare v=$(leaky)', 'export v=$(leaky)', 'local v="$(leaky)"', 'readonly v=$(leaky)'):
            with self.subTest(form=form):
                self.assertEqual(commands_with_the_lock(helper + form + '\n'), [form, 'leak one'])
        self.assertEqual(commands_with_the_lock(helper + 'local v w\n'), [])

    def test_one_line_helpers_are_followed(self):
        script = 'quick() { leak two; }\n' + ACQUIRE + '\ntrue || quick\n'
        self.assertEqual(commands_with_the_lock(script), ['true || quick', 'leak two;'])

    def test_hidden_or_dynamic_commands_fail_closed(self):
        helper = ACQUIRE + '\nleaky() {\n leak one\n}\n'
        forms = [('value=${x:-$(leaky)}', 'parameter expansion'), ('value="${x:-`leaky`}"', 'parameter expansion'),
                 *((word + ' leaky', word) for word in ('time', 'trap', 'command', 'builtin', 'xargs', 'exec')),
                 ('"$fn"', 'dynamic command word'), ('"$@"', 'dynamic command word'), ('$fn arg', 'dynamic command word'),
                 ('${fn}', 'dynamic command word'), ('true && "$fn"', 'dynamic command word'),
                 ('value=$(( $(leaky) + 1 ))', 'arithmetic'), ('value=$(( `leaky` + 1 ))', 'arithmetic'),
                 ('value="$(( $(leaky) ))"', 'arithmetic'), ("bash -c '$(leaky)'", 'single quote'),
                 ("bash -c 'x `leaky`'", 'single quote'), ('true \\\n leaky', 'line continuation'),
                 ('l\\eaky', 'escaped command word'), ('\\leaky', 'escaped command word'),
                 ('true && "\\leaky"', 'escaped command word'), ('echo [[ ; leaky ; ]]', 'test outside command position'),
                 ('echo (( ; leaky ; ))', 'test outside command position'), ('leaky <<EOF', 'here-document'),
                 ('leaky <<<x', 'here-document'), ('echo ! [[ ; leaky ; ]]', 'test outside command position'),
                 ('echo if [[ ; leaky ; ]]', 'test outside command position'),
                 ('echo then (( ; leaky ; ))', 'test outside command position'),
                 ('echo x!; ! echo ! [[ ; leaky ; ]]', 'test outside command position'),
                 ('echo do [[ ; leaky ; ]]', 'test outside command position'),
                 ('true | echo ! [[ ; leaky ; ]]', 'test outside command position'),
                 ('true | echo [[ ; leaky ; ]]', 'test outside command position')]
        for form, construct in forms:
            with self.subTest(form=form), self.assertRaisesRegex(ValueError, construct):
                commands_with_the_lock(helper + form + '\n')
        self.assertEqual(commands_with_the_lock(helper + '"$dir/tool" run\n'), ['"$dir/tool" run'])
        self.assertEqual(commands_with_the_lock(helper + "'leaky'\n"), ["'leaky'", 'leak one'])
        for form in ('[[ -n $x ]] && leaky', '! [[ -n $x ]] || leaky', 'if [[ $x == "a;b" ]]; then leaky; fi',
                     'while (( i < 2 )); do leaky; done', 'echo a\\ b; leaky', 'if ! [[ -n $x ]]; then leaky; fi',
                     'true;[[ -n $x ]] && leaky', 'while ! (( i > 2 )); do leaky; done'):
            with self.subTest(form=form):
                self.assertEqual(commands_with_the_lock(helper + form + '\n'), [form, 'leak one'])

    def test_the_updater_installer_closes_the_lock_for_every_command_that_does_not_take_it(self):
        self.assertEqual(updater_commands_with_the_lock(), [
            'unlocked check_inputs "$@"', 'python3 -I "$source_dir/publish.py" ingress-withdraw', 'unlocked publish_updater',
            '"$target/trachuan-deploy" ingress-support --policy "$bundle/deploy-policy.json"',
            '"$target/trachuan-deploy" elect-ingress --installer',
            'unlocked retire_updaters', 'finish', 'unlocked cleanup', 'exit "$status"'])
        for name in ('install-steps.sh',):
            Script((HOST / name).read_text())

    def test_every_trap_handler_runs_with_the_lock(self):
        helper = ACQUIRE + '\nleaky() {\n leak one\n}\n'
        self.assertEqual(commands_with_the_lock(helper + "trap 'leaky' EXIT\n"), ['leaky', 'leak one'])
        self.assertEqual(commands_with_the_lock(helper + "never() {\n trap 'true && leaky' EXIT INT\n}\n"),
                         ['true && leaky', 'leak one'])
        self.assertEqual(commands_with_the_lock(helper + "trap 'leaky " + CLOSE + "' EXIT\n"), [])
        for form in ('trap leaky EXIT', 'trap "leaky" EXIT', "trap 'leaky'", "x() {\n trap -- 'leaky' EXIT\n}"):
            with self.subTest(form=form), self.assertRaisesRegex(ValueError, 'trap'):
                commands_with_the_lock(helper + form + '\n')

    def test_a_trap_set_inside_a_closed_wrapper_call_still_runs_with_the_lock(self):
        wrapper = 'unlocked() {\n "$@" ' + CLOSE + '\n}\nleaky() {\n leak one\n}\nsetup() {\n trap \'leaky\' EXIT\n}\n'
        self.assertEqual(commands_with_the_lock(ACQUIRE + '\n' + wrapper + 'unlocked setup\n'),
                         ['unlocked setup', 'leaky', 'leak one'])
        script = Script('[[ $lock_fd =~ x ]]\n' + wrapper.replace(CLOSE, '{lock_fd}<&-') + 'unlocked setup\n', '{lock_fd}<&-')
        self.assertEqual(script.statements(1, len(script.lines), frozenset()) + script.traps(),
                         ['unlocked setup', 'leaky', 'leak one'])

    def test_an_inline_close_covers_only_the_last_command(self):
        helper = ACQUIRE + '\nleaky() {\n leak one\n}\n'
        for form in ('true && leaky ', 'true || leaky ', 'true; leaky ', 'true | leaky ', 'leaky && true '):
            with self.subTest(form=form), self.assertRaisesRegex(ValueError, 'list with an inline close'):
                commands_with_the_lock(helper + form + CLOSE + '\n')
        self.assertEqual(commands_with_the_lock(helper + 'leaky ' + CLOSE + ' # note\n'), [])
        self.assertEqual(commands_with_the_lock(helper + 'leaky # ' + CLOSE + '\n'), ['leaky # ' + CLOSE, 'leak one'])

    def test_unmatched_braces_and_unknown_function_headers_fail_closed(self):
        for script, construct in ((ACQUIRE + '\n leak\n}\n', 'unmatched brace'),
                                  (ACQUIRE + '\nstep2() {\n leak\n  }\n}\n', 'unmatched brace'),
                                  (ACQUIRE + '\nstep2(){\n leak\n}\nstep2\n', 'unmatched brace'),
                                  (ACQUIRE + '\nstep2() { leak; } # helper\nstep2\n', 'subshell')):
            with self.subTest(script=script), self.assertRaisesRegex(ValueError, construct):
                commands_with_the_lock(script)


if __name__ == '__main__':
    unittest.main()
