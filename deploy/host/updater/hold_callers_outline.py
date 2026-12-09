import ast

from .hold_callers_text import local_names, signature


def _decorated(node, name):
    return any((isinstance(item, ast.Name) and item.id == name) or (isinstance(item, ast.Attribute) and item.attr == name)
               for item in node.decorator_list)


class Outline(ast.NodeVisitor):
    def __init__(self, module, resolve):
        self.module, self.resolve, self.qual = module, resolve, []
        self.functions, self.classes, self.properties = {}, set(), {}
        self.imported, self.packages, self.bound, self.renamed = {}, {}, set(), {}
        self.instances, self.locals = {}, {}

    def visit_Name(self, node):
        if isinstance(node.ctx, ast.Store):
            self.bound.add(node.id)

    def visit_Assign(self, node):
        made = node.value.func if isinstance(node.value, ast.Call) else None
        name = made.id if isinstance(made, ast.Name) else made.attr if isinstance(made, ast.Attribute) else None
        for target in node.targets:
            if name is not None and isinstance(target, ast.Name):
                self.instances[('.'.join(self.qual), target.id)] = self.renamed.get(name, name)
        self.generic_visit(node)

    def visit_arg(self, node):
        self.bound.add(node.arg)

    def visit_ClassDef(self, node):
        self.classes.add('.'.join([*self.qual, node.name]))
        self.qual.append(node.name)
        self.generic_visit(node)
        self.qual.pop()

    def visit_FunctionDef(self, node):
        owner = '.'.join(self.qual)
        qualified = '.'.join([*self.qual, node.name])
        self.functions[qualified] = signature(node, owner in self.classes)
        self.locals[qualified] = local_names(node)
        if _decorated(node, 'property'):
            self.properties[qualified] = node.name
        self.qual.append(node.name)
        self.generic_visit(node)
        self.qual.pop()

    visit_AsyncFunctionDef = visit_FunctionDef

    def visit_Lambda(self, node):
        self.functions['.'.join([*self.qual, '<lambda>'])] = signature(node, False)
        self.locals['.'.join([*self.qual, '<lambda>'])] = local_names(node)
        self.generic_visit(node)

    def visit_Import(self, node):
        for alias in node.names:
            found = self.resolve(self.module, alias.name)
            if found is not None:
                self.packages[alias.asname or alias.name] = found

    def visit_ImportFrom(self, node):
        source = self.resolve(self.module, node.module) if node.module else None
        for alias in node.names:
            local = alias.asname or alias.name
            self.renamed[local] = alias.name
            if source is not None:
                self.imported[local] = (source, alias.name)
                continue
            module = self.resolve(self.module, ((node.module or '') + '.' + alias.name).lstrip('.'))
            if module is not None:
                self.packages[local] = module

    def identity(self, qual, node):
        if isinstance(node, ast.Name):
            for depth in range(len(qual), -1, -1):
                qualified = '.'.join([*qual[:depth], node.id])
                if qualified in self.functions or qualified in self.classes:
                    return (self.module, qualified)
            return self.imported.get(node.id)
        if isinstance(node, ast.Attribute):
            base = ast.unparse(node.value)
            owner = self.owner(qual)
            if base in ('self', 'cls') and owner:
                return (self.module, owner + '.' + node.attr)
            if base in self.packages:
                return (self.packages[base], node.attr)
            if base in self.classes:
                return (self.module, base + '.' + node.attr)
        return None

    def owner(self, qual):
        for depth in range(len(qual), 0, -1):
            if '.'.join(qual[:depth]) in self.classes:
                return '.'.join(qual[:depth])
        return None
