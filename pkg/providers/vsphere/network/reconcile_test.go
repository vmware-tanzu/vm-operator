// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package network_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"
	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/network"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("ReconcileNetworkInterfaces", func() {

	var (
		ctx             context.Context
		results         *network.NetworkInterfaceResults
		currentEthCards object.VirtualDeviceList

		deviceChanges []vimtypes.BaseVirtualDeviceConfigSpec
		err           error
	)

	BeforeEach(func() {
		results = &network.NetworkInterfaceResults{}
	})

	JustBeforeEach(func() {
		deviceChanges, err = network.ReconcileNetworkInterfaces(
			ctx,
			results,
			currentEthCards)
	})

	DescribeTableSubtree("NetworkConfig",
		func(networkCfg builder.VCSimNetworkConfig) {
			const (
				interfaceName0 = "eth0"
			)

			var (
				ethCard vimtypes.BaseVirtualEthernetCard
				obj     ctrlclient.Object
			)

			BeforeEach(func() {
				ethCard = &vimtypes.VirtualVmxnet3{}

				switch networkCfg.Provider {
				case pkgcfg.NetworkProviderTypeVDS:
					ethCard.GetVirtualEthernetCard().AddressType = string(vimtypes.VirtualEthernetCardMacTypeGenerated)
					ethCard.GetVirtualEthernetCard().MacAddress = ""
					ethCard.GetVirtualEthernetCard().ExternalId = ""
					ethCard.GetVirtualEthernetCard().Backing = &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{
						Port: vimtypes.DistributedVirtualSwitchPortConnection{
							PortgroupKey: "pg-1",
						},
					}
				case pkgcfg.NetworkProviderTypeNSXT:
					ethCard.GetVirtualEthernetCard().MacAddress = "my-mac"
					ethCard.GetVirtualEthernetCard().AddressType = string(vimtypes.VirtualEthernetCardMacTypeAssigned)
					ethCard.GetVirtualEthernetCard().ExternalId = "my-ext-id"
					ethCard.GetVirtualEthernetCard().Backing = &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{
						Port: vimtypes.DistributedVirtualSwitchPortConnection{
							PortgroupKey: "pg-1",
						},
					}
				case pkgcfg.NetworkProviderTypeVPC:
					ethCard.GetVirtualEthernetCard().MacAddress = "my-mac"
					ethCard.GetVirtualEthernetCard().AddressType = string(vimtypes.VirtualEthernetCardMacTypeAssigned)
					ethCard.GetVirtualEthernetCard().ExternalId = "my-ext-id"
					ethCard.GetVirtualEthernetCard().SubnetId = "/projects/my-project/vpcs/foo/subnets/old-subnet"
					ethCard.GetVirtualEthernetCard().Backing = &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{
						Port: vimtypes.DistributedVirtualSwitchPortConnection{
							PortgroupKey: "pg-1",
						},
					}
				default:
					// The named network environment requires no setup.
				}

				switch networkCfg.Provider {
				case pkgcfg.NetworkProviderTypeVDS:
					obj = &netopv1alpha1.NetworkInterface{
						ObjectMeta: metav1.ObjectMeta{
							Name: "my-vds-interface",
							Labels: map[string]string{
								network.VMInterfaceNameLabel: interfaceName0,
							},
						},
						Status: netopv1alpha1.NetworkInterfaceStatus{
							NetworkID: "pg-1",
						},
					}
				case pkgcfg.NetworkProviderTypeNSXT:
					obj = &ncpv1alpha1.VirtualNetworkInterface{
						ObjectMeta: metav1.ObjectMeta{
							Name: "my-ncp-interface",
							Labels: map[string]string{
								network.VMInterfaceNameLabel: interfaceName0,
							},
						},
						Status: ncpv1alpha1.VirtualNetworkInterfaceStatus{
							InterfaceID: ethCard.GetVirtualEthernetCard().ExternalId,
							MacAddress:  ethCard.GetVirtualEthernetCard().MacAddress,
						},
					}
				case pkgcfg.NetworkProviderTypeVPC:
					obj = &vpcv1alpha1.SubnetPort{
						ObjectMeta: metav1.ObjectMeta{
							Name: "my-vpc-interface",
							Labels: map[string]string{
								network.VMInterfaceNameLabel: interfaceName0,
							},
						},
						Status: vpcv1alpha1.SubnetPortStatus{
							Attachment: vpcv1alpha1.PortAttachment{
								ID: ethCard.GetVirtualEthernetCard().ExternalId,
							},
							NetworkInterfaceConfig: vpcv1alpha1.NetworkInterfaceConfig{
								MACAddress: ethCard.GetVirtualEthernetCard().MacAddress,
							},
						},
					}
				default:
					// The named network environment requires no setup.
				}
			})

			AfterEach(func() {
				ethCard = nil
				obj = nil
				currentEthCards = nil
			})

			It("Returns success for empty input", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(BeEmpty())
			})

			When("Add", func() {
				BeforeEach(func() {
					results.Devices = append(results.Devices, network.Device{
						InterfaceName: interfaceName0,
						EthCard:       ethCard.(vimtypes.BaseVirtualDevice),
					})

				})

				It("Returns Add Operation", func() {
					Expect(err).ToNot(HaveOccurred())

					Expect(deviceChanges).To(HaveLen(1))
					dc0 := deviceChanges[0].GetVirtualDeviceConfigSpec()
					Expect(dc0.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
					Expect(dc0.Device).To(Equal(ethCard.(vimtypes.BaseVirtualDevice)))
				})
			})

			When("Edit", func() {
				BeforeEach(func() {
					curEthCard := *ethCard.GetVirtualEthernetCard()

					ethCard.GetVirtualEthernetCard().Backing = &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{
						Port: vimtypes.DistributedVirtualSwitchPortConnection{
							PortgroupKey: "pg-new-42",
						},
					}

					results.Devices = append(results.Devices, network.Device{
						InterfaceName: interfaceName0,
						EthCard:       ethCard.(vimtypes.BaseVirtualDevice),
					})

					results.OrphanedNetworkInterfaces = append(results.OrphanedNetworkInterfaces, obj)

					currentEthCards = append(currentEthCards, &curEthCard)
				})

				It("Returns Edit Operation", func() {
					Expect(err).ToNot(HaveOccurred())

					Expect(deviceChanges).To(HaveLen(1))
					dc0 := deviceChanges[0].GetVirtualDeviceConfigSpec()
					Expect(dc0.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationEdit))
					Expect(dc0.Device.GetVirtualDevice().Backing).To(Equal(ethCard.GetVirtualEthernetCard().Backing))
					Expect(dc0.Device.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().SubnetId).To(BeEmpty())
				})

				When("Network Interface CR is old and does not have interface name label", func() {
					BeforeEach(func() {
						obj.SetName("foo-" + interfaceName0)
						delete(obj.GetLabels(), network.VMInterfaceNameLabel)
					})

					It("Returns Edit Operation", func() {
						Expect(err).ToNot(HaveOccurred())

						Expect(deviceChanges).To(HaveLen(1))
						dc0 := deviceChanges[0].GetVirtualDeviceConfigSpec()
						Expect(dc0.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationEdit))
						Expect(dc0.Device.GetVirtualDevice().Backing).To(Equal(ethCard.GetVirtualEthernetCard().Backing))
						Expect(dc0.Device.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().SubnetId).To(BeEmpty())
					})

					When("An earlier, non-matching orphaned CR without the label also exists", func() {
						BeforeEach(func() {
							// decoyObj also lacks the interface name label but is
							// for a different interface, so it does not match any
							// current ethernet card. It is placed ahead of obj so
							// that finding obj requires looking past index 0 of
							// the without-label candidates.
							decoyObj := obj.DeepCopyObject().(ctrlclient.Object)
							decoyObj.SetName("foo-some-other-interface")
							delete(decoyObj.GetLabels(), network.VMInterfaceNameLabel)

							switch d := decoyObj.(type) {
							case *netopv1alpha1.NetworkInterface:
								d.Status.NetworkID = "decoy-network-id"
							case *ncpv1alpha1.VirtualNetworkInterface:
								d.Status.InterfaceID = "decoy-ext-id"
							case *vpcv1alpha1.SubnetPort:
								d.Status.Attachment.ID = "decoy-ext-id"
							}

							results.OrphanedNetworkInterfaces = append(
								[]ctrlclient.Object{decoyObj}, results.OrphanedNetworkInterfaces...)
						})

						It("still matches obj and returns Edit Operation", func() {
							Expect(err).ToNot(HaveOccurred())

							Expect(deviceChanges).To(HaveLen(1))
							dc0 := deviceChanges[0].GetVirtualDeviceConfigSpec()
							Expect(dc0.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationEdit))
							Expect(dc0.Device.GetVirtualDevice().Backing).To(Equal(ethCard.GetVirtualEthernetCard().Backing))
							Expect(dc0.Device.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().SubnetId).To(BeEmpty())
						})
					})
				})
			})

			When("Remove", func() {
				BeforeEach(func() {
					currentEthCards = append(currentEthCards, ethCard.(vimtypes.BaseVirtualDevice))
				})

				It("Returns Remove Operation", func() {
					Expect(err).ToNot(HaveOccurred())

					Expect(deviceChanges).To(HaveLen(1))
					dc0 := deviceChanges[0].GetVirtualDeviceConfigSpec()
					Expect(dc0.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))
					Expect(dc0.Device.GetVirtualDevice().Backing).To(Equal(ethCard.GetVirtualEthernetCard().Backing))
				})
			})
		},
		Entry("VDS", builder.VCSimNetworkVDS),
		Entry("NSX-T", builder.VCSimNetworkNSXT),
		Entry("VPC", builder.VCSimNetworkVPC),
	)
})
