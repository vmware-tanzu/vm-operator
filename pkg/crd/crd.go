// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crd

import (
	"context"
	"embed"
	"fmt"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/vmware-tanzu/vm-operator/config/crd"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

// UnstructuredBases returns a list of the base CRDs.
func UnstructuredBases() ([]unstructured.Unstructured, error) {
	files, err := crd.Bases.ReadDir("bases")
	if err != nil {
		return nil, fmt.Errorf("failed to read embedded crd bases: %w", err)
	}

	// The following command may be used to list the expected CRD files:
	//
	//   /bin/ls ./config/crd/bases | xargs -n1 echo | sed 's~^\(.\{1,\}\)~case "bases/\1":~g'
	crds := make([]unstructured.Unstructured, len(files))
	for i := range files {
		crds[i].Object = map[string]any{}
		if err := decode(
			crd.Bases,
			"bases/"+files[i].Name(),
			&crds[i]); err != nil {

			return nil, err
		}
	}

	return crds, nil
}

// UnstructuredExternal returns a list of the external CRDs.
func UnstructuredExternal() ([]unstructured.Unstructured, error) {
	files, err := crd.External.ReadDir("external-crds")
	if err != nil {
		return nil, fmt.Errorf(
			"failed to read embedded crd external bases: %w", err)
	}

	// The following command may be used to list the expected CRD files:
	//
	//   /bin/ls ./config/crd/external-crds | xargs -n1 echo | sed 's~^\(.\{1,\}\)~case "external-crds/\1":~g'
	crds := make([]unstructured.Unstructured, len(files))
	for i := range files {
		crds[i].Object = map[string]any{}
		if err := decode(
			crd.External,
			"external-crds/"+files[i].Name(),
			&crds[i]); err != nil {

			return nil, err
		}
	}

	return crds, nil
}

// +kubebuilder:rbac:groups=apiextensions.k8s.io,resources=customresourcedefinitions,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apiextensions.k8s.io,resources=customresourcedefinitions/status,verbs=get;update;patch

// Install installs the CRDs into the provided Kubernetes environment based on
// the current set of feature/capability flags. This will also remove any APIs
// from the provided environment if their flags have been disabled.
func Install( //nolint:gocyclo
	ctx context.Context,
	k8sClient ctrlclient.Client,
	mutateFn func(kind string, obj *unstructured.Unstructured) error) error {

	baseCRDs, err := UnstructuredBases()
	if err != nil {
		return fmt.Errorf("failed to read embedded crd bases: %w", err)
	}

	externalCRDs, err := UnstructuredExternal()
	if err != nil {
		return fmt.Errorf("failed to read embedded crd external bases: %w", err)
	}

	crds := slices.Concat(baseCRDs, externalCRDs)
	logger := pkglog.FromContextOrDefault(ctx)
	features := pkgcfg.FromContext(ctx).Features

	for i := range crds {
		c := &crds[i]
		k, _, err := unstructured.NestedString(c.Object, "spec", "names", "kind")
		if err != nil {
			return fmt.Errorf("failed to get crd name: %w", err)
		}

		logger.Info("Processing CRD", "kind", k)

		if mutateFn != nil {
			if err := mutateFn(k, c); err != nil {
				return fmt.Errorf("failed to mutate crd %s: %w", k, err)
			}
		}

		// Use the following command from the root of this project to print a
		// full and current list of CRD names:
		//
		//   /bin/ls ./config/crd/bases | xargs -I% -n1 grep '    kind: ' config/crd/bases/% | sed 's~^.\{1,\}: \(.\{1,\}\)~case "\1":~g'
		//
		// The output from the above command may be pasted directly into the
		// following "switch" statement in order to keep it up-to-date.
		switch k {
		case "ComputePolicy",
			"PolicyEvaluation",
			"RequiredDuringExecutionVMPlacementPolicy",
			"TagPolicy":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VSpherePolicies,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "AutomaticVMEvictionPolicy",
			"BestEffortRestartPolicy":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VSpherePolicies && features.VMEviction,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "ControlledRebalancingPolicy":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VSpherePolicies && features.ControlledRebalancingPolicy,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "Tag":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.TaggingAPI,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "StoragePolicy":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.BringYourOwnEncryptionKey ||
					features.VMSharedDisks ||
					features.AllDisksArePVCs ||
					features.FastDeploy ||
					features.HostLocalStorage,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "EncryptionClass":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.BringYourOwnEncryptionKey,
				c,
				k,
				nil); err != nil {

				return err
			}
		// case "ClusterVirtualMachineImage":
		// case "ContentLibraryProvider":
		// case "ContentSourceBinding":
		// case "ContentSource":
		// case "VirtualMachineClassBinding":
		// case "VirtualMachineClass":
		case "VirtualMachineClassInstance":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.ImmutableClasses,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "VirtualMachineGroupPublishRequest":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VMGroups,
				c,
				k,
				nil); err != nil {

				return err
			}
		case "VirtualMachineGroup":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VMGroups,
				c,
				k,
				func(
					kind string,
					obj *unstructured.Unstructured,
					shouldRemoveFields bool) error {

					if !features.VMServiceClasslessVM {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("bootOrder", "[]", "powerOffDelay")); err != nil {

							return err
						}
					}

					return nil
				}); err != nil {

				return err
			}
		case "VirtualMachineImageCache":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.FastDeploy,
				c,
				k,
				nil); err != nil {

				return err
			}
		// case "VirtualMachineImage":
		// case "VirtualMachinePublishRequest":
		case "VirtualMachineReplicaSet":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.K8sWorkloadMgmtAPI,
				c,
				k,
				func(kind string, obj *unstructured.Unstructured, shouldRemoveFields bool) error {
					if features.BringYourOwnNetworkInterface {
						return nil
					}
					if err := removeFields(ctx, k, obj, shouldRemoveFields,
						specFieldPath("template", "spec", "network", "interfaces", "[]", "externalRef")); err != nil {
						return err
					}
					return removeValidationRules(ctx, k, obj, shouldRemoveFields,
						specCELPath("template", "spec", "network", "interfaces", "[]"), "externalRef")
				}); err != nil {

				return err
			}
		case "VirtualMachine":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				true,
				c,
				k,
				func(
					kind string,
					obj *unstructured.Unstructured,
					shouldRemoveFields bool) error {

					if !features.ImmutableClasses {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("class")); err != nil {

							return err
						}
					}

					if !features.VMGroups {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("bootOptions"),
							specFieldPath("groupName")); err != nil {

							return err
						}
					}

					if !features.VMSnapshots {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("currentSnapshotName"),
							statusFieldPath("currentSnapshot"),
							statusFieldPath("rootSnapshots")); err != nil {

							return err
						}
					}

					if !features.VSpherePolicies {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("policies"),
							statusFieldPath("policies")); err != nil {

							return err
						}
					}

					if !features.GuestCustomizationVCDParity {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("bootstrap", "linuxPrep", "password"),
							specFieldPath("bootstrap", "linuxPrep", "scriptText"),
							specFieldPath("bootstrap", "linuxPrep", "expirePasswordAfterNextLogin"),
							specFieldPath("bootstrap", "sysprep", "sysprep", "scriptText"),
							specFieldPath("bootstrap", "sysprep", "sysprep", "expirePasswordAfterNextLogin"),
						); err != nil {

							return err
						}
					}

					if !features.VMSharedDisks && !features.AllDisksArePVCs {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("volumes", "[]", "applicationType"),
							specFieldPath("volumes", "[]", "controllerBusNumber"),
							specFieldPath("volumes", "[]", "controllerType"),
							specFieldPath("volumes", "[]", "diskMode"),
							specFieldPath("volumes", "[]", "sharingMode"),
							specFieldPath("volumes", "[]", "unitNumber"),

							specFieldPath("hardware", "ideControllers"),
							specFieldPath("hardware", "nvmeControllers"),
							specFieldPath("hardware", "sataControllers"),
							specFieldPath("hardware", "scsiControllers"),
							// Only remove part of RAC related fields, keeping
							// the remaining cdrom configs.
							specFieldPath("hardware", "cdrom", "[]", "controllerBusNumber"),
							specFieldPath("hardware", "cdrom", "[]", "controllerType"),
							specFieldPath("hardware", "cdrom", "[]", "unitNumber"),

							statusFieldPath("volumes", "[]", "controllerBusNumber"),
							statusFieldPath("volumes", "[]", "controllerType"),
							statusFieldPath("volumes", "[]", "diskMode"),
							statusFieldPath("volumes", "[]", "sharingMode"),

							statusFieldPath("hardware", "controllers"),
						); err != nil {

							return err
						}
					}

					if !features.VMServiceClasslessVM {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("advanced", "preferHtEnabled"),
							specFieldPath("advanced", "hugePages1GEnabled"),
							specFieldPath("advanced", "timeTrackerLowLatencyEnabled"),
							specFieldPath("advanced", "cpuAffinityExclusiveNoStatsEnabled"),
							specFieldPath("advanced", "vmxSwapEnabled"),
							specFieldPath("advanced", "pnumaNodeAffinity"),
							specFieldPath("advanced", "extraConfig"),
							specFieldPath("network", "interfaces", "[]", "vnumaNodeID"),
							specFieldPath("network", "interfaces", "[]", "vmxnet3"),
							specFieldPath("network", "interfaces", "[]", "advancedProperties"),
							specFieldPath("resources"),
							specFieldPath("cpuAdvanced"),
							specFieldPath("memoryAdvanced"),
							statusFieldPath("extraConfig"),
						); err != nil {

							return err
						}
						if err := removeValidationRules(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specCELPath("network", "interfaces", "[]"),
							"vmxnet3",
						); err != nil {

							return err
						}
					}

					// The interface type is also used by VMNetworkUnitNumbers:
					// type SRIOV marks an interface whose unit number does not
					// identify its device, and the NIC unit-number backfill
					// records it. Remove the field only when neither feature
					// is enabled.
					if !features.VMServiceClasslessVM && !features.VMNetworkUnitNumbers {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("network", "interfaces", "[]", "type")); err != nil {

							return err
						}
					}

					if !features.BringYourOwnNetworkInterface {
						if err := removeFields(ctx, k, obj, shouldRemoveFields,
							specFieldPath("network", "interfaces", "[]", "externalRef")); err != nil {
							return err
						}
						if err := removeValidationRules(ctx, k, obj, shouldRemoveFields,
							specCELPath("network", "interfaces", "[]"), "externalRef"); err != nil {
							return err
						}
					}

					if !features.VMNetworkUnitNumbers {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("network", "interfaces", "[]", "unitNumber"),
							statusFieldPath("network", "interfaces", "[]", "unitNumber")); err != nil {

							return err
						}
					}

					if !features.WorkloadIPv6 {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("network", "interfaces", "[]", "ipamModes"),
						); err != nil {

							return err
						}
						if err := removeValidationRules(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specCELPath("network", "interfaces", "[]"),
							"ipamModes",
						); err != nil {

							return err
						}
					}

					return nil
				}); err != nil {

				return err
			}

		case "VirtualMachineService":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				true,
				c,
				k,
				func(
					kind string,
					obj *unstructured.Unstructured,
					shouldRemoveFields bool) error {

					if !features.WorkloadIPv6 {
						if err := removeFields(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specFieldPath("ipFamilies"),
							specFieldPath("ipFamilyPolicy"),
						); err != nil {

							return err
						}
						if err := removeValidationRules(
							ctx,
							k,
							obj,
							shouldRemoveFields,
							specCELPath(),
							"ipFamilies",
							"ipFamilyPolicy",
						); err != nil {

							return err
						}
					}

					return nil
				}); err != nil {

				return err
			}
		// case "VirtualMachineSetResourcePolicy":
		case "VirtualMachineSnapshot":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VMSnapshots,
				c,
				k,
				nil); err != nil {

				return err
			}
		// case "VirtualMachineWebConsoleRequest":
		// case "WebConsoleRequest":
		case "ConfigTarget",
			"VirtualMachineClassInventory",
			"VirtualMachineConfigOptions",
			"VirtualMachineGuestOptions":
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				features.VMServiceClasslessVM,
				c,
				k,
				nil); err != nil {

				return err
			}
		default:
			if err := updateOrDeleteUnstructured(
				ctx,
				k8sClient,
				true,
				c,
				k,
				nil); err != nil {

				return err
			}
		}
	}

	return nil
}

