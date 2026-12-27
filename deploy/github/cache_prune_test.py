import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest

import yaml

SCRIPT = Path(__file__).with_name('cache_prune.py')
WORKFLOWS = SCRIPT.parents[2] / '.github/workflows'
HASH = 'a' * 64


def saved_go_keys():
    keys = []
    for path in sorted(WORKFLOWS.glob('*.yml')):
        for job in yaml.safe_load(path.read_text())['jobs'].values():
            for step in job.get('steps', []):
                key = step.get('with', {}).get('key', '')
                if not step.get('uses', '').startswith(('actions/cache@', 'actions/cache/save@')):
                    continue
                if not key.startswith('go-'):
                    continue
                for leg in job.get('strategy', {}).get('matrix', {}).get('include', [{}]):
                    expanded = key
                    for name, value in leg.items():
                        expanded = expanded.replace('${{ matrix.%s }}' % name, str(value))
                    keys.append(expanded)
    return keys


def concrete(key, sha):
    for placeholder, value in (('runner.os', 'Linux'), ('runner.arch', 'X64'),
                               ("hashFiles('go.sum')", HASH), ('github.sha', sha)):
        key = key.replace('${{ %s }}' % placeholder, value)
    return key


def cache(id, key, date, ref='refs/heads/main'):
    return {'id': id, 'key': key, 'ref': ref, 'created_at': f'2026-11-{date:02}T00:00:00Z',
            'size_in_bytes': id * 10}


def select(caches, pages=None):
    with tempfile.TemporaryDirectory() as directory:
        listing = Path(directory) / 'listing.json'
        listing.write_text(''.join(json.dumps({'total_count': len(caches), 'actions_caches': page})
                                   for page in pages or [caches]))
        result = subprocess.run([sys.executable, str(SCRIPT), 'select', str(listing)],
                                capture_output=True, text=True, check=True)
    return sorted(int(line) for line in result.stdout.splitlines() if line)


class CachePruneTest(unittest.TestCase):
    def test_keeps_the_newest_copy_of_every_go_cache_the_workflows_save(self):
        keys = saved_go_keys()
        self.assertTrue(keys)
        caches = []
        for index, key in enumerate(keys):
            self.assertNotIn('matrix.', key)
            for copy, (date, sha) in enumerate(((1, 'b'), (2, 'c'))):
                caches.append(cache(index * 2 + copy + 1, concrete(key, sha * 40), date))
        self.assertEqual(select(caches), [index * 2 + 1 for index in range(len(keys))])

    def test_keeps_one_copy_per_ref_and_leaves_other_caches(self):
        key = saved_go_keys()[0]
        caches = [cache(1, concrete(key, 'b' * 40), 1), cache(2, concrete(key, 'c' * 40), 3),
                  cache(3, concrete(key, 'd' * 40), 2, 'refs/pull/1/merge'),
                  cache(4, 'golangci-lint.cache-Linux-2973-' + 'e' * 40, 1),
                  cache(5, 'golangci-lint.cache-Linux-2973-' + 'f' * 40, 2)]
        self.assertEqual(select(caches, [caches[:3], caches[1:]]), [1])

    def test_removes_every_copy_of_a_job_no_workflow_saves(self):
        caches = [cache(id, f'go-Linux-X64-{job}-{HASH}-{"b" * 40}', id)
                  for id, job in enumerate(('static', 'integration-integration', 'retired'), 1)]
        self.assertEqual(select(caches), [1, 2, 3])


class LiveJobsTest(unittest.TestCase):
    def live(self, text):
        import cache_prune
        with tempfile.TemporaryDirectory() as directory:
            Path(directory, 'ci.yml').write_text(text)
            return cache_prune.live_jobs(Path(directory))

    def workflow(self, key, matrix=''):
        return (f'jobs:\n  one:\n{matrix}    steps:\n      - uses: actions/cache/save@abc\n'
                f'        with:\n          key: {key}\n')

    def key(self, job):
        return "go-${{ runner.os }}-${{ runner.arch }}-" + job + "-${{ hashFiles('go.sum') }}-${{ github.sha }}"

    def test_expands_the_matrix(self):
        matrix = '    strategy:\n      matrix:\n        include:\n          - part: a\n          - part: b-c\n'
        self.assertEqual(self.live(self.workflow(self.key('x-${{ matrix.part }}'), matrix)), {'x-a', 'x-b-c'})

    def test_refuses_a_key_it_cannot_read_instead_of_pruning_its_job(self):
        for key in (self.key('x-${{ matrix.part }}'), self.key('x-${{ env.PART }}'), 'go-shared'):
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, 'cache key'):
                self.live(self.workflow(key))

    def test_refuses_to_prune_when_no_workflow_saves_a_go_cache(self):
        with self.assertRaisesRegex(ValueError, 'no Go cache'):
            self.live(self.workflow('native-x'))


if __name__ == '__main__':
    unittest.main()
