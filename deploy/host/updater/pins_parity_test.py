from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from updater import deploy_image_pins as image_pins


HOST = Path(__file__).resolve().parents[1]
BASH = shutil.which('bash')
DIGEST = 'sha256:' + 'a' * 64
START = 'for key in SERVER_IMAGE WEB_IMAGE QUERYEMBED_IMAGE CADDY_IMAGE POSTGRES_IMAGE CLOUDFLARED_IMAGE; do\n'
END = ' [[ -n ${!key} ]] || refuse "missing $key"\ndone\n'
NAMES = ('SERVER_IMAGE', 'WEB_IMAGE', 'QUERYEMBED_IMAGE', 'CADDY_IMAGE', 'POSTGRES_IMAGE')
VALID = b''.join(b'%s=example.test/%s@%s\n' % (name.encode(), name.lower().encode(), DIGEST.encode()) for name in NAMES)


def shell_reader():
    script = (HOST / 'render-units.sh').read_text()
    start = script.index(START)
    end = script.index(END, start) + len(END)
    return ('set -euo pipefail\npins=$1\nrefuse() { printf "refused" >&2; exit 65; }\n' + script[start:end] +
            'for key in SERVER_IMAGE WEB_IMAGE QUERYEMBED_IMAGE CADDY_IMAGE POSTGRES_IMAGE CLOUDFLARED_IMAGE; do\n'
            ' printf "%s=%s\\0" "$key" "${!key}"\ndone\n')


class PinsParityTest(unittest.TestCase):
    def shell(self, path):
        result = subprocess.run([BASH, '-c', shell_reader(), 'pins', str(path)], capture_output=True)
        if result.returncode == 65:
            return None
        self.assertEqual(result.returncode, 0, result.stderr)
        values = {}
        for item in result.stdout.split(b'\0')[:-1]:
            key, _, value = item.partition(b'=')
            if value:
                values[key.decode()] = value.decode('utf-8', 'surrogateescape')
        return values

    def python(self, path):
        try:
            return image_pins.read_pins(path)
        except ValueError:
            return None

    def test_render_units_and_read_pins_accept_the_same_files_with_the_same_values(self):
        line = b'SERVER_IMAGE=example.test/server_image@' + DIGEST.encode()
        connector = b'CLOUDFLARED_IMAGE=example.test/tunnel@' + DIGEST.encode() + b'\n'
        cases = {
            'canonical': VALID,
            'reordered with comments and blank lines': b'# pins\n\n' + b'\n'.join(reversed(VALID.splitlines())) + b'\n\n',
            'no final newline': VALID.rstrip(b'\n'),
            'optional connector': VALID + connector,
            'crlf': VALID.replace(b'\n', b'\r\n'),
            'blank line with a carriage return': VALID + b'\r\n',
            'line of spaces': VALID + b'   \n',
            'vertical tab separator': VALID.replace(b'\n', b'\x0b', 1),
            'form feed separator': VALID.replace(b'\n', b'\x0c', 1),
            'next line separator': VALID.replace(b'\n', b'\xc2\x85', 1),
            'line separator': VALID.replace(b'\n', ' '.encode(), 1),
            'trailing space': VALID.replace(b'\n', b' \n', 1),
            'space before the key': b' ' + VALID,
            'space after the key': VALID.replace(b'SERVER_IMAGE=', b'SERVER_IMAGE =', 1),
            'space before the value': VALID.replace(b'SERVER_IMAGE=', b'SERVER_IMAGE= ', 1),
            'export prefix': b'export ' + VALID,
            'double quoted': VALID.replace(line, b'SERVER_IMAGE="' + line.split(b'=', 1)[1] + b'"'),
            'leading quote only': VALID.replace(line, b'SERVER_IMAGE="' + line.split(b'=', 1)[1]),
            'empty value': VALID.replace(line, b'SERVER_IMAGE='),
            'bare digest': VALID.replace(line, b'SERVER_IMAGE=' + DIGEST.encode()),
            'digest without its prefix': VALID.replace(DIGEST.encode(), b'a' * 64, 1),
            'two at signs': VALID.replace(line, b'SERVER_IMAGE=a@b@' + DIGEST.encode()),
            'upper case digest': VALID.replace(DIGEST.encode(), DIGEST.upper().encode(), 1),
            'upper case hex only': VALID.replace(DIGEST.encode(), ('sha256:' + 'A' * 64).encode(), 1),
            'short digest': VALID.replace(DIGEST.encode(), DIGEST[:-1].encode(), 1),
            'non-ascii repository': VALID.replace(b'example.test/server_image', 'exämple.test/server'.encode(), 1),
            'invalid utf-8 repository': VALID.replace(b'example.test/server_image', b'ex\xffmple.test/server', 1),
            'nul byte': VALID.replace(b'example.test/server_image', b'example.test/ser\0ver_image', 1),
            'duplicate': VALID + line + b'\n',
            'unknown key': VALID + b'OTHER_IMAGE=example.test/other@' + DIGEST.encode() + b'\n',
            'lower case key': VALID.replace(b'SERVER_IMAGE', b'server_image', 1),
            'no separator': VALID + b'SERVER_IMAGE\n',
            'empty key': VALID + b'=example.test/x@' + DIGEST.encode() + b'\n',
            'comment after a space': VALID + b' # note\n',
        }
        for name in NAMES:
            cases['missing ' + name] = b''.join(item + b'\n' for item in VALID.splitlines() if not item.startswith(name.encode()))
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'images.env'
            for label, data in cases.items():
                with self.subTest(label):
                    path.write_bytes(data)
                    self.assertEqual(self.python(path), self.shell(path))
            path.write_bytes(VALID)
            self.assertIsNotNone(self.shell(path))


if __name__ == '__main__':
    unittest.main()
