// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// LifecycleState is the Schema for the lifecyclestates API.
//
// Target identity is expressed via metadata: the owning workload is
// referenced by metadata.ownerReferences (binding) and by the
// metadata.labels[lifecycle.vcfa.vmware.com/target-group|target-kind]
// selectors (indexing). LifecycleState has no spec.target field.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=lstate
// +kubebuilder:printcolumn:name="Kind",type="string",JSONPath=".metadata.ownerReferences[?(@.controller==true)].kind"
// +kubebuilder:printcolumn:name="Target",type="string",JSONPath=".metadata.ownerReferences[?(@.controller==true)].name"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp",description="Time since creation"
type LifecycleState struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   LifecycleStateSpec   `json:"spec,omitempty"`
	Status LifecycleStateStatus `json:"status,omitempty"`
}

// LifecycleStateSpec is the desired stage-level configuration of a
// LifecycleState. It carries no target identity; see the type comment
// on LifecycleState for how the target is referenced.
type LifecycleStateSpec struct {
	// +optional
	// +listType=map
	// +listMapKey=name
	Stages []StageSpec `json:"stages,omitempty"`
}

// StageSpec records resource-operator pause and release intent.
// New stages start false/false; pause sets true/false; release sets false/true.
// A later pause clears the release marker in the same request.
type StageSpec struct {
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// +optional
	WorkflowPaused bool `json:"workflowPaused,omitempty"`

	// +optional
	WorkflowResumed bool `json:"workflowResumed,omitempty"`
}

// LifecycleStateStatus is the controller-maintained view of the
// workflow. The framework owns snapshots and conditions; participants report
// their own outcomes through the status subresource.
type LifecycleStateStatus struct {
	// +optional
	// +listType=map
	// +listMapKey=name
	Stages []StageStatus `json:"stages,omitempty"`
}

// StageStatus summarizes progress for a single stage: the aggregate
// Conditions (HooksReady) and the per-hook state map.
type StageStatus struct {
	Name string `json:"name"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=lifecycleHookRef
	Hooks []HookStatus `json:"hooks,omitempty"`
}

// HookState is the lifecycle state of a single hook entry within a
// stage. The state machine is Pending -> InProgress -> (Succeeded|Failed).
type HookState string

const (
	// HookStatePending marks a hook that has been registered but has
	// not yet been observed by its owner.
	HookStatePending HookState = "Pending"
	// HookStateInProgress marks a hook whose owner has acknowledged it
	// and is actively working toward a terminal state.
	HookStateInProgress HookState = "InProgress"
	// HookStateSucceeded is a terminal state indicating the hook owner
	// completed its work successfully.
	HookStateSucceeded HookState = "Succeeded"
	// HookStateFailed is a terminal state indicating the hook owner
	// reported an unrecoverable failure or the hook timed out under
	// TimeoutPolicyFail.
	HookStateFailed HookState = "Failed"
)

// HookStatus is the controller-maintained status of a single hook
// entry within a stage.
type HookStatus struct {
	// +kubebuilder:validation:Required
	LifecycleHookRef string `json:"lifecycleHookRef"`

	// +kubebuilder:validation:Required
	LifecycleHookUID types.UID `json:"lifecycleHookUID"`

	// OwnedBy is the identity of the hook creator (copied from the
	// LifecycleHook's created-by annotation at initialization time).
	// Immutable after set.
	// +kubebuilder:validation:Required
	OwnedBy string `json:"ownedBy"`

	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=Pending;InProgress;Succeeded;Failed
	State HookState `json:"state"`

	// +optional
	// +kubebuilder:validation:MaxLength=1024
	Message string `json:"message,omitempty"`

	// +kubebuilder:validation:Required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`

	// +kubebuilder:validation:Required
	ExpiresAt metav1.Time `json:"expiresAt"`

	// TimeoutPolicy describes how the LifecycleState controller resolves
	// a hook that exceeds its Timeout.
	// +kubebuilder:validation:Required
	TimeoutPolicy LifecycleHookTimeoutPolicy `json:"timeoutPolicy"`

	// TraceID is a W3C Trace Context trace-id (32 lowercase hex characters,
	// not all zeros) minted by the framework when the entry is created.
	// Blocking services use it to correlate their work for this entry.
	// Immutable after set; absent on entries created before it was introduced.
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{32}$`
	TraceID string `json:"traceId,omitempty"`
}

// LifecycleStateList contains a list of LifecycleState.
// +kubebuilder:object:root=true
type LifecycleStateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LifecycleState `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &LifecycleState{}, &LifecycleStateList{})
}
