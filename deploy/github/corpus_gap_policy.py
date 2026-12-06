import hashlib
import json

from manifest import require_match
from gap_profile import DETECTORS, DETECTOR_HASHES, RECIPE_HASHES

SEVERITIES = ('blocking', 'review', 'info')
FINDINGS_SCHEMA_3 = 3
GAP_POLICY_KEYS = {'registry_sha256', 'migrations'}
GAP_MIGRATION_KEYS = {'name', 'kind', 'mode'}
STAGE_GAP_KEYS = {'stage', 'item_key', 'kind', 'detail', 'finding_key'}
FINDING_KEYS = {'key', 'detector', 'subject', 'discriminator', 'fingerprint', 'semantics',
                'severity', 'first_rel', 'status', 'carried'}
MIGRATION_SPECS = {'knowledge-stale/1': ('knowledge_stale', {'enforce', 'observe'})}
MIGRATION_REGISTRY_SHA256 = 'ef3a7507c746ea923cdfd5d36f220e185242185e610154e36fafdfbe968918b5'
GAP_KINDS = frozenset('ambiguous_tree_text appendix_registration_stale appendix_unavailable appendix_unreadable article_number_out_of_range article_sequence baseline_served chunk_omission consolidated_status_unordered consolidated_status_unresolved correction_evidence_unavailable detail_id_mismatch embedding_input_bytes_exceeded embedding_input_too_long empty_text eval_floor_failed eval_rejection_failed file_format_unsupported file_too_large image_content invalid_ancestry invalid_date invalid_source_data invalid_validity_interval knowledge_stale listing_only listing_unstable missing_attachment missing_commencement missing_effective_date multiple_commencement_sentences multiple_effect_articles named_document_ambiguous named_document_missing needs_ocr no_chunks no_text no_text_source no_tree not_found ocr_flagged ocr_label_flagged ocr_rejected ocr_waiver_stale override_target_missing partial_status_unexplained relation_anchor_ambiguous relation_article_unresolved relation_clause_unresolved relation_text_ambiguous_target relation_text_document_level relation_text_grammar relation_text_identity_conflict relation_text_local_number relation_text_mixed_verbs relation_text_multi_target relation_text_nested_scope relation_text_scope_rejected relation_text_source_incomplete relation_text_source_order relation_text_type_mismatch relation_text_unbalanced_quote relation_text_unlinked_target relation_text_unquoted_wording relation_text_unsupported_locator relation_text_yearless_number response_too_large scope_removed seed_article_missing source_identity_ambiguous source_provenance_missing source_replaced source_unavailable source_withdrawn_retained structure_uncertain summary_field_capped summary_outline_capped summary_row_capped table_text text_limit text_number_mismatch text_source_ambiguous tree_headings_only tree_headings_partial tree_text_partial tree_too_large unassigned unknown_node_kind unknown_relation_code unknown_status unknown_target unresolved_provision_relation withdrawn'.split())


def findings_hash(value):
    text = json.dumps(value, ensure_ascii=False, separators=(',', ':'))
    text = text.replace('<', '\\u003c').replace('>', '\\u003e').replace('&', '\\u0026')
    text = text.replace('\u2028', '\\u2028').replace('\u2029', '\\u2029')
    return 'sha256:' + hashlib.sha256(text.encode()).hexdigest()


def refuse_unsupported_gap_policy(run, findings=None):
    fields = ('gap_policy', 'effective_unaccepted_gaps', 'stage_gaps_sha256')
    run_has_policy = isinstance(run, dict) and any(isinstance(key, str) and key.lower() in fields for key in run)
    findings_have_policy = isinstance(findings, dict) and any(
        isinstance(key, str) and (key.lower() in ('gap_policy', 'stage_gaps') or
                                  key.lower() == 'schema' and value == FINDINGS_SCHEMA_3)
        for key, value in findings.items())
    bindings = findings.get('bindings') if isinstance(findings, dict) else None
    new_bindings = isinstance(bindings, dict) and any(
        isinstance(key, str) and key.lower() in ('stage_gaps_sha256', 'evidence_recipe_sha256') for key in bindings)
    if run_has_policy or findings_have_policy or new_bindings:
        raise ValueError('gap policy verification not supported yet')


