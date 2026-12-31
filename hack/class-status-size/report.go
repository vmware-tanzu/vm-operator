// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

//go:embed testdata/v1alpha5-vm.json
var v1a5VMJSON []byte

//go:embed testdata/v1alpha5-class.json
var v1a5ClassJSON []byte

type obj = map[string]any

// tier is one scale point. Devices per zone are assumptions; every other
// figure of the zone comes from the ConfigTarget dump.
type tier struct {
	name                   string
	namespaces, classesPer int
	vms                    int
	vgpus, directPath      int
}

var tiers = []tier{
	{"low", 1000, 20, 5000, 5, 10},
	{"typical", 1000, 20, 10000, 30, 100},
	{"high", 1000, 20, 25000, 100, 500},
	{"x-high", 2500, 25, 40000, 200, 1000},
}

// hostLimits are the real per-host limits read from the ConfigTarget.
type hostLimits struct {
	maxCPUs, numaNodes int
	maxMemMiB          int64
	vgpuProfiles       []string
}

func readHost(path string) (hostLimits, error) {
	var h hostLimits
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return h, err
	}
	var ct struct {
		MaxCPUsPerHost int `json:"maxCpusPerHost"`
		NumNumaNodes   int `json:"numNumaNodes"`
		SupportedMaxMB int64
		Profiles       []struct {
			ProfileName string `json:"profileName"`
		} `json:"vgpuProfileInfo"`
	}
	if err := json.Unmarshal(b, &ct); err != nil {
		return h, err
	}
	var raw obj
	if err := json.Unmarshal(b, &raw); err != nil {
		return h, err
	}
	h.maxCPUs, h.numaNodes = ct.MaxCPUsPerHost, ct.NumNumaNodes
	if v, ok := raw["supportedMaxMemMB"].(float64); ok {
		h.maxMemMiB = int64(v)
	}
	for _, p := range ct.Profiles {
		h.vgpuProfiles = append(h.vgpuProfiles, p.ProfileName)
	}
	if h.maxCPUs == 0 || h.maxMemMiB == 0 || len(h.vgpuProfiles) == 0 {
		return h, fmt.Errorf("%s lacks maxCpusPerHost, supportedMaxMemMB or vgpuProfileInfo", path)
	}
	return h, nil
}

