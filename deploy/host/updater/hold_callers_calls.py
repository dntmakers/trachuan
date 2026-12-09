import ast

from .hold_callers_flow import Flow
from .hold_callers_text import (COPYING, DYNAMIC, EDGE_NAMES, HOLD_HELPERS, HOLD_NAMES, HOLD_VALUED, MODULES, OPENERS,
                                 PATH_KEYWORDS, PATHS, REMOVING, WRITING, fold, is_hold_path, is_state_path, read_flags,
                                 read_mode, text, tracked, verbs)


class Module(Flow):
    def reset(self):
        super().reset()
        self.stated, self.written = set(), set()

    def report(self):
        return self.found | {(self.module + '.py', function, 'state-removal') for function in self.stated & self.written}

    def note(self, kinds):
        if kinds & HOLD_VALUED:
            self.flag('hold')
        if 'unit' in kinds:
            self.flag('edge')
        if 'state' in kinds:
            self.stated.add(self.current())

    def referenced(self, name):
        for role in tracked(name, self.package['tracked']):
            self.flag('tracked')
            self.flag('role:' + role)

    def tokens(self, value):
        if value is not None:
            for verb in verbs(value):
                self.flag('token:' + verb)

    def knows(self, owner):
        return (owner in {name.split('.')[-1] for name in self.outline.classes} or owner in self.outline.renamed.values()
                or bool(set(self.outline.packages.values()) & self.package['classes'].get(owner, set())))

    def method(self, receiver, name):
        for key in self.package['tracked']:
            owner, _, method = key.rpartition('.')
            if method == name and owner and self.knows(owner):
                resolved = self.made(receiver)
                if resolved is None or resolved == owner or resolved not in self.package['classes']:
                    self.referenced(key)

    def made(self, receiver):
        if isinstance(receiver, ast.Call) and isinstance(receiver.func, (ast.Name, ast.Attribute)):
            name = receiver.func.id if isinstance(receiver.func, ast.Name) else receiver.func.attr
            name = self.outline.renamed.get(name, name)
            return name if name in self.package['classes'] else None
        if not isinstance(receiver, ast.Name):
            return None
        if receiver.id in ('self', 'cls') and self.owner():
            return self.owner().split('.')[-1]
        if receiver.id in self.outline.classes or receiver.id in self.outline.imported:
            return self.outline.renamed.get(receiver.id, receiver.id)
        return self.outline.instances.get(('.'.join(self.qual), receiver.id))

    def visit_Name(self, node):
        if isinstance(node.ctx, ast.Load):
            self.note(self.kinds_of(node.id))
            self.tokens(self.env().get(node.id))
            if node.id not in self.outline.bound:
                self.referenced(self.outline.renamed.get(node.id, node.id))

    def visit_Attribute(self, node):
        if isinstance(node.ctx, ast.Load):
            kinds = set(self.attributes.get(text(node), set()))
            if is_hold_path(node) or node.attr in self.package['hold_properties'] or node.attr in HOLD_NAMES:
                kinds.add('hold')
            if node.attr in EDGE_NAMES:
                kinds.add('unit')
            if is_state_path(node):
                kinds.add('state')
            if self.owner():
                kinds |= self.carried.get(self.owner(), {}).get(text(node), set())
            if isinstance(node.value, ast.Name) and node.value.id in self.outline.packages:
                kinds |= self.package['exported'].get(self.outline.packages[node.value.id], {}).get(node.attr, set())
            self.note(kinds)
            self.tokens(self.env().get(text(node)))
            if not is_hold_path(node):
                self.referenced(node.attr)
                self.method(node.value, node.attr)
        self.generic_visit(node)

    def visit_Constant(self, node):
        if isinstance(node.value, str):
            self.note(self.folded(node, {}))
            self.tokens(node.value)
            if node.value.isidentifier() and '_' in node.value:
                self.referenced(node.value)

    def folding(self, node):
        self.note(self.folded(node, self.env()))
        self.tokens(fold(node, self.env()))
        self.generic_visit(node)

    visit_BinOp = visit_JoinedStr = visit_Subscript = folding

    def dynamic(self, node, name):
        if name in DYNAMIC:
            for argument in node.args[1:2] if name == 'getattr' else node.args[:1]:
                value = fold(argument, self.env())
                if isinstance(value, str):
                    self.referenced(value)
                    self.method(node.args[0] if name == 'getattr' else None, value)

    def bound(self, node, identity):
        parameters = self.package['removers'].get(identity)
        found = self.package['signatures'].get(identity)
        arguments = [*node.args, *(keyword.value for keyword in node.keywords)]
        if found is None or any(isinstance(item, ast.Starred) for item in node.args) or any(
                keyword.arg is None for keyword in node.keywords):
            return arguments
        positional, keywords, vararg, kwarg = found
        chosen = [item for index, item in enumerate(node.args)
                  if (positional[index] if index < len(positional) else vararg) in parameters]
        chosen += [keyword.value for keyword in node.keywords
                   if (keyword.arg if keyword.arg in positional or keyword.arg in keywords else kwarg) in parameters]
        return chosen

    def text_method(self, node, name):
        receiver = node.func.value if isinstance(node.func, ast.Attribute) else None
        return name in PATHS and receiver is not None and text(receiver) not in MODULES and (
            len(node.args) != 1 or bool(node.keywords))

    def targets_of(self, node, name, identity, passed):
        arguments = [*node.args, *(keyword.value for keyword in node.keywords)]
        receiver = node.func.value if isinstance(node.func, ast.Attribute) else None
        if passed:
            return arguments
        if self.package['removers'].get(identity):
            return self.bound(node, identity)
        if name in REMOVING and not self.text_method(node, name):
            if receiver is None or text(receiver) in MODULES or text(receiver) in self.outline.packages:
                if any(isinstance(item, ast.Starred) for item in node.args):
                    return arguments
                return [*node.args[:PATHS.get(name, 1)], *(k.value for k in node.keywords if k.arg in PATH_KEYWORDS)]
            return [receiver, *arguments]
        return []

    def written_to(self, node, name):
        receiver = node.func.value if isinstance(node.func, ast.Attribute) else None
        keywords = {keyword.arg: keyword.value for keyword in node.keywords}
        if name in COPYING:
            return [node.args[1] if len(node.args) > 1 else keywords.get('dst')]
        if name in WRITING:
            if receiver is not None and text(receiver) not in MODULES:
                return [receiver]
            return [node.args[0] if node.args else keywords.get('path')]
        if name != 'open':
            return []
        mode = keywords.get('mode', keywords.get('flags'))
        if receiver is not None and text(receiver) == 'os':
            flags = node.args[1] if len(node.args) > 1 else mode
            read = flags is not None and read_flags(flags, self.expression)
            return [] if read else [node.args[0] if node.args else keywords.get('path')]
        if receiver is not None and text(receiver) not in OPENERS:
            return [] if read_mode(node.args[0] if node.args else mode, self.env()) else [receiver]
        target = node.args[0] if node.args else keywords.get('file')
        return [] if read_mode(node.args[1] if len(node.args) > 1 else mode, self.env()) else [target]

    def named(self, node):
        env = self.env()
        if fold(node, env) is not None:
            return True
        if isinstance(node, ast.BinOp) and isinstance(node.op, ast.Div):
            return fold(node.right, env) is not None
        if isinstance(node, ast.Call) and self.callee(node.func)[0] in ('join', 'joinpath') and node.args:
            return fold(node.args[-1], env) is not None
        return False

    def mark(self, kinds):
        for kind in kinds:
            if kind.startswith('param:'):
                _, qualified, name = kind.split(':')
                self.removers.setdefault((self.module, qualified), set()).add(name)

    def visit_Call(self, node):
        self.note(self.folded(node, self.env()))
        self.tokens(fold(node, self.env()))
        name, identity, receiver_kinds = self.callee(node.func)
        receiver = node.func.value if isinstance(node.func, ast.Attribute) else None
        arguments = [*node.args, *(keyword.value for keyword in node.keywords)]
        self.note(self.returned(node))
        self.dynamic(node, name)
        kinds = set(receiver_kinds)
        for argument in arguments:
            kinds |= self.mentions(argument)
        passed = any(self.removing_value(argument) for argument in arguments)
        direct = name in REMOVING and not self.text_method(node, name)
        helper = bool(self.package['removers'].get(identity))
        removing = passed or direct or helper
        fallback = not removing and self.removes(name, identity, receiver is not None)
        chosen = self.targets_of(node, name, identity, passed)
        chosen_kinds = set()
        for item in chosen:
            chosen_kinds |= self.mentions(item)
        if receiver is not None and receiver in chosen:
            chosen_kinds |= receiver_kinds
        written = [item for item in self.written_to(node, name) if item is not None]
        if name == 'clear' and (node.args or node.keywords):
            first = node.args[0] if node.args else node.keywords[0].value
            if not (isinstance(fold(first, self.env()), str) and fold(first, self.env()) != 'deploy'):
                self.flag('clear')
                self.flag('hold')
            self.mark(kinds)
        general = kinds if (passed or direct or fallback) else chosen_kinds
        if name in HOLD_HELPERS or ((removing or fallback) and general & HOLD_VALUED) or any(
                self.mentions(item) & HOLD_VALUED for item in written):
            self.flag('remove')
            self.flag('hold')
        bulk = chosen if (passed or direct) else []
        if any(not self.named(item) for item in (*bulk, *written)):
            self.written.add(self.current())
        if removing:
            self.mark(chosen_kinds)
        self.generic_visit(node)
