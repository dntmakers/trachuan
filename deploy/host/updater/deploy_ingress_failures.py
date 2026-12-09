class FenceIncomplete(Exception):
    def __init__(self, message, failures):
        self.failures = tuple(failures)
        super().__init__('%s: %s' % (message, '; '.join(describe(failure, repr(failure)) for failure in self.failures)))


def fold_note(error, note):
    notes = getattr(error, '__notes__', None)
    if notes is None:
        notes = error.__notes__ = []
    if type(notes) is list:
        notes.append(note)


def notes(error):
    found = getattr(error, '__notes__', None)
    return [note for note in found if type(note) is str] if type(found) is list else []


def describe(error, text=None):
    text = str(error) if text is None else text
    return '; '.join(([text] if text else []) + notes(error))
