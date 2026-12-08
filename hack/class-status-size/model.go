// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The types below are a LOCAL DRAFT of the per-zone resolved limits in
// VirtualMachineClass.status (model.md "VirtualMachineClass.status"). They are
// not the API. Entries hold only the key fields a class needs to name them.

type rng struct {
	Min int64 `json:"min"`
	Max int64 `json:"max"`
}

type vgpuEntry struct {
	ProfileName string `json:"profileName"`
	DisplayName string `json:"displayName,omitempty"` // --display-fields only
}

type directPathEntry struct {
	VendorID    int64  `json:"vendorID"`
	DeviceID    int64  `json:"deviceID"`
	CustomLabel string `json:"customLabel,omitempty"`
	VendorName  string `json:"vendorName,omitempty"` // --display-fields only
	DeviceName  string `json:"deviceName,omitempty"` // --display-fields only
}

// sriovEntry is a what-if: SR-IOV is not in the spec's schema (research.md,
// Finding 9), so its key fields are assumed.
type sriovEntry struct {
	VendorID int64  `json:"vendorID"`
	DeviceID int64  `json:"deviceID"`
	Label    string `json:"label,omitempty"`
}

type matcher struct {
	Key string `json:"key"`
}

type extraConfig struct {
	Allowed []matcher `json:"allowed,omitempty"`
	Denied  []matcher `json:"denied,omitempty"`
}

type zoneStatus struct {
	Name       string             `json:"name"`
	Conditions []metav1.Condition `json:"conditions"`
	Ranges     map[string]rng     `json:"ranges"`
	Enums      map[string][]any   `json:"enums"`
	VGPUCount  rng                `json:"vGPUCount"`
	VGPUs      []vgpuEntry        `json:"vGPUs,omitempty"`
	DirectPath []directPathEntry  `json:"dynamicDirectPathIODevices,omitempty"`
	SRIOV      []sriovEntry       `json:"sriov,omitempty"`
	ExtraConf  extraConfig        `json:"extraConfig"`
}

type params struct {
	vgpus, directPath, sriov, ecAllowed, ecDenied int
	label                                         int
	display                                       bool
	// limit caps the entries in each device list. A Deny class lists only
	// the entries its author wrote; an Allow class lists everything in the
	// zone. Negative means no cap.
	limit int
}

// capped returns n, or the cap when the class lists fewer entries.
func (p params) capped(n int) int {
	if p.limit >= 0 && p.limit < n {
		return p.limit
	}
	return n
}

var presets = map[string]params{
	"low":     {vgpus: 5, directPath: 10, sriov: 0, ecAllowed: 1, ecDenied: 0, label: 0},
	"typical": {vgpus: 30, directPath: 100, sriov: 64, ecAllowed: 1, ecDenied: 5, label: 8},
	"high":    {vgpus: 100, directPath: 500, sriov: 256, ecAllowed: 5, ecDenied: 50, label: 32},
}

// realProfiles reads vGPU profile names from a ConfigTarget dump.
func realProfiles(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ct struct {
		VgpuProfileInfo []struct {
			ProfileName string `json:"profileName"`
		} `json:"vgpuProfileInfo"`
	}
	if err := json.Unmarshal(b, &ct); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range ct.VgpuProfileInfo {
		out = append(out, p.ProfileName)
	}
	return out, nil
}