func strictDecode(b []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

func toObj(b []byte) obj {
	var o obj
	if err := json.Unmarshal(b, &o); err != nil {
		panic(err)
	}
	return o
}

// fieldsV1 builds the managedFields tree the API server stores for the
// given part of an object: an "f:" key per field, "k:" keys for lists keyed
// by name or type, and an empty object for atomic lists and leaves.
func fieldsV1(v any) any {
	switch t := v.(type) {
	case obj:
		out := obj{}
		for k, c := range t {
			out["f:"+k] = fieldsV1(c)
		}
		return out
	case []any:
		out := obj{}
		for _, e := range t {
			m, ok := e.(obj)
			if !ok {
				return obj{}
			}
			key := "name"
			if _, has := m["type"]; has && m["name"] == nil {
				key = "type"
			}
			if m[key] == nil {
				return obj{}
			}
			kb, _ := json.Marshal(obj{key: m[key]}) //nolint:errchkjson // The value was decoded from JSON, so it marshals.
			out["k:"+string(kb)] = fieldsV1(m)
		}
		return out
	}
	return obj{}
}

func managed(manager, apiVersion, sub string, part any) obj {
	e := obj{
		"manager": manager, "operation": "Update", "apiVersion": apiVersion,
		"time": "2026-03-02T09:16:41Z", "fieldsType": "FieldsV1",
		"fieldsV1": fieldsV1(part),
	}
	if sub != "" {
		e["subresource"] = sub
	}
	return e
}

// withManagedFields adds the entries a real object carries: the writer of
// the spec and labels, the controller's metadata writes and its status writes.
func withManagedFields(o obj, specManager string) obj {
	apiVersion, _ := o["apiVersion"].(string)
	meta := o["metadata"].(obj)
	userPart := obj{"f:metadata": fieldsV1(obj{"labels": meta["labels"]})}
	if spec, ok := o["spec"]; ok {
		userPart["f:spec"] = fieldsV1(spec)
	}
	ctrlPart := obj{"f:metadata": obj{"f:annotations": fieldsV1(meta["annotations"]), "f:finalizers": obj{}}}
	mf := []any{
		managed(specManager, apiVersion, "", obj{}),
		managed("vm-operator", apiVersion, "", obj{}),
	}
	mf[0].(obj)["fieldsV1"] = userPart
	mf[1].(obj)["fieldsV1"] = ctrlPart
	if st, ok := o["status"]; ok {
		mf = append(mf, managed("vm-operator", apiVersion, "status", obj{"status": st}))
		mf[2].(obj)["fieldsV1"] = obj{"f:status": fieldsV1(st)}
	}
	meta["managedFields"] = mf
	return o
}

// annotationLimit is the Kubernetes cap on the total size of all annotations.
const annotationLimit = 256 * 1024

// convData returns what the conversion annotation holds for a class: the
// object without metadata. With whole set, the spec and status are both
// kept. Otherwise only the spec fields that PreserveClassConversionData
// stores today are kept.
func convData(o obj, whole bool) obj {
	out := obj{}
	if whole {
		for k, v := range o {
			if k != "metadata" {
				out[k] = v
			}
		}
		return out
	}
	spec, _ := o["spec"].(obj)
	keep := obj{}
	for _, k := range []string{"cpu", "memory", "resources", "reservedProfileName"} {
		if v, ok := spec[k]; ok {
			keep[k] = v
		}
	}
	if hw, ok := spec["hardware"].(obj); ok {
		h := obj{}
		for _, k := range []string{"vGPUs", "dynamicDirectPathIODevices"} {
			if v, ok := hw[k]; ok {
				h[k] = v
			}
		}
		keep["hardware"] = h
	}
	out["spec"] = keep
	return out
}

func sz(o any) int {
	b, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	return len(b)
}

// v1a6VM is the v1alpha5 VM re-expressed in v1alpha6: the class values the
// VM now carries (spec 015, T032) are written to its spec at create.
func v1a6VM() obj {
	o := toObj(v1a5VMJSON)
	o["apiVersion"] = "vmoperator.vmware.com/v1alpha6"
	spec := o["spec"].(obj)
	spec["resources"] = obj{"size": obj{"cpu": "2", "memory": "4Gi"}}
	return o
}

func rng(lo, hi any) obj { return obj{"min": lo, "max": hi} }

func qMem(mib int64) string {
	if mib%1024 == 0 {
		return fmt.Sprintf("%dGi", mib/1024)
	}
	return fmt.Sprintf("%dMi", mib)
}

func devices(h hostLimits, n int) []any {
	vgpu := make([]any, 0, n)
	for i := range n {
		name := h.vgpuProfiles[i%len(h.vgpuProfiles)]
		if i >= len(h.vgpuProfiles) {
			name = fmt.Sprintf("%s-%d", name, i/len(h.vgpuProfiles))
		}
		vgpu = append(vgpu, obj{"profileName": name})
	}
	return vgpu
}

func directPath(n int) []any {
	out := make([]any, 0, n)
	for i := range n {
		out = append(out, obj{"vendorID": 4318, "deviceID": 8000 + i, "customLabel": fmt.Sprintf("gpu-%d", i)})
	}
	return out
}

// zoneStatus builds the status of one zone. A class with unlistedFieldPolicy
// Allow reports every field a VM can set and every device the zone has; a
// Deny class reports only what its spec lists, with at most listed devices.
func zoneStatusFor(name string, h hostLimits, allow bool, vgpus, dps, listed int) obj {
	cpuMax := fmt.Sprint(h.maxCPUs)
	memMax := qMem(h.maxMemMiB)
	z := obj{
		"name":   name,
		"cpu":    rng("1", cpuMax),
		"memory": rng("4Mi", memMax),
		"resources": obj{
			"requests": obj{"cpu": rng("0", cpuMax), "memory": rng("0", memMax)},
			"limits":   obj{"cpu": rng("1", cpuMax), "memory": rng("4Mi", memMax)},
		},
		"reservedProfileNames": []any{"gold", "silver", "bronze"},
	}
	nv, ndp := vgpus, dps
	if !allow {
		nv, ndp = min(vgpus, listed), min(dps, listed)
	}
	vg := devices(h, nv)
	z["hardware"] = obj{
		"vGPUs":                      obj{"count": rng(0, 4), "devices": vg},
		"dynamicDirectPathIODevices": obj{"count": rng(0, 4), "devices": directPath(ndp)},
	}
	if allow {
		z["resources"].(obj)["shares"] = obj{
			"cpu":    obj{"level": []any{"Low", "Normal", "High", "Custom"}, "value": rng(1, 1000000)},
			"memory": obj{"level": []any{"Low", "Normal", "High", "Custom"}, "value": rng(1, 1000000)},
		}
		z["cpuAdvanced"] = obj{
			"topology": obj{
				"coresPerSocket": rng(1, h.maxCPUs),
				"vnumaNodeCount": rng(1, h.numaNodes),
			},
			"latencySensitivity":                  []any{"Normal", "High", "HighWithHyperthreading"},
			"hotAddEnabled":                       []any{true, false},
			"iommuEnabled":                        []any{true, false},
			"nestedHardwareVirtualizationEnabled": []any{true, false},
			"performanceCountersEnabled":          []any{true, false},
		}
		z["memoryAdvanced"] = obj{
			"hotAddEnabled":          []any{true, false},
			"reservationLockedToMax": []any{true, false},
		}
		z["bootOptions"] = obj{
			"firmware":            []any{"bios", "efi"},
			"networkBootProtocol": []any{"IP4", "IP6"},
		}
		z["hardware"].(obj)["version"] = rng(13, 22)
		z["network"] = obj{"interfaces": obj{"count": rng(0, 10)}}
		z["disks"] = obj{"count": rng(1, 60)}
	}
	return z
}

var zoneNames = []string{"zone-a", "zone-b", "zone-c", "zone-d", "zone-e"}

func classV1a6(h hostLimits, t tier, allow bool, zones, listed int) obj {
	policy := "Deny"
	if allow {
		policy = "Allow"
	}
	cpuMax := fmt.Sprint(h.maxCPUs)
	spec := obj{
		"description":         "Medium, 2 vCPU, 4 GiB",
		"externalID":          "best-effort-medium",
		"unlistedFieldPolicy": policy,
	}
	if !allow {
		spec["cpu"] = obj{"min": "1", "max": cpuMax, "default": "2"}
		spec["memory"] = obj{"min": "4Mi", "max": qMem(h.maxMemMiB), "default": "4Gi"}
		spec["resources"] = obj{"requests": obj{"cpu": obj{"min": "0", "max": cpuMax}}}
		spec["hardware"] = obj{
			"vGPUs": obj{"count": obj{"max": 4}, "allowed": allowedEntries("profileName", listed)},
			"dynamicDirectPathIODevices": obj{"count": obj{"max": 4},
				"allowed": allowedEntries("vendorID", listed)},
		}
	}
	zs := make([]any, 0, zones)
	for i := range zones {
		zs = append(zs, zoneStatusFor(zoneNames[i], h, allow, t.vgpus, t.directPath, listed))
	}
	cond := func(typ string) obj {
		return obj{"type": typ, "status": "True", "observedGeneration": 2,
			"lastTransitionTime": "2026-03-02T09:16:41Z", "reason": "Ready"}
	}
	o := obj{
		"apiVersion": "vmoperator.vmware.com/v1alpha6", "kind": "VirtualMachineClass",
		"metadata": toObj(v1a5ClassJSON)["metadata"],
		"spec":     spec,
		"status": obj{
			"observedGeneration": 2,
			"conditions":         []any{cond("Ready"), cond("HardwareCompatible"), cond("DevicePolicyResolved")},
			"zones":              zs,
		},
	}
	o["metadata"].(obj)["labels"] = obj{"vmoperator.vmware.com/class-source": "wcp",
		"vmoperator.vmware.com/schema-version": "v1alpha6"}
	return withManagedFields(o, "wcp-controller")
}

func allowedEntries(key string, n int) []any {
	var out []any
	for i := range n {
		switch key {
		case "profileName":
			out = append(out, obj{"matcher": obj{key: fmt.Sprintf("profile-%d", i)}, "count": obj{"max": 2}})
		default:
			out = append(out, obj{"matcher": obj{"vendorID": 4318, "deviceID": 8000 + i}, "count": obj{"max": 2}})
		}
	}
	return out
}

func kb(n float64) string { return fmt.Sprintf("%.1f KiB", n/1024) }
func mb(n float64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.2f GiB", n/(1<<30))
	}
	return fmt.Sprintf("%.1f MiB", n/(1<<20))
}

