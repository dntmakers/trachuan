import json_parse
import yaml
import os
from pathlib import Path
import re
import subprocess
import sys


KEY = re.compile(r'^go-[^-]+-[^-]+-([a-z0-9-]+)-[0-9a-f]{64}-[0-9a-f]{40}$')
SAVED_KEY = re.compile(re.escape('go-${{ runner.os }}-${{ runner.arch }}-') + '([a-z0-9-]+)' +
                       re.escape("-${{ hashFiles('go.sum') }}-${{ github.sha }}"))
SAVERS = ('actions/cache@', 'actions/cache/save@')
WORKFLOWS = Path(__file__).resolve().parents[2] / '.github/workflows'


def pages(text):
    decoder = json_parse.decoder()
    while text.strip():
        page, end = decoder.raw_decode(text.lstrip())
        yield from page['actions_caches']
        text = text.lstrip()[end:]


def live_jobs(workflows):
    names = set()
    for path in sorted(workflows.glob('*.yml')):
        for job in yaml.safe_load(path.read_text())['jobs'].values():
            for step in job.get('steps', []):
                key = step.get('with', {}).get('key', '')
                if not step.get('uses', '').startswith(SAVERS) or not key.startswith('go-'):
                    continue
                for leg in job.get('strategy', {}).get('matrix', {}).get('include', [{}]):
                    expanded = key
                    for name, value in leg.items():
                        expanded = expanded.replace('${{ matrix.%s }}' % name, str(value))
                    match = SAVED_KEY.fullmatch(expanded)
                    if not match:
                        raise ValueError(f'{path.name}: unreadable Go cache key {expanded}')
                    names.add(match.group(1))
    if not names:
        raise ValueError(f'no Go cache is saved under {workflows}')
    return names


def select(caches, live):
    groups = {}
    for cache in {cache['id']: cache for cache in caches}.values():
        match = KEY.fullmatch(cache['key'])
        if match:
            job = match.group(1)
            group = (cache['key'].rsplit('-', 2)[0], cache['ref'])
            groups.setdefault((job in live, group), []).append(cache)
    return [cache['id'] for (kept, _), group in groups.items()
            for cache in sorted(group, key=lambda c: (c['created_at'], c['id']), reverse=True)[int(kept):]]


def listing(endpoint):
    result = subprocess.run(['gh', 'api', '--paginate', endpoint], check=True, capture_output=True, text=True)
    return list(pages(result.stdout))


def report(label, caches):
    print(f"{label}: {len(caches)} caches, {sum(cache['size_in_bytes'] for cache in caches)} bytes", flush=True)


def main():
    if len(sys.argv) == 3 and sys.argv[1] == 'select':
        print(*select(list(pages(Path(sys.argv[2]).read_text())), live_jobs(WORKFLOWS)), sep='\n')
        return
    live = live_jobs(WORKFLOWS)
    endpoint = f"repos/{os.environ['GITHUB_REPOSITORY']}/actions/caches"
    caches = listing(endpoint)
    report('Before', caches)
    for cache_id in select(caches, live):
        subprocess.run(['gh', 'api', '--method', 'DELETE', f'{endpoint}/{cache_id}'], check=True)
    report('After', listing(endpoint))


if __name__ == '__main__':
    main()
