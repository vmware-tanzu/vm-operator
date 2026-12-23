# Tasks for [blob image caching](spec.md)

[Plan](plan.md) · Epic TBD

## Foundation

- [x] T001 [US1] [vmop-4423] Define the [status contract](model.md) in `api/v1alpha6/virtualmachineimagecache_types.go` and read the capability in `pkg/config/capabilities/capabilities.go`.

## Hardware

- [x] T002 [US1] [vmop-4423] Resolve and validate content in `pkg/providers/vsphere/contentlibrary/cache_item.go` and `pkg/providers/vsphere/contentlibrary/content_library_provider.go`. Bound missing file reports in `pkg/util/blobtemplate/blobtemplate.go` and check the reader in `pkg/providers/vsphere/vmprovider.go`. Cover the corresponding paths in `pkg/providers/vsphere/contentlibrary/content_library_test.go`, `pkg/util/blobtemplate/blobtemplate_test.go` and `pkg/providers/vsphere/vmprovider_sync_vmi_test.go`.
- [x] T003 [US1] [vmop-4423] Consolidate hardware reconciliation in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller.go` and scope test clients by provider ID through `Reconciler.ClientsForItem`.

## Locations and verification

- [x] T004 [US2] [vmop-4423] Resolve the inventory and copy files in `pkg/providers/vsphere/imagecache/files.go`. Preserve opaque files in `pkg/util/vsphere/library/item_cache.go` and test stage transitions in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller_test.go`.
- [x] T005 [US2] [vmop-4423] Add Supervisor scenarios in `test/e2e/vmservice/vmservice/virtualmachine/vm_blob_cache.go` with the capability in `test/e2e/vmservice/consts/consts.go` and registration in `test/e2e/vmservice/vmservice_test.go`.
- [ ] T006 [US2] Validate the experimental scenario on a PodVM v2 Supervisor before removing its experimental label.

## Review follow-up

- [x] T007 [US1] [vmop-4423] Preserve hardware readiness on lookup failures and identify confirmed ISO entries in `pkg/providers/vsphere/contentlibrary/cache_item.go`. Document the capability requirements in `docs/concepts/workloads/vm-controller.md`.
- [x] T008 [US2] [vmop-4423] Detect download version changes in `pkg/providers/vsphere/contentlibrary/content_library_provider.go`, block mismatched OVF copies and retry blob location failures in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller.go`. Cover these transitions in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller_test.go` and library version changes in `test/e2e/vmservice/vmservice/virtualmachine/vm_blob_cache.go`.
- [x] T009 [US1] [vmop-4423] Invalidate old locations on successful blob version changes in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller.go`. Verify failed sync and metadata refresh in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller_test.go` and `test/e2e/vmservice/vmservice/virtualmachine/vm_blob_cache.go`.
- [x] T010 [US1] [vmop-4423] Recheck OVF content versions after storage resolution in `pkg/providers/vsphere/contentlibrary/cache_item.go`, reuse the version mismatch error in `pkg/providers/vsphere/contentlibrary/content_library_provider.go` and test retry on a hardware hit in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller_test.go`.
- [x] T011 [US2] [vmop-4423] Isolate destination inventory errors in `pkg/providers/vsphere/imagecache/files.go`. Verify mixed valid and missing locations in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller_test.go` and `test/e2e/vmservice/vmservice/virtualmachine/vm_blob_cache.go`.
- [x] T012 [US1] [vmop-4423] Restore the status in `api/v1alpha5/virtualmachineimagecache_conversion.go` as v1alpha3 and v1alpha4 do, and verify that all three preserve blob status in `api/test/v1alpha5/conversion_test.go`.
- [x] T013 [US2] [vmop-4423] Retry OVF and VM image failures in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller.go` and classify missing inventory as terminal in `pkg/providers/vsphere/imagecache/files.go`. Verify recovery without another event and mixed transient and invalid locations in `controllers/virtualmachineimagecache/virtualmachineimagecache_controller_test.go`. A Supervisor test cannot inject a transient copy failure, so this has no E2E scenario.
