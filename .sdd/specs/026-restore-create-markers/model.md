# Model: Restore, Failover and Import Markers

No CRD field, status condition or conversion changes. The contract is the set of VirtualMachine annotations below, and the webhook rules that read them.

| Annotation | Set by | May add, change or remove it | Lifetime on the VirtualMachine | In VM Operator's backup |
|------------|--------|------------------------------|--------------------------------|-------------------------|
| `vmoperator.vmware.com/restored-vm` | WCP Service's registration through the RegisterVM API, on the create of a VirtualMachine and on the update with which it restores an existing one | A privileged account only, on a create or an update | Until VM Operator next reconciles the VirtualMachine's configuration | No |
| `vmoperator.vmware.com/failed-over-vm` | WCP Service's registration through the RegisterVM API, on the create of a VirtualMachine and on the update with which it fails over an existing one | A privileged account only, on a create or an update | Until VM Operator next reconciles the VirtualMachine's configuration | No |
| `vmoperator.vmware.com/imported-vm` | The mobility operator's import, on the create of a VirtualMachine | A privileged account only, on a create or an update | The VirtualMachine's lifetime | Yes |

This spec changes three things in the table:

- For the three markers, the guard compares presence as well as value, so adding or removing a marker with an empty value is also a change.
- `restored-vm` and `failed-over-vm` no longer stay for the VirtualMachine's lifetime.
- `restored-vm` and `failed-over-vm` are no longer in backups.

## Webhook rules

- Validation: a create or update by an account that is not privileged that adds, removes or changes one of the three markers is refused with a `Forbidden` error on `metadata.annotations[<annotation>]`: `modifying this annotation is not allowed for non-admin users`.
- Mutation: a create that carries one of the three markers gets no `spec.imageName` from a CD-ROM entry.

The other rules that read a marker, unchanged by this spec:

- On an update, with the incremental restore feature enabled, `failed-over-vm` lets a privileged account clear the image: change `spec.image` or `spec.imageName` and leave the VirtualMachine with neither. Without the marker, any change of either field is refused, that clear included. An update that changes neither field is admitted, with or without the marker. An update that clears one of the two fields and keeps the other is refused, with or without the marker. With `MutableNetworks` off, `failed-over-vm` also lets any account change the name, network, external reference and MAC address of a network interface.
- On a create, the image check reads all three markers, but admits and refuses the same creates with or without one.

## Known limitations

- A VirtualMachine that VM Operator does not reconcile, such as one paused by annotation, keeps `restored-vm` and `failed-over-vm` until its reconcile resumes.
- Once `failed-over-vm` is removed, an update of the VirtualMachine gets the rules of any other VirtualMachine. With `MutableNetworks` off, a change of a network interface's name, network, external reference or MAC address is refused. With the incremental restore feature enabled, a privileged account's clear of the image, as the rules above define it, is refused unless the request carries the marker again. The Supervisor capability `supports_VM_service_mutable_networks`, which turns `MutableNetworks` on, ships enabled.
- A RegisterVM failover of a VirtualMachine that still carries `failed-over-vm`, and an in-place restore of such a VirtualMachine from a backup that carries it, can lose the marker. This happens when VM Operator removes it between WCP Service's read and its patch, which omits unchanged keys. The request is then checked without the marker and can be refused. A retry of a failover succeeds, because RegisterVM skips the disks that already have a PersistentVolume and a PersistentVolumeClaim. A retry of an in-place restore registers the backup's disks again under new names; whether it succeeds is not verified.
- With the `K8sWorkloadMgmtAPI` feature on, a VirtualMachineReplicaSet copies its template's annotations, the markers included, onto each VirtualMachine it creates. It creates them as VM Operator, which the guard admits, and the ReplicaSet webhook does not check them. Keep the markers out of templates. The fix belongs in the ReplicaSet webhook; vmop-4582 tracks it.

## Example YAML

### DevOps user: a create with a marker that has an empty value

The create is refused with `metadata.annotations[vmoperator.vmware.com/restored-vm]: Forbidden: modifying this annotation is not allowed for non-admin users`. Before this spec it was admitted.

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
  annotations:
    vmoperator.vmware.com/restored-vm: ""
spec:
  className: best-effort-small
  imageName: vmi-0123456789abcdef0
  storageClass: my-storage-class
```

### CSP admin: an imageless create with a marker and a CD-ROM entry

Where VM Operator admits imageless creates, the create is admitted and `spec.imageName` stays unset. Before this spec the mutation webhook set it to `vmi-0fedcba9876543210`.

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
  annotations:
    vmoperator.vmware.com/restored-vm: ""
spec:
  className: best-effort-small
  storageClass: my-storage-class
  guestID: ubuntu64Guest
  hardware:
    cdrom:
    - name: cdrom1
      connected: true
      image:
        kind: VirtualMachineImage
        name: vmi-0fedcba9876543210
```

### CSP admin: a restored VirtualMachine once VM Operator reconciles its configuration

The annotations of the VirtualMachine as the restore wrote them:

```yaml
metadata:
  annotations:
    vmoperator.vmware.com/restored-vm: ""
    example.com/owner: team-a
```

The same VirtualMachine once VM Operator next reconciles its configuration. The VM resource in its backups carries no marker either.

```yaml
metadata:
  annotations:
    example.com/owner: team-a
```

### CSP admin: an imported VirtualMachine

The VirtualMachine and the VM resource in its backups keep the marker, with the value the import set:

```yaml
metadata:
  annotations:
    vmoperator.vmware.com/imported-vm: "<value set by the import>"
```
