# Research: Direct Boot VMs from Blob Images

- **Spec**: [`spec.md`](./spec.md)

## vSphere direct boot

- Leaving `directBootInfo` unset on create disables direct boot. Leaving it unset on reconfigure preserves the configuration. The setters work only on a powered-off VM.
- `shared` must be set for every image path. An image that is not shared must be in the VM's home directory, which is why the metadata must set `shared: true` for files in the image cache.
- Image files must exist when the VM is configured.
- ESX accepts any path under `/vmfs/volumes/` and does not isolate tenants for shared images.
- ESX also accepts raw `directBoot.*` keys through ExtraConfig, so every ExtraConfig source must be covered.
- `checksum` and `defaultInitrds` are read-only.
- vCenter rejects `directBootInfo` in template operations.
- Direct boot requires hardware version 23, introduced in ESX 9.2. govmomi tags the `directBootInfo` property with VIM version `9.1.0.0`.

## Observations on testbeds

- **VMFS.** vCenter accepts a datastore path such as `[local-0] vm/vmlinuz` and writes the matching `/vmfs/volumes/<uuid>/...` path to the `.vmx`. No conversion is needed.
- **vSAN.** Not verified. The build tested accepted `directBootInfo` but did not forward it to ESX, for vSAN or VMFS. On vSAN a directory's friendly name is a symbolic link to a UUID-named directory.
- **Reading the configuration back.** `config.directBootInfo` was empty when read from one vCenter build, although the keys were in the `.vmx`. vCenter rejects the property at the client's default VIM version, so the E2E client uses the service version. Whether that explains the empty value is not confirmed. If it does not, the `.vmx` keys are the alternative to check. The provider does not depend on the property alone; it also checks the image type.

## vm-operator

- **Fast deploy** copies each `FilePaths` entry into the VM directory and attaches each `DiskPaths` entry, so blob files must be in neither. Both the direct and linked modes accept an empty disk list.
- **Cached file versions.** `status.locations` has no content version, and files of earlier versions stay on the datastore. A location can therefore be Ready with files of another version when a sync fails after new metadata is published, or when the image changes during placement. The cache directory name includes a hash of the content version, which the create path can check without an API change.
- **Default bootstrap.** With no `spec.bootstrap`, VM Operator applies LinuxPrep to Linux-family guest IDs. `otherGuest64` is not in that family.
- **Snapshot revert** replaces the whole VM spec with the one saved in the snapshot, and the webhook then validates it as an update by VM Operator.
- **Class ExtraConfig.** Class conversion turns raw ExtraConfig entries into typed defaults, except for keys that a VM's `spec.advanced.extraConfig` does not accept.

## Consumer

- The WCP Image Controller creates Image-fetcher VMs and sets the image only at create. It does not need to set a guest ID.
- It verifies image integrity itself from vCenter, so VM Operator ignores `sha256`.
- Clusters can include hosts older than ESX 9.2, so placement must see the hardware version.