func removeFields(
	ctx context.Context,
	k string,
	c *unstructured.Unstructured,
	shouldRemoveFields bool,
	fields ...[]string) error {

	logger := pkglog.FromContextOrDefault(ctx)

	for _, f := range fields {
		if !shouldRemoveFields {
			logger.Info(
				"Skipping CRD field removal",
				"kind", k,
				"field", strings.Join(f, "."))
		} else {
			logger.Info(
				"Removing CRD field",
				"kind", k,
				"field", strings.Join(f, "."))

			versions, _, err := unstructured.NestedSlice(
				c.Object, "spec", "versions")
			if err != nil {
				return fmt.Errorf(
					"failed to get crd %s versions: %w", k, err)
			}

			for k := range versions {
				v := versions[k].(map[string]any)
				unstructured.RemoveNestedField(v, f...)
			}

			if err := unstructured.SetNestedSlice(
				c.Object,
				versions,
				"spec",
				"versions"); err != nil {
				return fmt.Errorf(
					"failed to remove fields for crd %q: %w", k, err)
			}
		}
	}
	return nil
}

func updateOrDeleteUnstructured(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	enabled bool,
	c *unstructured.Unstructured,
	k string,
	mutateFn func(
		kind string,
		obj *unstructured.Unstructured,
		shouldRemoveFields bool) error,
) error {

	logger := pkglog.FromContextOrDefault(ctx)

	obj := unstructured.Unstructured{
		Object: map[string]any{},
	}
	obj.SetGroupVersionKind(c.GroupVersionKind())
	obj.SetName(c.GetName())
	obj.SetNamespace(c.GetNamespace())

	exists := true
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKeyFromObject(&obj),
		&obj); err != nil {

		if !apierrors.IsNotFound(err) {
			return fmt.Errorf("failed to get crd %q: %w", k, err)
		}

		exists = false
	}

	if !exists {
		//
		// Create the CRD
		//

		if enabled {
			if mutateFn != nil {
				logger.Info("Mutating CRD on create", "kind", k)
				if err := mutateFn(k, c, true); err != nil {
					return fmt.Errorf(
						"failed to mutate crd %q on create: %w", k, err)
				}
			}

			logger.Info("Creating CRD", "kind", k)
			if err := k8sClient.Create(ctx, c); err != nil {
				return fmt.Errorf("failed to create crd %q: %w", k, err)
			}
			logger.V(4).Info("Created CRD", "kind", k)
		} else {
			logger.Info("Skipped creation of CRD", "kind", k)
		}

		return nil
	}

	if !enabled {
		//
		// Delete the CRD
		//

		if pkgcfg.FromContext(ctx).CRDCleanupEnabled {
			logger.Info("Deleting CRD", "kind", k)
			if err := k8sClient.Delete(ctx, c); err != nil {
				if !apierrors.IsNotFound(err) {
					return fmt.Errorf("failed to delete crd %s: %w", k, err)
				}
			} else {
				logger.V(4).Info("Deleted CRD", "kind", k)
			}
		} else {
			logger.Info("Skipped CRD deletion", "kind", k)
		}
		return nil
	}

	//
	// Update the CRD
	//

	// Preserve the current object for comparison and patch generation.
	original := obj.DeepCopy()
	objPatch := ctrlclient.MergeFrom(original)

	// Get a possible CustomResourceConversion field value.
	crc, hasCRC, err := unstructured.NestedMap(
		obj.Object,
		"spec", "conversion")
	if err != nil {
		return fmt.Errorf("failed to get crd %q conversion: %w", k, err)
	}

	// Copy the new spec into position.
	spec, _, err := unstructured.NestedMap(c.Object, "spec")
	if err != nil {
		return fmt.Errorf("failed to get crd %q spec: %w", k, err)
	}
	if err := unstructured.SetNestedMap(
		obj.Object,
		spec,
		"spec"); err != nil {
		return fmt.Errorf("failed to set crd %q spec: %w", k, err)
	}

	// Reapply the CustomResourceConversion if one existed.
	if hasCRC {
		if err := unstructured.SetNestedMap(
			obj.Object,
			crc,
			"spec", "conversion"); err != nil {
			return fmt.Errorf("failed to set crd %q conversion: %w", k, err)
		}
	}

	// Do possible mutations.
	if mutateFn != nil {
		logger.Info("Mutating CRD on update", "kind", k)
		if err := mutateFn(
			k,
			&obj,
			pkgcfg.FromContext(ctx).CRDCleanupEnabled); err != nil {

			return fmt.Errorf(
				"failed to mutate crd %q on update: %w", k, err)
		}
	}

	// Avoid a write when the entire merge patch is empty after applying
	// mutations and preserving the existing conversion configuration.
	patchData, err := objPatch.Data(&obj)
	if err != nil {
		return fmt.Errorf("failed to generate patch for crd %q: %w", k, err)
	}
	if string(patchData) == "{}" {
		logger.Info("Skipped patch of unchanged CRD", "kind", k)
		return nil
	}

	// Patch the CRD with the change.
	if err := k8sClient.Patch(ctx, &obj, ctrlclient.RawPatch(objPatch.Type(), patchData)); err != nil {
		return fmt.Errorf("failed to patch crd %q: %w", k, err)
	}
	logger.Info("Patched CRD", "kind", k)

	return nil
}

