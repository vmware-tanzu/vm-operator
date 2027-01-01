# Conversion webhook performance

**Epic**: Pending

The current annotation writer converts the entire hub object into nested maps before discarding metadata. Managed fields make this particularly expensive on VM reads through older API versions.

1. Add a generic writer in `api/utilconversion` that encodes type metadata and pointers to the spec and status directly. Share annotation storage with the existing `MarshalData` helper and keep the existing reader.
2. Migrate the v1alpha1 to v1alpha5 writers. Keep class and class instance projections, metadata isolation and legacy CPU handling intact. Retain nested metadata such as ReplicaSet template labels.
3. Compare decoded annotations with the previous writer, verify older API edits survive round trips and benchmark VM conversion with managed fields. JSON key order can change. The annotation key and decoded data must remain compatible across upgrades and rollbacks.

This refactor leaves field restoration, API schemas and the webhook registration unchanged. It requires no cluster configuration or rollout coordination.

## Phase 2

The v1alpha5 VirtualMachine writer stores a subset of the hub spec. Retain the hub JSON field names and full status so the existing reader works with either annotation. Save the complete hub network spec to avoid duplicating the NIC schema. Restore only hub-only fields and explicit DHCP false values, matching NICs by name so client edits and reordering on the spoke survive.

## VM restoration

When converting a VM back to the hub, transfer hardware, affinity, policies and NIC IPAM modes from the freshly decoded annotation wherever the reader previously copied them. Keep spoke CD-ROM edits and match controller fields by name. Preserve explicitly empty policy lists. Assign decoded IPAM modes directly in v1alpha2–v1alpha5 because the writer omits empty lists. Verify ownership with mutation tests and measure allocations across all five spokes.

## VirtualMachineGroup

Share the v1alpha2–v1alpha5 annotation writer and reader in v1alpha6. Copy only `spec.bootOrder[].powerOffDelay` in both directions using hub types. Keep every boot order position, including entries without a delay, and restore only positions still present in the spoke. Verify that both full and compact annotations preserve spoke edits.

## VirtualMachineSnapshot

Save only `status.disks` in the v1alpha5 conversion annotation using the hub status type. Keep the full disk entries and verify that both full and compact annotations restore them without overwriting spoke edits to shared spec or status fields.

## Remaining resources

For VirtualMachineImageCache, save only what `ConvertTo` restores: the full status in v1alpha3 and v1alpha4, and `status.blob` in v1alpha5. Full annotations from earlier writers still restore the same fields, and the readers do not change.

VirtualMachinePublishRequest and VirtualMachineService keep the full annotation. Trimming it would add a second place to update for each new hub field, for little gain.

VirtualMachineReplicaSet (v1alpha3–v1alpha5) keeps the full annotation but takes ownership of the decoded template hardware instead of copying it.

For VirtualMachineClass and VirtualMachineClassInstance, resolve the `vmx` struct tags of the advanced fields once at package initialization. Previously every ConfigSpec promotion and projection reflected on them, including once per `extraConfig` entry.
