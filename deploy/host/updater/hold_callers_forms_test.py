import unittest

import ast

from . import deploy_host_caddy, deploy_ingress_holds
from .hold_callers_scan import production_vocabulary, scan_sources, vocabulary_of
from .hold_callers_test import GROUPS, HOST, TRACKED, edge_violations, read_violations, tracked_violations


VOCABULARY = production_vocabulary(HOST)


MENTIONS = {
    'canonical name': ("import os\ndef go(state):\n    os.unlink(CANONICAL['deploy'], dir_fd=state)\n", 'hold'),
    'legacy files': ("def go(state):\n    return LEGACY_FILES\n", 'hold'),
    'hold path': ("def go(paths):\n    return paths.hold.exists()\n", 'hold'),
    'percent hold name': ("def go(kind):\n    return '%s-hold' % kind\n", 'hold'),
    'format hold name': ("def go(kind):\n    return '{}-hold'.format(kind)\n", 'hold'),
    'built hold name': ("def go():\n    return 'deploy-' + 'hold'\n", 'hold'),
    'f-string hold name': ("def go():\n    kind = 'deploy'\n    return f'{kind}-hold'\n", 'hold'),
    'name assigned from a hold': ("def go(paths):\n    target = paths.hold\n    return target\n", 'hold'),
    'returned hold': ("def target(paths):\n    return paths.hold\ndef go(paths):\n    return target(paths)\n", 'hold'),
    'hold property': ("class Paths:\n    @property\n    def target(self):\n        return self.root / 'srv/trachuan/state/deploy-hold'\n"
                      "def go(paths):\n    return paths.target\n", 'hold'),
    'module-qualified hold name': ("from . import deploy_ingress_holds\ndef go():\n    return deploy_ingress_holds.CANONICAL\n",
                                   'hold'),
    'starred stop command': ("CADDY_STOP = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')\ndef go(host):\n"
                             "    host.user(*CADDY_STOP)\n", 'edge'),
    'stop command value': ("CADDY_STOP = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')\ndef go(runner):\n"
                           "    runner(CADDY_STOP)\n", 'edge'),
    'split command string': ("def go(runner):\n    runner('systemctl --user stop trachuan-caddy.service'.split())\n", 'edge'),
    'caddy image name': ("def go(images):\n    return images['caddy-image']\n", 'edge'),
    'caddy in a message': ("def go(result):\n    result.append('caddy start skipped: ingress closed')\n", 'edge'),
    'quadlet path': ("def go(files):\n    return 'quadlet/trachuan-cloudflared.container' in files\n", 'edge'),
    'command in a variable': ("def go(runner):\n    cmd = ['systemctl', '--user', 'stop', 'trachuan-caddy.service']\n    runner(cmd)\n",
                              'edge'),
    'built command': ("def go(runner, base):\n    unit = 'trachuan-caddy.service'\n    runner(base + ['stop', unit])\n", 'edge'),
    'command keyword': ("def go(runner):\n    runner(args=['systemctl', 'stop', 'caddy'])\n", 'edge'),
    'appended verb': ("def go(runner):\n    argv = ['systemctl', 'trachuan-caddy.service']\n    argv.append('stop')\n"
                      "    runner(argv)\n", 'edge'),
    'restart': ("def go(host):\n    host.user('systemctl', '--user', 'restart', 'trachuan-caddy.service')\n", 'edge'),
    'kill': ("def go(host):\n    host.user('systemctl', '--user', 'kill', 'trachuan-cloudflared.service')\n", 'edge'),
    'disable now': ("def go(host):\n    host.user('systemctl', '--user', 'disable', '--now', 'trachuan-caddy.service')\n", 'edge'),
    'podman kill': ("def go(host):\n    host.user('podman', 'kill', 'trachuan-caddy')\n", 'edge'),
    'podman rm': ("def go(host):\n    host.user('podman', 'rm', '-f', 'trachuan-cloudflared')\n", 'edge'),
    'unit constant': ("UNITS = ('trachuan-cloudflared.service',)\ndef go(host):\n    host.user('systemctl', 'kill', *UNITS)\n",
                      'edge'),
    'edge unit table': ("def go(name):\n    return EDGE_UNITS[name]\n", 'edge'),
    'host hold call': ("def go(host):\n    host.hold()\n", 'tracked'),
    'host hold reference': ("def go(host):\n    return host.hold\n", 'tracked'),
    'closer by name': ("def go(host):\n    return getattr(host, 'hold')\n", 'tracked'),
    'closers': ("def go(host):\n    hold, stop = closers(host)\n", 'tracked'),
    'run closers': ("def go(actions):\n    run_closers(actions)\n", 'tracked'),
    'close edges': ("def go(host):\n    close_edges(host).failure()\n", 'tracked'),
    'record first': ("def go(host):\n    record_first(host)\n", 'tracked'),
    'ensure edges closed': ("def go(host):\n    ensure_edges_closed(host, ('caddy',))\n", 'tracked'),
    'edge stop by name': ("def go(steps):\n    steps.append('stop_edges')\n", 'tracked'),
    'bootstrap election start': ("from .deploy_ingress_bootstrap import BootstrapIngress\n"
                                 "def go(paths, host, result, candidate):\n    ingress = BootstrapIngress(paths)\n"
                                 "    ingress.start(host, result, candidate)\n", 'tracked'),
    'bootstrap start on self': ("class BootstrapIngress:\n    def again(self, host, result, candidate):\n"
                                "        self.start(host, result, candidate)\n", 'tracked', 'BootstrapIngress.again'),
    'bootstrap start through an attribute': ("from .deploy_ingress_bootstrap import BootstrapIngress\nclass Run:\n    def go(self, host, result, candidate):\n"
                                             "        self.ingress.start(host, result, candidate)\n", 'tracked', 'Run.go'),
    'bootstrap start on a parameter': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(ingress, host, result, candidate):\n"
                                       "    ingress.start(host, result, candidate)\n", 'tracked'),
    'bootstrap start on a call result': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(make, paths, host, result, candidate):\n"
                                         "    make(paths).start(host, result, candidate)\n", 'tracked'),
    'bootstrap start after unpacking': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(paths, host, result, candidate):\n"
                                        "    ingress, other = BootstrapIngress(paths), None\n"
                                        "    ingress.start(host, result, candidate)\n", 'tracked'),
    'bootstrap start in a with block': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(opened, host, result, candidate):\n    with opened() as ingress:\n"
                                        "        ingress.start(host, result, candidate)\n", 'tracked'),
    'bootstrap start by getattr': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(ingress, host, result, candidate):\n"
                                   "    getattr(ingress, 'start')(host, result, candidate)\n", 'tracked'),
    'bootstrap start as a bound alias': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(ingress, host, result, candidate):\n    begin = ingress.start\n"
                                         "    begin(host, result, candidate)\n", 'tracked'),
    'bootstrap start after a conditional': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(paths, other, host, result, candidate):\n"
                                            "    ingress = BootstrapIngress(paths) if paths else other\n"
                                            "    ingress.start(host, result, candidate)\n", 'tracked'),
    'joined hold name': ("def go():\n    return '-'.join(('deploy', 'hold'))\n", 'hold'),
    'formatted hold name': ("def go():\n    return '{}{}'.format('deploy-', 'hold')\n", 'hold'),
    'joined constant parts': ("def go():\n    parts = ('deploy', 'hold')\n    return '-'.join(parts)\n", 'hold'),
    'unlisted caddy volume': ("def go():\n    return 'quadlet/trachuan-caddy-cache.volume'\n", 'edge'),
    'bootstrap start on a constructed receiver': ("from .deploy_ingress_bootstrap import BootstrapIngress\ndef go(paths, host, result, candidate):\n"
                                                  "    BootstrapIngress(paths).start(host, result, candidate)\n", 'tracked'),
    'systemd bus path': ("def go(bus):\n    return bus.get('/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice')\n",
                         'edge'),
    'start caddy': ("def go(host, result):\n    start_caddy(host, result)\n", 'tracked'),
    'start connector': ("def go(host):\n    host.start_connector()\n", 'tracked'),
    'open ingress': ("def go(host, pending):\n    open_ingress(host, pending)\n", 'tracked'),
    'election start': ("def go(paths, host, result):\n    start_election(paths, host, result, reconciled=True, closed=False)\n",
                       'tracked'),
    'aliased closer import': ("from .deploy_ingress_edges import close_edges as ce\ndef go(host):\n    ce(host)\n", 'tracked'),
    'aliased stop import': ("from .deploy_ingress_edges import ensure_edges_closed as stop\ndef go(host):\n    stop(host)\n",
                            'tracked'),
    'state path removal': ("import os\ndef go(paths, name):\n    os.remove(paths.holds_state / name)\n", 'state-removal'),
    'hold directory removal': ("import os\ndef go(paths, name):\n    os.remove(paths.hold.parent / name)\n", 'state-removal'),
    'state path unlink method': ("def go(paths, name):\n    (paths.holds_state / name).unlink()\n", 'state-removal'),
    'state listing': ("import os\ndef go(root_fd):\n    state = open_directory(root_fd, STATE)\n"
                      "    for name in os.listdir(state):\n        os.unlink(name, dir_fd=state)\n", 'state-removal'),
    'state tree': ("import shutil\ndef go(paths, kind):\n    shutil.rmtree(paths.holds_state / kind)\n", 'state-removal'),
    'state write by a conditional flag': (
        "import os\ndef go(paths, name):\n    flags = os.O_RDONLY if name else os.O_WRONLY | os.O_TRUNC\n"
        "    return os.open(paths.holds_state / name, flags)\n", 'state-removal'),
    'state copy': ("import shutil\ndef go(paths, source, name):\n    shutil.copyfile(source, paths.holds_state / name)\n",
                   'state-removal'),
    'nested function': ("def outer(paths):\n    def inner():\n        return paths.hold\n    return inner\n", 'hold',
                        'outer.inner'),
    'method': ("class A:\n    def go(self, paths):\n        return paths.hold\n", 'hold', 'A.go'),
}
REMOVALS = {
    'class constant hold': "import os\nclass C:\n    HOLD = 'deploy-hold'\ndef go():\n    os.remove(C.HOLD)\n",
    'parameter default hold': "import os\ndef go(name='deploy-hold'):\n    os.remove(name)\n",
    'keyword-only default hold': "import os\ndef go(*, name='deploy-hold'):\n    os.remove(name)\n",
    'private hold clear by method': "def go(holds, marker, finish):\n    holds.clear_private(marker, finish)\n",
    'hold reconcile by method': "def go(host):\n    host.reconcile_holds()\n",
    'formatted hold name': "import os\ndef go(directory, kind):\n    os.remove(directory / ('%s-hold' % kind))\n",
    'f-string hold name': "def go(directory, kind):\n    (directory / f'{kind}-hold').unlink()\n",
    'concatenated private hold': "import os\ndef go(directory, scope):\n    os.unlink(directory / (scope + '-secret-hold'))\n",
    'formatted hold name from a helper': ("import os\ndef name(kind):\n    return '%s-hold' % kind\n"
                                          "def go(directory, kind):\n    os.remove(directory / name(kind))\n"),
    'path keyword': "import os\ndef go(paths):\n    os.remove(path=paths.hold)\n",
    'dir_fd keyword': "import os\ndef go(paths):\n    os.unlink('x', dir_fd=paths.hold)\n",
    'imported alias': "from os import remove as r\ndef go(paths):\n    r(paths.hold)\n",
    'assigned alias': "import os\nrm = os.remove\ndef go(paths):\n    rm(paths.hold)\n",
    'bound method alias': "def go(paths):\n    u = paths.hold.unlink\n    u()\n",
    'bound clear alias': "def go(holds, lock):\n    c = holds.clear\n    c('deploy', lock)\n",
    'tuple unpacking': "import os\ndef go(state):\n    name, other = CANONICAL['deploy'], 1\n    os.unlink(name, dir_fd=state)\n",
    'helper parameter': ("import os\ndef drop(directory, name):\n    os.unlink(name, dir_fd=directory)\ndef go(state):\n"
                         "    drop(state, 'deploy-hold')\n"),
    'removing function as a value': "import functools, os\ndef go(paths):\n    functools.partial(os.remove, paths.hold)()\n",
    'returned hold removed': "import os\ndef target(paths):\n    return paths.hold\ndef go(paths):\n    os.remove(target(paths))\n",
    'write_bytes': "def go(paths):\n    paths.hold.write_bytes(b'')\n",
    'open for writing': "def go(paths):\n    open(paths.hold, 'w').close()\n",
    'io open for writing': "import io\ndef go(paths):\n    io.open(paths.hold, 'w').close()\n",
    'codecs open for writing': "import codecs\ndef go(paths):\n    codecs.open(paths.hold, 'w').close()\n",
    'os.open truncating': "import os\ndef go(paths):\n    os.open(paths.hold, os.O_WRONLY | os.O_TRUNC)\n",
    'copy over the hold': "import shutil\ndef go(paths, source):\n    shutil.copyfile(source, paths.hold)\n",
    'chmod': "def go(paths):\n    paths.hold.chmod(0)\n",
    'touch': "def go(paths):\n    paths.hold.touch()\n",
}
BENIGN = {
    'joined other name': "def go():\n    return '-'.join(('deploy', 'notes'))\n",
    'caddy volumes from the quadlet files': ("def go(host):\n    host.user('podman', 'volume', 'inspect', 'trachuan-caddy-data')\n"
                                             "    return ('quadlet/trachuan-caddy-config.volume', 'trachuan-caddy-data-volume.service',\n"
                                             "            'trachuan-caddy-config-volume')\n"),
    'other class start on a constructed receiver': ("from .deploy_ingress_bootstrap import BootstrapIngress\nclass Corpus:\n    def start(self, mode):\n        return mode\n"
                                                    "def go(mode):\n    Corpus().start(mode)\n"),
    'other class start': ("from .deploy_ingress_bootstrap import BootstrapIngress\nclass Corpus:\n    def start(self, mode):\n        return mode\n"
                          "def go(mode):\n    corpus = Corpus()\n    corpus.start(mode)\n"),
    'class constant that is no hold': "import os\nclass C:\n    NOTE = 'deploy-notes'\ndef go():\n    os.remove(C.NOTE)\n",
    'parameter default that is no hold': "import os\ndef go(name='notes'):\n    os.remove(name)\n",
    'escaped other unit': "def go(bus):\n    return bus.get('/org/freedesktop/systemd1/unit/trachuan_2dweb_2eservice')\n",
    'directory opened read-only by a conditional flag': (
        "import os\ndef go(paths, name):\n    flags = os.O_RDONLY | os.O_DIRECTORY if name else os.O_PATH | os.O_DIRECTORY\n"
        "    return os.open(paths.holds_state / name, flags)\n"),
    'formatted name that is no hold': "import os\ndef go(directory, kind):\n    os.remove(directory / ('%s-holder' % kind))\n",
    'stop as a result word': "def go(result, message):\n    result.write('failed', 'stop', message)\n",
    'stop as a log word': "def go(log, name):\n    log.info('stop', name)\n",
    'Caddyfile path': "def go(paths):\n    return paths.host / 'Caddyfile'\n",
    'caddy import file': "def go(paths):\n    return paths.host / 'client-address-check.caddy'\n",
    'caddy runtime files': "def go(runtime):\n    return runtime / 'caddy-permit.json', runtime / 'caddy-start-owed'\n",
    'caddy volume unit': "def go(host):\n    host.systemctl('start', 'trachuan-caddy-data-volume')\n",
    'connector secret name': "def go(names):\n    return 'cloudflared_tunnel_token' in names\n",
    'stop another unit': "def go(host):\n    host.systemctl('stop', 'web')\n",
    'string replace': "def go(text):\n    return text.replace('a', 'b')\n",
    'unrelated tree removal': "import shutil\ndef go(tmp):\n    shutil.rmtree(tmp)\n",
    'named state file': ("import os\ndef go(paths):\n"
                         "    os.replace(paths.holds_state / 'x.tmp', paths.holds_state / 'x.json')\n"),
    'read state listing': "import os\ndef go(paths):\n    return sorted(os.listdir(paths.holds_state))\n",
    'deploy state removal': "import os\ndef go(paths, name):\n    os.remove(paths.state / name)\n",
    'word ending in hold': "def go():\n    return 'threshold-hold'\n",
    'other start methods': ("from unittest import mock\ndef go(corpus, mode):\n    patcher = mock.patch('x')\n"
                            "    patcher.start()\n    corpus.start(mode)\n"),
    'hold ledger name': "def go(state):\n    return state / 'deploy-hold-ownership.json'\n",
    'holds lock name': "def go(run):\n    return run / 'trachuan-holds.lock'\n",
    'hold helper file': "def go(bundle):\n    return bundle / 'ingress-hold.py'\n",
    'clear a container': "def go(cache):\n    cache.clear()\n",
    'unlink another path': "def go(path):\n    path.unlink()\n",
    'aliased other import': "from .deploy_io import interrupted as late\ndef go(error):\n    return late(error)\n",
}