func runReport(args []string) {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	ct := fs.String("configtarget", "hack/class-status-size/testdata/configtarget-dc-cluster.json", "ConfigTarget JSON (real host limits and vGPU profile names)")
	out := fs.String("out", "hack/class-status-size/report.md", "report file")
	zones := fs.Int("zones", 3, "zones per class")
	listed := fs.Int("listed-entries", 5, "devices a Deny class lists")
	samples := fs.String("samples", "", "if set, write sample v1alpha6 VM and class JSON (low tier) to this directory")
	_ = fs.Parse(args)

	h, err := readHost(*ct)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	// The base objects must be valid for the real API types.
	var a5vm vmopv1a5.VirtualMachine
	var a5cl vmopv1a5.VirtualMachineClass
	var a6vm vmopv1.VirtualMachine
	if err := strictDecode(v1a5VMJSON, &a5vm); err != nil {
		fmt.Fprintln(os.Stderr, "v1alpha5 VM does not match the API type:", err)
		os.Exit(1)
	}
	if err := strictDecode(v1a5ClassJSON, &a5cl); err != nil {
		fmt.Fprintln(os.Stderr, "v1alpha5 class does not match the API type:", err)
		os.Exit(1)
	}
	b6, err := json.Marshal(v1a6VM())
	if err != nil {
		fmt.Fprintln(os.Stderr, "marshal v1alpha6 VM:", err)
		os.Exit(1)
	}
	if err := strictDecode(b6, &a6vm); err != nil {
		fmt.Fprintln(os.Stderr, "v1alpha6 VM does not match the API type:", err)
		os.Exit(1)
	}

	cl5 := withManagedFields(toObj(v1a5ClassJSON), "wcp-controller")
	vm6 := withManagedFields(v1a6VM(), "vcfa")
	cl5b := float64(sz(cl5))

	if *samples != "" {
		writeSamples(*samples, h, tiers[0], *zones, *listed, vm6)
	}

	var w strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&w, f+"\n", a...) }
	p("# Class status size report")
	p("")
	p("Generated by `go run ./hack/class-status-size report`. Sizes are the compact JSON of the whole object, as stored in etcd, including `managedFields`, `metadata` and the class `spec` and `status`.")
	p("")
	p("## Inputs")
	p("")
	p("- Zones per class: %d. A class in a namespace is a copy, so every namespace holds its own classes.", *zones)
	p("- Host limits come from a real ConfigTarget dump: %d CPUs per host, %d NUMA nodes, %s memory, %d vGPU profile names. Devices beyond the profiles in the dump are extrapolated (suffix added to a real name). DirectPath entries are assumed: the dumps contain no DirectPath devices.", h.maxCPUs, h.numaNodes, qMem(h.maxMemMiB), len(h.vgpuProfiles))
	p("- `Deny` classes list %d devices per list and report only the fields they list. `Allow` classes report every field a VM can set and every device the zone has. A `Deny` class never grows with the zone, so it is in the mix but not a column of its own.", *listed)
	p("- The v1alpha5 objects are realistic samples checked against the real v1alpha5 types (strict decode). `managedFields` is built from each object's own fields.")
	p("- Only classes are compared; VMs are not included.")
	p("- `extraConfig` is not in the status: it repeats the class spec, or the parent class's result when the class has no spec for it.")
	p("- SR-IOV is not in the status: it is not in the class schema yet.")
	p("- Conversion annotation (`vmoperator.vmware.com/conversion`): the object without metadata, as compact JSON, as `utilconversion.MarshalData` writes it. Kubernetes limits the total of all annotations on an object to 256 KiB. \"Spec subset\" is what `PreserveClassConversionData` stores today (cpu, memory, resources, reserved profile, vGPUs and DirectPath devices; no status, no `configSpec`). \"Whole CR\" is a what-if: spec plus status, which the code does not do today. Samples have an empty `configSpec`.")
	p("")
	p("## Base sizes")
	p("")
	p("| Object | v1alpha5 | v1alpha6 |")
	p("|---|---|---|")
	p("| VirtualMachineClass (spec, empty status) | %s | see tiers |", kb(cl5b))
	p("")

	for _, t := range tiers {
		allow := float64(sz(classV1a6(h, t, true, *zones, *listed)))
		deny := float64(sz(classV1a6(h, t, false, *zones, *listed)))
		nCR := t.namespaces * t.classesPer
		p("## %s: %d namespaces × %d classes × %d zones, %d VMs (not sized here)", t.name, t.namespaces, t.classesPer, *zones, t.vms)
		p("")
		p("Zone has %d vGPU profiles and %d DirectPath devices (assumed). One `Allow` class: **%s**. One `Deny` class: %s. v1alpha5 class: %s.", t.vgpus, t.directPath, kb(allow), kb(deny), kb(cl5b))
		p("")
		p("| `Allow` share | v1alpha6 class (avg) | of which status | vs v1alpha5 class | v1alpha6 classes total (%d) | v1alpha5 classes total | increase |", nCR)
		p("|---|---|---|---|---|---|---|")
		stAllow := float64(sz(classV1a6(h, t, true, *zones, *listed)["status"]))
		stDeny := float64(sz(classV1a6(h, t, false, *zones, *listed)["status"]))
		for _, s := range []float64{0.05, 0.5, 1} {
			avg := s*allow + (1-s)*deny
			st := s*stAllow + (1-s)*stDeny
			ct6 := avg * float64(nCR)
			ct5 := cl5b * float64(nCR)
			p("| %.0f%% | %s | %s | %.1f× | %s | %s | +%s |", 100*s, kb(avg), kb(st), avg/cl5b, mb(ct6), mb(ct5), mb(ct6-ct5))
		}
		p("")
		wa, wd := float64(sz(convData(classV1a6(h, t, true, *zones, *listed), true))), float64(sz(convData(classV1a6(h, t, false, *zones, *listed), true)))
		sa, sd := float64(sz(convData(classV1a6(h, t, true, *zones, *listed), false))), float64(sz(convData(classV1a6(h, t, false, *zones, *listed), false)))
		p("Conversion annotation (limit %s for all annotations). Today (spec subset, no status): `Allow` %s (%.0f%%), `Deny` %s (%.0f%%). If the whole CR with status were serialized (not the current behavior): `Allow` %s (%.0f%%), `Deny` %s (%.0f%%).", kb(annotationLimit), kb(sa), 100*sa/annotationLimit, kb(sd), 100*sd/annotationLimit, kb(wa), 100*wa/annotationLimit, kb(wd), 100*wd/annotationLimit)
		p("")
		p("Largest `Allow` class: %.1f%% of the 1.5 MiB etcd request limit. One namespace list at 100%% `Allow`: %s. Cluster-wide class list at 100%% `Allow`: %s.", 100*allow/(1.5*(1<<20)), mb(allow*float64(t.classesPer)), mb(allow*float64(nCR)))
		p("")
	}
	if err := os.WriteFile(filepath.Clean(*out), []byte(w.String()), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Print(w.String())
}

// writeSamples writes sample v1alpha6 objects, indented, to dir.
func writeSamples(dir string, h hostLimits, t tier, zones, listed int, vm6 obj) {
	files := map[string]obj{
		"v1alpha6-vm.json":         vm6,
		"v1alpha6-class-deny.json": classV1a6(h, t, false, zones, listed),
	}
	for _, tt := range tiers {
		files["v1alpha6-class-allow-"+tt.name+".json"] = classV1a6(h, tt, true, zones, listed)
	}
	for name, o := range files {
		b, err := json.MarshalIndent(o, "", "  ")
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(filepath.Clean(dir), name), b, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}
}
