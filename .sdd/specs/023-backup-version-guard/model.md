# Model: Backup Version Annotation

No CRD field, status condition or conversion changes. The contract is one VirtualMachine annotation and the webhook rule that guards it.

| Annotation | Set by | Read by | May add, change or remove it | Lifetime on the VirtualMachine | In VM Operator's backup |
|------------|--------|---------|------------------------------|--------------------------------|-------------------------|
| `vmoperator.vmware.com/backup-version` | VM Operator, each time it writes a backup with `VMIncrementalRestore` enabled; WCP Service's registration through the RegisterVM API, from the backup, when it restores a VirtualMachine | VM Operator, before each backup, to detect a vendor's restore; WCP Service's registration, to choose between a restore to the existing VirtualMachine and a disk-only restore | A privileged account only, on a create or an update | From the first backup or restore that writes it until the VirtualMachine is deleted; each backup replaces the value | Yes, with the version of that backup |

This spec changes one cell: before it, any account could set the annotation on a create, or add, change or remove it on an update.

## Webhook rule

- Validation: a create or an update by an account that is not privileged must not add, change or remove `backup-version`. An empty value counts as a value. The webhook refuses such a write with a `Forbidden` error on `metadata.annotations[vmoperator.vmware.com/backup-version]`: `modifying this annotation is not allowed for non-admin users`. A create's old object has no annotation, so any `backup-version` on a create is an add.

## Example YAML

### DevOps user: a create with the annotation

A create by an account that is not privileged, such as from a manifest copied from a live VM, is refused with `metadata.annotations[vmoperator.vmware.com/backup-version]: Forbidden: modifying this annotation is not allowed for non-admin users`. Before this spec it was admitted.

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
  annotations:
    vmoperator.vmware.com/backup-version: "1797611949253"
spec:
  className: best-effort-small
  imageName: vmi-0123456789abcdef0
  storageClass: my-storage-class
```

### DevOps user: a change on an update

A merge patch by an account that is not privileged, on a VirtualMachine whose `backup-version` is `"1797611949253"`, is refused with `metadata.annotations[vmoperator.vmware.com/backup-version]: Forbidden: modifying this annotation is not allowed for non-admin users`. Before this spec it was admitted. A patch that sets the annotation to `null` or to `""` is refused the same way.

```yaml
metadata:
  annotations:
    vmoperator.vmware.com/backup-version: "1797611949254"
```

### DevOps user: what stays admitted

- An update that keeps `backup-version` unchanged, as a read-modify-write of the live VirtualMachine does.
- A create without `backup-version`.

### Privileged account: a create or a change

The create and the patch of the first two examples, sent by a privileged account, such as WCP Service's SSO account or the control plane's kubernetes-admin, are admitted. A CSP admin's own SSO identity is not privileged.
