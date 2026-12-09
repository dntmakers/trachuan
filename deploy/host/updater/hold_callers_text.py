import ast
import builtins
import re


HOLD_TEXT = 'deploy-hold'
HOLD_SUFFIX = '-hold'
HOLD_NAMES = frozenset(('CANONICAL', 'PUBLIC_FILES', 'LEGACY_FILES'))
HOLD_PLACEHOLDER = re.compile(r'(?:%s|%\(\w+\)s|\{[^{}]*\})(-.*)')
HOLD_VALUED = frozenset(('hold', 'named'))
STATE_TEXT = 'srv/trachuan/state'
STATE_ATTRIBUTES = frozenset(('holds_state',))
STATE_NAMES = frozenset(('STATE',))
EDGE_NAMES = frozenset(('EDGE_UNITS',))
EDGE_EXCLUSIONS = tuple(re.compile(pattern) for pattern in (r'\.(json|caddy)$', r'^caddy-(permit|start-owed)'))
VOLUME_FORMS = ('', '.volume', '-volume', '-volume.service')
STOPPING = frozenset(('stop', 'kill', 'disable', 'rm', 'restart'))
STARTING = frozenset(('start', 'restart', 'enable'))
VERBS = STOPPING | STARTING
COMMANDS = frozenset(('systemctl', 'podman', 'busctl'))
ESCAPES = {'_2d': '-', '_2e': '.', '_40': '@'}
HOLD_HELPERS = frozenset(('unlink_hold', 'remove_hold', 'clear_hold', 'clear_canonical', 'clear_private', 'reconcile_holds'))
REMOVING = HOLD_HELPERS | frozenset(('remove', 'unlink', 'rmtree', 'rename', 'renames', 'replace', 'removedirs', 'rmdir',
                                     'truncate'))
PATHS = {'rename': 2, 'replace': 2, 'renames': 2}
PATH_KEYWORDS = frozenset(('path', 'src', 'dst'))
WRITING = frozenset(('write_bytes', 'write_text', 'touch', 'chmod', 'fchmod', 'lchmod', 'ftruncate'))
COPYING = frozenset(('copyfile', 'copy', 'copy2', 'move', 'copytree'))
OPENERS = frozenset(('io', 'codecs'))
READ_FLAGS = frozenset(('O_RDONLY', 'O_NOFOLLOW', 'O_NONBLOCK', 'O_DIRECTORY', 'O_CLOEXEC', 'O_NOCTTY', 'O_PATH',
                        'O_SEARCH'))
DYNAMIC = frozenset(('getattr', 'methodcaller', 'attrgetter'))
UNSAFE_BUILTINS = DYNAMIC | frozenset(('setattr', 'delattr', 'exec', 'eval', 'compile', '__import__', 'vars', 'globals',
                                       'locals'))
PASSING = frozenset(('Path', 'PurePath', 'str', 'fspath', 'join', 'joinpath', 'with_name', 'with_suffix', 'resolve',
                     'absolute', 'expanduser', 'realpath', 'abspath', 'normpath', 'SimpleNamespace', 'dict', 'tuple',
                     'list', 'namedtuple'))
MODULES = frozenset(('os', 'shutil'))
OPAQUE = frozenset(('exists', 'is_file', 'is_dir', 'is_symlink', 'isinstance', 'len', 'bool', 'any', 'all', 'stat',
                    'lstat', 'fstat', 'sha256', 'hexdigest', 'S_ISREG', 'S_ISDIR', 'S_ISLNK', 'S_IMODE'))
SAFE = OPAQUE | frozenset((
    'readlink', 'read_text', 'read_bytes', 'read', 'fdopen', 'close', 'fsync', 'listdir', 'scandir', 'iterdir', 'glob',
    'rglob', 'link', 'symlink', 'mkdir', 'makedirs', 'chown', 'fchown', 'utime', 'write', 'tuple', 'list', 'set',
    'frozenset', 'dict', 'sorted', 'str', 'repr', 'print', 'items', 'keys', 'values', 'get', 'join', 'format',
    'startswith', 'endswith', 'index', 'count', 'Path', 'append', 'add', 'extend', 'update', 'encode', 'decode', 'dumps',
    'loads', 'hasattr', 'zip', 'enumerate', 'max', 'min', 'int', 'next', 'iter', 'map', 'filter', 'reversed', 'reverse',
    'range', 'type', 'id', 'hash', 'with_name', 'with_suffix', 'relative_to', 'resolve', 'fullmatch', 'match', 'search',
    'split', 'rsplit', 'strip', 'partition', 'lower', 'upper', 'copy', 'deepcopy', 'fspath', 'basename', 'dirname',
    'abspath', 'realpath', 'normpath', 'sum', 'bytes', 'add_argument', 'add_parser', 'add_subparsers', 'SimpleNamespace',
    'ValueError', 'OSError', 'RuntimeError', 'KeyError', 'TypeError', 'FileNotFoundError', 'FileExistsError',
    'PermissionError', 'SystemExit', 'open')) | (frozenset(dir(builtins)) - UNSAFE_BUILTINS)


