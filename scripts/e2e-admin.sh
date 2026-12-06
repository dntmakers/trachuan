#!/usr/bin/env bash

admin_pid=""
admin_start() {
  : "${tmp_dir:?}"
  local ready_timeout="${E2E_ADMIN_READY_TIMEOUT:-60}" urls
  if [[ ! "$ready_timeout" =~ ^[1-9][0-9]?$ ]] || (( ready_timeout > 60 )); then
    echo "e2e: invalid admin readiness timeout" >&2
    return 1
  fi
  mkdir -m 700 "$tmp_dir/admin-state"
  : > "$tmp_dir/admin-ready"
  (cd "$tmp_dir" && exec ./adminportalfixture -listen 127.0.0.1:0 -control 127.0.0.1:0 \
    -state-dir admin-state) >"$tmp_dir/admin-ready" 2>"$tmp_dir/admin.log" &
  admin_pid=$!
  urls=$(python3 - "$tmp_dir/admin-ready" "$admin_pid" "$ready_timeout" <<'PY'
import http.client
import json
import os
import re
import signal
import subprocess
import sys
import time

class Deadline(Exception):
    pass

def expired(*_):
    raise Deadline()

def check_owners(ports, pid):
    for port in ports:
        result = subprocess.run(['lsof', '-nP', '-iTCP:' + str(port), '-sTCP:LISTEN', '-t'],
                                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
        if result.returncode != 0 or result.stdout.strip() != str(pid):
            sys.exit('e2e: admin ports not owned by fixture')

signal.signal(signal.SIGALRM, expired)
signal.setitimer(signal.ITIMER_REAL, int(sys.argv[3]))
pid = int(sys.argv[2])
try:
    while True:
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            sys.exit('e2e: admin fixture exited')
        with open(sys.argv[1], encoding='utf-8') as f:
            line = f.readline()
        if line.endswith('\n'):
            try:
                value = json.loads(line)
                urls = [value['url'], value['control']]
                if set(value) != {'url', 'control'} or len(set(urls)) != 2:
                    raise ValueError()
                ports = []
                for url in urls:
                    match = re.fullmatch(r'http://127\.0\.0\.1:([1-9][0-9]{0,4})', url)
                    if not match or int(match[1]) > 65535:
                        raise ValueError()
                    ports.append(int(match[1]))
            except (ValueError, TypeError, KeyError):
                sys.exit('e2e: invalid admin readiness')
            check_owners(ports, pid)
            try:
                connection = http.client.HTTPConnection('127.0.0.1', ports[0], timeout=1)
                connection.request('GET', '/allowlist')
                response = connection.getresponse()
                ready = response.status == 200
                connection.close()
            except (OSError, http.client.HTTPException):
                ready = False
            if ready:
                check_owners(ports, pid)
                os.kill(pid, 0)
                print(*urls)
                break
        time.sleep(0.1)
except Deadline:
    sys.exit('e2e: admin fixture did not start')
PY
) || return 1
  read -r E2E_ADMIN_URL E2E_ADMIN_CONTROL_URL <<< "$urls"
  export E2E_ADMIN_URL E2E_ADMIN_CONTROL_URL
}

admin_stop() {
  if [[ -n "$admin_pid" ]]; then
    local stop_timeout="${E2E_ADMIN_STOP_TIMEOUT:-15}" deadline failed=0
    if [[ ! "$stop_timeout" =~ ^[1-9][0-9]?$ ]] || (( stop_timeout > 60 )); then
      stop_timeout=15
    fi
    if jobs -pr | grep -Fxq "$admin_pid"; then
      kill -TERM "$admin_pid" 2>/dev/null || true
    fi
    deadline=$((SECONDS + stop_timeout))
    while jobs -pr | grep -Fxq "$admin_pid"; do
      if (( SECONDS >= deadline )); then
        kill -KILL "$admin_pid" 2>/dev/null || true
        failed=1
        break
      fi
      sleep 0.1
    done
    wait "$admin_pid" || failed=1
    admin_pid=""
    if (( failed )); then
      echo "e2e: admin fixture cleanup failed" >&2
      return 1
    fi
  fi
}
