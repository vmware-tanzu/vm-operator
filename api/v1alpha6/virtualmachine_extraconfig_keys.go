// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"regexp"
	"strings"
)

// systemReservedExtraConfigKeys is the set of exact ExtraConfig keys that
// vm-operator manages itself. A VM or a class cannot set them through
// spec.advanced.extraConfig. A test in the root module keeps it in step with
// the constants the controllers use.
var systemReservedExtraConfigKeys = map[string]bool{
	"disk.enableUUID":                    true,
	"vmx.reboot.powerCycle":              true,
	"resourcepool.vmResourceProfileId":   true,
	"RUN.container":                      true,
	"vmservice.namespacedName":           true,
	"tools.deployPkg.fileName":           true,
	"vmware.tools.gosc.ignoretoolscheck": true,
	"maintenance.vm.evacuation.poweroff": true,
	"pciPassthru.use64bitMMIO":           true,
	"pciPassthru.64bitMMIOSizeGB":        true,
}

// IsSystemReservedExtraConfigKey reports whether key is reserved for internal
// vm-operator use and must not be set by users through
// spec.advanced.extraConfig. Keys with the "vmservice." or "guestinfo."
// prefix are also reserved.
func IsSystemReservedExtraConfigKey(key string) bool {
	return systemReservedExtraConfigKeys[key] ||
		strings.HasPrefix(key, "vmservice.") ||
		strings.HasPrefix(key, "guestinfo.")
}

// directBootExtraConfigPrefix is the lower-cased prefix of the ExtraConfig keys
// that configure direct boot.
const directBootExtraConfigPrefix = "directboot."

// IsDirectBootExtraConfigKey reports whether key has the "directBoot." prefix,
// compared case-insensitively. Direct boot is configured only through the image,
// so users must not set these keys.
func IsDirectBootExtraConfigKey(key string) bool {
	return strings.HasPrefix(strings.ToLower(key), directBootExtraConfigPrefix)
}

var ethernetDeviceKeyRE = regexp.MustCompile(`^ethernet\d+\.`)

// IsEthernetDeviceKey reports whether key is a live VMX ExtraConfig key in the
// ethernetN namespace, such as "ethernet0.ctxPerDev".
func IsEthernetDeviceKey(key string) bool {
	return ethernetDeviceKeyRE.MatchString(key)
}
