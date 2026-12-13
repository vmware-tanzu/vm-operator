# Implementation Plan: Direct Boot VMs from Blob Images

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: vmop-4224
- **Date**: 2026-12-24

## Summary

When a VM is created from a blob image, the vSphere provider parses the image's cached `metadata.json`, waits for the boot files on the placed datastore, and sets `ConfigSpec.DirectBootInfo` to the cached paths. Fast deploy then creates the VM with no image disks. The webhooks and provider keep raw `directBoot.*` ExtraConfig keys from bypassing this.

## Technical context

- **API versions touched**: none. `api/v1alpha6` gains the helper `IsDirectBootExtraConfigKey`, the condition reason `SourceVirtualMachineDirectBootReason` and no field.
- **Modules touched**: root, `api` and `test/e2e`.
- **Dependencies**: govmomi with `VirtualMachineDirectBootInfo` and `VMX23`, pinned in the root and `test/e2e` modules.
- **Platform**: hardware version 23 needs ESX 9.2 or later.

## Constitution check

| Rule | Status | Notes |
|------|--------|-------|
| API compatibility | OK | No field or conversion schema change. Only field descriptions change in the CRDs. |
| Pure conversions | OK | Class conversion checks only the key's prefix. |
| Thin controllers | OK | The publish request controller only marks a condition. Logic is in the provider, `pkg/util/vmopv1` and `pkg/vmconfig/directboot`. |
| No direct vSphere calls from controllers | OK | All vCenter access is in the provider. |
| Webhooks | OK | Checks extend the existing VM, VM class and storage quota validators. |
| Testing | OK | `pkg/vmconfig/directboot` has one suite file and one test file. |
| E2E in the same change | OK | `vm_directboot.go`. The specs that use a blob image are labeled `experimental` because the testbed must provide the items. The VM class rejection has unit coverage only. |

## Project structure

```
api/v1alpha6/                        direct boot key helper, class conversion
pkg/util/                            ExtraConfig filter
pkg/util/vmopv1/                     blob image check, shared by all callers
pkg/util/blobtemplate/               metadata.json parser, shared with spec 023
pkg/vmconfig/directboot/             metadata and cached paths to DirectBootInfo
pkg/providers/vsphere/               create path, snapshot revert
pkg/providers/vsphere/vmlifecycle/   blob routing, refusals
pkg/providers/vsphere/session/       ExtraConfig filter, resize skip
pkg/providers/vsphere/virtualmachine/extraconfig/
                                     existing keys left alone
webhooks/virtualmachine/validation/       VM key checks
webhooks/virtualmachineclass/validation/  class key checks
webhooks/unifiedstoragequota/validation/  no disks needed for a blob image
controllers/virtualmachinepublishrequest/ publish refusal
test/e2e/vmservice/                  direct boot scenario
```

## API / CRD strategy

No schema change. [`model.md`](./model.md) describes the inputs and the vSphere configuration produced.

## Controller / webhook impact

### Create path (`pkg/providers/vsphere`)

The steps run in this order. The hardware version is set before placement so that placement sees it. The boot files are known only after placement.

1. **Gates.** `vmCreateGenConfigSpec` refuses a blob image when Fast Deploy is off for the Supervisor or for the VM. `vmCreateGenConfigSpecImage` refuses it when `Features.PodVMV2` is off. Both use `markNotCreated`, because an error returned before the create call does not otherwise set `Created`.
2. **Cache lookup.** `GetVirtualMachineImageCache` requires `status.blob` at the image's content version. A ready cache with only `status.ovf` returns `errBlobImageCachedAsOVF`, which names both types and wraps `VMICacheNotReadyError`, so the VM is reconciled when the cache is refreshed.
3. **Metadata.** `GetBlobMetadataFromCache` checks that the ConfigMap holds the same content version as `status.blob`, then parses it into `createArgs.BlobMetadata`. The image contributes an otherwise empty ConfigSpec.
4. **Hardware version and guest ID.** `BlobHardwareVersion` takes the larger of the ConfigSpec version and the metadata's minimum, and rejects a minimum above 255. `DefaultGuestIDIfEmpty` defaults to `otherGuest64`. `SanitizeVMClassConfigSpec` has already cleared the class guest ID.
5. **ExtraConfig.** `WithoutDirectBoot` filters the merged class, image, global and spec ExtraConfig.
6. **Boot files.** `vmCreateGetSourceFilePaths` waits for the placed location. A location's status does not record a content version, so `cachedFilesHaveVersion` compares each file's directory with the cache directory of the requested version. If they differ, creation waits with `VMICacheNotReadyError`. The files fill `CachedFileNames`, but not `DiskPaths` or `FilePaths`, which fast deploy would attach or copy.
7. **Direct boot.** `vmCreateDirectBoot` sets `ConfigSpec.DirectBootInfo` from `directboot.Info`, replacing any class value. A boot file with no cached path sets `Created=False` and names the file. Datastore paths are used as is, because vCenter translates them.
8. **Create.** `deployFromContentLibrary` sends a `blob` item to fast deploy only when `CreateArgs.ImageType` is `BLOB` and `DirectBootInfo` is set. Any other item type, and a VM-backed image in `CreateVirtualMachine`, is refused when `DirectBootInfo` is set.