def validate_schema3_shape(findings):
    def visit(value, path=()):
        if value is None:
            if path != ('stage_gaps', '*', 'finding_key'):
                raise ValueError('null schema 3 field')
        elif isinstance(value, str):
            try:
                value.encode('utf-8')
            except UnicodeEncodeError as exc:
                raise ValueError('invalid schema 3 Unicode') from exc
        elif type(value) is int:
            if not -(2**63) <= value < 2**63:
                raise ValueError('schema 3 integer exceeds int64')
        elif type(value) is bool:
            pass
        elif isinstance(value, list):
            for child in value:
                visit(child, path + ('*',))
        elif isinstance(value, dict):
            for key, child in value.items():
                visit(key)
                visit(child, path + (key,))
        else:
            raise ValueError('invalid schema 3 value')

    visit(findings)
    for field in ('new', 'gone', 'carried'):
        if not isinstance(findings.get(field), list) or any(not isinstance(item, str) for item in findings[field]):
            raise ValueError('invalid schema 3 finding key list')
    decisions = findings.get('unmatched')
    if not isinstance(decisions, list):
        raise ValueError('invalid unmatched decisions')
    for decision in decisions:
        if (not isinstance(decision, dict) or set(decision) != {'id', 'key', 'fingerprint', 'semantics', 'first_rel'} or
                any(not isinstance(decision[field], str) for field in ('id', 'key', 'fingerprint', 'first_rel')) or
                type(decision['semantics']) is not int):
            raise ValueError('invalid unmatched decision')


def check_gap_policy(value):
    if not isinstance(value, dict) or set(value) != GAP_POLICY_KEYS:
        raise ValueError('invalid findings gap policy fields')
    registry_hash = value['registry_sha256']
    require_match(r'[0-9a-f]{64}', registry_hash, 'migration registry hash')
    if registry_hash != MIGRATION_REGISTRY_SHA256:
        raise ValueError('migration registry hash mismatch')
    migrations = value['migrations']
    if not isinstance(migrations, list) or len(migrations) != 1:
        raise ValueError('invalid migration policy list')
    modes, previous = {}, ''
    for migration in migrations:
        if not isinstance(migration, dict) or set(migration) != GAP_MIGRATION_KEYS:
            raise ValueError('invalid migration policy entry')
        name, kind, mode = migration['name'], migration['kind'], migration['mode']
        if not isinstance(name, str):
            raise ValueError('invalid migration name')
        spec = MIGRATION_SPECS.get(name)
        if (name <= previous or spec is None or kind != spec[0] or
                not isinstance(mode, str) or mode not in spec[1] or kind in modes):
            raise ValueError('invalid or duplicate migration policy entry')
        previous, modes[kind] = name, mode
    return modes