def text(node):
    return ast.unparse(node)


def is_hold_path(node):
    return isinstance(node, ast.Attribute) and node.attr == 'hold' and text(node.value).split('.')[-1] == 'paths'


def is_state_path(node):
    if isinstance(node, ast.Attribute) and node.attr == 'parent' and is_hold_path(node.value):
        return True
    return isinstance(node, ast.Attribute) and node.attr in STATE_ATTRIBUTES and text(node.value).split('.')[-1] == 'paths'


def _strings(value):
    return value if isinstance(value, tuple) else (value,)


def hold_text(value):
    return any(item in (HOLD_TEXT, HOLD_SUFFIX) or item.endswith('/' + HOLD_TEXT) for item in _strings(value))


def state_text(value):
    return any(STATE_TEXT in item for item in (*_strings(value), '/'.join(_strings(value))))


def _parts(value):
    return [part.rsplit('/', 1)[-1] for item in _strings(value) for part in item.split()]


def _hold_part(part, holds):
    placeholder = HOLD_PLACEHOLDER.fullmatch(part)
    suffix = placeholder.group(1) if placeholder else part
    ending = suffix.startswith('-') and (suffix == HOLD_SUFFIX or any(name.endswith(suffix) for name in holds))
    return part in holds or ending


def named_text(value, vocabulary):
    return any(_hold_part(part, vocabulary['holds']) for part in _parts(value))


def edge_token(part, vocabulary):
    part = re.sub('|'.join(ESCAPES), lambda match: ESCAPES[match.group(0)], part)
    volumes = {name + form for name in vocabulary.get('volumes', ()) for form in VOLUME_FORMS}
    if part.rsplit('/', 1)[-1] in volumes or any(pattern.search(part) for pattern in EDGE_EXCLUSIONS):
        return False
    return bool(vocabulary['edges'] & set(re.split(r'[-./@:]', part)))


def unit_text(value, vocabulary):
    return any(edge_token(part, vocabulary) for item in _strings(value) for part in item.split())


def verbs(value):
    if isinstance(value, tuple):
        return {part for item in value for part in (item, *item.split()) if part in VERBS}
    words = value.split() if isinstance(value, str) else []
    return set(words) & VERBS if len(words) == 1 or COMMANDS & set(words) else set()


def _bound(node, env):
    if node is None:
        return None
    if isinstance(node, ast.Constant) and type(node.value) is int:
        return node.value
    if isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.USub):
        inner = _bound(node.operand, env)
        return -inner if isinstance(inner, int) else ValueError
    return ValueError


def _subscript(node, env):
    value = fold(node.value, env)
    if value is None:
        return None
    if isinstance(node.slice, ast.Slice):
        parts = [_bound(part, env) for part in (node.slice.lower, node.slice.upper, node.slice.step)]
        return None if ValueError in parts else value[slice(*parts)]
    index = _bound(node.slice, env)
    if index is ValueError or index is None:
        return None
    try:
        return value[index]
    except IndexError:
        return None


def _call(node, env):
    if not isinstance(node.func, ast.Attribute) or node.keywords:
        return None
    base = fold(node.func.value, env)
    arguments = [fold(argument, env) for argument in node.args]
    if not isinstance(base, str) or any(argument is None for argument in arguments):
        return None
    if node.func.attr == 'join' and len(arguments) == 1 and isinstance(arguments[0], tuple):
        return base.join(arguments[0])
    if node.func.attr == 'format' and all(isinstance(argument, str) for argument in arguments):
        return base.format(*arguments)
    if node.func.attr in ('lower', 'upper', 'strip', 'lstrip', 'rstrip') and not arguments:
        return getattr(base, node.func.attr)()
    return None


