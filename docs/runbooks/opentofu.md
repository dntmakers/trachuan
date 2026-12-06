# Plan and apply OCI infrastructure

`deploy/oci/` describes the OCI resources of the production host: compute,
volumes, network, buckets, IAM users, groups and policies, the vault and its
key, logging, alarms and email. DNS is not here; it is managed with the `cf` CLI
([deployment](../design/deployment.md#domain-and-dns)). Customer secret keys,
SMTP credentials and vault secret contents are never managed here, so state
holds no secret values.

## Credentials

- **Provider:** the OCI CLI profile in `~/.oci/config`. Plans use a profile that
  can read the tenancy; only the coordinator applies.
- **State:** Object Storage bucket `trachuan-tfstate` (private, versioned)
  through its S3-compatible endpoint. The IAM user `trachuan-tfstate` holds one
  customer secret key, kept in `~/.config/trachuan/tfstate.env` (mode 0600) as
  `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. Its policy reads that bucket
  and manages its objects only. Source the file in a subshell; never print it.
- **Variables:** copy `terraform.tfvars.example` to `terraform.tfvars` (ignored
  by Git) and fill in the tenancy and compartment OCIDs and the alarm email.

## Plan

```sh
cd deploy/oci
(set -a; . ~/.config/trachuan/tfstate.env; set +a
 tofu init -input=false
 tofu plan -input=false)
```

A plan on an unchanged tenancy reports no changes. Any change in a plan must be
explained before it is applied.

## Apply

Only the coordinator applies, from a reviewed pull request with green CI on its
commit, using the same subshell with `tofu apply`. The backend has no lock, so
state-writing operations (`apply`, `import`, `state` commands) run one at a time
from the coordinator's session only; plans may run in parallel because they
write nothing. The instance, volumes, reserved IP, buckets, vault and key carry
`prevent_destroy`; a plan that would replace one of them stops at plan time and
needs a reviewed change of approach, never a forced apply.

State and saved plans contain service-user emails and creator tags. Keep any
local copy (`tofu state pull`, a saved plan, or the `errored.tfstate` OpenTofu
writes when the backend rejects a write) in private scratch storage, never in
the repository; `.gitignore` excludes state and plan files. To recover from a
failed write, push the local copy with `tofu state push` once the backend
answers; the bucket keeps earlier versions for rollback.

## sc365 release read key

After applying the IAM resources, find the OCID of the user
`trachuan-sc365-release-read` in the OCI Console. Create a customer secret key
with the OCI CLI, writing the response directly to a new private file. The
secret is returned only on creation; never print it or put it in OpenTofu state.

```sh
umask 077
set -C
oci iam customer-secret-key create --user-id "$SC365_USER_OCID" \
  --display-name sc365-release-read > "$SC365_KEY_FILE"
```

Use a new file path for `SC365_KEY_FILE`, in private storage. Deliver the key ID
and secret from its `data.id` and `data.key` fields to the consumer's private
credential store through a secure channel, then remove the local file. Do not
put either value in command arguments or logs. To rotate, create a second key
and install it at the consumer before revoking the old one.

Prove the new key through the S3-compatible endpoint using the consumer's S3
client: list objects in bucket `trachuan-releases` with prefix `vn/`, using the
new key and path-style addressing. For example, with AWS CLI credentials loaded
securely from the consumer's store, set `OCI_NAMESPACE` and `OCI_REGION` and
run:

```sh
aws s3api list-objects-v2 --bucket trachuan-releases --prefix vn/ \
  --region "$OCI_REGION" \
  --endpoint-url "https://${OCI_NAMESPACE}.compat.objectstorage.${OCI_REGION}.oraclecloud.com" \
  --max-items 5 --query 'Contents[].Key'
```

A successful list, even if empty, proves object listing only. Set
`SC365_OBJECT_KEY` to a real, nonempty release object under `vn/` from the
output. If none is suitable, list another page or a more specific prefix. Set
`SC365_PROBE_FILE` to a new throwaway file path. With the same new key, read the
first byte:

```sh
aws s3api get-object --bucket trachuan-releases --key "$SC365_OBJECT_KEY" \
  --range bytes=0-0 --region "$OCI_REGION" \
  --endpoint-url "https://${OCI_NAMESPACE}.compat.objectstorage.${OCI_REGION}.oraclecloud.com" \
  "$SC365_PROBE_FILE"
```

Confirm the request succeeded and remove the probe file. A HeadObject request is
not enough: Oracle distinguishes object inspection from object reading in its
[Object Storage policy reference](https://docs.oracle.com/en-us/iaas/Content/Identity/Reference/objectstoragepolicyreference.htm).
An OCI CLI Object Storage request uses OCI API credentials and does not prove
the customer secret key. Once the consumer confirms the new key works, revoke
the old key using its ID (not its secret):

```sh
oci iam customer-secret-key delete --user-id "$SC365_USER_OCID" \
  --customer-secret-key-id "$OLD_KEY_ID" --force
```

For revocation without replacement, delete the active key the same way and
remove it from the consumer's credential store. See Oracle's
[customer secret key instructions](https://docs.oracle.com/en-us/iaas/Content/Identity/access/working-with-customer-secret-keys.htm).

## Import a resource created outside OpenTofu

Add an `import` block with the resource address and the import identifier the
provider documents for that resource type in a local file that Git ignores
(`imports.tf`). Most types take the OCID; buckets take
`n/{namespace}/b/{bucket}`, logs `logGroupId/{logGroupId}/logId/{logId}` and
vault keys `managementEndpoint/{endpoint}/keys/{keyId}`. Write the matching
resource configuration and run a plan until it shows only the import and no
changes. The coordinator applies the import; then delete the local file.
