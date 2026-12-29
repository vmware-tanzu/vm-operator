// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package manifestbuilders

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"
)

const (
	subnetKind    = "Subnet"
	subnetSetKind = "SubnetSet"

	// cidrSubnetSize is the IPv4 Subnet size of a CIDR Subnet or SubnetSet.
	cidrSubnetSize = 16
)

type SubnetOrSubnetSet struct {
	Kind      string `json:"kind,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
}

// DHCPSubnetOrSubnetSet returns a Subnet or SubnetSet, depending on
// subnet.Kind, that uses a DHCP server. An error is returned if subnet.Kind
// is neither Subnet nor SubnetSet.
func DHCPSubnetOrSubnetSet(subnet SubnetOrSubnetSet, private bool) (ctrlclient.Object, error) {
	return subnetOrSubnetSet(subnet, 0, vpcv1alpha1.DHCPConfigModeServer, private)
}

// CIDRSubnetOrSubnetSet returns a Subnet or SubnetSet, depending on
// subnet.Kind, with a fixed IPv4 Subnet size. An error is returned if
// subnet.Kind is neither Subnet nor SubnetSet.
func CIDRSubnetOrSubnetSet(subnet SubnetOrSubnetSet, private bool) (ctrlclient.Object, error) {
	return subnetOrSubnetSet(subnet, cidrSubnetSize, "", private)
}

func subnetOrSubnetSet(
	subnet SubnetOrSubnetSet,
	ipv4SubnetSize int,
	dhcpMode string,
	private bool) (ctrlclient.Object, error) {

	accessMode := vpcv1alpha1.AccessMode(vpcv1alpha1.AccessModePublic)
	if private {
		accessMode = vpcv1alpha1.AccessMode(vpcv1alpha1.AccessModePrivate)
	}
	dhcpConfig := vpcv1alpha1.SubnetDHCPConfig{
		Mode: vpcv1alpha1.DHCPConfigMode(dhcpMode),
	}
	objectMeta := metav1.ObjectMeta{
		Namespace: subnet.Namespace,
		Name:      subnet.Name,
	}

	switch subnet.Kind {
	case subnetKind:
		return &vpcv1alpha1.Subnet{
			TypeMeta:   typeMeta(vpcv1alpha1.GroupVersion.String(), subnetKind),
			ObjectMeta: objectMeta,
			Spec: vpcv1alpha1.SubnetSpec{
				IPv4SubnetSize:   ipv4SubnetSize,
				AccessMode:       accessMode,
				SubnetDHCPConfig: dhcpConfig,
			},
		}, nil
	case subnetSetKind:
		return &vpcv1alpha1.SubnetSet{
			TypeMeta:   typeMeta(vpcv1alpha1.GroupVersion.String(), subnetSetKind),
			ObjectMeta: objectMeta,
			Spec: vpcv1alpha1.SubnetSetSpec{
				IPv4SubnetSize:   ipv4SubnetSize,
				AccessMode:       accessMode,
				SubnetDHCPConfig: dhcpConfig,
			},
		}, nil
	default:
		return nil, fmt.Errorf("invalid kind %q: must be %s or %s",
			subnet.Kind, subnetKind, subnetSetKind)
	}
}