def fold(node, env):
    if isinstance(node, ast.Constant):
        return node.value if isinstance(node.value, str) else None
    if isinstance(node, ast.Name):
        return env.get(node.id)
    if isinstance(node, ast.Attribute):
        return env.get(text(node))
    if isinstance(node, (ast.Tuple, ast.List)):
        parts = [fold(element, env) for element in node.elts]
        return tuple(parts) if all(isinstance(part, str) for part in parts) else None
    if isinstance(node, ast.JoinedStr):
        parts = [fold(value.value if isinstance(value, ast.FormattedValue) else value, env) for value in node.values]
        bare = all(not isinstance(value, ast.FormattedValue) or value.format_spec is None for value in node.values)
        return ''.join(parts) if bare and all(isinstance(part, str) for part in parts) else None
    if isinstance(node, ast.BinOp):
        left, right = fold(node.left, env), fold(node.right, env)
        if isinstance(node.op, ast.Add) and left is not None and type(left) is type(right):
            return left + right
        if isinstance(node.op, ast.Mod) and isinstance(left, str) and right is not None:
            try:
                return left % right
            except (TypeError, ValueError):
                return None
        return None
    if isinstance(node, ast.Subscript):
        return _subscript(node, env)
    if isinstance(node, ast.Call):
        return _call(node, env)
    return None


def read_flags(node, lookup, depth=0):
    if depth > 8:
        return False
    if isinstance(node, ast.IfExp):
        return read_flags(node.body, lookup, depth + 1) and read_flags(node.orelse, lookup, depth + 1)
    if isinstance(node, ast.BinOp) and isinstance(node.op, ast.BitOr):
        return read_flags(node.left, lookup, depth + 1) and read_flags(node.right, lookup, depth + 1)
    if isinstance(node, ast.Attribute):
        return node.attr in READ_FLAGS
    if isinstance(node, ast.Name):
        found = lookup(node.id)
        return node.id in READ_FLAGS or (found is not None and read_flags(found, lookup, depth + 1))
    if isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id == 'getattr' and len(node.args) >= 2:
        named = node.args[1].value if isinstance(node.args[1], ast.Constant) else None
        return named in READ_FLAGS and all(read_flags(rest, lookup, depth + 1) for rest in node.args[2:])
    return False


def read_mode(node, env):
    if node is None:
        return True
    mode = fold(node, env)
    return isinstance(mode, str) and not any(letter in mode for letter in 'wax+')


def targets(node):
    if isinstance(node, (ast.Tuple, ast.List)):
        for element in node.elts:
            yield from targets(element)
    elif isinstance(node, ast.Starred):
        yield from targets(node.value)
    else:
        yield node


def signature(node, method):
    arguments = node.args
    positional = [argument.arg for argument in [*getattr(arguments, 'posonlyargs', []), *arguments.args]]
    if method and positional[:1] in (['self'], ['cls']):
        positional = positional[1:]
    return (positional, [argument.arg for argument in arguments.kwonlyargs],
            arguments.vararg.arg if arguments.vararg else None, arguments.kwarg.arg if arguments.kwarg else None)


def local_names(node):
    arguments = node.args
    names = {argument.arg for argument in (*getattr(arguments, 'posonlyargs', []), *arguments.args, *arguments.kwonlyargs,
                                           arguments.vararg, arguments.kwarg) if argument is not None}
    declared = set()
    pending = list(node.body) if isinstance(node.body, list) else [node.body]
    while pending:
        child = pending.pop()
        if isinstance(child, (ast.Global, ast.Nonlocal)):
            declared.update(child.names)
        elif isinstance(child, ast.Name) and isinstance(child.ctx, (ast.Store, ast.Del)):
            names.add(child.id)
        elif isinstance(child, (ast.Import, ast.ImportFrom)):
            names.update((alias.asname or alias.name).split('.')[0] for alias in child.names)
        elif isinstance(child, ast.ExceptHandler) and child.name:
            names.add(child.name)
        if isinstance(child, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            names.add(child.name)
            pending.extend(child.decorator_list)
            continue
        if isinstance(child, (ast.Lambda, ast.ListComp, ast.SetComp, ast.DictComp, ast.GeneratorExp)):
            continue
        pending.extend(ast.iter_child_nodes(child))
    return frozenset(names - declared)


def parameter_names(found):
    positional, keywords, vararg, kwarg = found
    return [*positional, *keywords, *(name for name in (vararg, kwarg) if name)]


def tracked(name, names):
    return {role for key, role in names.items() if name == key or (key.endswith('*') and name.startswith(key[:-1]))}
