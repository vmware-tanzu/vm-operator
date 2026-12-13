# Feature Specification: Direct Boot VMs from Blob Images

- **Feature branch**: `aniketd/configure-directbootinfo-reordered`
- **Fork**: `aniket-deole/vm-operator`
- **PR target**: `vmware-tanzu/vm-operator`, main
- **Created**: 2026-12-24
- **Status**: In Progress
- **Epic**: vmop-4224
- **Depends on**: [Blob images in VirtualMachineImageCache](../023-vmic-blob-cache/spec.md)

---

## Background

PodVM v2 uses short-lived Image-fetcher VMs, which the WCP Image Controller creates as VM Service VMs. To power on quickly they boot directly: ESX loads a Linux kernel and a list of initrds from a datastore, with no OS disk and no firmware boot.

The kernel and initrds are published as a blob-type content library item. Its `metadata.json` names the boot files and gives the initrd order, the boot arguments and the minimum hardware version. [Spec 023](../023-vmic-blob-cache/spec.md) covers validating and caching such an item. This spec covers creating a VM from one.

## Goals

### Creating the VM

- Creating a VirtualMachine from a blob-type VirtualMachineImage or ClusterVirtualMachineImage MUST produce a direct boot VM. No other image type produces one.
- The VM's direct boot configuration MUST match the image's `metadata.json`: the kernel, the initrds in ascending `order` with ties in file order, and the kernel and init arguments verbatim.
- The VM MUST boot from the cached files in place. The files MUST NOT be copied to the VM's directory or attached as disks, so the VM has no disks from the image.
- The boot arguments and the boot files MUST come from the same content version of the image. Creation waits while the cache holds only the files of another version.
- The guest ID MUST default to `otherGuest64` when `spec.guestID` is not set. A guest ID in the VM class is ignored, as it is for every image type. The default is not a Linux-family guest ID, so the default LinuxPrep customization is not applied.
- The hardware version MUST be the larger of the version derived from the VM class and `spec.minHardwareVersion`, and the image's `compatibility.minHardwareVersion`. When the class has no version, the usual minimums for PCI passthrough devices, PVCs and a vTPM are part of the derived version. Direct boot adds no minimum of its own.
- Direct boot MUST be configured only when the VM is created. Later changes to the image MUST NOT affect existing VMs.

### Preconditions and failures

- A VM MUST be created from a blob image only when the Supervisor has the `supports_podvm_v2` capability and Fast Deploy enabled. Otherwise the request is admitted, `Created` is False with a message naming what is missing, and creation is retried. Fast Deploy can also be off for one VM, because of its fast deploy mode, instance storage, or encrypted storage without bring your own encryption keys. The message names these causes.
- The image's type and the content library item's type MUST agree that the image is a blob. A VM is not created when they disagree.
- An image cache that is not ready MUST NOT fail the VM permanently. Creation proceeds once the cache is ready, without recreating the VM. The storage quota webhook MUST NOT reject the VM because the image has no disks.
- A direct boot configuration set by a VM class MUST be replaced for a blob image, and the create MUST be refused for any other content library image and for VM-backed images. A class therefore cannot make an unrelated image boot from its own files.

### `directBoot.*` ExtraConfig keys

ESX also accepts direct boot configuration as raw `directBoot.*` ExtraConfig keys, which would bypass the image. The prefix is compared in any case, and these rules do not depend on the capability.

- On a VM, `spec.advanced.extraConfig` MUST NOT accept such a key on create. On update, a key that is added or whose value changes is rejected. An unchanged key, or removing one, is admitted.
- On a VM class, a new default for such a key in the class's advanced policies MUST be rejected. A default already stored on the class is admitted. A key in the class's raw ConfigSpec stays there and is not turned into a typed default.
- VM Operator MUST NOT write such a key to a VM from any source: the class, the image, the global ExtraConfig or the VM's spec. It also does not clear one that a VM already has.
- Reverting a VM to a snapshot MUST drop such keys from the restored spec, so the restored spec can be saved.

### Data disks

- A direct boot VM MUST be able to use PVCs in `spec.volumes`, including one that already exists. The main use is a host-local PVC, whose placement [spec 022](../022-host-local-storage/spec.md) covers. The guest must find and mount the disk itself, as the boot arguments come only from the image.
- The VM's home and the cached boot files are on a datastore of the VM's own storage class, not of the PVC's. With a shared storage class, one cached copy can serve VMs on several hosts.

### Compatibility

- `spec.advanced.bootDiskCapacity` MUST be ignored for a direct boot VM, which has no boot disk. A VM is a direct boot VM when vCenter reports its `config.directBootInfo`, or when `spec.image` refers to a blob image, since vCenter may not return the property. A data disk MUST NOT be resized.
- Publishing a direct boot VM MUST be refused, because its boot files are not part of the VM. The VirtualMachinePublishRequest gets `SourceValid` False with the reason `SourceVirtualMachineDirectBoot` and is not retried.
- Publishing any other VM as a template MUST NOT copy `directBoot.*` ExtraConfig keys.
- VMs created from OVF, ISO and VM-backed images MUST behave as before, apart from the refusals above.

## Non-goals

