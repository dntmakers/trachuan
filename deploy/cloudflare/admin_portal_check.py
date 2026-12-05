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

def _validated_response(response):
    if (
        type(response) is not HTTPResponse
        or type(response.status) is not int
        or not 100 <= response.status <= 599
        or type(response.headers) is not dict
        or type(response.body) is not bytes
    ):
        raise ValueError("invalid HTTP response shape")
    if any(type(key) is not str or type(value) is not str for key, value in response.headers.items()):
        raise ValueError("invalid HTTP headers")
    return response

def _dns_name(value):
    return (value[:-1] if value.endswith(".") else value).lower()

def _valid_dns_name(value):
    if not isinstance(value, str):
        return False
    if value == ".":
        return True
    normalized = _dns_name(value)
    labels = normalized.split(".")
    return len(normalized) <= 253 and bool(labels) and all(
        re.fullmatch(r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?", label)
        for label in labels
    )

def _validate_dns_section(records, query_name, section):
    if not isinstance(records, list):
        raise OSError("invalid DNS record section")
    for record in records:
        if not isinstance(record, dict) or record.keys() != {"name", "type", "TTL", "data"}:
            raise OSError("invalid DNS record shape")
        if (
            not _valid_dns_name(record["name"])
            or type(record["type"]) is not int
            or type(record["TTL"]) is not int
            or record["TTL"] < 0
            or not isinstance(record["data"], str)
        ):
            raise OSError("invalid DNS record shape")
        owner = _dns_name(record["name"])
        if section == "Answer":
            if record["type"] != 257 or owner != _dns_name(query_name):
                raise OSError("unexpected DNS answer record")
            continue
        suffix = _dns_name(query_name)
        if record["type"] != 6 or not (suffix == owner or suffix.endswith("." + owner)):
            raise OSError("unexpected DNS authority record")
        soa = record["data"].split()
        if (
            len(soa) != 7
            or not _valid_dns_name(soa[0])
            or not _valid_dns_name(soa[1])
            or any(not re.fullmatch(r"\d+", part) or int(part) > 4294967295 for part in soa[2:])
        ):
            raise OSError("invalid DNS SOA authority data")
    return records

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
        records = socket.getaddrinfo(name, None, socket.AF_UNSPEC, socket.SOCK_STREAM)
        if not isinstance(records, (list, tuple)):
            raise OSError("invalid system DNS response")
        addresses = set()
        for item in records:
            if not isinstance(item, tuple) or len(item) != 5:
                raise OSError("invalid system DNS answer")
            answer_family, socktype, protocol, canonname, sockaddr = item
            if (
                answer_family not in {socket.AF_INET, socket.AF_INET6}
                or socktype != socket.SOCK_STREAM
                or protocol != socket.IPPROTO_TCP
                or not isinstance(canonname, str)
            ):
                raise OSError("unexpected system DNS answer type")
            if answer_family != family:
                continue
            expected_length = 2 if family == socket.AF_INET else 4
            if not isinstance(sockaddr, tuple) or len(sockaddr) != expected_length:
                raise OSError("invalid system DNS address")
            if (
                type(sockaddr[1]) is not int
                or not 0 <= sockaddr[1] <= 65535
                or (family == socket.AF_INET6 and (
                    type(sockaddr[2]) is not int or type(sockaddr[3]) is not int
                ))
            ):
                raise OSError("invalid system DNS address metadata")
            address_text = sockaddr[0]
            if type(address_text) is not str:
                raise OSError("invalid system DNS address")
            address = ipaddress.ip_address(address_text)
            if address.version != (4 if family == socket.AF_INET else 6):
                raise OSError("invalid system DNS address family")
            if family == socket.AF_INET6 and address.scope_id is not None:
                raise OSError("scoped system DNS address is invalid")
            addresses.add(str(address))
        return sorted(addresses)
    if record_type != "CAA":
        raise ValueError("unsupported DNS record type")
    query = urllib.parse.urlencode({"name": name, "type": "CAA"})
    response = _validated_response(request(f"https://cloudflare-dns.com/dns-query?{query}"))
    if response.status != 200:
        raise OSError("DNS-over-HTTPS returned an unexpected status")
    try:
        payload = json.loads(response.body)
    except (UnicodeDecodeError, json.JSONDecodeError) as error:
        raise OSError("invalid DNS-over-HTTPS response") from error
    if not isinstance(payload, dict):
        raise OSError("invalid DNS-over-HTTPS response")
    required = {"Status", "TC", "Question"}
    allowed = required | {"Answer", "Authority", "RD", "RA", "AD", "CD", "Comment", "edns_client_subnet"}
    if not required <= payload.keys() or not payload.keys() <= allowed:
        raise OSError("invalid DNS-over-HTTPS response shape")
    if type(payload["Status"]) is not int or payload["Status"] != 0:
        raise OSError("DNS lookup returned an unexpected status")
    if type(payload["TC"]) is not bool or payload["TC"]:
        raise OSError("DNS response is truncated or has an invalid TC flag")
    if any(key in payload and type(payload[key]) is not bool for key in ("RD", "RA", "AD", "CD")):
        raise OSError("invalid DNS-over-HTTPS response flags")
    if "Comment" in payload and not isinstance(payload["Comment"], str):
        raise OSError("invalid DNS-over-HTTPS response comment")
    if "edns_client_subnet" in payload and not isinstance(payload["edns_client_subnet"], str):
        raise OSError("invalid DNS-over-HTTPS client subnet")
    question = payload["Question"]
    if not (
        isinstance(question, list)
        and len(question) == 1
        and isinstance(question[0], dict)
        and question[0].keys() == {"name", "type"}
        and isinstance(question[0]["name"], str)
        and type(question[0]["type"]) is int
        and _dns_name(question[0]["name"]) == _dns_name(name)
        and question[0]["type"] == 257
    ):
        raise OSError("DNS question does not match the request")
    _validate_dns_section(payload.get("Authority", []), name, "Authority")
    answers = _validate_dns_section(payload.get("Answer", []), name, "Answer")
    return [answer["data"] for answer in answers]

def _cloudflare_ranges(request):
    ranges = []
    for version, ip_version in (("v4", 4), ("v6", 6)):
        response = _validated_response(request(f"https://www.cloudflare.com/ips-{version}"))
        if response.status != 200:
            raise OSError("Cloudflare IP list returned an unexpected status")
        try:
            lines = response.body.decode("ascii").splitlines()
        except UnicodeDecodeError as error:
            raise ValueError("invalid Cloudflare IP list") from error
        if not lines or any(not line or line != line.strip() for line in lines):
            raise ValueError("invalid Cloudflare IP list")
        parsed = [ipaddress.ip_network(line) for line in lines]
        if any(network.version != ip_version or str(network) != line for network, line in zip(parsed, lines)):
            raise ValueError("invalid Cloudflare IP range")
        ranges.extend(parsed)
    return ranges

def _address_records(name, resolver):
    addresses = set()
    for record_type, version in (("A", 4), ("AAAA", 6)):
        answers = resolver(name, record_type)
        if type(answers) not in {list, tuple}:
            raise ValueError("invalid DNS address answer")
        for answer in answers:
            if type(answer) is not str:
                raise ValueError("invalid DNS address answer")
            address = ipaddress.ip_address(answer)
            if address.version != version:
                raise ValueError("DNS address family did not match its record type")
            addresses.add(address)
    return addresses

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
        if normalized_tag in {"issue", "issuewild"} and ";" in value:
            return False
        if normalized_tag == "issue":
            issue_records.append(value.strip().lower().rstrip("."))
    return not issue_records or "letsencrypt.org" in issue_records

def _access_redirect(response, admin, access_team):
    if response.status != 302 or response.body != b"":
        return False
    location = response.headers.get("Location", response.headers.get("location", ""))
    if not isinstance(location, str) or len(location) > 2048:
        return False
    try:
        parsed = urllib.parse.urlparse(location)
        if (
            parsed.scheme.lower() != "https"
            or parsed.netloc.lower() != access_team.lower()
            or parsed.path != f"/cdn-cgi/access/login/{admin.lower()}"
            or parsed.params
            or parsed.fragment
        ):
            return False
        query = urllib.parse.parse_qsl(
            parsed.query, keep_blank_values=True, strict_parsing=True, max_num_fields=2
        )
        if len(query) != 2 or {key for key, _ in query} != {"kid", "redirect_url"}:
            return False
        values = dict(query)
        if not re.fullmatch(r"[A-Za-z0-9._~-]{1,256}", values["kid"]):
            return False
        return values["redirect_url"] in {"/", f"https://{admin.lower()}/"}
    except ValueError:
        return False

def _https_redirect_to_admin(response, admin):
    if response.status not in {301, 308} or response.body != b"":
        return False
    location = response.headers.get("Location", response.headers.get("location", ""))
    if not isinstance(location, str) or len(location) > 2048:
        return False
    try:
        parsed = urllib.parse.urlparse(location)
        if parsed.scheme.lower() != "https" or not parsed.netloc or "@" in parsed.netloc:
            return False
        host = (parsed.hostname or "").lower()
        return (
            host == admin.lower()
            and parsed.netloc.lower() == host
            and parsed.path == "/"
            and not parsed.params
            and not parsed.query
            and not parsed.fragment
        )
    except ValueError:
        return False

def run_checks(apex, www, admin, host_address, access_team, resolver=None, http_getter=None, proxy_ranges=None):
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
        except Exception:
            passed = False
        detail = "" if passed else "DNS lookup failed or addresses did not match the host"
        results.append(CheckResult(f"{label} resolves to the host and is DNS-only", passed, detail))
    try:
        ranges = [ipaddress.ip_network(item) if isinstance(item, str) else item for item in (proxy_ranges if proxy_ranges is not None else _cloudflare_ranges(request))]
        admin_addresses = _address_records(admin, dns)
        passed = bool(admin_addresses) and all(
            any(address.version == network.version and address in network for network in ranges)
            for address in admin_addresses
        )
    except Exception:
        passed = False
    detail = "" if passed else "Admin DNS lookup failed or answers were not Cloudflare proxy addresses"
    results.append(CheckResult("admin hostname is proxied", passed, detail))
    for name, label in ((apex, "apex"), (www, "www"), (admin, "admin")):
        try:
            caa = _effective_caa(name, apex, dns)
            passed = _allows_letsencrypt(caa)
        except Exception:
            passed = False
        detail = "" if passed else "CAA lookup failed or does not allow letsencrypt.org"
        results.append(CheckResult(f"CAA allows letsencrypt.org for {label}", passed, detail))
    try:
        response = _validated_response(request(f"https://{admin}/"))
    except Exception:
        response = None
    certificate_valid = response is not None and response.status == 302
    results.append(CheckResult(
        "admin hostname serves a valid certificate",
        certificate_valid,
        "" if certificate_valid else "HTTPS response failed validation",
    ))
    access_redirect = response is not None and _access_redirect(response, admin, access_team)
    results.append(CheckResult(
        "anonymous request redirects to Access",
        access_redirect,
        "" if access_redirect else "HTTPS response was not the expected Access redirect",
    ))
    no_portal = access_redirect
    results.append(CheckResult(
        "anonymous request never serves portal content",
        no_portal,
        "" if no_portal else "HTTPS response was not the expected Access redirect",
    ))
    try:
        response = _validated_response(request(f"http://{admin}/"))
        no_http_content = _https_redirect_to_admin(response, admin)
    except Exception:
        no_http_content = False
    results.append(CheckResult(
        "plain HTTP serves no portal content",
        no_http_content,
        "" if no_http_content else "HTTP response was not the expected HTTPS redirect",
    ))
    return results

def _hostname(value):
    value = value.rstrip(".")
    if len(value) > 253 or not all(
        re.fullmatch(r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?", label)
        for label in value.split(".")
    ):
        raise argparse.ArgumentTypeError("expected a DNS hostname")
    return value

def _access_team(value):
    value = _hostname(value).lower()
    if not re.fullmatch(r"[a-z0-9-]+\.cloudflareaccess\.com", value):
        raise argparse.ArgumentTypeError("expected a Cloudflare Access team hostname")
    return value

def main():
    parser = argparse.ArgumentParser(description="Check the admin portal route before opening it")
    parser.add_argument("--apex", required=True, type=_hostname)
    parser.add_argument("--www", required=True, type=_hostname)
    parser.add_argument("--admin", required=True, type=_hostname)
    parser.add_argument("--host-address", required=True, type=ipaddress.ip_address)
    parser.add_argument("--access-team", required=True, type=_access_team)
    args = parser.parse_args()
    results = run_checks(
        args.apex, args.www, args.admin, str(args.host_address), args.access_team
    )
    for result in results:
        status = "PASS" if result.passed else "FAIL"
        suffix = f": {result.detail}" if result.detail else ""
        print(f"{status}: {result.name}{suffix}")
    return 0 if all(result.passed for result in results) else 1

if __name__ == "__main__":
    raise SystemExit(main())
