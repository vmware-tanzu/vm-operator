// Copyright (c) 2020 VMware, Inc. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package testbed

import (
	"os"
)

var (
	GatewayUsername = getFromEnvWithDefault("GATEWAY_VM_USERNAME", "root")
	GatewayPassword = getFromEnvWithDefault("GATEWAY_VM_PASSWORD", "vmware")
	RootUsername    = getFromEnvWithDefault("SSH_USERNAME", "root")
	RootPassword    = getFromEnvWithDefault("SSH_PASSWORD", "vmware")
	AdminUsername   = getFromEnvWithDefault("VCSA_USERNAME", "Administrator@vsphere.local")
	AdminPassword   = getFromEnvWithDefault("VCSA_PASSWORD", "Admin!23")
)

func getFromEnvWithDefault(key, defaultVal string) string {
	val, ok := os.LookupEnv(key)
	if !ok {
		return defaultVal
	}

	return val
}
