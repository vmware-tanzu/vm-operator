// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package blobtemplate parses the metadata.json file of a blob-type content
// library item. The file describes which of the item's files are the kernel
// and the initrds of a direct-boot VM, in what order the initrds are loaded,
// and the boot arguments.
package blobtemplate

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	// FileTypeKernel is the type of the file that holds the kernel.
	FileTypeKernel = "kernel"

	// FileTypeInitrd is the type of a file that holds an initrd.
	FileTypeInitrd = "initrd"
)

// Metadata is the subset of metadata.json that vm-operator consumes. Every
// other field, such as schemaVersion, sha256, and sizeBytes, is ignored.
type Metadata struct {
	Compatibility Compatibility `json:"compatibility"`
	Files         []File        `json:"files"`
	DirectBoot    DirectBoot    `json:"directBoot"`
}

// Compatibility describes what the image requires from the platform.
type Compatibility struct {
	// MinHardwareVersion is the minimum hardware version the image requires.
	MinHardwareVersion int32 `json:"minHardwareVersion,omitempty"`
}

// File describes a file of the library item.
type File struct {
	// Name is the name of the file in the library item.
	Name string `json:"name"`

	// Type is the role of the file, ex. "kernel" or "initrd". Files with any
	// other type are ignored.
	Type string `json:"type"`

	// Order is the position of an initrd among the initrds. It is ignored for
	// all other types.
	Order int32 `json:"order"`

	// Shared is whether the file is shared by VMs. Parse requires it to be true
	// for a kernel or initrd file, since VMs boot from the cached file. vSphere
	// requires an unshared file to be in the VM's home directory, which is not
	// supported. It is ignored for all other types.
	Shared *bool `json:"shared,omitempty"`
}

// DirectBoot describes the boot arguments.
type DirectBoot struct {
	// Cmdline is the kernel command line arguments.
	Cmdline []string `json:"cmdline,omitempty"`

	// InitArgs is the arguments passed to the init process.
	InitArgs []string `json:"initargs,omitempty"`
}

// Parse decodes and validates the content of a metadata.json file. It returns
// an error if the data is not valid JSON, does not have exactly one kernel
// file, or has a kernel or initrd file that has no name or is not shared.
func Parse(data string) (*Metadata, error) {
	var m Metadata
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return nil, fmt.Errorf("failed to parse blob metadata: %w", err)
	}

	var kernels int
	for _, f := range m.Files {
		if f.Type != FileTypeKernel && f.Type != FileTypeInitrd {
			continue
		}
		if f.Name == "" {
			return nil, fmt.Errorf(
				"invalid blob metadata: %s file has an empty name", f.Type)
		}
		if f.Type == FileTypeKernel {
			kernels++
		}
	}

	if kernels != 1 {
		return nil, fmt.Errorf(
			"invalid blob metadata: expected exactly one %s file, found %d",
			FileTypeKernel, kernels)
	}

	for _, f := range m.BootFiles() {
		if f.Shared == nil || !*f.Shared {
			// Limit the size of the name, as the error is copied into conditions.
			return nil, fmt.Errorf(
				"invalid blob metadata: %s file %.256q must set shared to true",
				f.Type, f.Name)
		}
	}

	return &m, nil
}

// Kernel returns the kernel file. Parse guarantees there is exactly one.
func (m *Metadata) Kernel() File {
	for _, f := range m.Files {
		if f.Type == FileTypeKernel {
			return f
		}
	}
	return File{}
}

// Initrds returns the initrd files sorted by Order. Files with the same Order
// keep their relative order from the metadata.
func (m *Metadata) Initrds() []File {
	var initrds []File
	for _, f := range m.Files {
		if f.Type == FileTypeInitrd {
			initrds = append(initrds, f)
		}
	}
	slices.SortStableFunc(initrds, func(a, b File) int {
		return cmp.Compare(a.Order, b.Order)
	})
	return initrds
}

// BootFiles returns the kernel followed by the sorted initrds.
func (m *Metadata) BootFiles() []File {
	return append([]File{m.Kernel()}, m.Initrds()...)
}

// ValidateItemFiles checks boot file names against the case-sensitive library
// listing. It limits the number and length of the names reported in the error
// so that they fit in a condition message.
func (m *Metadata) ValidateItemFiles(itemFileNames []string) error {
	const maxNames = 10
	var missing []string
	var omitted int
	for _, f := range m.BootFiles() {
		if slices.Contains(itemFileNames, f.Name) {
			continue
		}
		if len(missing) == maxNames || len(f.Name) > 256 {
			omitted++
			continue
		}
		missing = append(missing, f.Name)
	}
	if omitted > 0 {
		missing = append(missing, fmt.Sprintf("(%d more omitted)", omitted))
	}
	if len(missing) > 0 {
		return fmt.Errorf(
			"blob metadata references files that are not in the library item: %s",
			strings.Join(missing, ", "))
	}
	return nil
}