### Existing VMs

- `UpdateConfigSpecExtraConfig` drops direct boot keys from the global ExtraConfig. `SpecBagKeys` and `DesiredVMExtraConfig` ignore them in the VM's spec, so they are neither written nor cleared.
- `updateVirtualDiskDeviceChanges` skips the boot disk resize when the VM's `config.directBootInfo` is set, or `IsImageRefBlob` finds that `spec.image` is a blob image.
- `restoreVMSpecFromSnapshot` removes direct boot keys from the restored spec. Otherwise the VM webhook would reject the spec after vSphere has already reverted, and every retry would fail.

### Publishing

- `checkIsSourceValid` refuses a VM whose image is a blob image with a `NoRequeueError`. It checks only the image, because vCenter versions before 9.1 reject the `config.directBootInfo` property.
- `FilteredExtraConfig` clears `directBoot.*` keys when `CloneVM` publishes another VM as a template.

### Webhooks

- The VM validator checks `spec.advanced.extraConfig` in `validateAdvanced`, outside the `VMServiceClasslessVM` gate, and compares with the old VM on update.
- The VM class validator rejects a new direct boot default next to the other reserved keys. Conversion keeps such keys in the raw ConfigSpec (`classExtraConfigKeyStaysRaw`), following the VM webhook's rules.
- The storage quota webhook requests no capacity for a blob image, as for an ISO image, so an image that is not ready does not fail the request.

No new role permission, controller, feature flag or watch. The `supports_podvm_v2` capability sets `Features.PodVMV2`, which spec 023 also uses.

## Test strategy

- **Unit**: metadata to `DirectBootInfo` mapping; key matching and filtering; hardware version and guest ID tables; blob metadata version checks; VM webhook on create and update; class webhook on update; storage quota for a blob image; publish refusal by image type; class conversion leaving the keys raw.
- **vcsim**: create from cached blob files with no disks; `Created=False` for the gates, an item cached as an OVF, and a boot file with no cached path; waiting when the cached files are of another version; both fast deploy modes; each refusal, as the error from the create call; resize skip with no disks, with a data disk, and without `config.directBootInfo`; class keys not written; snapshot revert dropping the key while restoring others. The simulator does not store `directBootInfo`, so these tests check the created VM and the errors, and the mapping is checked in unit tests. An image minimum above 255 is checked in a unit test of `BlobHardwareVersion`.
- **E2E** (`test/e2e/vmservice/vmservice/virtualmachine/vm_directboot.go`): one spec creates a VM from the `directboot-template` item, compares `config.directBootInfo` with the cached metadata, checks that it has no disks, powers it on and checks that it stays on for 30 seconds. A second does the same with the `directboot-with-disks` item, a PVC and `bootDiskCapacity`, and checks that the data disk keeps its size. Another checks that publishing is refused. These are skipped without the capability or Fast Deploy. The last checks on any Supervisor that `directBoot.*` keys are rejected on create and update.

## Rollout / migration

- Off unless the Supervisor reports `supports_podvm_v2` with Fast Deploy enabled. The ExtraConfig rules and the class refusals apply regardless.
- No backfill. VMs and classes that already have `directBoot.*` keys can still be updated.
- Image publishers must set `shared: true` on the kernel and every initrd, as spec 023 requires.
- Release note: VMs can be created from blob-type images, which boot directly from a kernel and initrds, on Supervisors with the PodVM v2 capability. Adding `directBoot.*` ExtraConfig keys to VMs, or new defaults for them to VM classes, is rejected. Direct boot VMs cannot be published.

## Complexity tracking

None.