func buildZone(p params, real []string) zoneStatus {
	now := metav1.NewTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cond := func(t, reason, msg string) metav1.Condition {
		return metav1.Condition{Type: t, Status: metav1.ConditionTrue, ObservedGeneration: 12,
			LastTransitionTime: now, Reason: reason, Message: msg}
	}
	z := zoneStatus{
		Name: "zone-a",
		Conditions: []metav1.Condition{
			cond("HardwareCompatible", "Compatible", ""),
			cond("WithinGovernance", "Within", ""),
			cond("Governing", "Governing", ""),
			cond("DevicePolicyResolved", "Resolved", ""),
		},
		Ranges: map[string]rng{},
		Enums:  map[string][]any{},
	}
	for _, k := range []string{"cpu", "memory", "requests.cpu", "requests.memory", "limits.cpu",
		"limits.memory", "shares", "cpuAdvanced.latencySensitivity", "memoryAdvanced.reservationLockedToMax",
		"numNumaNodes", "network.interfaces.count", "hardware.vGPUs.count", "disks.count",
		"vcpusPerSocket", "memoryHotAdd"} {
		z.Ranges[k] = rng{Min: 1, Max: 25149440}
	}
	hw := []any{}
	for v := 13; v <= 22; v++ {
		hw = append(hw, v)
	}
	z.Enums["hardware.version"] = hw
	z.Enums["network.interfaces.type"] = []any{"VMXNet3", "SRIOV", "E1000"}
	z.Enums["reservedProfileName"] = []any{"gold", "silver", "bronze"}
	z.Enums["bootOptions.firmware"] = []any{"bios", "efi"}

	z.VGPUCount = rng{Min: 1, Max: 3}
	for i := 0; i < p.capped(p.vgpus); i++ {
		e := vgpuEntry{}
		if i < len(real) {
			e.ProfileName = real[i]
		} else {
			e.ProfileName = fmt.Sprintf("nvidia-a100-%dc", i+1)
		}
		if p.display {
			e.DisplayName = "NVIDIA A100 profile " + e.ProfileName
		}
		z.VGPUs = append(z.VGPUs, e)
	}
	lbl := strings.Repeat("x", p.label)
	for i := 0; i < p.capped(p.directPath); i++ {
		e := directPathEntry{VendorID: 4318, DeviceID: int64(7000 + i), CustomLabel: lbl}
		if p.display {
			e.VendorName, e.DeviceName = "NVIDIA Corporation", "GA102GL [A10] rev a1"
		}
		z.DirectPath = append(z.DirectPath, e)
	}
	for i := 0; i < p.capped(p.sriov); i++ {
		z.SRIOV = append(z.SRIOV, sriovEntry{VendorID: 32902, DeviceID: int64(5000 + i), Label: lbl})
	}
	for i := 0; i < p.ecAllowed; i++ {
		z.ExtraConf.Allowed = append(z.ExtraConf.Allowed, matcher{Key: fmt.Sprintf("guestinfo.app%d.*", i)})
	}
	for i := 0; i < p.ecDenied; i++ {
		z.ExtraConf.Denied = append(z.ExtraConf.Denied, matcher{Key: fmt.Sprintf("guestinfo.secret%d.*", i)})
	}
	return z
}

func size(v any) int {
	b, _ := json.Marshal(v)
	return len(b)
}

func kib(n int) string { return fmt.Sprintf("%.1f KiB", float64(n)/1024) }
func mib(n float64) string {
	if n >= 1024*1024*1024 {
		return fmt.Sprintf("%.2f GiB", n/1024/1024/1024)
	}
	return fmt.Sprintf("%.1f MiB", n/1024/1024)
}

