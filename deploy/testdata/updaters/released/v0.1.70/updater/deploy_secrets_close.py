from .deploy_ingress_closing import reasons
from .deploy_ingress_edges import ClosingBlocked
from .deploy_io import CommandError, interrupt_of, interrupted
from .deploy_result import Result, ResultTooLarge
from .deploy_secret_scope import close_ingress
from .deploy_secrets_runtime import InvalidPassword


def failure_code(error):
    if isinstance(error, InvalidPassword):
        return 'InvalidPasswordForm'
    return error.code if isinstance(error, CommandError) and error.code else 'ReconcileError'


class SecretsClosing:
    def secure_ingress(self, names=None):
        names = self.default_names() if names is None else names
        late = None
        try:
            public = self.scope(names) == 'public'
        except Exception as error:
            public, late = True, error if interrupted(error) else None
        if public:
            try:
                close_ingress(self.host)
            except ClosingBlocked:
                if late is not None:
                    raise late
                raise
        if late is not None:
            raise late

    def run(self, force=False):
        try:
            return self.attempt(force)
        except ClosingBlocked as error:
            late = interrupt_of(error)
            if late is not None:
                raise late
            if isinstance(error.__context__, ResultTooLarge):
                raise error.__context__
            return self.block(error)

    def closing_after(self, text, action, *arguments):
        try:
            return action(*arguments)
        except ClosingBlocked as blocked:
            blocked.original = text
            raise

    def failure_text(self, error):
        code = failure_code(error)
        if self.storage is None:
            code = 'InvalidSecretsState'
        elif isinstance(error, ValueError) and 'REPLACE' in self.rules['vault_id'].upper():
            code = 'PlaceholderVault'
        return self.name + ': ' + code

    def block(self, error):
        self.failed, self.withheld, self.reopen = True, None, None
        self.blocked = reasons(str(error), getattr(error, 'original', None))
        Result(self.host.paths.result.with_name('secrets.json'), self.host.paths.log, host=self.host).write(
            'failed', 'secrets', self.blocked, kind='withheld')
        return False
