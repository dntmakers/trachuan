import hashlib
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from .ingress_vectors import MemoryResolver, digest, h, state


U64 = '18446744073709551615'
HELD = hashlib.sha256(b'held\n').hexdigest()
LEDGER_LIMIT = 16384


def pin(label, size=16384, sha256=None):
    return dict(id=h('pin-' + label), dev=U64, ino=U64, uid=0, mode=420, bytes=size, sha256=sha256 or h('pin-bytes-' + label))


def ref(label):
    return dict(sha256=h('ref-' + label), bytes=16777216)


def holds():
    return pin('marker', 5, HELD), pin('canonical', 5, HELD)


def by_id(pins):
    return sorted(pins, key=lambda item: item['id'])


def largest(others=6):
    marker, canonical = holds()
    extra = [pin('other-%d' % index) for index in range(others)]
    roots = sorted(h('root-%d' % index) for index in range(8))
    value = dict(generation=h('g'), transaction=h('t'), owner='contract-refusal', phase='verified', release='automatic',
                 episode=dict(id=h('episode'), attempts=3, known=True), stability=None,
                 holds=dict(kind='held', marker=marker, canonical=canonical), verification=ref('verification'),
                 refusal=ref('refusal'), admission=None, roots=roots, blocked=None)
    steps = [dict(kind='work', root=roots[index % 8], effect=15) for index in range(14)]
    steps += [dict(kind='link-hold', target='marker', before=extra[0], after=marker),
              dict(kind='link-hold', target='canonical', before=extra[1], after=canonical)]
    saved = sorted((dict(kind=kind, value=ref('%s-%d' % (kind, index))) for kind in ('provisioning', 'verification')
                    for index in range(32)), key=lambda item: (item['kind'], item['value']['sha256']))
    wal = dict(id=h('wal'), kind='transfer', before=h('before'), after=digest(value), prior_release='automatic',
               detail=dict(route='fix-forward', source=ref('source'), target=ref('target'), verification=ref('proof')),
               steps=steps, next=16, retain=dict(roots=roots, objects=saved, pins=by_id((extra + [marker, canonical])[:8])))
    return dict(version=1, state=value, wal=wal)


def pending_close(others):
    marker, canonical = holds()
    extra = [pin('other-%d' % index) for index in range(others)]
    value = dict(state(), holds=dict(kind='held', marker=marker, canonical=canonical))
    steps = [dict(kind='link-hold', target='marker', before=extra[0], after=marker),
             dict(kind='link-hold', target='canonical', before=extra[1], after=canonical)]
    wal = dict(id=h('close'), kind='close', before=h('before'), after=digest(value), prior_release=value['release'],
               detail=dict(cause='failure'), steps=steps, next=0, retain=dict(roots=[], objects=[], pins=by_id(extra)))
    return dict(version=1, state=value, wal=wal), [marker, canonical] + extra


class PinBoundTest(unittest.TestCase):
    def test_the_largest_ledger_with_eight_active_pins_fits_the_ledger_bound(self):
        record = codec.build('Ledger', largest())
        value = record.value()
        pins = {item['id'] for item in value['wal']['retain']['pins']} | {value['state']['holds'][name]['id'] for name in ('marker', 'canonical')}
        self.assertEqual((len(pins), len(value['wal']['steps']), len(value['wal']['retain']['objects'])), (8, 16, 64))
        self.assertLessEqual(len(record.raw), LEDGER_LIMIT)

    def test_a_ninth_active_pin_is_refused(self):
        with self.assertRaisesRegex(codec.Invalid, 'active pin bound'):
            codec.build('Ledger', largest(7))

    def test_closure_carries_eight_active_pins(self):
        value, pins = pending_close(6)
        resolver = MemoryResolver()
        resolver.add_pins(*pins)
        live = closure.live_refs(codec.build('Ledger', value), resolver)
        self.assertEqual(live.pin_ids, frozenset(item['id'] for item in pins))


if __name__ == '__main__':
    unittest.main()