func decode(fs embed.FS, fileName string, dst ctrlclient.Object) error {
	data, err := fs.ReadFile(fileName)
	if err != nil {
		return fmt.Errorf("failed to read embedded crd: %w", err)
	}
	if err := yaml.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("failed to decode embedded crd: %w", err)
	}
	return nil
}

func specFieldPath(fieldNames ...string) []string {
	result := []string{"schema", "openAPIV3Schema", "properties", "spec", "properties"}
	result = append(result, fieldNames[0])
	for _, name := range fieldNames[1:] {
		// Use "[]" to indicate previous element is an array type.
		if name == "[]" {
			result = append(result, "items")
			continue
		}
		result = append(result, "properties", name)
	}
	return result
}

func statusFieldPath(fieldNames ...string) []string {
	result := []string{"schema", "openAPIV3Schema", "properties", "status", "properties"}
	result = append(result, fieldNames[0])
	for _, name := range fieldNames[1:] {
		// Use "[]" to indicate previous element is an array type.
		if name == "[]" {
			result = append(result, "items")
			continue
		}
		result = append(result, "properties", name)
	}
	return result
}

// specCELPath returns the path to the x-kubernetes-validations array for a
// spec schema object, relative to a CRD version entry. With no arguments it
// returns the spec-level validations path. With arguments it returns the
// validations path for the schema at that field path (use "[]" for array
// items, e.g. "network", "interfaces", "[]").
func specCELPath(fieldNames ...string) []string {
	if len(fieldNames) == 0 {
		return []string{"schema", "openAPIV3Schema", "properties", "spec", "x-kubernetes-validations"}
	}
	return append(specFieldPath(fieldNames...), "x-kubernetes-validations")
}

