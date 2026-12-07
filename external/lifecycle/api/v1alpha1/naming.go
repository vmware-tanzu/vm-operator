// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/types"
)

// LifecycleStateName returns the canonical name of the LifecycleState for a
// target object, given the target's kind and UID. Both the Lifecycle
// Operator and a target operator (e.g. VM Operator) derive this name
// independently, so a Get by this name is how a target operator finds its
// own object's LifecycleState without a List.
func LifecycleStateName(kind string, uid types.UID) string {
	return fmt.Sprintf("%s-%s", strings.ToLower(kind), uid)
}

// SubscribedStagesName returns the canonical name of the
// LifecycleSubscribedStages object for one (target group, target kind) pair
// in a namespace. It is "lss-" plus the first 16 lowercase hexadecimal
// characters of the SHA-256 of group + "/" + kind, preserving input case, so
// the name fits Kubernetes object-name limits regardless of group/kind length.
// The Lifecycle Operator derives the same name.
func SubscribedStagesName(group, kind string) string {
	sum := sha256.Sum256([]byte(group + "/" + kind))

	return "lss-" + hex.EncodeToString(sum[:])[:16]
}
