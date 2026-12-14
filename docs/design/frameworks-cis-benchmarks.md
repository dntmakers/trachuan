# CIS Benchmarks in the frameworks corpus

Proposal, 2026-12-14. Give each product benchmark its own framework code. A
reader can cite a recommendation, read the complete procedure and follow a
reviewed link to a safeguard. `ciscontrols` remains a separate framework. Use
the existing [frameworks corpus](frameworks.md) and
[ADR 0016](../adr/0016-control-frameworks-corpus.md).

## Access and licence

On 2026-12-14 the owner chose to store the full benchmark text and serve it to
entitled users as licensed framework text. The decision sets product behavior.
It supplies no permission from CIS.

All 43 local PDFs point to the
[CIS SecureSuite terms](https://www.cisecurity.org/cis-securesuite/cis-securesuite-membership-terms-of-use/)
on printed page 1 (physical page 2, Terms of Use). Debian 9, 10, 11, Debian 11
STIG and Ubuntu 20.04 STIG give the link alone there. The other 38, including
both priority editions, direct third-party authors to CIS Legal for guidance on
citations and excerpts. They say it is “NEVER acceptable” to host a benchmark in
“ANY format” on a “non-CIS owned” site (same page). No reviewed page grants
redistribution rights. The short notice in the five older files supplies no
exemption.

**Apparent conflict.** Hosting the full text on trachuan appears to breach that
restriction even behind an allowlist and even as parsed records. Private
hosting, service providers, derived indexes and downstream reuse need separate
consideration. The linked terms, membership, any negotiated grant and the use of
copies marked internal or archived remain unverified. Do not inherit the
Controls workbook licence.

[Source approval](frameworks-source-approval.md) covers direct public mapping
facts only. It requires **no** intake, storage, text-serving or coding-agent
approval and grants none. A benchmark PDF has no `direct_mapping` field under
either registry path.

### Publication boundary

Intake, parsing, building and evaluation may proceed now on the MacBook, within
the
[approved locations](frameworks-access.md#licensed-material-and-where-it-may-be).
Under the owner's 2026-12-14 update every coding agent run there may read
licensed material for the approved uses, here parser acceptance and title
drafting. These permissions do not cover general uploads, OCR or agent
adjudication of licensed cases.

A nonempty edition `parser` in the frozen `sources/frameworks.yaml` enables the
edition for the whole build. For local trials use a private working copy of the
registry under `FRAMEWORKS_WORK_DIR`, at `sources/frameworks.yaml` relative to
the trial working directory. Keep the complete trial inputs there or in
`FRAMEWORKS_SOURCE_DIR`. Use separate private title, case and mapping inputs for
that run. Never upload, sign or promote a trial dump.

**Publication gate.** Omit the edition from the release registry until the owner
records licence coverage for that copy, including extraction, retention,
provider processing, third-party hosting, intended readers, the private release
path, backups and reduced records and export. Seek written CIS guidance where
coverage is unclear. Only then add the verified entry with its parser and build
anew under a fresh release ID. This applies even to owner-only service. Each
public edge still needs owner review.

After clearance keep `SERVER_FRAMEWORKS=entitled` and the owner as sole grantee
pending the broader [terms review](frameworks-access.md#rollout). A live grant
for any code opens the surface. Only `*` or the exact benchmark code grants its
text across versions. Check existing grants before release.

## Edition inventory

The local handoff contains 43 PDFs, 213,766,659 bytes. Match each exact basename
in `SHA256SUMS` to the product and version on physical page 1. Reject missing,
extra or duplicate files, digest reuse and unexplained title or version
differences. Normalize `V` to `v`. Drop packaging suffixes such as `PDF`,
`ARCHIVE` and `FINAL_UPDATE` from identifiers only. Preserve lifecycle evidence
privately. Verify the AWS end-user compute `vNext` qualifier and the Workspace
watermark during intake.

Use `cisbench` plus a stable lowercase alphanumeric product and variant token.
Preserve the singular Foundation or plural Foundations from the product line. OS
target release, STIG and managed modes distinguish concurrent products. Only the
benchmark edition goes in `version`. Freeze the chosen token across renames. Use
`CIS <product> Benchmark` in `name` and `CIS <product>` in `aliases`. Family and
Product below are editorial inputs only. Review expanded aliases for global
uniqueness after registry folding. Never claim `CIS` or `CIS Controls`.

Dates are proposed `released` values from the US-format cover dates. Confirm
publication dates at intake, use null if unknown. `Nodes` estimates the whole
edition's control count from the ID column of Appendix: Summary Table, including
headings. It is provisional, especially where the checklist and body disagree.
Keep all counts by kind private.

| Family     | Product                             | Code                                 | Version | Released   | Nodes |
| ---------- | ----------------------------------- | ------------------------------------ | ------- | ---------- | ----: |
| GCP        | GCP Foundation                      | `cisbenchgcpfoundation`              | v5.0.1  | 2026-10-28 |   105 |
| AWS        | AWS Foundations                     | `cisbenchawsfoundations`             | v7.1.0  | 2026-10-02 |   113 |
| AWS        | AWS Compute                         | `cisbenchawscompute`                 | v2.0.1  | 2026-12-04 |   104 |
| AWS        | AWS Database                        | `cisbenchawsdatabase`                | v2.1.1  | 2026-12-02 |   111 |
| AWS        | AWS End User Compute                | `cisbenchawsendusercompute`          | v1.2.0  | 2025-07-01 |    41 |
| AWS        | AWS Storage                         | `cisbenchawsstorage`                 | v1.0.1  | 2026-11-17 |    64 |
| Azure      | Azure Foundations                   | `cisbenchazurefoundations`           | v7.0.0  | 2026-10-30 |   172 |
| Azure      | Azure AI and ML                     | `cisbenchazureaiml`                  | v1.0.0  | 2026-11-25 |   164 |
| Azure      | Azure Compute                       | `cisbenchazurecompute`               | v2.0.1  | 2026-11-13 |   128 |
| Azure      | Azure Database                      | `cisbenchazuredatabase`              | v2.0.1  | 2026-11-09 |    68 |
| Azure      | Azure Storage                       | `cisbenchazurestorage`               | v2.0.1  | 2026-12-10 |    94 |
| OCI        | OCI Foundations                     | `cisbenchocifoundations`             | v3.1.2  | 2026-11-03 |    63 |
| SaaS       | Google Workspace Foundations        | `cisbenchgoogleworkspacefoundations` | v1.3.0  | 2025-06-30 |   146 |
| SaaS       | Microsoft 365 Foundations           | `cisbenchm365foundations`            | v7.0.0  | 2026-05-20 |   211 |
| SaaS       | Oracle SaaS Cloud Applications      | `cisbenchoraclesaas`                 | v1.0.0  | 2025-11-14 |    54 |
| Kubernetes | Kubernetes                          | `cisbenchkubernetes`                 | v2.1.0  | 2026-09-30 |   154 |
| Kubernetes | GKE                                 | `cisbenchgke`                        | v2.1.0  | 2026-12-01 |    76 |
| Kubernetes | GKE Autopilot                       | `cisbenchgkeautopilot`               | v2.1.0  | 2026-12-01 |    47 |
| Kubernetes | EKS                                 | `cisbencheks`                        | v2.1.0  | 2026-10-31 |    65 |
| Kubernetes | EKS Auto Mode                       | `cisbencheksautomode`                | v1.1.0  | 2026-10-31 |    49 |
| Kubernetes | AKS                                 | `cisbenchaks`                        | v2.1.0  | 2026-09-30 |    68 |
| Kubernetes | AKS Automatic                       | `cisbenchaksautomatic`               | v1.0.0  | 2026-09-30 |    48 |
| Kubernetes | OKE                                 | `cisbenchoke`                        | v2.0.0  | 2026-07-02 |    61 |
| Kubernetes | OpenShift Container Platform        | `cisbenchopenshift`                  | v2.0.0  | 2026-08-01 |   134 |
| Kubernetes | OpenShift Virtual Machine Extension | `cisbenchopenshiftvm`                | v1.0.0  | 2025-10-30 |    32 |
| Debian     | Debian 9                            | `cisbenchdebian9`                    | v1.0.1  | 2020-01-13 |   258 |
| Debian     | Debian 10                           | `cisbenchdebian10`                   | v2.0.0  | 2023-05-30 |   342 |
| Debian     | Debian 11                           | `cisbenchdebian11`                   | v2.0.0  | 2024-03-29 |   371 |
| Debian     | Debian 11 STIG                      | `cisbenchdebian11stig`               | v1.0.0  | 2023-08-31 |   458 |
| Debian     | Debian 12                           | `cisbenchdebian12`                   | v2.0.0  | 2026-05-28 |   401 |
| Debian     | Debian 13                           | `cisbenchdebian13`                   | v1.1.0  | 2026-08-26 |   418 |
| RHEL       | RHEL 8                              | `cisbenchrhel8`                      | v4.0.1  | 2026-11-30 |   389 |
| RHEL       | RHEL 8 STIG                         | `cisbenchrhel8stig`                  | v2.0.0  | 2024-11-25 |   631 |
| RHEL       | RHEL 9                              | `cisbenchrhel9`                      | v3.0.1  | 2026-11-30 |   417 |
| RHEL       | RHEL 9 STIG                         | `cisbenchrhel9stig`                  | v1.0.0  | 2025-04-29 |   453 |
| RHEL       | RHEL 10                             | `cisbenchrhel10`                     | v1.0.1  | 2025-09-30 |   394 |
| Ubuntu     | Ubuntu 20.04 LTS                    | `cisbenchubuntu2004`                 | v3.0.0  | 2025-03-31 |   386 |
| Ubuntu     | Ubuntu 20.04 LTS STIG               | `cisbenchubuntu2004stig`             | v2.0.0  | 2023-08-31 |   460 |
| Ubuntu     | Ubuntu 22.04 LTS                    | `cisbenchubuntu2204`                 | v3.0.0  | 2025-10-30 |   375 |
| Ubuntu     | Ubuntu 22.04 LTS STIG               | `cisbenchubuntu2204stig`             | v1.0.0  | 2025-05-08 |   180 |
| Ubuntu     | Ubuntu 24.04 LTS                    | `cisbenchubuntu2404`                 | v2.0.0  | 2026-05-28 |   401 |
| Ubuntu     | Ubuntu 24.04 LTS STIG               | `cisbenchubuntu2404stig`             | v1.0.0  | 2025-06-12 |   189 |
| Ubuntu     | Ubuntu 26.04 LTS                    | `cisbenchubuntu2604`                 | v1.0.0  | 2026-08-26 |   418 |

### Further families

These observations guide new profiles. Their page ranges identify the Summary
Table. Do not inherit the priority editions' geometry or required fields.

- Workspace (240–248) has level prefixes and optional references and mappings.
  Microsoft 365 (600–613) has multiple E3/E5 profile entries and goes directly
  to change history.
- Kubernetes (296–305) qualifies levels by node role and uses
  `Appendix: Change Log`. Ubuntu 24.04 (972–995) includes server and workstation
  profiles. RHEL 8 STIG (1655–1695) adds `MITRE ATT&CK Mappings:`. Preserve
  these tables as private text. Debian 9 (420–427) uses Scored and Not Scored, a
  separate classification. Never translate them into automation status.

### Private source paths

The right column is relative to `FRAMEWORKS_SOURCE_DIR`. Keep the original
handoff unchanged. Verify the file at the registered path against the original
before use.

| Handoff basename                                                                                | Registry path                                                  |
| ----------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| `CIS_Google_Cloud_Platform_Foundation_Benchmark_v5.0.1.pdf`                                     | `cis/benchmarks/cisbenchgcpfoundation-v5.0.1.pdf`              |
| `CIS_Amazon_Web_Services_Foundations_Benchmark_v7.1.0.pdf`                                      | `cis/benchmarks/cisbenchawsfoundations-v7.1.0.pdf`             |
| `CIS_AWS_Compute_Services_Benchmark_v2.0.1.pdf`                                                 | `cis/benchmarks/cisbenchawscompute-v2.0.1.pdf`                 |
| `CIS_AWS_Database_Services_Benchmark_v2.1.1.pdf`                                                | `cis/benchmarks/cisbenchawsdatabase-v2.1.1.pdf`                |
| `CIS_AWS_End_User_Compute_Services_Benchmark_v1.2.0.pdf`                                        | `cis/benchmarks/cisbenchawsendusercompute-v1.2.0.pdf`          |
| `CIS_AWS_Storage_Services_Benchmark_v1.0.1.pdf`                                                 | `cis/benchmarks/cisbenchawsstorage-v1.0.1.pdf`                 |
| `CIS_Microsoft_Azure_Foundations_Benchmark_v7.0.0.pdf`                                          | `cis/benchmarks/cisbenchazurefoundations-v7.0.0.pdf`           |
| `CIS_Microsoft_Azure_AI_ML_Services_Benchmark_v1.0.0.pdf`                                       | `cis/benchmarks/cisbenchazureaiml-v1.0.0.pdf`                  |
| `CIS_Microsoft_Azure_Compute_Services_Benchmark_v2.0.1.pdf`                                     | `cis/benchmarks/cisbenchazurecompute-v2.0.1.pdf`               |
| `CIS_Microsoft_Azure_Database_Services_Benchmark_v2.0.1.pdf`                                    | `cis/benchmarks/cisbenchazuredatabase-v2.0.1.pdf`              |
| `CIS_Microsoft_Azure_Storage_Services_Benchmark_v2.0.1.pdf`                                     | `cis/benchmarks/cisbenchazurestorage-v2.0.1.pdf`               |
| `CIS_Oracle_Cloud_Infrastructure_Foundations_Benchmark_v3.1.2.pdf`                              | `cis/benchmarks/cisbenchocifoundations-v3.1.2.pdf`             |
| `CIS_Google_Workspace_Foundations_Benchmark_v1.3.0.pdf`                                         | `cis/benchmarks/cisbenchgoogleworkspacefoundations-v1.3.0.pdf` |
| `CIS_Microsoft_365_Foundations_Benchmark_v7.0.0.pdf`                                            | `cis/benchmarks/cisbenchm365foundations-v7.0.0.pdf`            |
| `CIS_Oracle_SaaS_Cloud_Applications_Benchmark_v1.0.0.pdf`                                       | `cis/benchmarks/cisbenchoraclesaas-v1.0.0.pdf`                 |
| `CIS_Kubernetes_Benchmark_v2.1.0 PDF.pdf`                                                       | `cis/benchmarks/cisbenchkubernetes-v2.1.0.pdf`                 |
| `CIS_Google_Kubernetes_Engine_(GKE)_Benchmark_v2.1.0_PDF.pdf`                                   | `cis/benchmarks/cisbenchgke-v2.1.0.pdf`                        |
| `CIS_Google_Kubernetes_Engine_(GKE)_Autopilot_Benchmark_v2.1.0.pdf`                             | `cis/benchmarks/cisbenchgkeautopilot-v2.1.0.pdf`               |
| `CIS_Amazon_Elastic_Kubernetes_Service_(EKS)_Benchmark_v2.1.0.pdf`                              | `cis/benchmarks/cisbencheks-v2.1.0.pdf`                        |
| `CIS_Amazon_Elastic_Kubernetes_Service_(EKS)_Auto_Mode_Benchmark_v1.1.0.pdf`                    | `cis/benchmarks/cisbencheksautomode-v1.1.0.pdf`                |
| `CIS_Azure_Kubernetes_Service_(AKS)_Benchmark_v2.1.0 PDF.pdf`                                   | `cis/benchmarks/cisbenchaks-v2.1.0.pdf`                        |
| `CIS_Azure_Kubernetes_Service_Automatic_(AKS_Automatic)_Benchmark_v1.0.0 PDF.pdf`               | `cis/benchmarks/cisbenchaksautomatic-v1.0.0.pdf`               |
| `CIS_Oracle_Cloud_Infrastructure_Container_Engine_for_Kubernetes(OKE)_Benchmark_v2.0.0_PDF.pdf` | `cis/benchmarks/cisbenchoke-v2.0.0.pdf`                        |
| `CIS Red Hat OpenShift Container Platform Benchmark V2.0.0 PDF.pdf`                             | `cis/benchmarks/cisbenchopenshift-v2.0.0.pdf`                  |
| `CIS_Redhat_OpenShift_Virtual_Machine_Extension_Benchmark_V1.0.0_PDF.pdf`                       | `cis/benchmarks/cisbenchopenshiftvm-v1.0.0.pdf`                |
| `CIS_Debian_Linux_9_Benchmark_v1.0.1_ARCHIVE.pdf`                                               | `cis/benchmarks/cisbenchdebian9-v1.0.1.pdf`                    |
| `CIS_Debian_Linux_10_Benchmark_v2.0.0_ARCHIVE.pdf`                                              | `cis/benchmarks/cisbenchdebian10-v2.0.0.pdf`                   |
| `CIS_Debian_Linux_11_Benchmark_v2.0.0.pdf`                                                      | `cis/benchmarks/cisbenchdebian11-v2.0.0.pdf`                   |
| `CIS_Debian_Linux_11_STIG_Benchmark_v1.0.0_FINAL_UPDATE.pdf`                                    | `cis/benchmarks/cisbenchdebian11stig-v1.0.0.pdf`               |
| `CIS_Debian_Linux_12_Benchmark_v2.0.0.pdf`                                                      | `cis/benchmarks/cisbenchdebian12-v2.0.0.pdf`                   |
| `CIS_Debian_Linux_13_Benchmark_v1.1.0.pdf`                                                      | `cis/benchmarks/cisbenchdebian13-v1.1.0.pdf`                   |
| `CIS_Red_Hat_Enterprise_Linux_8_Benchmark_v4.0.1.pdf`                                           | `cis/benchmarks/cisbenchrhel8-v4.0.1.pdf`                      |
| `CIS_Red_Hat_Enterprise_Linux_8_STIG_Benchmark_v2.0.0.pdf`                                      | `cis/benchmarks/cisbenchrhel8stig-v2.0.0.pdf`                  |
| `CIS_Red_Hat_Enterprise_Linux_9_Benchmark_v3.0.1.pdf`                                           | `cis/benchmarks/cisbenchrhel9-v3.0.1.pdf`                      |
| `CIS_Red_Hat_Enterprise_Linux_9_STIG_Benchmark_v1.0.0.pdf`                                      | `cis/benchmarks/cisbenchrhel9stig-v1.0.0.pdf`                  |
| `CIS_Red_Hat_Enterprise_Linux_10_Benchmark_v1.0.1.pdf`                                          | `cis/benchmarks/cisbenchrhel10-v1.0.1.pdf`                     |
| `CIS_Ubuntu_Linux_20.04_LTS_Benchmark_v3.0.0.pdf`                                               | `cis/benchmarks/cisbenchubuntu2004-v3.0.0.pdf`                 |
| `CIS_Ubuntu_Linux_20.04_LTS_STIG_Benchmark_v2.0.0.pdf`                                          | `cis/benchmarks/cisbenchubuntu2004stig-v2.0.0.pdf`             |
| `CIS_Ubuntu_Linux_22.04_LTS_Benchmark_v3.0.0.pdf`                                               | `cis/benchmarks/cisbenchubuntu2204-v3.0.0.pdf`                 |
| `CIS_Ubuntu_Linux_22.04_LTS_STIG_Benchmark_v1.0.0.pdf`                                          | `cis/benchmarks/cisbenchubuntu2204stig-v1.0.0.pdf`             |
| `CIS_Ubuntu_Linux_24.04_LTS_Benchmark_v2.0.0.pdf`                                               | `cis/benchmarks/cisbenchubuntu2404-v2.0.0.pdf`                 |
| `CIS_Ubuntu_Linux_24.04_LTS_STIG_Benchmark_v1.0.0.pdf`                                          | `cis/benchmarks/cisbenchubuntu2404stig-v1.0.0.pdf`             |
| `CIS_Ubuntu_Linux_26.04_LTS_Benchmark_v1.0.0.pdf`                                               | `cis/benchmarks/cisbenchubuntu2604-v1.0.0.pdf`                 |

Add one [registry](../../sources/frameworks.yaml) entry per approved edition.
Set publisher `Center for Internet Security`, `language: en`,
`access: licensed`, verified `licence_kind` and `licence_url`,
`citation_scheme: cis-benchmark` and `ordinal: 1` for each first edition. Later
editions take the next ordinal within the code. Order by release date then
ordinal. Register one private relative `cis/benchmarks/<code>-<version>.pdf`
path as `text`/`pdf` with measured byte size and lower-case SHA-256 checked
against the handoff. Set `parse_source` to that exact path. Changed bytes
require fresh review and a new binding. Never replace a signed edition in place.

## Identity and version changes

Use `(code, version, printed number)` and the standard
[handle](frameworks-results.md#handles-and-identity), for example
`fw:cisbenchgcpfoundation:v5.0.1#1.1.1`. The fragment is the citation. It has no
law anchor, page, level, assessment, slug or generated suffix.

For `cis-benchmark` store only ASCII `[1-9][0-9]*(\.[1-9][0-9]*)*` matched in
full within 64 bytes. `citation_norm` equals that spelling. Handles and reviewed
keys use the exact printed number. For lookup use the existing case-insensitive
code or alias followed by a space and citation. Apply the
[query gate](../../internal/frameworks/serve/request.go) first. Search and
golden-case resolution remove ASCII spaces from the citation and require the
result to match that grammar and an existing node. Thus `1 . 1` finds `1.1`, but
`01.1`, `1.`, level tags and prefixed labels have no citation match. An
unmatched query falls through to search. An unmatched in-release positive fails
evaluation. Pin a version handle for one edition.

Emit `section` nodes for numbered headings at every depth and `recommendation`
nodes for assessed items. Each non-root's parent is the open section obtained by
dropping its last component. Emit in document order with zero-based ordinals,
roots at `Parent = -1` and `status: active`. Keep direct section prose even on
branches with no assessed children.

The first slice emits no benchmark-to-benchmark links or lineage. Each product
has one edition and no reviewed predecessor. Leave `supersedes` and `amends`
null. Preserve earlier handles on every move, split, reuse or renumbering. A
later edition gives even an unchanged number a new identity. Review downstream
references against
[identity and change files](frameworks-downstream.md#one-reduced-projection).
Change history can prompt review but never redirects a handle or generates an
edge.

## Controls references

The priority tables label versions `v8` and `v7`. A version cell may align with
the middle of a multi-line safeguard. Neither an `8.1` citation nor a history
reference (Microsoft 365 physical page 623) proves a v8.1 mapping. No explicit
v8.1 mapping row was confirmed. Keep older rows, placeholders, uncertain targets
and implementation group marks as private text. Never infer a version from the
available catalog.

The [benchmark source rule](frameworks-links.md#benchmark-to-controls) governs
new edges. The existing
[workbook rule](../../internal/frameworks/relate/edge_key.go) covers outgoing
rows from Controls. Keep candidates outside the build until the
[reader rollout](frameworks-relate-recipes.md#benchmark-rollout) completes.

## Verification and limits

Follow the [PDF profile](frameworks-cis-benchmarks-profile.md) for private
acceptance. Before introducing a code or alias, the coordinator audits every
existing negative in private `golden.csv` against the proposed registry using
only the question and registry. Reject or retarget invalid negatives in
`golden-review.yaml` with the updated CSV digest before the first affected
snapshot. Never use retrieved text or scores to change a label.

Exercise exact handles, ancestor and adjacent misses, profile variants, split
procedures and cross-version lookups on a restored dump. Under
[evaluation](frameworks-evaluation.md), new licensed positives without an
attested matching legacy verdict stay `unverified`, diagnostic only. Do not use
an agent to adjudicate them. Require the reviewed case file, public-only
calibration, open and filtered runs, floors, paired non-regression, free-only
and mixed mutation invariance, restored edges and downstream byte checks. Keep
private reports and floors outside Git.

Deploy compatible readers and verify the release floor before signing. Measure
parser limits, local embedding time, evaluation copies per licensed code, dump
size, host memory and latency with both corpora. No new online service. Follow
the [release runbook](../runbooks/frameworks-release.md). If rights lapse, stop
serving affected material, rebuild without it and roll back only to a
still-permitted release. Share only approved
[downstream identities and changes](frameworks-downstream.md).

**Unverified.** The pinned extractor, visual coverage, source rights, production
capacity and release gates have not been tested here. Reconcile PDF repair
warnings in Kubernetes editions, missing profile labels in Ubuntu 20.04 and a
checklist entry without a matching body opener in Ubuntu 24.04 against rendered
pages before admission. A checklist estimate alone never clears an edition.
