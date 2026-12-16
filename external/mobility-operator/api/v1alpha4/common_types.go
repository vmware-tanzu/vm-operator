// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha4

// The condition reasons of the mobility operator's own apis/v1alpha4/common_types.go
// that this repository uses. The rest of that file is not copied here.

// Common condition reasons for mobility operator resources.
const (
	// ReasonInProgress indicates whether the resource is in progress.
	ReasonInProgress = "InProgress"
)

// Common condition reasons for failure handling across mobility operator resources.
const (
	// ReasonObjectNotFound indicates that one or more required objects could not be found.
	ReasonObjectNotFound = "ObjectNotFound"
)

// Terminal failure reasons. A False condition with one of these means the
// operation cannot reach a successful state without a spec change. The
// controller still reconciles the object and re-evaluates the condition on
// every pass. Do not use them for failures that may clear on their own.
//
// On VirtualMachineInfraMigration and VolumeMigration, the CSI Syncer treats
// Ready=False with one of these as final: it stops polling and fails the
// modify.
const (
	// ReasonNotSupported indicates the product does not support the requested
	// transition for any object like this one.
	ReasonNotSupported = "NotSupported"

	// ReasonInfeasible indicates the requested transition is supported, but
	// this object's state or placement prevents it, or the target policy does
	// not exist.
	ReasonInfeasible = "Infeasible"
)