// removeValidationRules removes x-kubernetes-validations entries from the
// schema object at validationsPath that reference (by "self.<fieldName>"
// substring match) any of the given fieldNames. This prevents the
// kube-apiserver from rejecting a CRD because a CEL rule references a field
// that was removed from the schema.
func removeValidationRules(
	ctx context.Context,
	k string,
	c *unstructured.Unstructured,
	shouldRemove bool,
	validationsPath []string,
	fieldNames ...string) error {

	if !shouldRemove {
		return nil
	}

	versions, _, err := unstructured.NestedSlice(c.Object, "spec", "versions")
	if err != nil {
		return fmt.Errorf("failed to get crd %s versions: %w", k, err)
	}

	changed := false
	for i := range versions {
		v := versions[i].(map[string]any)

		existing, _, _ := unstructured.NestedSlice(v, validationsPath...)
		if len(existing) == 0 {
			continue
		}

		versionChanged := false
		var filtered []interface{}
		for _, entry := range existing {
			ruleMap, ok := entry.(map[string]interface{})
			if !ok {
				filtered = append(filtered, entry)
				continue
			}
			ruleText, _ := ruleMap["rule"].(string)

			references := false
			for _, fieldName := range fieldNames {
				// Use "self.<fieldName>" to avoid substring false-positives
				// (e.g. matching "type" inside "type(self)").
				if strings.Contains(ruleText, "self."+fieldName) {
					references = true
					break
				}
			}
			if references {
				versionChanged = true
				changed = true
			} else {
				filtered = append(filtered, entry)
			}
		}

		if versionChanged {
			if len(filtered) == 0 {
				unstructured.RemoveNestedField(v, validationsPath...)
			} else if err := unstructured.SetNestedSlice(v, filtered, validationsPath...); err != nil {
				return fmt.Errorf("failed to update CEL rules for crd %q: %w", k, err)
			}
		}
	}

	if changed {
		pkglog.FromContextOrDefault(ctx).Info(
			"Removing CRD CEL rules referencing removed fields",
			"kind", k,
			"fields", strings.Join(fieldNames, ","))
		if err := unstructured.SetNestedSlice(c.Object, versions, "spec", "versions"); err != nil {
			return fmt.Errorf("failed to update versions for crd %q: %w", k, err)
		}
	}
	return nil
}
