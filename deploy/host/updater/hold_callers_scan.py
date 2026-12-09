import ast
from pathlib import Path

from .hold_callers_calls import Module
from .hold_callers_outline import Outline
from .hold_callers_text import SAFE


SCANNER = ('hold_callers_calls.py', 'hold_callers_flow.py', 'hold_callers_outline.py', 'hold_callers_registry.py',
           'hold_callers_scan.py', 'hold_callers_text.py')


def _resolver(modules):
    stems = {}
    for module in modules:
        stems.setdefault(module.rsplit('/', 1)[-1], []).append(module)

    def resolve(importer, dotted):
        stem = dotted.rsplit('.', 1)[-1]
        if not stem:
            return None
        directory = importer.rsplit('/', 1)[0] if '/' in importer else ''
        local = (directory + '/' if directory else '') + stem
        if local in modules:
            return local
        found = stems.get(stem, [])
        return found[0] if len(found) == 1 else None
    return resolve


def _properties(outlines, returns):
    return {name for module, outline in outlines.items() for qualified, name in outline.properties.items()
            if (module, qualified) in returns}


def _constant(value):
    if isinstance(value, ast.Dict):
        return {key.value: item.value if isinstance(item, ast.Constant) else None
                for key, item in zip(value.keys, value.values) if isinstance(key, ast.Constant)}
    if isinstance(value, (ast.Tuple, ast.List)):
        return tuple(item.value for item in value.elts if isinstance(item, ast.Constant))
    return None


def vocabulary_of(trees):
    found = {}
    for tree in trees:
        for node in tree.body:
            if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
                if node.targets[0].id in ('EDGE_UNITS', 'CANONICAL', 'PRIVATE'):
                    found[node.targets[0].id] = _constant(node.value) or {}
    canonical, private = found.get('CANONICAL', {}), found.get('PRIVATE', ())
    holds = {name for name in canonical.values() if isinstance(name, str)}
    holds |= {kind + '-hold' for kind in (*canonical, *private) if isinstance(kind, str)}
    return {'edges': frozenset(found.get('EDGE_UNITS', {})), 'holds': frozenset(holds)}


def production_vocabulary(root):
    root = Path(root)
    found = vocabulary_of(ast.parse((root / name).read_text()) for name in (
        'updater/deploy_host_caddy.py', 'updater/deploy_ingress_holds.py'))
    return dict(found, volumes=frozenset(path.stem for path in (root / 'quadlet').glob('*.volume')))


def scan_sources(sources, tracked, vocabulary):
    trees = {file[:-len('.py')] if file.endswith('.py') else file: ast.parse(code) for file, code in sources.items()}
    resolve = _resolver(set(trees))
    outlines = {}
    for module, tree in trees.items():
        outline = Outline(module, resolve)
        outline.visit(tree)
        outlines[module] = outline
    signatures = {(module, qualified): found for module, outline in outlines.items()
                  for qualified, found in outline.functions.items()}
    for module, outline in outlines.items():
        for qualified in outline.classes:
            signatures.setdefault((module, qualified), signatures.get((module, qualified + '.__init__'),
                                                                      ([], [], 'args', 'kwargs')))
    names = {qualified.rsplit('.', 1)[-1] for outline in outlines.values()
             for qualified in [*outline.functions, *outline.classes]}
    package = {'removers': {}, 'remover_names': set(), 'aliases': {}, 'names': names, 'signatures': signatures,
               'tracked': tracked, 'safe': SAFE, 'returns': set(), 'return_names': set(), 'hold_properties': set(),
               'exported': {}, 'vocabulary': vocabulary, 'values': {}, 'classes': {}}
    for module, outline in outlines.items():
        for qualified in outline.classes:
            package['classes'].setdefault(qualified.split('.')[-1], set()).add(module)
    exported = {}
    while True:
        modules = {}
        for module, tree in trees.items():
            imported = {local: exported.get(source, {}).get(name, set())
                        for local, (source, name) in outlines[module].imported.items()}
            modules[module] = Module(module, tree, outlines[module], package, imported).run()
        removers = {}
        for found in modules.values():
            for identity, parameters in found.removers.items():
                removers.setdefault(identity, set()).update(parameters)
        for module, outline in outlines.items():
            for qualified in outline.classes:
                if (module, qualified + '.__init__') in removers:
                    removers[(module, qualified)] = removers[(module, qualified + '.__init__')]
        aliases = {(module, name): alias for module, found in modules.items() for name, alias in found.aliases.items()
                   if '.' not in name}
        returns = set().union(*(found.returns for found in modules.values()))
        current = {module: {name: {kind for kind in kinds if not kind.startswith('param:')}
                            for name, kinds in found.scopes[()].items()} for module, found in modules.items()}
        values = {module: {name: value for name, value in found.constants[()].items() if value is not None}
                  for module, found in modules.items()}
        state = (removers, aliases, returns, current, values)
        if state == (package['removers'], package['aliases'], package['returns'], exported, package['values']):
            return set().union(*(found.report() for found in modules.values()))
        package.update(removers=removers, aliases=aliases, returns=returns,
                       remover_names={qualified.rsplit('.', 1)[-1] for _, qualified in removers},
                       return_names={qualified.rsplit('.', 1)[-1] for _, qualified in returns},
                       hold_properties=_properties(outlines, returns), values=values)
        exported = current
        package['exported'] = current


def sources_under(root):
    root = Path(root)
    return {str(path.relative_to(root)): path.read_text() for path in sorted(root.rglob('*.py'))
            if '__pycache__' not in path.parts and not path.name.endswith('_test.py') and path.name not in SCANNER}
