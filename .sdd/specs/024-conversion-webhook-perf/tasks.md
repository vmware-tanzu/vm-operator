# Conversion webhook performance tasks

**Epic**: Pending

- [x] T001 Add typed serialization and retain the existing writer and reader in `api/utilconversion`.
- [x] T002 Migrate the spoke converters and shared class helper in `api/v1alpha1` through `api/v1alpha6`.
- [x] T003 Verify annotation compatibility, metadata edits and VM allocation costs in `api/test/utilconversion`.
- [x] T004 Save selected v1alpha5 VirtualMachine spec fields, including the full hub network spec, and test both annotation formats with spoke edits and reordered NICs.
- [x] T005 Reuse decoded VM fields in v1alpha1–v1alpha5 and test ownership, CD-ROM edits and empty policy lists in `api/test/utilconversion`.
- [x] T006 Share VirtualMachineGroup delay preservation in `api/v1alpha6/virtualmachinegroup_conversion.go` across v1alpha2–v1alpha5 and test both annotation formats in `api/test/utilconversion/conversion_test.go`.
- [x] T007 Preserve snapshot disks in `api/v1alpha5/virtualmachinesnapshot_conversion.go` and test both annotation formats in `api/test/utilconversion/conversion_test.go`.
- [x] T008 Save only restored fields for VirtualMachineImageCache in `api/v1alpha3` through `api/v1alpha5`, test both annotation formats in `api/test/utilconversion/conversion_test.go` and fuzz the v1alpha3 and v1alpha4 conversions.
- [x] T009 Reuse decoded template hardware in the v1alpha3–v1alpha5 `virtualmachinereplicaset_conversion.go`.
- [x] T010 Cache class `vmx` keys in `api/v1alpha6/virtualmachineclass_advanced_helpers.go` and benchmark class conversion in `api/test/utilconversion/conversion_test.go`.
