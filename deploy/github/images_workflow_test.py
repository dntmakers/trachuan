import copy
import hashlib
import json
from pathlib import Path
import re
import unittest

import yaml


WORKFLOW = Path(__file__).resolve().parents[2] / '.github/workflows/images.yml'
JOB_HASHES = {
    'host-suite': '8aeed33e7661630ed741a675c5fe0fd7ae87acc7a25eab6977351920bcc83a87',
    'images': '196c34ab10320d66f9225d46dc7b3605b7c1dd629a9de81aaf8b0e9d102aa312',
    'release': '47e07f19dbf0929edb3639e9068e40f31b1e247dabbfb28fef0bb20f5f64e158',
}
PERMITTED = {
    'images': {
        'Push images and collect digests': '1a2b832e0beee5384fc206df054df66f8ab668889d35209d1a7f3376d032057c',
        'Attest server': 'd5404923583c6cd127609f6dec2a60b8b4e6bac99aee25ca4d469b527c144cfd',
        'Attest web': '6d4ad1ddbdc1f133bfbf784164124c53a2b1ff93ac6a0329fbb0583b7f3c5d1d',
        'Attest queryembed': 'a90f4c6eb4d98f9f6ff66230873bb8d72812f0854d310282e8dc7386ba635366',
        'Attest postgres': '904e228a68a732266098ff7d490acdcf46dd2389d4e4307e31f7e15b0b351fb7',
        'Record image references': '262496bd430f498a62211e2c1266220cd9c4aa158e29ce1a39de92f497e14ea2',
        'Log out of image registry': '0500828a0ed9832b1553eefa8443536bb068d05203b4542730e4ced27c39e1fc',
    },
    'release': {
        'Require successful main CI': 'a60c3bf772217e78b1b4bebe909c7c3f8b291c248a8ebca1cc4fdbe024fa99d3',
        'Build host bundle and manifest': 'a05e3cee4a710f7fb01a8b212d293d70a80de97dec6e92e87840c0b8b1d10919',
        'Sign, verify and publish release': '6a26e520d66232a8c583eda087074b956e1dd4c38af5710fc2da68b35ec71abc',
    },
}
CREDENTIAL = re.compile(r'\b(?:secrets\b|github\s*(?:\.\s*token\b|\[\s*[\'\"]token[\'\"]\s*\])|GITHUB_TOKEN\b)', re.I)


def fingerprint(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


def has_credential(value):
    if isinstance(value, dict):
        return any(has_credential(key) or has_credential(item) for key, item in value.items())
    if isinstance(value, list):
        return any(has_credential(item) for item in value)
    return isinstance(value, str) and bool(CREDENTIAL.search(value))


class ImagesWorkflowTest(unittest.TestCase):
    def setUp(self):
        self.workflow = yaml.safe_load(WORKFLOW.read_text())

    def check_credential_order(self):
        common = {key: self.workflow[key] for key in ('defaults', 'env', 'permissions', 'concurrency')
                  if key in self.workflow}
        jobs = self.workflow['jobs']
        self.assertEqual(set(jobs), set(JOB_HASHES))
        for name, job in jobs.items():
            exposed = has_credential(self.workflow.get('env', {})) or has_credential(
                {key: value for key, value in job.items() if key != 'steps'})
            seen = []
            for step in job.get('steps', []):
                exposed = exposed or has_credential(step)
                if exposed:
                    step_name = step.get('name', step.get('uses', '<unnamed>'))
                    actual = fingerprint(step)
                    self.assertEqual(actual, PERMITTED.get(name, {}).get(step_name),
                                     f'{name}: {step_name}: review permitted step hash {actual}')
                    self.assertNotIn(step_name, seen)
                    seen.append(step_name)
            self.assertEqual(seen, list(PERMITTED.get(name, {})), name)
            actual = fingerprint({'workflow': common, 'job': job})
            self.assertEqual(actual, JOB_HASHES[name], f'{name}: review job fingerprint {actual}')

    def test_credential_order(self):
        self.check_credential_order()

    def test_credential_order_rejects_unsafe_changes(self):
        original = self.workflow
        for mutation in ('installer', 'action', 'changed attestation', 'duplicate', 'job environment',
                         'workflow defaults', 'remove credential', 'reusable job'):
            with self.subTest(mutation=mutation):
                self.workflow = copy.deepcopy(original)
                jobs = self.workflow['jobs']
                steps = jobs['images']['steps']
                if mutation == 'installer':
                    release = jobs['release']['steps']
                    install = next(step for step in release if step.get('name') == 'Install signing and registry tools')
                    release.remove(install)
                    release.append(install)
                elif mutation == 'action':
                    steps.insert(-1, {'name': 'Unexpected action', 'uses': 'example/action@123'})
                elif mutation == 'changed attestation':
                    next(step for step in steps if step.get('name') == 'Attest server')['with']['push-to-registry'] = False
                elif mutation == 'duplicate':
                    steps.insert(-1, copy.deepcopy(steps[-2]))
                elif mutation == 'job environment':
                    jobs['images']['env']['TOKEN'] = '${{ secrets.TOKEN }}'
                elif mutation == 'workflow defaults':
                    self.workflow['defaults'] = {'run': {'shell': 'bash -c "apt install example; {0}"'}}
                elif mutation == 'remove credential':
                    push = next(step for step in steps if step.get('name') == 'Push images and collect digests')
                    push['env'].pop('GHCR_TOKEN')
                    push['run'] = push['run'].replace('$GHCR_TOKEN', '$TOKEN')
                else:
                    jobs['reusable'] = {'uses': 'example/repo/.github/workflows/job.yml@main', 'secrets': 'inherit'}
                with self.assertRaises(AssertionError):
                    self.check_credential_order()
        self.workflow = original
