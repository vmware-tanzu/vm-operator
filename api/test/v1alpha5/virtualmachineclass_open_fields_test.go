// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// This is the schema test for the conversion rule that a converted class lets
// its VMs do exactly what they could do before (spec 015, T035 and T106d):
// every field a v1alpha5 VM could set that has a class policy path is listed
// in a converted class as {} (or {default: v}), and no other field is.
//
// Every leaf path of the v1alpha5 VirtualMachineSpec must be in exactly one of
// the tables below, so a field added to the VM spec cannot be missed. The test
// derives the VM paths from the Go type; the tables only classify them.
//
// When a story adds a class policy for a VM field, it moves that field's entry
// from classPathPending to classPathMapped in the same change; the test fails
// until it does.
var (
	// classPathMapped lists VM spec paths that have a class policy path in the
	// v1alpha6 class, and what a converted class holds there.
	classPathMapped = map[string]string{
		"spec.minHardwareVersion": "hardware.version",
		"spec.network.interfaces": "network.interfaces",
	}

	// classPathPending lists VM spec paths whose class policy is planned but
	// not in the v1alpha6 class schema yet (model.md, "Per-field reference"),
	// with the class path it will use. The class path must not exist yet.
	classPathPending = map[string]string{
		"spec.bootOptions.firmware":            "bootOptions.firmware",
		"spec.bootOptions.networkBootProtocol": "bootOptions.networkBootProtocol",
	}

	// classPathExcluded lists VM spec paths that have no class policy path and
	// are never checked against a class, with the reason. model.md ("Per-field
	// reference") names every one of them as having no class counterpart.
	classPathExcluded = map[string]string{
		"spec.advanced.changeBlockTracking":           "not governed by the class: already shipped, not telco-required (vmop decision 2026-12-11)",
		"spec.bootOptions.efiSecureBoot":              "not governed by the class: already shipped, not telco-required (vmop decision 2026-12-11)",
		"spec.bootOptions.bootDelay":                  "not governed by the class: already shipped, not telco-required (vmop decision 2026-12-11)",
		"spec.bootOptions.bootRetry":                  "not governed by the class: already shipped, not telco-required (vmop decision 2026-12-11)",
		"spec.bootOptions.bootRetryDelay":             "not governed by the class: already shipped, not telco-required (vmop decision 2026-12-11)",
		"spec.image":                                  "per-VM input: the image",
		"spec.imageName":                              "per-VM input: the image",
		"spec.className":                              "selects the class",
		"spec.class":                                  "references the class instance",
		"spec.storageClass":                           "per-VM input: storage",
		"spec.crypto":                                 "per-VM input: encryption",
		"spec.bootstrap":                              "per-VM input: guest bootstrap",
		"spec.volumes":                                "per-VM input: volumes",
		"spec.affinity":                               "per-VM input: placement",
		"spec.reserved":                               "per-VM input: resource policy",
		"spec.powerState":                             "per-VM runtime state",
		"spec.powerOffMode":                           "per-VM runtime state",
		"spec.suspendMode":                            "per-VM runtime state",
		"spec.restartMode":                            "per-VM runtime state",
		"spec.nextRestartTime":                        "per-VM runtime state",
		"spec.readinessProbe":                         "per-VM input: readiness",
		"spec.instanceUUID":                           "per-VM identity",
		"spec.biosUUID":                               "per-VM identity",
		"spec.guestID":                                "per-VM input: guest OS",
		"spec.currentSnapshotName":                    "per-VM runtime state",
		"spec.groupName":                              "per-VM input: group membership",
		"spec.policies":                               "per-VM input: policy references",
		"spec.promoteDisksMode":                       "per-VM input: disk promotion",
		"spec.network.hostName":                       "per-VM input: network names",
		"spec.network.domainName":                     "per-VM input: network names",
		"spec.network.disabled":                       "per-VM input: network",
		"spec.network.nameservers":                    "per-VM input: network addresses",
		"spec.network.searchDomains":                  "per-VM input: network names",
		"spec.hardware":                               "per-VM input: CD-ROM and controllers",
		"spec.advanced.bootDiskCapacity":              "per-VM input: boot disk",
		"spec.advanced.defaultVolumeProvisioningMode": "per-VM input: volumes",
		"spec.bootOptions.bootOrder":                  "per-VM input: boot order",
	}

	// classOwnedPaths lists the class paths that hold class presets rather
	// than a policy for a VM field; a converted class lists them as it always
	// has, so they are not an opened VM field.
	classOwnedPaths = []string{
		"cpu", "memory", "resources", "reservedProfileName", "reservedSlots",
		"controllerName", "description", "configSpec", "unlistedFieldPolicy",
		"externalID", "name",
		"hardware.instanceStorage", "hardware.vGPUs",
		"hardware.dynamicDirectPathIODevices",
	}
)

