# Conversion webhook performance tasks

**Epic**: Pending

- [x] T001 Add typed serialization and retain the existing writer and reader in `api/utilconversion`.
- [x] T002 Migrate the spoke converters and shared class helper in `api/v1alpha1` through `api/v1alpha6`.
- [x] T003 Verify annotation compatibility, metadata edits and VM allocation costs in `api/test/utilconversion`.
- [x] T004 Save selected v1alpha5 VirtualMachine spec fields, including the full hub network spec, and test both annotation formats with spoke edits and reordered NICs.