- A VirtualMachine API field for direct boot. The image is the only input.
- Restricting which accounts or namespaces may use a blob image. See "Known limitations".
- Changing or removing the direct boot configuration of an existing VM.
- Reporting the direct boot configuration or image checksums in VirtualMachine status.
- Verifying `sha256` or `sizeBytes` from `metadata.json`.
- Rules between direct boot and firmware, boot order or secure boot.
- Caching blob items, removing cached files, or managing their lifetime when a VM is destroyed.
- Reporting the blob type on content library items, which is an image-registry-operator change.

## User stories / acceptance criteria

### US1 — Partner engineer (WCP Image Controller)

- **Given** a Ready blob image whose metadata lists a kernel and two initrds with `order` 1 and 0, **When** a VM is created from it, **Then** the VM powers on with no disks, and its vSphere direct boot configuration has the cached kernel, the `order` 0 initrd followed by the `order` 1 initrd, and the image's arguments.
- **Given** a Supervisor with `supports_host_local_storage`, and a Bound host-local PVC, **When** a VM that names the PVC in `spec.volumes` is created from a blob image, **Then** it powers on, on the one host that can reach the PVC, with the PVC as its only disk. With a `WaitForFirstConsumer` host-local PVC, the volume is provisioned on the VM's host.
- **Given** the VM of the first scenario, **When** its datastore directory is listed, **Then** it has no copy of the kernel, initrds or `metadata.json`.
- **Given** a blob image whose cache is not ready, **When** a VM is created from it, **Then** the VM waits and is created once the cache is ready.
- **Given** a blob image at a new content version whose files are not cached yet, **When** a VM is created from it, **Then** the VM waits, even if the files of the previous version are cached.
- **Given** a class with hardware version 21 and an image with `minHardwareVersion: 23`, **When** a VM is created, **Then** it has hardware version 23. With a class at version 25 it has version 25.
- **Given** no `spec.guestID` and no `spec.bootstrap`, **When** a VM is created from a blob image, **Then** its guest ID is `otherGuest64` and no guest customization is applied.
- **Given** a direct boot VM, **When** its image moves to a new content version, **Then** the VM's direct boot configuration is unchanged.

### US2 — DevOps user

- **Given** any image, **When** a VM is created with the key `directBoot.linux` or `DIRECTBOOT.cmdline` in `spec.advanced.extraConfig`, **Then** the request is rejected.
- **Given** a VM that already has such a key, **When** another field is changed, or the key is removed, **Then** the update is admitted.
- **Given** a snapshot whose saved spec has such a key, **When** the VM is reverted to it, **Then** the revert completes and the VM's spec does not have the key.
- **Given** a direct boot VM, **When** `spec.advanced.bootDiskCapacity` is set, **Then** the VM still powers on, and a data disk it has keeps its size.
- **Given** a direct boot VM, **When** a VirtualMachinePublishRequest names it as the source, **Then** nothing is published and `SourceValid` is False with the reason `SourceVirtualMachineDirectBoot`.

### US3 — CSP admin

- **Given** a Supervisor without `supports_podvm_v2`, or with Fast Deploy off, **When** a VM is created from a blob image, **Then** it is admitted but not created, and `Created` is False naming what is missing.
- **Given** an image of type `BLOB` whose library item is cached as an OVF, **When** a VM is created from it, **Then** it is not created and `Created` is False naming both types.
- **Given** a VM class that sets a direct boot configuration, **When** a VM is created from an OVF or VM-backed image, **Then** the create is refused and `Created` is False.
- **Given** a VM class, **When** a `directBoot.*` default is added to its advanced policies, **Then** the request is rejected.

## Known limitations

- **No access control.** Any account that can create a VM, use a VM class and see a blob image can create a direct boot VM from it. ClusterVirtualMachineImages are visible to every namespace, and neither ESX nor vCenter isolates tenants for shared boot files. Users cannot choose the files or arguments, which come only from the image. Publishing a blob image therefore offers it to every namespace that can see it.
- **Linux-family guest IDs.** A direct boot VM whose `spec.guestID` is a Linux-family guest ID, and that has no `spec.bootstrap`, gets the default LinuxPrep customization, which cannot work without an OS disk and VMware Tools. Set `spec.bootstrap.disabled: true`. LinuxPrep and Sysprep are not supported on direct boot VMs.
- **Dropped class keys.** `directBoot.*` keys in a class's raw ConfigSpec are dropped when a VM is created, without a message.
- **Status of existing keys.** A `directBoot.*` key that a VM already has can disappear from `status.extraConfig` while it is still set on the vSphere VM.
- **Restoring from a backup.** Creating a VM from a saved manifest that has a `directBoot.*` key is rejected. Remove the key first.
- **Storage quota.** Raising `spec.advanced.bootDiskCapacity` on a direct boot VM requests quota for a resize that does not happen, as it does for ISO VMs. The swap file of a direct boot VM is not counted when it is created.
- **Deleted images.** If the image of a direct boot VM is deleted and vCenter does not return `config.directBootInfo`, VM Operator cannot tell that it is a direct boot VM. Setting `spec.advanced.bootDiskCapacity` on it can then keep it from powering on, and a publish request is not refused by VM Operator.

## Open questions

- [NEEDS CLARIFICATION: does a diskless VM with guest ID `otherGuest64` boot on a 9.2 ESX build, or does direct boot need another guest ID? Owner: vm-operator with the Image Controller team. Blocks T011.]
- [NEEDS CLARIFICATION: does vCenter translate a datastore path to a boot file on vSAN, as it does on VMFS? Owner: vm-operator, on a vSAN testbed. Blocks T012.]
