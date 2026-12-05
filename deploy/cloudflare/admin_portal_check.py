#!/usr/bin/env python3

import argparse
from dataclasses import dataclass
import ipaddress
import json
import re
import socket
import urllib.error
import urllib.parse
import urllib.request


@dataclass(frozen=True)
class HTTPResponse:
    status: int
    headers: dict
    body: bytes


@dataclass(frozen=True)
class CheckResult:
    name: str
    passed: bool
    detail: str = ""


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, response, code, message, headers, new_url):
        return None


def http_get(url):
    request = urllib.request.Request(
        url,
        headers={"Accept": "application/dns-json"} if "cloudflare-dns.com" in url else {},
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect)
    try:
        response = opener.open(request, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return HTTPResponse(response.status, dict(response.headers.items()), response.read())


def resolve(name, record_type, request=http_get):
    if record_type in {"A", "AAAA"}:
        family = socket.AF_INET if record_type == "A" else socket.AF_INET6
        return sorted({
            item[4][0]
            for item in socket.getaddrinfo(name, None, family, socket.SOCK_STREAM)
        })
    if record_type != "CAA":
        raise ValueError(f"unsupported DNS record type: {record_type}")
    query = urllib.parse.urlencode({"name": name, "type": "CAA"})
    response = request(f"https://cloudflare-dns.com/dns-query?{query}")
    if response.status != 200:
        raise OSError(f"DNS-over-HTTPS returned HTTP {response.status}")
    payload = json.loads(response.body)
    if payload.get("Status") != 0:
        raise OSError(f"DNS lookup returned status {payload.get('Status')}")
    return [answer["data"] for answer in payload.get("Answer", []) if answer.get("type") == 257]


def _cloudflare_ranges(request):
    ranges = []
    for version in ("v4", "v6"):
        response = request(f"https://www.cloudflare.com/ips-{version}")
        if response.status != 200:
            raise OSError(f"Cloudflare IP list returned HTTP {response.status}")
        ranges.extend(
            ipaddress.ip_network(line.strip())
            for line in response.body.decode("ascii").splitlines()
            if line.strip()
        )
    if not ranges:
        raise ValueError("Cloudflare IP list is empty")
    return ranges


def _address_records(name, resolver):
    return {
        ipaddress.ip_address(address)
        for record_type in ("A", "AAAA")
        for address in resolver(name, record_type)
    }


def _effective_caa(hostname, apex, resolver):
    host_labels = hostname.rstrip(".").lower().split(".")
    apex_labels = apex.rstrip(".").lower().split(".")
    if host_labels[-len(apex_labels):] != apex_labels:
        raise ValueError("admin hostname is outside the apex")
    for index in range(len(host_labels)):
        name = ".".join(host_labels[index:])
        records = resolver(name, "CAA")
        if records:
            return records
    return []


def _allows_letsencrypt(records):
    issue_records = []
    for record in records:
        match = re.fullmatch(r'\s*(\d+)\s+([A-Za-z0-9-]+)\s+"(.*)"\s*', record)
        if not match:
            return False
        flag, tag, value = match.groups()
        if int(flag) < 0 or int(flag) > 255:
            return False
        normalized_tag = tag.lower()
        if int(flag) & 128 and normalized_tag not in {"issue", "issuewild", "iodef"}:
            return False
        if normalized_tag == "issue":
            issuer = value.split(";", 1)[0].strip().lower().rstrip(".")
            issue_records.append(issuer)
    return not issue_records or "letsencrypt.org" in issue_records


def _access_redirect(response, admin):
    if not 300 <= response.status < 400:
        return False
    location = response.headers.get("location", response.headers.get("Location", ""))
    parsed = urllib.parse.urlparse(location)
    host = (parsed.hostname or "").lower()
    trusted_host = not host or host == admin.lower() or host.endswith(".cloudflareaccess.com")
    secure_scheme = not parsed.scheme or parsed.scheme.lower() == "https"
    return trusted_host and secure_scheme and parsed.path.startswith("/cdn-cgi/access/login/")


def run_checks(apex, www, admin, host_address, resolver=None, http_getter=None, proxy_ranges=None):
    request = http_get if http_getter is None else http_getter
    dns = (lambda name, record_type: resolve(name, record_type, request)) if resolver is None else resolver
    results = []
    try:
        expected = ipaddress.ip_address(host_address)
    except ValueError:
        expected = None
    for name, label in ((apex, "apex"), (www, "www")):
        try:
            addresses = _address_records(name, dns)
            passed = expected is not None and addresses == {expected}
            detail = "" if passed else "DNS addresses do not match the host address exactly"
        except Exception as error:
            passed, detail = False, str(error)
        results.append(CheckResult(f"{label} resolves to the host and is DNS-only", passed, detail))
    try:
        ranges = [ipaddress.ip_network(item) if isinstance(item, str) else item for item in (proxy_ranges if proxy_ranges is not None else _cloudflare_ranges(request))]
        admin_addresses = _address_records(admin, dns)
        passed = bool(admin_addresses) and all(
            any(address.version == network.version and address in network for network in ranges)
            for address in admin_addresses
        )
        detail = "" if passed else "admin DNS answers are not all in Cloudflare's published ranges"
    except Exception as error:
        passed, detail = False, str(error)
    results.append(CheckResult("admin hostname is proxied", passed, detail))
    try:
        caa = _effective_caa(admin, apex, dns)
        passed = _allows_letsencrypt(caa)
        detail = "" if passed else "effective CAA records do not allow letsencrypt.org"
    except Exception as error:
        passed, detail = False, str(error)
    results.append(CheckResult("CAA allows letsencrypt.org", passed, detail))
    try:
        response = request(f"https://{admin}/")
        tls_detail = ""
    except Exception as error:
        response = None
        tls_detail = str(error)
    results.append(CheckResult(
        "admin hostname serves a valid certificate", response is not None, tls_detail
    ))
    access_redirect = response is not None and _access_redirect(response, admin)
    access_detail = "" if access_redirect else "anonymous HTTPS response did not redirect to Cloudflare Access sign-in"
    results.append(CheckResult("anonymous request redirects to Access", access_redirect, access_detail))
    no_portal = response is not None and not 200 <= response.status < 300
    portal_detail = "" if no_portal else "anonymous HTTPS request received a successful page response"
    results.append(CheckResult("anonymous request never serves portal content", no_portal, portal_detail))
    try:
        response = request(f"http://{admin}/")
        passed = not 200 <= response.status < 300
        detail = "" if passed else "plain HTTP returned a successful page response"
    except Exception as error:
        passed, detail = False, str(error)
    results.append(CheckResult("plain HTTP serves no portal content", passed, detail))
    return results


def _hostname(value):
    value = value.rstrip(".")
    if len(value) > 253 or not all(
        re.fullmatch(r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?", label)
        for label in value.split(".")
    ):
        raise argparse.ArgumentTypeError("expected a DNS hostname")
    return value


def main():
    parser = argparse.ArgumentParser(description="Check the admin portal route before opening it")
    parser.add_argument("--apex", required=True, type=_hostname)
    parser.add_argument("--www", required=True, type=_hostname)
    parser.add_argument("--admin", required=True, type=_hostname)
    parser.add_argument("--host-address", required=True, type=ipaddress.ip_address)
    args = parser.parse_args()
    results = run_checks(args.apex, args.www, args.admin, str(args.host_address))
    for result in results:
        status = "PASS" if result.passed else "FAIL"
        suffix = f": {result.detail}" if result.detail else ""
        print(f"{status}: {result.name}{suffix}")
    return 0 if all(result.passed for result in results) else 1


if __name__ == "__main__":
    raise SystemExit(main())
