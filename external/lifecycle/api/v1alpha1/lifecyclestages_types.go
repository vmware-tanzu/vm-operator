// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LifecycleStages is the Schema for the lifecyclestages API.
//
// It is the cluster-scoped catalog of the stages one target (group, kind)
// exposes to the lifecycle framework. The operator that owns the target
// publishes it; the lifecycle framework reads it to validate LifecycleHooks and
// to build LifecycleStates.
//
// VM Operator writes the instance for VirtualMachine on startup.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster,shortName=ls
// +kubebuilder:printcolumn:name="Target",type="string",JSONPath=".spec.target.kind"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp",description="Time since creation"
type LifecycleStages struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +kubebuilder:validation:Required
	Spec LifecycleStagesSpec `json:"spec"`
}

// LifecycleStagesSpec is the declared set of stages for one target.
type LifecycleStagesSpec struct {
	// +kubebuilder:validation:Required
	Target LifecycleStagesTarget `json:"target"`

	// Stages lists the stages the target exposes, in no particular order.
	// +kubebuilder:validation:MinItems=1
	// +listType=map
	// +listMapKey=name
	Stages []LifecycleStageDefinition `json:"stages"`
}

// LifecycleStagesTarget identifies the (group, kind) the stages belong to.
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="target is immutable"
// +kubebuilder:validation:XValidation:rule="has(self.group) && size(self.group) > 0 && size(self.kind) > 0",message="group and kind must be nonempty"
// +kubebuilder:validation:XValidation:rule="has(self.group) && size(self.group) > 0 && size(self.group) <= 63 && self.group.matches('^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$')",message="spec.target.group must be a nonempty Kubernetes label value of at most 63 characters"
// +kubebuilder:validation:XValidation:rule="has(self.kind) && size(self.kind) > 0 && size(self.kind) <= 63 && self.kind.matches('^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$')",message="spec.target.kind must be a nonempty Kubernetes label value of at most 63 characters"
type LifecycleStagesTarget struct {
	// +kubebuilder:validation:Required
	Group string `json:"group"`

	// +kubebuilder:validation:Required
	Kind string `json:"kind"`
}

// LifecycleStageType is how often a stage is reached for one target.
type LifecycleStageType string

const (
	// LifecycleStageTypeReentrant marks a stage that can be reached repeatedly.
	LifecycleStageTypeReentrant LifecycleStageType = "Reentrant"
	// LifecycleStageTypeSingle marks a stage that is reached at most once.
	LifecycleStageTypeSingle LifecycleStageType = "Single"
)

// LifecycleStageDefinition declares one stage a target exposes.
type LifecycleStageDefinition struct {
	// Name is the stage name referenced by LifecycleHook.spec.stage and
	// LifecycleState.spec.stages[].name.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$`
	Name string `json:"name"`

	// Description is a human-readable summary of what the stage pauses before.
	// +optional
	Description string `json:"description,omitempty"`

	// Type is how often the stage is reached for one target, ex. Reentrant.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=Reentrant;Single
	Type LifecycleStageType `json:"type"`

	// Blocking indicates whether the target waits for the stage's hooks.
	// +kubebuilder:validation:Required
	Blocking bool `json:"blocking"`

	// EventName is the Event the target emits after the stage's action, if
	// any.
	// +optional
	// +kubebuilder:validation:MinLength=1
	EventName string `json:"eventName,omitempty"`

	// ConditionName is the condition on the target that reflects the stage's
	// hook status.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	ConditionName string `json:"conditionName"`
}

// LifecycleStagesList contains a list of LifecycleStages.
// +kubebuilder:object:root=true
type LifecycleStagesList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LifecycleStages `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &LifecycleStages{}, &LifecycleStagesList{})
}
