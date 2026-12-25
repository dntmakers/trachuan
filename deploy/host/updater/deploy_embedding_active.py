import functools
from pathlib import Path

from .deploy_embedding_module import MODULE_LIMIT, parse_module
from .deploy_io import read_json_bytes


@functools.lru_cache(maxsize=None)
def active_registry():
    path = Path(__file__).with_name('deploy_embedding_registry.py')
    return parse_module(read_json_bytes(path, 'embedding registry module', MODULE_LIMIT))
