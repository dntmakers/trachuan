from contextlib import contextmanager
import errno
import os
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_executor as executor_module
from . import deploy_ingress_private as private
from . import deploy_ingress_reducer as reducer
from .deploy_ingress_codec import Refused
from .deploy_ingress_exec_services import Blocked, Superseded
from .deploy_ingress_failures import FenceIncomplete, describe
from .deploy_ingress_files import Unreadable
from .deploy_ingress_journal import Journal
from .ingress_exec_failure_test import FailureVectors
from .ingress_exec_fixture import ref
from .ingress_exec_vectors import STATE_NEW, STATE_OLD


def referenced(raw):
    value = codec.decode_ledger(raw).value()
    pins = list(value['state']['holds'].values())
    if value['wal'] is not None:
        pins += value['wal']['retain']['pins']
        for step in value['wal']['steps']:
            pins += [step.get('before'), step.get('after')]
    return [pin for pin in pins if isinstance(pin, dict)]


@contextmanager
def writes(index=None, land=True):
    real, count = private.PrivateFile.write, [0]

    def write(file, data):
        count[0] += 1
        if count[0] != index:
            return real(file, data)
        if land:
            real(file, data)
        raise OSError('ledger directory sync failed')
    with mock.patch.object(private.PrivateFile, 'write', write):
        yield count


class PinCleanupTest(FailureVectors):
    def clean_writes(self):
        self.failing_intent()
        with writes() as count:
            self.executor().replay()
        return count[0]

    def test_pins_survive_any_journal_write_that_lands_and_then_fails(self):
        total = self.clean_writes()
        self.assertGreaterEqual(total, 2)
        for index in range(1, total + 1):
            with self.subTest(write=index):
                self.fresh()
                before = set(self.failing_intent())
                with writes(index), self.assertRaises(OSError):
                    self.executor().replay()
                pins = referenced(self.ledger_path.read_bytes())
                self.assertTrue({pin['id'] for pin in pins} - before)
                for pin in pins:
                    self.stores.pins.verify(pin)
                self.executor('again').replay()
                recovered = self.ledger_path.read_bytes()
                self.assertIsNone(codec.decode_ledger(recovered).value()['wal'])
                for pin in referenced(recovered):
                    self.stores.pins.verify(pin)

    def test_pins_are_dropped_when_the_publication_never_lands(self):
        pins = self.failing_intent()
        raw = self.ledger_path.read_bytes()
        with writes(1, land=False), self.assertRaises(OSError):
            self.executor().replay()
        self.assertEqual((self.pin_ids(), self.ledger_path.read_bytes()), (pins, raw))

    def test_pins_are_kept_when_the_ledger_cannot_be_reread(self):
        pins = self.failing_intent()
        real, failed = private.PrivateFile.current, []

        def write(file, data):
            failed.append(data)
            raise OSError('ledger write failed')

        def current(file):
            if failed:
                raise Unreadable('io', 'ledger unreadable')
            return real(file)
        with mock.patch.object(private.PrivateFile, 'write', write), mock.patch.object(private.PrivateFile, 'current', current), \
                self.assertRaises(OSError):
            self.executor().replay()
        self.assertTrue(set(self.pin_ids()) > set(pins))

    def test_fence_runs_before_pin_cleanup_and_collects_its_failure(self):
        self.failing_intent()
        raw = self.ledger_path.read_bytes()
        self.permit.write_bytes(b'{}\n')
        cleanup = OSError('pin unlink failed')
        with mock.patch.object(reducer, 'classify_failure', return_value=reducer.Fence('forced')), \
                mock.patch.object(executor_module, 'drop_pins', side_effect=cleanup), self.assertRaises(FenceIncomplete) as caught:
            self.executor().replay()
        self.assertEqual(caught.exception.failures, (cleanup,))
        self.assertTrue(str(caught.exception).endswith("; forced: OSError('pin unlink failed')"))
        self.assertFalse(self.permit.exists())
        self.assertEqual((self.services.calls, self.ledger_path.read_bytes()), ([('stop_edges',)], raw))

    def test_fence_reports_every_failure(self):
        self.seed_ledger(b'{"state":')
        os.chmod(self.root / 'run/trachuan-ingress', 0o777)
        holds = OSError('hold fence failed')
        with mock.patch.object(executor_module, 'hold_fence', side_effect=holds), self.assertRaises(FenceIncomplete) as caught:
            self.executor().replay()
        found = caught.exception.failures
        self.assertTrue(all(repr(error) in str(caught.exception) for error in found))
        self.assertEqual(([type(error) for error in found], found[1]), ([Unreadable, OSError], holds))
        self.assertEqual(self.services.calls, [('stop_edges',)])

    def test_a_failed_pin_cleanup_is_a_visible_note_on_the_original_error(self):
        self.failing_intent()
        original = OSError(errno.EIO, 'ledger write failed')
        with mock.patch.object(Journal, 'publish', side_effect=original), \
                mock.patch.object(executor_module, 'drop_pins', side_effect=OSError('pin unlink failed')), \
                self.assertRaises(OSError) as caught:
            self.executor().replay()
        self.assertIs(caught.exception, original)
        self.assertEqual((original.args, str(original)), ((errno.EIO, 'ledger write failed'), '[Errno 5] ledger write failed'))
        self.assertEqual(describe(original), "[Errno 5] ledger write failed; pin cleanup failed: OSError('pin unlink failed')")

    def test_a_failed_deferred_edge_stop_is_a_visible_note_on_the_original_error(self):
        self.seed_ledger(b'{"state":')
        os.chmod(self.root / 'run/trachuan-ingress', 0o777)
        self.services.fail = ('stop_edges', OSError(errno.EIO, 'edge stop failed'))
        with self.assertRaises(FenceIncomplete) as caught:
            self.executor().replay()
        self.assertTrue(describe(caught.exception).endswith("; deferred action failed: OSError(5, 'edge stop failed')"))
        self.assertNotIn('deferred', str(caught.exception))

    def test_a_refused_close_stops_as_blocked_and_keeps_the_wal(self):
        for target in ('evidence', 'superseded', 'aborted'):
            with self.subTest(close=target):
                self.fresh()
                if target == 'evidence':
                    raw, _, _ = self.committed_steady()
                    self.seed_alias('var/lib/trachuan-deploy/state.json', b'{"other":1}\n')
                    intent = self.repair(raw, [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(STATE_NEW))])
                    os.unlink(self.canonical)
                elif target == 'superseded':
                    raw, _, _ = self.committed_steady()
                    intent = self.repair(raw, [dict(kind='unit', action='reset-caddy', gate=self.gate())])
                    self.services.fail = ('unit', Superseded('caddy is not inactive after reset-failed'))
                    os.unlink(self.canonical)
                else:
                    intent = self.activate()
                    self.services.is_running = False
                pins = self.pin_ids()
                with mock.patch.object(reducer, 'supersede', side_effect=Refused('close refused')), self.assertRaises(Blocked):
                    self.executor().run(intent)
                self.assertEqual(self.pin_ids(), pins)
                pending = codec.decode_ledger(self.ledger_path.read_bytes()).value()['wal']
                self.assertEqual(pending['id'], intent.ledger.value()['wal']['id'])
