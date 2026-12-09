LEGACY_CUTOFF = {'vn': '20261118_2'}
DECISION_FIELDS = ('eval_report_sha256', 'previous_report_sha256', 'findings_sha256', 'identity_sha256', 'changes_sha256')


def older_shape_allowed(country, rel):
    cutoff = LEGACY_CUTOFF.get(country)
    return cutoff is not None and rel == cutoff


def has_decision(run):
    return any(field in run for field in DECISION_FIELDS)


def first_signing_allowed(country, rel, run):
    return has_decision(run) or older_shape_allowed(country, rel)


def require_status_country(country):
    if country != 'vn':
        raise ValueError('public status does not serve country ' + str(country))