func verdict(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func runModel(args []string) {
	fs := flag.NewFlagSet("model", flag.ExitOnError)
	var (
		preset   = fs.String("preset", "", "low, typical or high (empty: run all three)")
		ct       = fs.String("configtarget", "", "ConfigTarget JSON from the dump step (real vGPU profile names)")
		zones    = fs.Int("zones", 3, "zones per class")
		ns       = fs.Int("namespaces", 1000, "namespaces")
		classes  = fs.Int("classes", 20, "classes per namespace")
		display  = fs.Bool("display-fields", false, "add display names to device entries")
		classMax = fs.Int("class-budget-kib", 100, "per-class budget (KiB)")
		totalMax = fs.Int("total-budget-mib", 500, "total budget for all classes (MiB)")
		changed  = fs.Float64("changed-fraction", 1, "share of classes whose content changes in one event")
		vgpus    = fs.Int("vgpus", -1, "override vGPU profiles per zone")
		dp       = fs.Int("directpath", -1, "override DirectPath devices per zone")
		sriov    = fs.Int("sriov", -1, "override SR-IOV entries per zone")
		allowF   = fs.Float64("allow-fraction", 0.05, "share of classes with unlistedFieldPolicy Allow (full device lists)")
		listed   = fs.Int("listed-entries", 5, "entries per device list in a Deny class (what the author wrote)")
	)
	_ = fs.Parse(args)

	real, err := realProfiles(*ct)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	names := []string{"low", "typical", "high"}
	if *preset != "" {
		names = []string{*preset}
	}
	const etcdMax, apiMax = 1.5 * 1024 * 1024, 3 * 1024 * 1024
	nCRs := *ns * *classes

	fmt.Printf("%d namespaces x %d classes = %d class CRs, %d zones each; display-fields=%v; real vGPU names=%d\n",
		*ns, *classes, nCRs, *zones, *display, len(real))
	fmt.Printf("limits: etcd request %s, apiserver body %s (verified in module cache); budgets: class %d KiB, total %d MiB\n\n",
		mib(etcdMax), mib(apiMax), *classMax, *totalMax)

	for _, n := range names {
		p, ok := presets[n]
		if !ok {
			fmt.Fprintln(os.Stderr, "unknown preset", n)
			os.Exit(1)
		}
		p.display = *display
		if *vgpus >= 0 {
			p.vgpus = *vgpus
		}
		if *dp >= 0 {
			p.directPath = *dp
		}
		if *sriov >= 0 {
			p.sriov = *sriov
		}
		p.limit = -1
		allow := buildZone(p, real) // unlistedFieldPolicy Allow: full lists
		p.limit = *listed
		deny := buildZone(p, real) // Deny: only the listed entries
		allowClass := 2048 + *zones*size(allow) + 120
		denyClass := 2048 + *zones*size(deny) + 120
		mixed := *allowF*float64(allowClass) + (1-*allowF)*float64(denyClass)

		fmt.Printf("== %s: zone has vgpus=%d directpath=%d sriov=%d (assumed except vGPU names) ==\n", n, p.vgpus, p.directPath, p.sriov)
		fmt.Printf("  Allow class zone %s (conditions %s, ranges+enums %s, vGPU %s, DirectPath %s, SR-IOV %s, extraConfig %s)\n",
			kib(size(allow)), kib(size(allow.Conditions)), kib(size(allow.Ranges)+size(allow.Enums)),
			kib(size(allow.VGPUs)), kib(size(allow.DirectPath)), kib(size(allow.SRIOV)), kib(size(allow.ExtraConf)))
		for _, c := range []struct {
			name  string
			bytes int
		}{{"Allow class", allowClass}, {fmt.Sprintf("Deny class (%d entries/list)", *listed), denyClass}} {
			fmt.Printf("  %-32s %s = %.1f%% of etcd limit  [class budget %s]  etcd %s apiserver %s\n",
				c.name, kib(c.bytes), 100*float64(c.bytes)/etcdMax, verdict(c.bytes <= *classMax*1024),
				verdict(float64(c.bytes) <= etcdMax), verdict(float64(c.bytes) <= apiMax))
		}
		budget := float64(*totalMax) * 1024 * 1024
		total := mixed * float64(nCRs)
		worst := float64(allowClass) * float64(nCRs)
		best := float64(denyClass) * float64(nCRs)
		fmt.Printf("  all %d classes, %.0f%% Allow: %s  [total budget %s]\n", nCRs, 100**allowF, mib(total), verdict(total <= budget))
		fmt.Printf("  bounds: all Deny %s [%s], all Allow %s [%s]\n", mib(best), verdict(best <= budget), mib(worst), verdict(worst <= budget))
		fmt.Printf("  one namespace list (%d classes) %.1f MiB at this mix; cluster-wide list %s\n",
			*classes, mixed*float64(*classes)/1024/1024, mib(total))
		// Allow-fraction at which the total budget is reached.
		if worst > best {
			f := (budget - best) / (worst - best)
			switch {
			case f >= 1:
				fmt.Printf("  budget holds even at 100%% Allow\n")
			case f <= 0:
				fmt.Printf("  budget fails even at 0%% Allow\n")
			default:
				fmt.Printf("  budget holds up to %.0f%% Allow classes\n", 100*f)
			}
		}
		// Write rate: one environment-browser event rewrites every class that
		// resolves from it, unless unchanged writes are skipped.
		w := float64(nCRs) * *changed
		fmt.Printf("  one event, no skip: %d writes, %s to etcd; with skip-if-unchanged at %.0f%% changed: %.0f writes, %s\n\n",
			nCRs, mib(total), 100**changed, w, mib(w*mixed))
	}
	fmt.Println("Note: DirectPath, SR-IOV, ranges, enums and extraConfig counts are assumptions; only vGPU names come from a real dump.")
}