def check_schema3_findings(findings, detectors, modes):
    validate_schema3_shape(findings)
    rows = findings['stage_gaps']
    if not isinstance(rows, list):
        raise ValueError('invalid stage gaps')
    for kind, mode in modes.items():
        entry = detectors.get(kind)
        severity = 'blocking' if mode == 'enforce' else 'review'
        if entry is None or entry['severity'] != severity:
            raise ValueError('missing or forged migration detector: ' + kind)
    known_findings = {}
    for finding in findings['findings']:
        subject = finding.get('subject') if isinstance(finding, dict) else None
        if (not isinstance(finding, dict) or set(finding) != FINDING_KEYS or
                any(not isinstance(finding.get(field), str) for field in ('key', 'detector', 'discriminator', 'fingerprint', 'first_rel')) or
                not finding['key'] or not finding['detector'] or finding.get('status') not in ('open', 'accepted') or
                finding.get('severity') not in SEVERITIES or type(finding.get('semantics')) is not int or
                finding['semantics'] < 1 or type(finding.get('carried')) is not bool or
                not isinstance(subject, dict) or set(subject) != {'type', 'fields'} or
                not isinstance(subject['type'], str) or not isinstance(subject['fields'], list) or
                any(not isinstance(field, str) for field in subject['fields'])):
            raise ValueError('invalid schema 3 finding fields')
        if finding['key'] in known_findings:
            raise ValueError('duplicate finding key')
        known_findings[finding['key']] = finding
    referenced, previous = set(), None
    for row in rows:
        if not isinstance(row, dict) or set(row) != STAGE_GAP_KEYS:
            raise ValueError('invalid stage gap fields')
        if (not isinstance(row['stage'], str) or row['stage'] not in ('discover', 'expand', 'fetch', 'extract', 'relate', 'chunk', 'embed', 'build', 'eval') or
                not isinstance(row['item_key'], str) or not row['item_key'] or
                not isinstance(row['kind'], str) or row['kind'] not in GAP_KINDS or
                not isinstance(row['detail'], str) or any('\x00' in row[field] for field in ('stage', 'item_key', 'kind', 'detail'))):
            raise ValueError('invalid stage gap row')
        ordering = tuple(row[field] for field in ('stage', 'item_key', 'kind', 'detail'))
        if previous is not None and ordering <= previous:
            raise ValueError('stage gap rows are not uniquely sorted')
        previous = ordering
        finding_key = row['finding_key']
        mode = modes.get(row['kind'])
        if mode is None:
            if finding_key is not None:
                raise ValueError('unmigrated stage gap has a finding key')
            continue
        if not isinstance(finding_key, str) or not finding_key:
            raise ValueError('migrated stage gap has no finding key')
        finding = known_findings.get(finding_key)
        key = findings_hash([row['kind'], 'stage_item', [row['stage'], row['item_key']], row['detail']])
        severity = 'blocking' if mode == 'enforce' else 'review'
        subject = finding.get('subject') if isinstance(finding, dict) else None
        if (finding is None or finding['detector'] != row['kind'] or
                not isinstance(subject, dict) or set(subject) != {'type', 'fields'} or
                subject['type'] != 'stage_item' or subject['fields'] != [row['stage'], row['item_key']] or
                finding['key'] != key or finding['discriminator'] != row['detail'] or
                finding['semantics'] != 2 or
                finding['severity'] != severity):
            raise ValueError('stage gap finding identity differs')
        referenced.add(finding_key)
    for finding in known_findings.values():
        mode = modes.get(finding['detector'])
        if mode is None:
            continue
        subject = finding.get('subject')
        severity = 'blocking' if mode == 'enforce' else 'review'
        identity = (isinstance(subject, dict) and set(subject) == {'type', 'fields'} and
                    subject['type'] == 'stage_item' and isinstance(subject['fields'], list) and
                    len(subject['fields']) == 2 and bool(finding['discriminator']) and not finding['carried'] and
                    finding['semantics'] == 2 and finding['severity'] == severity and
                    finding['key'] == findings_hash([finding['detector'], subject['type'], subject['fields'],
                                                     finding['discriminator']]))
        if not identity or (finding['key'] in referenced) == finding['carried']:
            raise ValueError('migrated finding carry state or identity is invalid')
        require_match(r'sha256:[0-9a-f]{64}', finding['fingerprint'], 'finding fingerprint')
    inventory = [[row[field] for field in ('stage', 'item_key', 'kind', 'detail')] for row in rows]
    if findings_hash(inventory) != findings['bindings']['stage_gaps_sha256']:
        raise ValueError('stage gaps digest differs from inventory')
    return dict(schema=FINDINGS_SCHEMA_3, policy=findings['gap_policy'],
                stage_gaps_sha256=findings['bindings']['stage_gaps_sha256'].removeprefix('sha256:'), enforce_rows=sum(
        1 for row in rows if modes.get(row['kind']) == 'enforce'))


def validate_gap_counters(run, gap_contract):
    if gap_contract is None:
        if any(field in run for field in ('gap_policy', 'effective_unaccepted_gaps', 'stage_gaps_sha256')):
            raise ValueError('schema 2 run contains schema 3 gap fields')
        if type(run.get('unaccepted_gaps')) is not int or run['unaccepted_gaps'] != 0:
            raise ValueError('schema 2 run must have zero integer raw gaps')
        return
    if any(field not in run for field in ('gap_policy', 'effective_unaccepted_gaps', 'stage_gaps_sha256')):
        raise ValueError('schema 3 run requires the complete gap policy group')
    require_match(r'[0-9a-f]{64}', run['stage_gaps_sha256'], 'stage gaps digest')
    if run['stage_gaps_sha256'] != gap_contract['stage_gaps_sha256']:
        raise ValueError('stage gaps digest differs from findings')
    if check_gap_policy(run['gap_policy']) != check_gap_policy(gap_contract['policy']):
        raise ValueError('run gap policy differs from findings')
    raw = run.get('unaccepted_gaps')
    effective = run['effective_unaccepted_gaps']
    if type(raw) is not int or type(effective) is not int or raw < 0 or effective < 0:
        raise ValueError('invalid schema 3 gap counters')
    if raw != effective + gap_contract['enforce_rows']:
        raise ValueError('schema 3 gap counter invariant failed')
    if effective != 0:
        raise ValueError('schema 3 run has effective legacy gaps')
    if any(mode == 'observe' for mode in check_gap_policy(run['gap_policy']).values()) and raw != 0:
        raise ValueError('observe mode requires zero publication gap counters')
