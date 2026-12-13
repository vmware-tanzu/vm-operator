// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package directboot builds the vSphere direct-boot configuration of a VM
// created from a blob-type image.
package directboot

import (
	"fmt"
	"strings"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
)

// Info returns the DirectBootInfo for a VM created from a blob image, given
// the image metadata and the cached datastore path of each item file, keyed by
// the item file name. The kernel becomes the Linux image and the initrds follow
// in their metadata order. Each image's shared flag is taken from the metadata.
// The cached path is used as is, since vCenter translates a datastore path to
// the host path. It returns an error naming every boot file that has no cached
// path.
func Info(
	md *blobtemplate.Metadata,
	cachedPaths map[string]string) (*vimtypes.VirtualMachineDirectBootInfo, error) {

	if md == nil {
		return nil, fmt.Errorf("blob metadata is nil")
	}

	var missing []string
	for _, f := range md.BootFiles() {
		if cachedPaths[f.Name] == "" {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf(
			"blob files have no cached path: %s", strings.Join(missing, ", "))
	}

	imageSpec := func(f blobtemplate.File) (vimtypes.VirtualMachineDirectBootInfoImageSpec, error) {
		if f.Shared == nil {
			return vimtypes.VirtualMachineDirectBootInfoImageSpec{},
				fmt.Errorf("blob file %q has no shared flag", f.Name)
		}
		shared := *f.Shared
		return vimtypes.VirtualMachineDirectBootInfoImageSpec{
			Path:   cachedPaths[f.Name],
			Shared: &shared,
		}, nil
	}

	kernel, err := imageSpec(md.Kernel())
	if err != nil {
		return nil, err
	}

	info := &vimtypes.VirtualMachineDirectBootInfo{
		LinuxImage: &kernel,
		Cmdline:    md.DirectBoot.Cmdline,
		Initargs:   md.DirectBoot.InitArgs,
	}

	for _, f := range md.Initrds() {
		initrd, err := imageSpec(f)
		if err != nil {
			return nil, err
		}
		info.Initrds = append(info.Initrds, initrd)
	}

	return info, nil
}
