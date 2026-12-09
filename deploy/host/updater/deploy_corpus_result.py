from datetime import datetime, timezone

from .deploy_activation_record import ALERTS
from .deploy_result import Result, overflow_receipt


class ReleaseResult(Result):
    def __init__(self, paths, clock, name='release', integrity=list, host=None):
        super().__init__(paths.result.with_name(name + '.json'), paths.log.with_name(name + '.log'),
                         lambda: datetime.fromtimestamp(clock(), timezone.utc).isoformat().replace('+00:00', 'Z'), host=host)
        self.integrity = integrity

    def overflow(self, value=None):
        codes = (value or {}).get('integrity', [])
        safe = [code for code in codes if isinstance(code, str) and code in ALERTS] if isinstance(codes, list) else []
        return overflow_receipt(self.started, self.clock(), self.previous, None, list(dict.fromkeys(safe)))

    def write(self, status, step, message, digest=None, manifest=None, mode=None):
        manifest = manifest or {}
        finished = self.clock()
        waiting = self.previous.get('waiting_since')
        waiting_hash = self.previous.get('waiting_manifest_hash', self.previous.get('manifest_hash'))
        if status == 'waiting':
            waiting = waiting if waiting is not None and waiting_hash == digest else finished
            waiting_hash = digest
        elif status in ('ok', 'current', 'verified'):
            waiting, waiting_hash = None, None
        value = dict(status=status, step=step, message=self.led(message), manifest_hash=digest,
                     release=manifest.get('rel'), rel=manifest.get('rel'), mode=mode,
                     sequence=manifest.get('sequence'), extensions=manifest.get('extensions'),
                     started_at=self.started, finished_at=finished,
                     waiting_since=waiting, waiting_manifest_hash=waiting_hash if waiting else None,
                     integrity=self.integrity(),
                     last_success_at=finished if status in ('ok', 'verified', 'current')
                     else self.previous.get('last_success_at'))
        self.publish(value)
        self.previous = value
