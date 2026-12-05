from contextlib import redirect_stdout
import importlib.util
import io
import pathlib
import sys
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location(
    "admin_portal_check", pathlib.Path(__file__).with_name("admin_portal_check.py")
)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class AdminPortalCheckTest(unittest.TestCase):
    def setUp(self):
        self.records = {
            ("trachuan.vn", "A"): ["192.0.2.10"],
            ("trachuan.vn", "AAAA"): [],
            ("www.trachuan.vn", "A"): ["192.0.2.10"],
            ("www.trachuan.vn", "AAAA"): [],
            ("admin.trachuan.vn", "A"): ["104.16.1.1"],
            ("admin.trachuan.vn", "AAAA"): [],
            ("trachuan.vn", "CAA"): ['0 issue "letsencrypt.org"'],
            ("www.trachuan.vn", "CAA"): [],
            ("admin.trachuan.vn", "CAA"): [],
        }
        self.requests = {
            "https://admin.trachuan.vn/": MODULE.HTTPResponse(
                302,
                {"location": "https://team.cloudflareaccess.com/cdn-cgi/access/login/app"},
                b"",
            ),
            "http://admin.trachuan.vn/": MODULE.HTTPResponse(301, {"location": "https://admin.trachuan.vn/"}, b""),
        }

    def run_checks(self):
        return MODULE.run_checks(
            "trachuan.vn",
            "www.trachuan.vn",
            "admin.trachuan.vn",
            "192.0.2.10",
            resolver=lambda name, record_type: self.records[(name, record_type)],
            http_getter=lambda url: self.requests[url],
            proxy_ranges=["104.16.0.0/13"],
        )

    def test_all_checks_pass_for_expected_public_configuration(self):
        results = self.run_checks()
        self.assertTrue(all(result.passed for result in results), results)

    def test_public_hostnames_must_match_the_host_address(self):
        self.records[("www.trachuan.vn", "A")] = ["203.0.113.8"]
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["www resolves to the host and is DNS-only"].passed)

    def test_admin_hostname_must_resolve_to_a_proxy_address(self):
        self.records[("admin.trachuan.vn", "A")] = ["203.0.113.8"]
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["admin hostname is proxied"].passed)

    def test_caa_must_allow_lets_encrypt(self):
        self.records[("trachuan.vn", "CAA")] = ['0 issue "pki.goog"']
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["CAA allows letsencrypt.org"].passed)

    def test_tls_failure_fails_the_certificate_check(self):
        def http_get(url):
            if url.startswith("https:"):
                raise OSError("certificate verification failed")
            return self.requests[url]

        results = MODULE.run_checks(
            "trachuan.vn", "www.trachuan.vn", "admin.trachuan.vn", "192.0.2.10",
            resolver=lambda name, record_type: self.records[(name, record_type)],
            http_getter=http_get,
            proxy_ranges=["104.16.0.0/13"],
        )
        by_name = {result.name: result for result in results}
        self.assertFalse(by_name["admin hostname serves a valid certificate"].passed)

    def test_anonymous_request_must_redirect_to_access_login(self):
        self.requests["https://admin.trachuan.vn/"] = MODULE.HTTPResponse(
            200, {"cf-ray": "test"}, b"admin portal"
        )
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["anonymous request redirects to Access"].passed)
        self.assertFalse(results["anonymous request never serves portal content"].passed)

    def test_access_redirect_to_an_untrusted_host_fails(self):
        self.requests["https://admin.trachuan.vn/"] = MODULE.HTTPResponse(
            302, {"location": "https://attacker.example/cdn-cgi/access/login/app"}, b""
        )
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["anonymous request redirects to Access"].passed)

    def test_caa_policy_on_a_parent_domain_is_effective(self):
        self.records[("trachuan.vn", "CAA")] = []
        self.records[("vn", "CAA")] = ['0 issue "pki.goog"']
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["CAA allows letsencrypt.org"].passed)

    def test_unknown_critical_caa_tag_fails_closed(self):
        self.records[("trachuan.vn", "CAA")] = ['128 unknown "value"']
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["CAA allows letsencrypt.org"].passed)

    def test_plain_http_must_not_serve_portal_content(self):
        self.requests["http://admin.trachuan.vn/"] = MODULE.HTTPResponse(
            200, {}, b"admin portal"
        )
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["plain HTTP serves no portal content"].passed)

    def test_command_returns_nonzero_when_a_check_fails(self):
        with patch.object(sys, "argv", ["admin_portal_check.py", "--apex", "trachuan.vn", "--www", "www.trachuan.vn", "--admin", "admin.trachuan.vn", "--host-address", "192.0.2.10"]), \
             patch.object(MODULE, "run_checks", return_value=[MODULE.CheckResult("failed check", False)]), \
             redirect_stdout(io.StringIO()):
            self.assertEqual(MODULE.main(), 1)


if __name__ == "__main__":
    unittest.main()
