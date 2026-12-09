import unittest
from unittest import mock

from updater import deploy_ingress_edges as edges
from updater.deploy_contract import ContractError, contract_failure
from updater.deploy_io import StopRequested, interrupt_of, interrupted
from updater.reopen_forward_test import ForwardFixture


LINKS = ('__cause__', '__context__')


class InterruptWalkTest(unittest.TestCase):
    def test_an_interrupt_in_either_link_is_found_behind_a_non_interrupt_in_the_other(self):
        for plain_link in LINKS:
            for inner_link in LINKS:
                with self.subTest(plain=plain_link, inner=inner_link):
                    stop = StopRequested('updater interrupted')
                    middle = ValueError('middle')
                    setattr(middle, inner_link, stop)
                    outer = ValueError('outer')
                    setattr(outer, plain_link, OSError('plain'))
                    setattr(outer, LINKS[1 - LINKS.index(plain_link)], middle)
                    self.assertIs(interrupt_of(outer), stop)
                    self.assertTrue(interrupted(outer))

    def test_a_chain_without_an_interrupt_is_not_one_and_a_cycle_ends(self):
        first, second = ValueError('a'), OSError('b')
        first.__cause__, second.__context__ = second, first
        self.assertIsNone(interrupt_of(first))
        self.assertFalse(interrupted(first))
        self.assertFalse(interrupted(None))

    def test_an_interrupt_behind_a_cycle_is_still_found(self):
        stop = InterruptedError('stop')
        first, second = ValueError('a'), OSError('b')
        first.__cause__, second.__cause__ = second, first
        second.__context__ = stop
        self.assertIs(interrupt_of(first), stop)


class EdgeStopCollectionTest(ForwardFixture, unittest.TestCase):
    def stopper(self, failures):
        def stopping(host, name):
            if name in failures:
                raise failures[name]
        return mock.patch.object(edges, 'stop_edge_for_interrupted_install', side_effect=stopping)

    def test_an_interrupt_on_a_later_edge_beats_an_ordinary_error_on_an_earlier_one(self):
        with self.stopper({'caddy': ValueError('edge did not stop'), 'cloudflared': StopRequested('updater interrupted')}):
            with self.assertRaises(edges.EdgeStopUnproven) as caught:
                edges.ensure_edges_closed(self.host, edges.EDGES)
        self.assertTrue(interrupted(caught.exception))
        self.assertIsInstance(caught.exception.__cause__, StopRequested)

    def test_an_ordinary_error_alone_is_not_an_interrupt(self):
        with self.stopper({'caddy': ValueError('edge did not stop')}):
            with self.assertRaises(edges.EdgeStopUnproven) as caught:
                edges.ensure_edges_closed(self.host, edges.EDGES)
        self.assertFalse(interrupted(caught.exception))
        self.assertIn('edge did not stop', str(caught.exception))

    def test_the_first_ordinary_error_is_reported_when_several_fail(self):
        with self.stopper({'caddy': ValueError('first'), 'cloudflared': OSError('second')}):
            with self.assertRaises(edges.EdgeStopUnproven) as caught:
                edges.ensure_edges_closed(self.host, edges.EDGES)
        self.assertIn('first', str(caught.exception))


class ContractChainTest(unittest.TestCase):
    def test_a_contract_error_in_either_link_is_found_behind_a_plain_error_in_the_other(self):
        for plain_link in LINKS:
            for contract_link in LINKS:
                with self.subTest(plain=plain_link, contract=contract_link):
                    middle = ValueError('middle')
                    setattr(middle, contract_link, ContractError('unsupported contract'))
                    outer = ValueError('outer')
                    setattr(outer, plain_link, OSError('plain'))
                    setattr(outer, LINKS[1 - LINKS.index(plain_link)], middle)
                    self.assertTrue(contract_failure(outer))

    def test_a_chain_without_a_contract_error_is_not_one(self):
        first, second = ValueError('a'), OSError('b')
        first.__cause__, second.__context__ = second, first
        self.assertFalse(contract_failure(first))
        self.assertFalse(contract_failure(None))
