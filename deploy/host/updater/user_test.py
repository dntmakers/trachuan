import unittest

from updater.deploy_user import UserCommand, check_cancel


class CancelIngressTest(unittest.TestCase):
    def test_only_bounded_ingress_stop_commands_are_allowed(self):
        for services in (('trachuan-caddy.service',), ('trachuan-cloudflared.service',),
                         ('trachuan-caddy.service', 'trachuan-cloudflared.service')):
            with self.subTest(services=services):
                check_cancel(UserCommand('systemctl', ('--user', 'stop', *services)), 10)
        for services in (('trachuan-server.service',), ('trachuan-cloudflared.service', 'trachuan-caddy.service')):
            with self.subTest(services=services), self.assertRaises(ValueError):
                check_cancel(UserCommand('systemctl', ('--user', 'stop', *services)), 10)
