import os
from pathlib import Path
import tempfile
import unittest


class LocalVerifierTest(unittest.TestCase):
    def test_explicit_kind_controls_cli_identity(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            binary = root / 'corpus'
            binary.write_text('#!/bin/sh\nprintf "%s\\n" "$@" > "$(dirname "$6")/argv"\nexec /bin/cat "$6"\n')
            binary.chmod(0o700)
            manifest, bundle = root / 'manifest', root / 'bundle'
            bundle.write_bytes(b'{}')
            for kind, data, identity in (('law', b'{"country":"vn","rel":"20990101_1"}', 'vn'),
                                         ('frameworks', b'{"rel":"20990101_1"}', 'frameworks')):
                with self.subTest(kind=kind):
                    manifest.write_bytes(data)
                    local_verifier(str(binary), kind)(manifest, bundle, '', '', '', '')
                    self.assertEqual((root / 'argv').read_text().splitlines(),
                                     ['release-input', 'verify', identity, '20990101_1',
                                      '--manifest', str(manifest), '--bundle', str(bundle)])
            for kind in (None, '', 'other'):
                with self.subTest(kind=kind), self.assertRaises(ValueError):
                    local_verifier(str(binary), kind)
            with self.assertRaises(TypeError):
                local_verifier(str(binary))

    def test_frameworks_verifier_refuses_law_signature_and_altered_bytes(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            binary, manifest, bundle = root / 'corpus', root / 'manifest', root / 'bundle'
            manifest.write_bytes(b'{"rel":"20990101_1"}')
            bundle.write_bytes(b'law signer')
            binary.write_text('#!/bin/sh\n[ "$(/bin/cat "$8")" = "frameworks signer" ] || exit 1\nexec /bin/cat "$6"\n')
            binary.chmod(0o700)
            verifier = local_verifier(str(binary), 'frameworks')
            with self.assertRaises(ValueError):
                verifier(manifest, bundle, '', '', '', '')
            bundle.write_bytes(b'frameworks signer')
            verifier(manifest, bundle, '', '', '', '')
            binary.write_text("#!/bin/sh\nprintf '{}'\n")
            with self.assertRaises(ValueError):
                local_verifier(str(binary), 'frameworks')(manifest, bundle, '', '', '', '')

    def test_rejects_replaced_executable_after_construction(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            binary = root / 'corpus'
            binary.write_text('#!/bin/sh\nexit 1\n')
            binary.chmod(0o700)
            verifier = local_verifier(str(binary), 'law')
            replacement = root / 'replacement'
            replacement.write_text('#!/bin/sh\nexec /bin/cat "$6"\n')
            replacement.chmod(0o700)
            replacement.replace(binary)
            manifest, bundle = root / 'manifest', root / 'bundle'
            manifest.write_bytes(b'{"country":"vn","rel":"20990101_1"}')
            bundle.write_bytes(b'{}')
            with self.assertRaises(ValueError):
                verifier(manifest, bundle, '', '', '', '')

    def test_rejects_final_component_replaced_by_symlink(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            binary = root / 'corpus'
            binary.write_text('#!/bin/sh\nexec /bin/cat "$6"\n')
            binary.chmod(0o700)
            verifier = local_verifier(str(binary), 'law')
            binary.rename(root / 'old')
            binary.symlink_to(root / 'old')
            manifest, bundle = root / 'manifest', root / 'bundle'
            manifest.write_bytes(b'{"country":"vn","rel":"20990101_1"}')
            bundle.write_bytes(b'{}')
            with self.assertRaises(ValueError):
                verifier(manifest, bundle, '', '', '', '')

    def test_ancestor_replaced_by_symlink_is_refused(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            parent = root / 'bin'
            parent.mkdir()
            binary = parent / 'corpus'
            binary.write_text('#!/bin/sh\nexec /bin/cat "$6"\n')
            binary.chmod(0o700)
            verifier = local_verifier(str(binary), 'law')
            parent.rename(root / 'old')
            parent.symlink_to(root / 'old', target_is_directory=True)
            manifest, bundle = root / 'manifest', root / 'bundle'
            manifest.write_bytes(b'{"country":"vn","rel":"20990101_1"}')
            bundle.write_bytes(b'{}')
            with self.assertRaises(ValueError):
                verifier(manifest, bundle, '', '', '', '')

    def test_output_and_exit_must_both_match(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            binary = root / 'corpus'
            manifest = root / 'manifest.json'
            bundle = root / 'bundle.json'
            manifest.write_bytes(b'{"country":"vn","rel":"20990101_1"}')
            bundle.write_bytes(b'{}')
            for script, accepted in (("printf '%s' '{\"country\":\"vn\",\"rel\":\"20990101_1\"}'", True),
                                     ("printf '{}'", False),
                                     ("printf '%s' '{\"country\":\"vn\",\"rel\":\"20990101_1\"}'; exit 1", False)):
                binary.write_text('#!/bin/sh\n' + script + '\n')
                binary.chmod(0o700)
                verifier = local_verifier(str(binary), 'law')
                if accepted:
                    verifier(manifest, bundle, '', '', '', '')
                else:
                    with self.assertRaises(ValueError):
                        verifier(manifest, bundle, '', '', '', '')

    def test_rejects_checkout_and_non_executable_binary(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            binary = root / 'corpus'
            binary.write_text('')
            with self.assertRaises(ValueError):
                local_verifier(str(binary), 'law')
            binary.chmod(0o700)
            (root / '.git').mkdir()
            with self.assertRaises(ValueError):
                local_verifier(str(binary), 'law')

    def test_refuses_nonregular_file_and_symlink_in_ancestor(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            fifo = root / 'fifo'
            os.mkfifo(fifo, 0o700)
            with self.assertRaises(ValueError):
                local_verifier(str(fifo), 'law')
            binary = root / 'corpus'
            binary.write_text('#!/bin/sh\nexit 0\n')
            binary.chmod(0o700)
            alias = root / 'alias'
            alias.symlink_to(root, target_is_directory=True)
            with self.assertRaises(ValueError):
                local_verifier(str(alias / 'corpus'), 'law')

    def test_rejects_symlink_and_relative_binary(self):
        from local_verifier import local_verifier
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory).resolve() / 'corpus'
            binary.write_text('')
            binary.chmod(0o700)
            link = binary.parent / 'link'
            link.symlink_to(binary)
            for path in (str(link), 'corpus'):
                with self.assertRaises(ValueError):
                    local_verifier(path, 'law')


if __name__ == '__main__':
    unittest.main()
