// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package internal

import (
	"slices"

	vimtypes "github.com/vmware/govmomi/vim25/types"
)

// Redacted is the value that replaces sensitive data in logged objects.
const Redacted = "***"

// SanitizeCustomizationSpec returns a copy of the CustomizationSpec with
// sensitive values Redacted.
func SanitizeCustomizationSpec(cs vimtypes.CustomizationSpec) vimtypes.CustomizationSpec {
	switch identity := cs.Identity.(type) {
	case *CustomizationCloudinitPrep:
		cloudInitPrep := *identity
		cloudInitPrep.Userdata = Redacted
		cs.Identity = &cloudInitPrep
	case *vimtypes.CustomizationLinuxPrep:
		linuxPrep := *identity
		if linuxPrep.Password != nil {
			password := *linuxPrep.Password
			password.Value = Redacted
			linuxPrep.Password = &password
		}
		if linuxPrep.ScriptText != "" {
			linuxPrep.ScriptText = Redacted
		}
		cs.Identity = &linuxPrep
	case *vimtypes.CustomizationSysprepText:
		sysPrepText := *identity
		sysPrepText.Value = Redacted
		cs.Identity = &sysPrepText
	case *vimtypes.CustomizationSysprep:
		sysPrep := *identity
		if sysPrep.GuiUnattended.Password != nil {
			password := *sysPrep.GuiUnattended.Password
			if password.Value != "" {
				password.Value = Redacted
			}
			sysPrep.GuiUnattended.Password = &password
		}
		if sysPrep.Identification.DomainAdminPassword != nil {
			password := *sysPrep.Identification.DomainAdminPassword
			if password.Value != "" {
				password.Value = Redacted
			}
			sysPrep.Identification.DomainAdminPassword = &password
		}
		if sysPrep.ScriptText != "" {
			sysPrep.ScriptText = Redacted
		}
		if sysPrep.UserData.ProductId != "" {
			sysPrep.UserData.ProductId = Redacted
		}
		if runOnce := sysPrep.GuiRunOnce; runOnce != nil {
			runOnceCopy := *runOnce
			runOnceCopy.CommandList = slices.Clone(runOnce.CommandList)
			for i := range runOnceCopy.CommandList {
				runOnceCopy.CommandList[i] = Redacted
			}
			sysPrep.GuiRunOnce = &runOnceCopy
		}
		cs.Identity = &sysPrep
	}

	return cs
}