var _ = Describe("VMClass open fields", Label("api"), func() {
	var vmPaths []string

	BeforeEach(func() {
		vmPaths = nil
		collectJSONLeafPaths(reflect.TypeOf(vmopv1a5.VirtualMachineSpec{}), "spec", nil, &vmPaths)
		Expect(vmPaths).NotTo(BeEmpty())
	})

	classify := func(path string) (kind, key string) {
		best := ""
		for _, t := range []struct {
			kind  string
			paths map[string]string
		}{
			{"mapped", classPathMapped},
			{"pending", classPathPending},
			{"excluded", classPathExcluded},
		} {
			for p := range t.paths {
				if (path == p || strings.HasPrefix(path, p+".")) && len(p) > len(best) {
					best, kind = p, t.kind
				}
			}
		}
		return kind, best
	}

	It("classifies every field of the v1alpha5 VM spec", func() {
		var unclassified []string
		for _, p := range vmPaths {
			if kind, _ := classify(p); kind == "" {
				unclassified = append(unclassified, p)
			}
		}
		Expect(unclassified).To(BeEmpty(),
			"a field of the v1alpha5 VM spec is in none of classPathMapped, classPathPending or classPathExcluded. "+
				"Decide whether it has a class policy path, then add it to the matching table.")
	})

	It("has no stale entries", func() {
		for _, table := range []map[string]string{classPathMapped, classPathPending, classPathExcluded} {
			for p := range table {
				found := false
				for _, v := range vmPaths {
					if v == p || strings.HasPrefix(v, p+".") {
						found = true
						break
					}
				}
				Expect(found).To(BeTrue(), "%s is not a path of the v1alpha5 VM spec", p)
			}
		}
	})

	It("keeps each field in one table", func() {
		for p := range classPathMapped {
			Expect(classPathPending).NotTo(HaveKey(p))
			Expect(classPathExcluded).NotTo(HaveKey(p))
		}
		for p := range classPathPending {
			Expect(classPathExcluded).NotTo(HaveKey(p))
		}
	})

	It("has the class path of every mapped field and not yet of a pending one", func() {
		for vmPath, classPath := range classPathMapped {
			Expect(hasJSONPath(reflect.TypeOf(vmopv1.VirtualMachineClassSpec{}), classPath)).To(BeTrue(),
				"%s maps to class path %s, which is not in the v1alpha6 class spec", vmPath, classPath)
		}
		for vmPath, classPath := range classPathPending {
			Expect(hasJSONPath(reflect.TypeOf(vmopv1.VirtualMachineClassSpec{}), classPath)).To(BeFalse(),
				"%s now has class path %s: move it from classPathPending to classPathMapped", vmPath, classPath)
		}
	})

	It("lists exactly the mapped fields in a converted class", func() {
		spoke := &vmopv1a5.VirtualMachineClass{}
		Expect(json.Unmarshal([]byte(`{
			"metadata":{"name":"c","namespace":"ns"},
			"spec":{
				"hardware":{"cpus":2,"memory":"1Gi","devices":{
					"vgpuDevices":[{"profileName":"gpu-a"}],
					"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2}]},
					"instanceStorage":{"storageClass":"local","volumes":[{"size":"1Gi"}]}},
				"policies":{"resources":{"requests":{"cpu":"1","memory":"1Gi"},"limits":{"cpu":"2","memory":"2Gi"}}},
				"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-19"},
				"reservedProfileID":"profile-a","reservedSlots":2
			}}`), spoke)).To(Succeed())
		var hub vmopv1.VirtualMachineClass
		Expect(spoke.ConvertTo(&hub)).To(Succeed())
		Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))

		data, err := json.Marshal(hub.Spec)
		Expect(err).NotTo(HaveOccurred())
		var spec map[string]any
		Expect(json.Unmarshal(data, &spec)).To(Succeed())

		var listed []string
		collectMapLeafPaths(spec, "", &listed)
		mapped := map[string]bool{}
		for _, classPath := range classPathMapped {
			mapped[classPath] = true
		}
		for _, p := range listed {
			owned := false
			for _, o := range classOwnedPaths {
				if p == o || strings.HasPrefix(p, o+".") {
					owned = true
					break
				}
			}
			if !owned {
				// A range is listed through its bounds and default.
				field := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(p, ".default"), ".min"), ".max")
				Expect(mapped).To(HaveKey(field), "a converted class lists %s, which is not a mapped field", p)
			}
		}
		for classPath := range mapped {
			Expect(listed).To(ContainElement(Or(Equal(classPath), HavePrefix(classPath+"."))), "a converted class does not list %s", classPath)
		}
		Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{Default: int32Ptr(19)}))
	})
})

// collectJSONLeafPaths appends the JSON path of every leaf of a struct type.
// A leaf is a non-struct field, or a struct from another API group such as a
// quantity. The walk passes through slices and pointers.
func collectJSONLeafPaths(t reflect.Type, prefix string, seen []reflect.Type, out *[]string) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct ||
		strings.HasPrefix(t.PkgPath(), "k8s.io/apimachinery") {

		*out = append(*out, prefix)
		return
	}
	for _, s := range seen {
		if s == t {
			*out = append(*out, prefix)
			return
		}
	}
	seen = append(seen, t)
	for i := range t.NumField() {
		f := t.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		switch name {
		case "-":
			continue
		case "":
			collectJSONLeafPaths(f.Type, prefix, seen, out)
		default:
			collectJSONLeafPaths(f.Type, prefix+"."+name, seen, out)
		}
	}
	sort.Strings(*out)
}

// hasJSONPath returns true when a dotted JSON path exists in a struct type.
func hasJSONPath(t reflect.Type, path string) bool {
	for _, name := range strings.Split(path, ".") {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return false
		}
		var next reflect.Type
		for i := range t.NumField() {
			f := t.Field(i)
			if strings.Split(f.Tag.Get("json"), ",")[0] == name {
				next = f.Type
				break
			}
		}
		if next == nil {
			return false
		}
		t = next
	}
	return true
}

// collectMapLeafPaths appends the path of every value of a decoded JSON object
// that is not a non-empty object. An empty object is a leaf: it is a field
// listed with no bounds.
func collectMapLeafPaths(m map[string]any, prefix string, out *[]string) {
	for k, v := range m {
		p := k
		if prefix != "" {
			p = prefix + "." + k
		}
		if child, ok := v.(map[string]any); ok && len(child) > 0 {
			collectMapLeafPaths(child, p, out)
			continue
		}
		*out = append(*out, p)
	}
}