TOKENS = {
    'argv constant in the module': ("STOP = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')\n"
                                    "def go(runner):\n    runner(STOP)\n", {'stop'}),
    'verb constant': ("VERB = 'stop'\ndef go(host):\n    host.user('systemctl', '--user', VERB, 'trachuan-caddy.service')\n",
                      {'stop'}),
    'concatenated verb': ("def go(host):\n    host.user('systemctl', '--user', 'sto' + 'p', 'trachuan-caddy.service')\n",
                          {'stop'}),
    'percent verb': ("def go(host):\n    host.user('systemctl', '--user', '%s' % 'stop', 'trachuan-caddy.service')\n", {'stop'}),
    'f-string command': ("def go(host):\n    verb = 'stop'\n    host.run(f'systemctl --user {verb} trachuan-caddy.service')\n",
                         {'stop'}),
    'class constant': ("class C:\n    STOP = ('systemctl', 'stop', 'trachuan-caddy.service')\ndef go(runner):\n"
                       "    runner(C.STOP)\n", {'stop'}),
    'command string': ("def go(host):\n    host.run('systemctl --user start trachuan-caddy.service')\n", {'start'}),
    'single verb': ("def go(host):\n    host.systemctl('start', 'caddy')\n", {'start'}),
    'message words': ("def go(log):\n    log.info('trachuan-caddy start failed')\n", set()),
    'message constant': ("MESSAGE = 'caddy start skipped: ingress closed'\ndef go(result):\n    result.append(MESSAGE)\n",
                         set()),
    'joined verb': ("def go(host):\n    host.user('systemctl', ''.join(('st', 'op')), 'trachuan-caddy.service')\n", {'stop'}),
    'formatted verb': ("def go(host):\n    host.user('systemctl', '{}'.format('stop'), 'trachuan-caddy.service')\n", {'stop'}),
    'joined message': ("def go(log):\n    log.info(' '.join(('caddy stop', 'failed')))\n", set()),
    'built message': ("def go(log):\n    log.info('caddy stop ' + 'failed')\n", set()),
}


