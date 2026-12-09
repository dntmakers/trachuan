import ast

from .hold_callers_text import (DYNAMIC, EDGE_NAMES, HOLD_NAMES, HOLD_VALUED, MODULES, OPAQUE, PASSING, REMOVING,
                                 STATE_NAMES, WRITING, fold, hold_text, is_hold_path, is_state_path, named_text,
                                 parameter_names, state_text, targets, text, unit_text)

KEPT = frozenset(('hold', 'named', 'state', 'unit'))


ALIASED = REMOVING | WRITING | DYNAMIC | frozenset(('clear', 'open'))


class Flow(ast.NodeVisitor):
    def __init__(self, module, tree, outline, package, imported):
        self.module, self.tree, self.outline, self.package, self.imported = module, tree, outline, package, imported
        self.scopes, self.constants, self.attributes, self.carried, self.aliases = {(): {}}, {(): {}}, {}, {}, {}
        self.expressions, self.bodies, self.class_values, self.cached, self.revision = {}, [], {}, (None, None), 0
        self.found, self.removers, self.returns = set(), {}, set()
        self.qual, self.functions = [], []
        values = package.get('values', {})
        self.base = {local: values.get(source, {}).get(name) for local, (source, name) in outline.imported.items()}
        for local, module in outline.packages.items():
            self.base.update({local + '.' + name: value for name, value in values.get(module, {}).items()})

    def size(self):
        return (sum(len(kinds) for names in self.scopes.values() for kinds in names.values()),
                sum(len(names) for names in self.constants.values()), sum(len(kinds) for kinds in self.attributes.values()),
                sum(value is not None for names in self.class_values.values() for value in names.values()),
                sum(len(kinds) for names in self.carried.values() for kinds in names.values()), len(self.aliases),
                sum(len(names) for names in self.removers.values()), len(self.returns))

    def reset(self):
        self.found = set()

    def run(self):
        while True:
            before = self.size()
            self.reset()
            self.visit(self.tree)
            if self.size() == before:
                return self

    def current(self):
        named = [name for name in self.functions if not name.endswith('<lambda>')]
        return named[-1] if named else '<module>'

    def flag(self, kind):
        self.found.add((self.module + '.py', self.current(), kind))

    def owner(self):
        return self.outline.owner(self.qual)

    def local(self, name, depth):
        return depth > 0 and name in self.outline.locals.get(self.functions[depth - 1], ())

    def body(self):
        return self.bodies[-1][0] if self.bodies and self.bodies[-1][1] == len(self.functions) else None

    def env(self):
        key = (tuple(self.functions), tuple(self.qual), self.body(), self.revision)
        if self.cached[0] != key:
            self.cached = (key, self.merged())
        return self.cached[1]

    def merged(self):
        merged = dict(self.base)
        for owner, names in self.class_values.items():
            merged.update({owner.split('.')[-1] + '.' + name: value for name, value in names.items()})
        if self.owner() in self.class_values:
            for prefix in ('self.', 'cls.', ''):
                if prefix or self.body() == self.owner():
                    merged.update({prefix + name: value for name, value in self.class_values[self.owner()].items()})
        for depth in range(len(self.functions) + 1):
            if depth:
                for name in self.outline.locals.get(self.functions[depth - 1], ()):
                    merged.pop(name, None)
            merged.update(self.constants.get(tuple(self.functions[:depth]), {}))
        return {name: value for name, value in merged.items() if value is not None}

    def expression(self, name):
        for depth in range(len(self.functions), -1, -1):
            scope = self.expressions.get(tuple(self.functions[:depth]), {})
            if name in scope:
                return scope[name]
            if self.local(name, depth):
                return None
        return None

    def flow(self, node):
        full = self.mentions(node)
        return {kind for kind in full if not kind.startswith('param:')} | {
            kind for kind in self.mentions(node, True) if kind.startswith('param:')}

    def kinds_of(self, name):
        kinds = set(self.imported.get(name, ()))
        if name in HOLD_NAMES:
            kinds.add('hold')
        if name in EDGE_NAMES:
            kinds.add('unit')
        if name in STATE_NAMES:
            kinds.add('state')
        for depth in range(len(self.functions), -1, -1):
            kinds |= self.scopes.get(tuple(self.functions[:depth]), {}).get(name, set())
            if self.local(name, depth):
                break
        return kinds

    def walk(self, node, values=False):
        yield node
        if isinstance(node, ast.Call):
            name = self.callee(node.func)[0]
            if name in OPAQUE or (values and name not in PASSING):
                return
        for child in ast.iter_child_nodes(node):
            yield from self.walk(child, values)

    def folded(self, node, env):
        value = fold(node, env)
        if value is None:
            return set()
        words = self.package['vocabulary']
        return {kind for kind, found in (('hold', hold_text(value)), ('named', named_text(value, words)),
                                         ('state', state_text(value)), ('unit', unit_text(value, words))) if found}

    def mentions(self, node, values=False):
        kinds, env = set(), self.env()
        for child in self.walk(node, values):
            kinds |= self.folded(child, env)
            if isinstance(child, ast.Name):
                kinds |= self.kinds_of(child.id)
            elif isinstance(child, ast.Attribute):
                if is_hold_path(child) or 'hold' in self.attributes.get(text(child), ()):
                    kinds.add('hold')
                if is_state_path(child):
                    kinds.add('state')
                kinds |= self.attributes.get(text(child), set()) - {'hold'}
                if self.owner():
                    kinds |= self.carried.get(self.owner(), {}).get(text(child), set())
                if isinstance(child.value, ast.Name) and child.value.id in self.outline.packages:
                    module = self.outline.packages[child.value.id]
                    kinds |= self.package['exported'].get(module, {}).get(child.attr, set())
                if isinstance(child.ctx, ast.Load) and child.attr in self.package['hold_properties']:
                    kinds.add('hold')
            elif isinstance(child, ast.Call):
                kinds |= self.returned(child)
        return kinds

    def returned(self, node):
        name, identity, receiver = self.callee(node.func)
        kinds = set()
        module = isinstance(node.func, ast.Attribute) and text(node.func.value) in MODULES
        if identity in self.package['returns'] or (identity is None and not module and name in self.package['return_names']):
            kinds.add('hold')
        return kinds

    def store(self, name, kinds):
        if kinds:
            self.scopes.setdefault(tuple(self.functions), {}).setdefault(name, set()).update(kinds)

    def constant(self, name, value):
        scope = self.constants.setdefault(tuple(self.functions), {})
        before = scope.get(name, self)
        if name in scope and scope[name] != value:
            scope[name] = None
        elif name not in scope:
            scope[name] = value
        self.revision += scope[name] is not before

    def bind(self, target, kinds, alias, value=None):
        for leaf in targets(target):
            if isinstance(leaf, ast.Name) and self.body() is not None:
                for prefix in ('self.', 'cls.', self.body().split('.')[-1] + '.'):
                    if kinds & KEPT:
                        self.attributes.setdefault(prefix + leaf.id, set()).update(kinds & KEPT)
                names = self.class_values.setdefault(self.body(), {})
                folded = fold(value, self.env()) if value is not None and leaf is target else None
                before = names.get(leaf.id, self)
                names[leaf.id] = folded if names.get(leaf.id, folded) == folded else None
                self.revision += names[leaf.id] is not before
            elif isinstance(leaf, ast.Name):
                self.store(leaf.id, kinds)
                if leaf is target:
                    self.constant(leaf.id, fold(value, self.env()) if value is not None else None)
                    scope = self.expressions.setdefault(tuple(self.functions), {})
                    scope[leaf.id] = value if scope.get(leaf.id, value) is value else None
                if alias:
                    self.aliases[leaf.id] = alias
            elif isinstance(leaf, ast.Attribute):
                if kinds & KEPT:
                    self.attributes.setdefault(text(leaf), set()).update(kinds & KEPT)
                carried = {kind for kind in kinds if kind.startswith('param:')}
                if carried and self.owner() and text(leaf.value) == 'self':
                    self.carried.setdefault(self.owner(), {}).setdefault(text(leaf), set()).update(carried)
                if alias:
                    self.aliases[text(leaf)] = alias

    def identity(self, node):
        return self.outline.identity(self.qual, node)

    def callee(self, node):
        if isinstance(node, (ast.Name, ast.Attribute)) and text(node) in self.aliases:
            name, receiver = self.aliases[text(node)]
            return name, None, receiver
        identity = self.identity(node)
        if identity is not None and identity in self.package['aliases']:
            name, receiver = self.package['aliases'][identity]
            return name, identity, receiver
        if isinstance(node, ast.Name):
            return self.outline.renamed.get(node.id, node.id), identity, set()
        if isinstance(node, ast.Attribute):
            return node.attr, identity, self.mentions(node.value)
        return None, None, set()

    def removes(self, name, identity, method):
        if name in REMOVING or identity in self.package['removers']:
            return True
        return (method and identity is None and name in self.package['remover_names'] and name not in self.package['safe']
                and not name.startswith('__'))

    def removing_value(self, node):
        if not isinstance(node, (ast.Name, ast.Attribute)):
            return False
        name, identity, _ = self.callee(node)
        return name in REMOVING or bool(self.package['removers'].get(identity))

    def assigned(self, targets_, value):
        alias = None
        if isinstance(value, (ast.Name, ast.Attribute)):
            name, identity, receiver = self.callee(value)
            if name in ALIASED or name in self.package['tracked'] or self.package['removers'].get(identity):
                alias = (name, receiver)
        kinds = self.flow(value)
        for target in targets_:
            self.bind(target, kinds, alias, value)

    def enter(self, qualified, node):
        arguments = node.args
        positional = [*getattr(arguments, 'posonlyargs', []), *arguments.args]
        pairs = [*zip(positional[len(positional) - len(arguments.defaults):], arguments.defaults),
                 *zip(arguments.kwonlyargs, arguments.kw_defaults)]
        defaults = {argument.arg: self.flow(default) for argument, default in pairs if default is not None}
        self.functions.append(qualified)
        scope = self.scopes.setdefault(tuple(self.functions), {})
        for name in parameter_names(self.outline.functions[qualified]):
            scope.setdefault(name, set()).add('param:%s:%s' % (qualified, name))
            scope[name].update(kind for kind in defaults.get(name, ()) if not kind.startswith('param:'))
        self.generic_visit(node)
        self.functions.pop()

    def visit_ClassDef(self, node):
        self.qual.append(node.name)
        self.bodies.append(('.'.join(self.qual), len(self.functions)))
        self.generic_visit(node)
        self.bodies.pop()
        self.qual.pop()

    def visit_FunctionDef(self, node):
        self.qual.append(node.name)
        self.enter('.'.join(self.qual), node)
        self.qual.pop()

    visit_AsyncFunctionDef = visit_FunctionDef

    def visit_Lambda(self, node):
        self.enter('.'.join([*self.qual, '<lambda>']), node)

    def visit_Return(self, node):
        if node.value is not None and self.mentions(node.value, True) & HOLD_VALUED and self.functions:
            self.returns.add((self.module, self.functions[-1]))
        self.generic_visit(node)

    def visit_ImportFrom(self, node):
        if self.outline.resolve(self.module, node.module or '') is None:
            for alias in node.names:
                if alias.name in ALIASED:
                    self.aliases[alias.asname or alias.name] = (alias.name, set())
        self.generic_visit(node)

    def visit_Assign(self, node):
        self.assigned(node.targets, node.value)
        self.generic_visit(node)

    def visit_AnnAssign(self, node):
        if node.value is not None:
            self.assigned([node.target], node.value)
        self.generic_visit(node)

    def visit_AugAssign(self, node):
        self.bind(node.target, self.flow(node.value), None)
        if isinstance(node.target, ast.Name) and self.body() is None:
            self.constant(node.target.id, None)
        self.generic_visit(node)

    def visit_NamedExpr(self, node):
        self.assigned([node.target], node.value)
        self.generic_visit(node)

    def visit_For(self, node):
        self.bind(node.target, self.flow(node.iter), None)
        self.generic_visit(node)

    visit_AsyncFor = visit_For

    def visit_comprehension(self, node):
        self.bind(node.target, self.flow(node.iter), None)
        self.generic_visit(node)

    def visit_withitem(self, node):
        if node.optional_vars is not None:
            self.bind(node.optional_vars, self.flow(node.context_expr), None)
        self.generic_visit(node)
