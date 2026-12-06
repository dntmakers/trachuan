import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import ts from 'typescript';

const source = ts.createSourceFile('openapi.ts', readFileSync(new URL('../gen/openapi.ts', import.meta.url), 'utf8'), ts.ScriptTarget.Latest, true);
const names = new Set(['ChangesResult', 'ChangeDocumentAdded', 'ChangeDocumentRemoved', 'ChangeDocumentValidity', 'ChangeProvisionText', 'ChangeDocumentKey']);
const found = new Set();
function visit(node) {
  if (ts.isPropertySignature(node) && node.name && names.has(node.name.getText(source))) {
    const name = node.name.getText(source);
    found.add(name);
    function check(child) {
      assert.ok(!ts.isIndexSignatureDeclaration(child), `${name} contains an index signature`);
      ts.forEachChild(child, check);
    }
    check(node);
  }
  ts.forEachChild(node, visit);
}
visit(source);
assert.deepEqual(found, names);
