# Blob images in VirtualMachineImageCache

- **Feature branch**: `aniketd/4423-blob-type-for-vmic`
- **Fork**: `aniket-deole/vm-operator`
- **PR target**: `vmware-tanzu/vm-operator`, main
- **Created**: 2026-12-19
- **Status**: Draft
- **Epic**: TBD

## Goals

- The cache MUST process blob items only on Supervisors with Fast Deploy and PodVM v2 enabled.
- Hardware readiness MUST require valid metadata for the requested version. A cache with no locations MUST support metadata alone.
- Every requested location MUST contain every blob file unchanged before becoming ready.

## Non-goals

- Booting a VM, interpreting metadata fields beyond those needed to validate an item, changing the disk format of OVF images or deleting previously cached datastore files.

## User stories and acceptance criteria

### US1 — Platform engineer

A valid item has exactly one named kernel and zero or more named initrds, all present in the item. The kernel and every initrd MUST set `shared` to `true`, because VMs boot from the cached files in place and vSphere requires files that are not shared to be in the VM's home directory. An item that omits the flag or sets it to `false` is invalid, including one cached before this requirement: its hardware becomes not ready until the item is republished with the flag. The cache publishes the original metadata and version, including after upgrading a cache with a null OVF. Repeated reconciliation of a current metadata-only cache requires no library lookup. A missing, malformed, oversized or incomplete document prevents copying. A failed update preserves the last good metadata. A version mismatch retries without publishing mismatched data. Disabling PodVM v2 prevents further blob downloads and copies even for existing caches.

When the cached hardware still matches the requested version, a failed lookup or a newer library version leaves hardware ready. The provider reports the failure and retries without copying files. This also applies to OVF and confirmed ISO items. A legacy null envelope alone cannot establish that an item is an ISO.

### US2 — CSP admin

Adding a location to a valid cache copies all files, including metadata and files ending in .vmdk, as opaque files. Failed synchronization or incomplete storage prevents a successful copy. Removing the last location removes its readiness requirements. Existing VM and OVF images retain their disk handling.

A blob copy failure at one location does not prevent attempts at other locations. The cache reports each result and retries failed work. If an OVF download session reports a different version, the cache retries without copying disks into the requested version's directory.

## Open questions

- [NEEDS CLARIFICATION: Feature owner to confirm the parent epic for vmop-4423 before merge.]