def found_in(text, file='deploy_x.py'):
    return scan_sources({file: text}, TRACKED, VOCABULARY)


def reported(found):
    return {entry for entry in found if not entry[2].startswith(('token:', 'role:'))}


def tokens(found, file='deploy_x.py', function='go'):
    return {entry[2][len('token:'):] for entry in found if entry[:2] == (file, function) and entry[2].startswith('token:')}


class ScannerTest(unittest.TestCase):
    def test_every_form_puts_its_function_in_the_mention_set(self):
        for label, (text, group, *where) in MENTIONS.items():
            with self.subTest(label):
                self.assertIn(('deploy_x.py', (where or ['go'])[0], group), found_in(text))

    def test_every_hold_removal_is_seen_for_the_reader_check(self):
        for label, text in REMOVALS.items():
            with self.subTest(label):
                found = found_in(text)
                self.assertTrue({('deploy_x.py', 'go', 'remove'), ('deploy_x.py', 'go', 'clear')} & found, found)
                self.assertIn(('deploy_x.py', 'go', 'hold'), found)

    def test_benign_forms_mention_nothing(self):
        for label, text in BENIGN.items():
            with self.subTest(label):
                self.assertEqual(reported(found_in(text)), set())

    def test_every_function_gets_the_verbs_of_the_constants_it_uses(self):
        for label, (text, expected) in TOKENS.items():
            with self.subTest(label):
                self.assertEqual(tokens(found_in(text)), expected)

    def test_imported_constants_carry_their_verbs(self):
        sources = {'deploy_user.py': "CADDY_STOP = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')\n"
                                     "NOTE = 'caddy stop failed'\n",
                   'deploy_b.py': "from .deploy_user import CADDY_STOP\ndef go(runner):\n    runner(CADDY_STOP)\n",
                   'deploy_c.py': "from . import deploy_user\ndef go(runner):\n    runner(deploy_user.CADDY_STOP)\n",
                   'deploy_d.py': "from .deploy_user import NOTE\ndef go(log):\n    log.info(NOTE)\n"}
        found = scan_sources(sources, TRACKED, VOCABULARY)
        self.assertEqual(tokens(found, 'deploy_b.py'), {'stop'})
        self.assertEqual(tokens(found, 'deploy_c.py'), {'stop'})
        self.assertEqual(tokens(found, 'deploy_d.py'), set())

    def test_a_class_constant_is_followed_through_self(self):
        found = found_in("import os\nclass C:\n    HOLD = 'deploy-hold'\n    def go(self):\n        os.remove(self.HOLD)\n")
        self.assertIn(('deploy_x.py', 'C.go', 'remove'), found)
        self.assertIn(('deploy_x.py', 'C.go', 'hold'), found)
        self.assertNotIn(('deploy_x.py', 'go', 'hold'), found_in(
            "class C:\n    HOLD = 'deploy-hold'\ndef go():\n    return HOLD\n"))

    def test_a_hold_name_imported_from_another_module_is_followed(self):
        sources = {'deploy_a.py': "from .deploy_ingress_holds import CANONICAL\nNAME = CANONICAL['deploy']\n",
                   'deploy_b.py': "from .deploy_a import NAME as target\ndef go():\n    return target\n"}
        self.assertIn(('deploy_b.py', 'go', 'hold'), scan_sources(sources, TRACKED, VOCABULARY))

    def test_an_edge_constant_from_another_module_is_followed(self):
        sources = {'deploy_user.py': "STOP = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')\n",
                   'deploy_b.py': "from . import deploy_user\ndef go(runner):\n    runner(deploy_user.STOP)\n",
                   'deploy_c.py': "from .deploy_user import STOP as halt\ndef go(host):\n    host.user(*halt)\n"}
        found = scan_sources(sources, TRACKED, VOCABULARY)
        self.assertIn(('deploy_b.py', 'go', 'edge'), found)
        self.assertIn(('deploy_c.py', 'go', 'edge'), found)

    def test_names_come_from_the_production_constants(self):
        self.assertEqual(VOCABULARY['edges'], set(deploy_host_caddy.EDGE_UNITS))
        self.assertEqual(VOCABULARY['volumes'], {path.stem for path in (HOST / 'quadlet').glob('*.volume')})
        self.assertIn('trachuan-caddy-data', VOCABULARY['volumes'])
        holds = {*deploy_ingress_holds.CANONICAL.values(), *deploy_ingress_holds.NAMES}
        self.assertEqual(VOCABULARY['holds'], holds)

    def test_a_unit_added_to_edge_units_becomes_a_mention(self):
        words = vocabulary_of([ast.parse("EDGE_UNITS = {'caddy': 'a', 'edge': 'b'}\n")])
        found = scan_sources({'deploy_x.py': "def go(host):\n    host.user('systemctl', 'stop', 'trachuan-edge.service')\n"},
                             TRACKED, words)
        self.assertIn(('deploy_x.py', 'go', 'edge'), found)
        self.assertNotIn(('deploy_x.py', 'go', 'edge'), found_in(
            "def go(host):\n    host.user('systemctl', 'stop', 'trachuan-edge.service')\n"))

    def test_only_mentions_and_removals_are_reported(self):
        for text, *_ in MENTIONS.values():
            for entry in reported(found_in(text)):
                self.assertIn(entry[2], (*GROUPS, 'remove', 'clear'))

    def test_a_local_name_does_not_inherit_a_module_name_it_shadows(self):
        found = found_in("CANONICAL = {'deploy': 'deploy-hold'}\nNAMES = {name + '-hold' for name in CANONICAL}\nimport os\n"
                         "def go(directory, name):\n    fd = os.open(name, os.O_RDONLY, dir_fd=directory)\n"
                         "    return os.read(fd, 10)\n")
        self.assertIn(('deploy_x.py', '<module>', 'hold'), found)
        self.assertFalse({entry for entry in found if entry[1] == 'go' and not entry[2].startswith('token:')})

    def test_a_parameter_does_not_fold_to_a_module_constant_it_shadows(self):
        found = found_in("name = 'deploy-hold'\ndef go(name):\n    return f'/srv/{name}'\n")
        self.assertIn(('deploy_x.py', '<module>', 'hold'), found)
        self.assertNotIn(('deploy_x.py', 'go', 'hold'), found)
        self.assertIn(('deploy_x.py', 'go', 'hold'), found_in("name = 'deploy-hold'\ndef go():\n    return f'/srv/{name}'\n"))

    def test_a_module_function_call_is_never_a_package_return(self):
        found = found_in("import os\ndef read(paths):\n    return paths.hold\ndef go(fd):\n    return os.read(fd, 10)\n")
        self.assertIn(('deploy_x.py', 'read', 'hold'), found)
        self.assertNotIn(('deploy_x.py', 'go', 'hold'), found)

    def test_a_tracked_reference_reports_the_role_of_the_name(self):
        found = found_in("def go(host, result):\n    start_caddy(host, result)\n    host.stop_edges()\n")
        self.assertEqual({entry[2] for entry in found if entry[2].startswith('role:')}, {'role:opening', 'role:edge'})

    def test_verb_tokens_come_from_whole_strings_and_their_words(self):
        found = found_in("def go(host):\n    host.user('systemctl --user restart x', 'enable')\n")
        self.assertEqual({entry[2] for entry in found if entry[2].startswith('token:')}, {'token:restart', 'token:enable'})

    def test_the_tracked_check_catches_an_undeclared_opener(self):
        found = {('a.py', 'go', 'tracked'), ('a.py', 'go', 'role:opening'), ('a.py', 'go', 'role:closing')}
        self.assertEqual(tracked_violations(found, {('a.py', 'go', 'tracked'): 'closing'}),
                         [('a.py', 'go', ['closing'], ['closing', 'opening'])])
        self.assertEqual(tracked_violations(found, {('a.py', 'go', 'tracked'): ('closing', 'opening', 'hold')}),
                         [('a.py', 'go', ['closing', 'hold', 'opening'], ['closing', 'opening'])])
        self.assertEqual(tracked_violations(found, {('a.py', 'go', 'tracked'): ('closing', 'opening')}), [])

    def test_the_edge_check_catches_an_undeclared_stop_or_start(self):
        found = {('a.py', 'go', 'edge'), ('a.py', 'go', 'token:stop'), ('a.py', 'go', 'token:restart')}
        self.assertEqual(edge_violations(found, {('a.py', 'go', 'edge'): 'status'}),
                         [('a.py', 'go', ['status'], ['restart', 'stop'])])
        self.assertEqual(edge_violations(found, {('a.py', 'go', 'edge'): ('stop', 'start')}), [])
        self.assertEqual(edge_violations(found, {('a.py', 'go', 'edge'): 'stop'}), [('a.py', 'go', ['stop'], ['restart'])])
        restart = {('a.py', 'go', 'edge'), ('a.py', 'go', 'token:restart')}
        self.assertEqual(edge_violations(restart, {('a.py', 'go', 'edge'): 'start'}), [('a.py', 'go', ['start'], ['restart'])])
        self.assertEqual(edge_violations(restart, {('a.py', 'go', 'edge'): ('start', 'stop')}), [])

    def test_the_read_check_catches_a_reader_that_removes(self):
        found = {('a.py', 'go', 'hold'), ('a.py', 'go', 'remove')}
        self.assertEqual(read_violations(found, {('a.py', 'go', 'hold'): 'read'}), [('a.py', 'go')])
        self.assertEqual(read_violations(found, {('a.py', 'go', 'hold'): 'clear'}), [])

if __name__ == '__main__':
    unittest.main()
