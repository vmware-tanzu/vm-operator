// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LifecycleHook is the Schema for the lifecyclehooks API.
//
// A LifecycleHook registers one actor's interest in pausing one stage of one
// target (group, kind) in a namespace. Lifecycle Operator fans out the union
// of all registered hooks for a stage into the status of the target's
// LifecycleState.
//
// VM Operator vendors this type for API completeness only. It does not read
// or list LifecycleHook directly; hook discovery is done via
// LifecycleSubscribedStages.
// +kubebuilder:object:root=true
// +kubebuilder:resource:shortName=lh
// +kubebuilder:printcolumn:name="Target",type="string",JSONPath=".spec.target.kind",description="The target kind"
// +kubebuilder:printcolumn:name="Stage",type="string",JSONPath=".spec.stage",description="The lifecycle stage"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp",description="Time since creation"
type LifecycleHook struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +kubebuilder:validation:Required
	Spec LifecycleHookSpec `json:"spec"`
}

// LifecycleHookTimeoutPolicy is the outcome recorded when a hook entry reaches
// its expiresAt.
// +kubebuilder:validation:Enum=Fail;Succeed
type LifecycleHookTimeoutPolicy string

const (
	// LifecycleHookTimeoutPolicyFail records the hook as Failed on timeout.
	LifecycleHookTimeoutPolicyFail LifecycleHookTimeoutPolicy = "Fail"
	// LifecycleHookTimeoutPolicySucceed records the hook as Succeeded on timeout.
	LifecycleHookTimeoutPolicySucceed LifecycleHookTimeoutPolicy = "Succeed"
)

// LifecycleHookSpec is the desired state of a LifecycleHook. Target, Stage
// and TimeoutPolicy are immutable after the hook is admitted. Only the hook
// owner, the identity in the created-by annotation, may change Timeout.
type LifecycleHookSpec struct {
	// +kubebuilder:validation:Required
	Target LifecycleHookTarget `json:"target"`

	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$`
	Stage string `json:"stage"`

	// Timeout is elapsed time from the snapshot time, in whole seconds.
	// Only the hook owner may change it after creation, under the same rules
	// as at creation; removing it applies the default again. A change applies
	// to snapshots initialized afterward: an initialized snapshot keeps the
	// expiresAt it recorded.
	// +optional
	// +kubebuilder:default="24h"
	// +kubebuilder:validation:MaxLength=32
	// +kubebuilder:validation:XValidation:rule="duration(self) > duration('0s') && duration(self).getMilliseconds() % 1000 == 0",message="spec.timeout must be a positive whole number of seconds"
	Timeout string `json:"timeout,omitempty"`

	// TimeoutPolicy is the outcome recorded when a snapshot entry reaches
	// its expiresAt. Immutable after creation.
	// +optional
	// +kubebuilder:default=Fail
	TimeoutPolicy LifecycleHookTimeoutPolicy `json:"timeoutPolicy,omitempty"`
}

// LifecycleHookTarget identifies a (group, kind) pair that the hook targets.
// +kubebuilder:validation:XValidation:rule="has(self.group) && size(self.group) > 0 && size(self.group) <= 63 && self.group.matches('^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$')",message="spec.target.group must be a nonempty Kubernetes label value of at most 63 characters"
// +kubebuilder:validation:XValidation:rule="has(self.kind) && size(self.kind) > 0 && size(self.kind) <= 63 && self.kind.matches('^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$')",message="spec.target.kind must be a nonempty Kubernetes label value of at most 63 characters"
type LifecycleHookTarget struct {
	// +kubebuilder:validation:Required
	Group string `json:"group"`

	// +kubebuilder:validation:Required
	Kind string `json:"kind"`
}

// LifecycleHookList contains a list of LifecycleHook.
// +kubebuilder:object:root=true
type LifecycleHookList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LifecycleHook `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &LifecycleHook{}, &LifecycleHookList{})
}
