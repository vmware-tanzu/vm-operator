# VMIC blob status

The optional v1alpha6 `status.blob` replaces `status.ovf` on successful blob publication. Its optional string fields `configMapName` and `providerVersion` identify the namespaced ConfigMap and the observed content version. Both are controller-managed and change on successful refresh. The mutable ConfigMap holds the original JSON in `value` and the version in `contentVersion`, together limited to 1 MiB. The version must match `spec.providerVersion` and the library version when fetching data. No new spec fields or immutability rules.

For US1, a metadata-only cache has no provider or file conditions.

```yaml
status:
  blob:
    configMapName: vmi-example
    providerVersion: "2"
```

For US2, each requested location reports files by logical name and destination path.

```yaml
status:
  locations:
  - datacenterID: datacenter-1
    datastoreID: datastore-2
    profileID: example
    files:
    - {name: vmlinuz, type: Other, id: "[ds] cache/kernel"}
    - {name: metadata.json, type: Other, id: "[ds] cache/metadata.json"}
```

`VirtualMachineImageCacheHardwareReady` reports metadata readiness. Failure sets reason `Failed` and blocks requested `VirtualMachineImageCacheProviderReady` and `VirtualMachineImageCacheFilesReady` with reason `Blocked`. Provider failures block file work for blobs. Files readiness aggregates per-location `Ready`. Top-level `Ready` summarizes applicable work.

For ISO images, the ConfigMap pairs the null envelope with `itemType: iso` after a successful library lookup. Other formats omit this key. Existing unmarked null entries require confirmation. When hardware matches the requested version, a library lookup failure leaves hardware ready and fails provider readiness. A failed blob copy leaves successful locations ready and retries the failed work.

Older v1alpha3–v1alpha5 object views omit the blob field. Conversion preserves hub data in the conversion annotation and restores it on round trip. The controller can rebuild metadata after a missing status or ConfigMap.
