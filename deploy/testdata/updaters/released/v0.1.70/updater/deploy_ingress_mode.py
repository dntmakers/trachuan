import hashlib
import json


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()


VERIFY, ACTIVATE = b'verify\n', b'activate\n'


def ref(data):
    return dict(sha256=hashlib.sha256(data).hexdigest(), bytes=len(data))


def root(before, after):
    return canonical(dict(version=1, kind='work', effects=[dict(kind='file', target='deploy-mode', before=ref(before), after=ref(after))])) + b'\n'


def objects():
    return dict(verify=VERIFY, activate=ACTIVATE, forward=root(VERIFY, ACTIVATE), inverse=root(ACTIVATE, VERIFY))


def objects_refs():
    return {name: ref(data) for name, data in objects().items()}


FORWARD = objects_refs()['forward']['sha256']
INVERSE = objects_refs()['inverse']['sha256']
