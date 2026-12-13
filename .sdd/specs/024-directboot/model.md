# Model: Direct Boot VMs from Blob Images

- **Spec**: [`spec.md`](./spec.md)

There is no CRD change. This document describes the inputs, the vSphere configuration they produce, and the VM's conditions. The cache's `status.blob` and its ConfigMap are described in [spec 023](../023-vmic-blob-cache/model.md).

## Example VirtualMachine

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: imgfetcher-abc12
  namespace: example
spec:
  className: best-effort-small
  image:
    kind: ClusterVirtualMachineImage
    name: vmi-0123456789abcdef0
  storageClass: example-policy
  powerState: PoweredOn
```

A VM is a direct boot VM when the image that `spec.image` names has `status.type: BLOB`, compared in any case.

## `metadata.json`

```json
{
  "compatibility": {"minHardwareVersion": 23},
  "files": [
    {"name": "vmlinuz", "type": "kernel", "shared": true},
    {"name": "initrd-b", "type": "initrd", "order": 1, "shared": true},
    {"name": "initrd-a", "type": "initrd", "order": 0, "shared": true}
  ],
  "directBoot": {
    "cmdline": ["console=ttyS0"],
    "initargs": ["example=/bin/init"]
  }
}
```

| Field | Rule | Result |
|-------|------|--------|
| `files[]` of type `kernel` | Exactly one, with a name and `shared: true`. | `directBootInfo.linuxImage` |
| `files[]` of type `initrd` | Zero or more, each with a name and `shared: true`. | `directBootInfo.initrds`, ascending by `order`, ties in file order |
| `directBoot.cmdline` | Optional. | `directBootInfo.cmdline`, verbatim |
| `directBoot.initargs` | Optional. | `directBootInfo.initargs`, verbatim |
| `compatibility.minHardwareVersion` | Optional, at most 255. | Lower bound of the VM's hardware version |

Other fields and other file types are ignored.

## Produced ConfigSpec

| Field | Value |
|-------|-------|
| `directBootInfo` | As above. Each `path` is the file's cached datastore path and each `shared` is `true`. `initrdPagesShared` is unset. |
| `version` | The larger of the version from the class and `spec.minHardwareVersion`, and the image's minimum. When the class has no version, the minimums for PCI passthrough devices, PVCs and a vTPM apply. Without an image minimum it is not changed. |
| `guestId` | `spec.guestID`, else `otherGuest64`. The class guest ID is ignored. |
| `deviceChange` | No disks from the image. |
| `extraConfig` | No `directBoot.*` keys. |

```yaml
directBootInfo:
  linuxImage:
    path: "[datastore1] vmi-<item>-<profile>-<version>/<kernel>"
    shared: true
  initrds:
  - path: "[datastore1] vmi-<item>-<profile>-<version>/<initrd-a>"
    shared: true
  - path: "[datastore1] vmi-<item>-<profile>-<version>/<initrd-b>"
    shared: true
  cmdline: ["console=ttyS0"]
  initargs: ["example=/bin/init"]
```

The `<version>` part of the directory is a hash of the content version. It is the only record of which version a cached file belongs to.

## Conditions

`Created=False` uses the reason `Error`. A VM that waits has `VirtualMachineConditionImageCacheReady=False` with the reason `NotReady`. The only new reason is `SourceVirtualMachineDirectBoot`, for a VirtualMachinePublishRequest.

| Situation | Result |
|-----------|--------|
| Capability or Fast Deploy off | `Created=False` naming what is missing. Retried. |
| Image type `BLOB`, item cached as OVF | `Created=False` naming both types. Retried, and reconciled when the cache changes. |
| Image type `OVF`, item cached as a blob | Waits, with the cache condition False. The cache never has an OVF for the image. |
| Cache not ready, or metadata of another version | Waits, with the cache condition False. |
| Cached files not ready, or of another version | Waits, with the cache condition False. |
| Boot file has no cached path | `Created=False` naming the file. Retried. |
| Image minimum hardware version above 255 | `Created=False` with the value. Retried. |
| Class direct boot configuration with a non-blob image | `Created=False` naming the VM class. Retried. |
| Publish request for a direct boot VM | `SourceValid=False` on the VirtualMachinePublishRequest. Not retried. |

A `Created=False` message can remain after its cause is gone, until the create call runs.
