// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
)

const (
	SubnetKind    = "Subnet"
	SubnetSetKind = "SubnetSet"
	DHCPConfig    = "DHCP"
	CIDRConfig    = "CIDR"
)

func GetSecurityPolicy(ctx context.Context, client ctrlclient.Client, ns, name string) (*vpcv1alpha1.SecurityPolicy, error) {
	securityPolicy := &vpcv1alpha1.SecurityPolicy{}

	key := types.NamespacedName{
		Namespace: ns,
		Name:      name,
	}

	err := client.Get(ctx, key, securityPolicy)
	if err != nil {
		return nil, err
	}

	return securityPolicy, nil
}

func GetSubnet(ctx context.Context, client ctrlclient.Client, ns, name string) (*vpcv1alpha1.Subnet, error) {
	subnet := &vpcv1alpha1.Subnet{}

	key := types.NamespacedName{
		Namespace: ns,
		Name:      name,
	}

	err := client.Get(ctx, key, subnet)
	if err != nil {
		return nil, err
	}

	return subnet, nil
}

func GetSubnetSet(ctx context.Context, client ctrlclient.Client, ns, name string) (*vpcv1alpha1.SubnetSet, error) {
	subnetSet := &vpcv1alpha1.SubnetSet{}

	key := types.NamespacedName{
		Namespace: ns,
		Name:      name,
	}

	err := client.Get(ctx, key, subnetSet)
	if err != nil {
		return nil, err
	}

	return subnetSet, nil
}

// CreateSubnetOrSubnetSetObject returns the Subnet or SubnetSet to create, with
// only the fields that were set.
func CreateSubnetOrSubnetSetObject(kind, name, ns, networkConfigType string, private bool) (ctrlclient.Object, error) {
	s := manifestbuilders.SubnetOrSubnetSet{
		Namespace: ns,
		Name:      name,
		Kind:      kind,
	}

	var (
		obj ctrlclient.Object
		err error
	)

	switch networkConfigType {
	case CIDRConfig:
		obj, err = manifestbuilders.CIDRSubnetOrSubnetSet(s, private)
	case DHCPConfig:
		obj, err = manifestbuilders.DHCPSubnetOrSubnetSet(s, private)
	default:
		return nil, fmt.Errorf("invalid network config type %q: must be %s or %s",
			networkConfigType, CIDRConfig, DHCPConfig)
	}

	if err != nil {
		return nil, err
	}

	return manifestbuilders.SubnetToUnstructured(obj), nil
}

// CreateSecurityPolicyObject returns the SecurityPolicy that allows ingress
// to VMs labeled role=allow-ingress.
func CreateSecurityPolicyObject(name, ns string) *vpcv1alpha1.SecurityPolicy {
	return manifestbuilders.VPCSecurityPolicy(manifestbuilders.SecurityPolicy{
		Namespace: ns,
		Name:      name,
	})
}
