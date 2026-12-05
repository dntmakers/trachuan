from contextlib import redirect_stdout
import importlib.util
import io
import json
import pathlib
import socket
import sys
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location(
    "admin_portal_check", pathlib.Path(__file__).with_name("admin_portal_check.py")
)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class AdminPortalCheckTest(unittest.TestCase):
    def test_resolve_rejects_truncated_doh_answers(self):
        payload = {
            "Status": 0,
            "TC": True,
            "Question": [{"name": "trachuan.vn", "type": 257}],
            "Answer": [],
        }
        request = lambda _: MODULE.HTTPResponse(200, {}, json.dumps(payload).encode())
        with self.assertRaises(OSError):
            MODULE.resolve("trachuan.vn", "CAA", request)

    def test_resolve_rejects_mismatched_doh_question(self):
        payload = {
            "Status": 0,
            "TC": False,
            "Question": [{"name": "other.example", "type": 257}],
            "Answer": [],
        }
        request = lambda _: MODULE.HTTPResponse(200, {}, json.dumps(payload).encode())
        with self.assertRaises(OSError):
            MODULE.resolve("trachuan.vn", "CAA", request)

    def test_resolve_accepts_real_nodata_response_with_authority_soa(self):
        payload = {
            "Status": 0,
            "TC": False,
            "RD": True,
            "RA": True,
            "AD": True,
            "CD": False,
            "Question": [{"name": "example.com", "type": 257}],
            "Authority": [{
                "name": "example.com",
                "type": 6,
                "TTL": 1800,
                "data": "elliott.ns.cloudflare.com. dns.cloudflare.com. 2421050422 10000 2400 604800 1800",
            }],
        }
        request = lambda _: MODULE.HTTPResponse(200, {}, json.dumps(payload).encode())
        self.assertEqual(MODULE.resolve("example.com", "CAA", request), [])
        payload["Authority"][0]["TTL"] = "1800"
        with self.assertRaises(OSError):
            MODULE.resolve("example.com", "CAA", request)

    def test_resolve_accepts_only_well_formed_caa_answers(self):
        payload = {
            "Status": 0,
            "TC": False,
            "Question": [{"name": "trachuan.vn", "type": 257}],
            "Answer": [{
                "name": "trachuan.vn",
                "type": 257,
                "TTL": 300,
                "data": '0 issue "letsencrypt.org"',
            }],
        }
        request = lambda _: MODULE.HTTPResponse(200, {}, json.dumps(payload).encode())
        self.assertEqual(
            MODULE.resolve("trachuan.vn", "CAA", request),
            ['0 issue "letsencrypt.org"'],
        )
        payload["Answer"][0]["type"] = 5
        with self.assertRaises(OSError):
            MODULE.resolve("trachuan.vn", "CAA", request)

    def test_resolve_distinguishes_ipv4_only_and_ipv6_only_answers(self):
        ipv4 = [(socket.AF_INET, socket.SOCK_STREAM, socket.IPPROTO_TCP, "", ("192.0.2.10", 0))]
        ipv6 = [(socket.AF_INET6, socket.SOCK_STREAM, socket.IPPROTO_TCP, "", ("2001:db8::10", 0, 0, 0))]
        with patch.object(socket, "getaddrinfo", return_value=ipv4):
            self.assertEqual(MODULE.resolve("example.com", "A"), ["192.0.2.10"])
            self.assertEqual(MODULE.resolve("example.com", "AAAA"), [])
        with patch.object(socket, "getaddrinfo", return_value=ipv6):
            self.assertEqual(MODULE.resolve("example.com", "A"), [])
            self.assertEqual(MODULE.resolve("example.com", "AAAA"), ["2001:db8::10"])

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
                {"location": "https://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=%2F"},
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
            "team.cloudflareaccess.com",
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
        self.assertFalse(results["CAA allows letsencrypt.org for admin"].passed)

    def test_tls_failure_fails_the_certificate_check(self):
        def http_get(url):
            if url.startswith("https:"):
                raise OSError("certificate verification failed")
            return self.requests[url]

        results = MODULE.run_checks(
            "trachuan.vn", "www.trachuan.vn", "admin.trachuan.vn", "192.0.2.10",
            "team.cloudflareaccess.com",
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

    def test_access_redirect_requires_an_exact_trusted_target(self):
        for location in (
            "https://attacker.example/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=%2F",
            "https://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn/extra?kid=aud-123&redirect_url=%2F",
            "https://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=%2F&evil=1",
            "https://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=https%3A%2F%2Fattacker.example%2F",
            "http://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=%2F",
        ):
            with self.subTest(location=location):
                self.requests["https://admin.trachuan.vn/"] = MODULE.HTTPResponse(
                    302, {"location": location}, b""
                )
                results = {result.name: result for result in self.run_checks()}
                self.assertFalse(results["anonymous request redirects to Access"].passed)

    def test_https_status_must_be_exactly_an_access_redirect(self):
        for status in (200, 301, 303, 307, 308, 399, 400, 500):
            with self.subTest(status=status):
                self.requests["https://admin.trachuan.vn/"] = MODULE.HTTPResponse(
                    status,
                    {"location": "https://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=%2F"},
                    b"",
                )
                results = {result.name: result for result in self.run_checks()}
                self.assertFalse(results["anonymous request redirects to Access"].passed)

    def test_http_status_and_redirect_target_must_match_allowlist(self):
        for status in (200, 302, 399, 404, 500, 503):
            with self.subTest(status=status):
                self.requests["http://admin.trachuan.vn/"] = MODULE.HTTPResponse(
                    status, {"location": "https://admin.trachuan.vn/"}, b""
                )
                results = {result.name: result for result in self.run_checks()}
                self.assertFalse(results["plain HTTP serves no portal content"].passed)
        for location in (
            "https://attacker.example/",
            "https://admin.trachuan.vn/other",
            "http://admin.trachuan.vn/",
        ):
            with self.subTest(location=location):
                self.requests["http://admin.trachuan.vn/"] = MODULE.HTTPResponse(
                    301, {"location": location}, b""
                )
                results = {result.name: result for result in self.run_checks()}
                self.assertFalse(results["plain HTTP serves no portal content"].passed)

    def test_redirect_responses_must_have_empty_bodies(self):
        self.requests["https://admin.trachuan.vn/"] = MODULE.HTTPResponse(
            302,
            {"location": "https://team.cloudflareaccess.com/cdn-cgi/access/login/admin.trachuan.vn?kid=aud-123&redirect_url=%2F"},
            b"portal content",
        )
        self.requests["http://admin.trachuan.vn/"] = MODULE.HTTPResponse(
            301, {"location": "https://admin.trachuan.vn/"}, b"portal content"
        )
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["anonymous request redirects to Access"].passed)
        self.assertFalse(results["plain HTTP serves no portal content"].passed)

    def test_caa_policy_on_a_parent_domain_is_effective(self):
        self.records[("trachuan.vn", "CAA")] = []
        self.records[("vn", "CAA")] = ['0 issue "pki.goog"']
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["CAA allows letsencrypt.org for admin"].passed)

    def test_caa_checks_apex_and_www_with_subdomain_override(self):
        self.records[("www.trachuan.vn", "CAA")] = ['0 issue "pki.goog"']
        results = {result.name: result for result in self.run_checks()}
        self.assertTrue(results["CAA allows letsencrypt.org for apex"].passed)
        self.assertFalse(results["CAA allows letsencrypt.org for www"].passed)
        self.assertTrue(results["CAA allows letsencrypt.org for admin"].passed)

    def test_caa_issue_parameters_are_rejected(self):
        for parameter in (
            "accounturi=https://example.com/acme",
            "validationmethods=dns-01",
        ):
            with self.subTest(parameter=parameter):
                self.records[("trachuan.vn", "CAA")] = [
                    f'0 issue "letsencrypt.org; {parameter}"'
                ]
                results = {result.name: result for result in self.run_checks()}
                self.assertFalse(results["CAA allows letsencrypt.org for apex"].passed)

    def test_unknown_critical_caa_tag_fails_closed(self):
        self.records[("trachuan.vn", "CAA")] = ['128 unknown "value"']
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["CAA allows letsencrypt.org for admin"].passed)

    def test_plain_http_must_not_serve_portal_content(self):
        self.requests["http://admin.trachuan.vn/"] = MODULE.HTTPResponse(
            200, {}, b"admin portal"
        )
        results = {result.name: result for result in self.run_checks()}
        self.assertFalse(results["plain HTTP serves no portal content"].passed)

    def test_command_returns_nonzero_when_a_check_fails(self):
        with patch.object(sys, "argv", ["admin_portal_check.py", "--apex", "trachuan.vn", "--www", "www.trachuan.vn", "--admin", "admin.trachuan.vn", "--host-address", "192.0.2.10", "--access-team", "team.cloudflareaccess.com"]), \
             patch.object(MODULE, "run_checks", return_value=[MODULE.CheckResult("failed check", False)]), \
             redirect_stdout(io.StringIO()):
            self.assertEqual(MODULE.main(), 1)

    def test_response_errors_never_reach_stdout(self):
        sentinel = "RESPONSE_BODY_SENTINEL"
        def resolver(name, record_type):
            raise RuntimeError(sentinel)
        def http_get(url):
            raise RuntimeError(sentinel)
        results = MODULE.run_checks(
            "trachuan.vn", "www.trachuan.vn", "admin.trachuan.vn", "192.0.2.10",
            "team.cloudflareaccess.com",
            resolver=resolver, http_getter=http_get, proxy_ranges=[],
        )
        with patch.object(sys, "argv", ["admin_portal_check.py", "--apex", "trachuan.vn", "--www", "www.trachuan.vn", "--admin", "admin.trachuan.vn", "--host-address", "192.0.2.10", "--access-team", "team.cloudflareaccess.com"]), \
             patch.object(MODULE, "run_checks", return_value=results):
            output = io.StringIO()
            with redirect_stdout(output):
                MODULE.main()
        self.assertNotIn(sentinel, output.getvalue())


if __name__ == "__main__":
    unittest.main()
