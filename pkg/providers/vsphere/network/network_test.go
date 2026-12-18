// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package network_test

import (
	"context"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/network"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var (
	netOPNetworkTypeMeta = metav1.TypeMeta{
		APIVersion: netopv1alpha1.SchemeGroupVersion.String(),
		Kind:       "Network",
	}
	nsxtNetworkTypeMeta = metav1.TypeMeta{
		APIVersion: ncpv1alpha1.SchemeGroupVersion.String(),
		Kind:       "VirtualNetwork",
	}
	vpcNetworkTypeMeta = metav1.TypeMeta{
		APIVersion: vpcv1alpha1.SchemeGroupVersion.String(),
		Kind:       "SubnetSet",
	}
	vpcSubnetNetworkTypeMeta = metav1.TypeMeta{
		APIVersion: vpcv1alpha1.SchemeGroupVersion.String(),
		Kind:       "Subnet",
	}
)

var _ = Describe("CreateAndWaitForNetworkInterfaces", Label(testlabels.VCSim), func() {

	const (
		macAddress = "01:02:03:04:aa:AA"
	)

	var (
		testConfig builder.VCSimTestConfig
		parentCtx  context.Context
		ctx        *builder.TestContextForVCSim

		vmCtx       pkgctx.VirtualMachineContext
		vm          *vmopv1.VirtualMachine
		networkSpec *vmopv1.VirtualMachineNetworkSpec

		devices     []network.Device
		err         error
		initObjects []client.Object

		expectedMACAddress = strings.ToLower(macAddress)
	)

	BeforeEach(func() {
		network.RetryTimeout = 1 * time.Millisecond

		testConfig = builder.VCSimTestConfig{}
		parentCtx = pkgcfg.NewContextWithDefaultConfig()

		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "network-test-vm",
				Namespace: "network-test-ns",
				UID:       "network-test-uid",
			},
		}

		networkSpec = &vmopv1.VirtualMachineNetworkSpec{}
		vm.Spec.Network = networkSpec
	})

	JustBeforeEach(func() {
		ctx = builder.NewTestContextForVCSim(parentCtx, testConfig, initObjects...)

		vmCtx = pkgctx.VirtualMachineContext{
			Context: ctx,
			Logger:  suite.GetLogger().WithName("network_test"),
			VM:      vm,
		}

		devices, err = network.CreateAndWaitForNetworkInterfaces(
			vmCtx,
			ctx.Client,
			ctx.VCClient.Client,
			ctx.Finder,
			nil,
			networkSpec)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
	})

	Context("Named Network", func() {
		// Use network vcsim automatically creates.
		const networkName = "DC0_DVPG0"

		BeforeEach(func() {
			testConfig.NumNetworks = 0
			testConfig.WithNetworkEnv = builder.NetworkEnvNamed
		})

		Context("network exists", func() {
			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:    "eth0",
						Network: &common.PartialObjectRef{Name: networkName},
						DHCP6:   ptr.To(true),
					},
				}
			})

			It("returns success", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(1))

				dev := devices[0]
				By("has expected backing", func() {
					Expect(dev.Backing).ToNot(BeNil())
					backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
					Expect(err).ToNot(HaveOccurred())
					backingInfo, ok := backing.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
					Expect(ok).To(BeTrue())
					dvpg, err := ctx.Finder.Network(ctx, networkName)
					Expect(err).ToNot(HaveOccurred())
					Expect(backingInfo.Port.PortgroupKey).To(Equal(dvpg.Reference().Value))
				})

				bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
				Expect(err).ToNot(HaveOccurred())
				bs := bootstraps[0]
				Expect(bs.DHCP4).To(BeFalse())
				Expect(bs.NoIPAM).To(BeFalse())
				Expect(bs.DHCP6).To(BeTrue()) // Only enabled if explicitly requested (which it is above).
			})
		})

		Context("network does not exist", func() {
			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:    "eth0",
						Network: &common.PartialObjectRef{Name: "bogus"},
					},
				}
			})

			It("returns error", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("unable to find named network"))
				Expect(devices).To(BeEmpty())
			})
		})
		Context("unit numbers", func() {
			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &common.PartialObjectRef{Name: networkName},
						UnitNumber: ptr.To(int32(9)),
					},
					{
						Name:    "eth1",
						Network: &common.PartialObjectRef{Name: networkName},
					},
				}
			})

			Context("feature enabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
						config.Features.VMNetworkUnitNumbers = true
					})
				})

				It("propagates spec unit numbers into results", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(devices).To(HaveLen(2))
					Expect(devices[0].InterfaceName).To(Equal("eth0"))
					Expect(devices[0].UnitNumber).To(Equal(ptr.To(int32(9))))
					Expect(devices[1].InterfaceName).To(Equal("eth1"))
					Expect(devices[1].UnitNumber).To(BeNil())
				})

				When("the numbered interface is SRIOV-typed", func() {
					BeforeEach(func() {
						networkSpec.Interfaces[0].Type = vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV
					})

					It("does not populate its result unit number", func() {
						Expect(err).ToNot(HaveOccurred())
						Expect(devices).To(HaveLen(2))
						Expect(devices[0].UnitNumber).To(BeNil())
					})
				})
			})

			Context("feature disabled", func() {
				// Default test config: VMNetworkUnitNumbers is false.
				It("does not populate result unit numbers", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(devices).To(HaveLen(2))
					Expect(devices[0].UnitNumber).To(BeNil())
					Expect(devices[1].UnitNumber).To(BeNil())
				})
			})
		})
	})

	Context("VDS", func() {
		const (
			interfaceName = "eth0"
			networkName   = "my-vds-network"
		)

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvVDS
		})

		Context("Simulate workflow", func() {
			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName,
						Network: &common.PartialObjectRef{
							TypeMeta: netOPNetworkTypeMeta,
							Name:     networkName,
						},
					},
				}
			})

			It("returns success", func() {
				// Assert test env is what we expect.
				Expect(ctx.GetNetwork(0).Backing.Reference().Type).To(Equal("DistributedVirtualPortgroup"))

				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				var externalID string
				By("simulate successful NetOP reconcile", func() {
					netInterface := &netopv1alpha1.NetworkInterface{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
							Namespace: vm.Namespace,
						},
					}
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
					Expect(metav1.IsControlledBy(netInterface, vm)).To(BeTrue())
					Expect(netInterface.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
					Expect(netInterface.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
					Expect(netInterface.Spec.NetworkName).To(Equal(networkName))

					externalID = netInterface.Spec.ExternalID
					// Expect(externalID).ToNot(BeEmpty())
					Expect(externalID).To(BeEmpty())

					netInterface.Status.ExternalID = externalID
					netInterface.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
					netInterface.Status.MacAddress = "" // NetOP doesn't set this.
					netInterface.Status.IPAssignmentMode = netopv1alpha1.NetworkInterfaceIPAssignmentModeStaticPool
					netInterface.Status.IPv6AssignmentMode = netopv1alpha1.NetworkInterfaceIPAssignmentModeStaticPool
					netInterface.Status.IPConfigs = []netopv1alpha1.IPConfig{
						{
							IP:         "192.168.1.110",
							IPFamily:   corev1.IPv4Protocol,
							Gateway:    "192.168.1.1",
							SubnetMask: "255.255.255.0",
						},
						{
							IP:         "fd1a:6c85:79fe:7c98:0000:0000:0000:000f",
							IPFamily:   corev1.IPv6Protocol,
							Gateway:    "fd1a:6c85:79fe:7c98:0000:0000:0000:0001",
							SubnetMask: "ffff:ffff:ffff:ff00:0000:0000:0000:0000",
						},
					}
					netInterface.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
						{
							Type:   netopv1alpha1.NetworkInterfaceReady,
							Status: corev1.ConditionTrue,
						},
					}
					Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())

				Expect(devices).To(HaveLen(1))
				dev := devices[0]
				Expect(dev.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVDS))
				Expect(dev.MacAddress).To(BeEmpty())
				Expect(dev.ExternalID).To(Equal(externalID))
				Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
				Expect(dev.Backing).ToNot(BeNil())
				Expect(dev.Backing.Reference()).To(Equal(ctx.GetNetwork(0).Backing.Reference()))
				Expect(dev.InterfaceName).To(Equal(interfaceName))

				bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
				Expect(err).ToNot(HaveOccurred())
				bs := bootstraps[0]
				Expect(bs.GuestDeviceName).To(Equal(interfaceName))

				Expect(bs.IPConfigs).To(HaveLen(2))
				ipConfig := bs.IPConfigs[0]
				Expect(ipConfig.IPCIDR).To(Equal("192.168.1.110/24"))
				Expect(ipConfig.IsIPv4).To(BeTrue())
				Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
				ipConfig = bs.IPConfigs[1]
				Expect(ipConfig.IPCIDR).To(Equal("fd1a:6c85:79fe:7c98::f/56"))
				Expect(ipConfig.IsIPv4).To(BeFalse())
				Expect(ipConfig.Gateway).To(Equal("fd1a:6c85:79fe:7c98:0000:0000:0000:0001"))
			})

			When("interfaceSpec provides MAC address", func() {
				BeforeEach(func() {
					networkSpec.Interfaces[0].MACAddr = macAddress
				})

				It("returns success with expected mac address", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NetOP reconcile", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						// No NetworkInterface Spec.MacAddress field to set.
						netInterface.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
						netInterface.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
							{
								Type:   netopv1alpha1.NetworkInterfaceReady,
								Status: corev1.ConditionTrue,
							},
						}
						Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(Equal(expectedMACAddress))
				})
			})

			When("v1a1 network interface exists", func() {
				BeforeEach(func() {
					netIf := &netopv1alpha1.NetworkInterface{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, true),
							Namespace: vm.Namespace,
						},
						Spec: netopv1alpha1.NetworkInterfaceSpec{
							NetworkName: networkName,
							Type:        netopv1alpha1.NetworkInterfaceTypeVMXNet3,
						},
					}

					initObjects = append(initObjects, netIf)
				})

				It("returns success", func() {
					// Assert test env is what we expect.
					Expect(ctx.GetNetwork(0).Backing.Reference().Type).To(Equal("DistributedVirtualPortgroup"))

					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NetOP reconcile", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, true),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(metav1.IsControlledBy(netInterface, vm)).To(BeTrue())
						Expect(netInterface.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
						Expect(netInterface.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
						Expect(netInterface.Spec.NetworkName).To(Equal(networkName))

						netInterface.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
						netInterface.Status.MacAddress = "" // NetOP doesn't set this.
						netInterface.Status.IPAssignmentMode = netopv1alpha1.NetworkInterfaceIPAssignmentModeStaticPool
						netInterface.Status.IPv6AssignmentMode = netopv1alpha1.NetworkInterfaceIPAssignmentModeStaticPool
						netInterface.Status.IPConfigs = []netopv1alpha1.IPConfig{
							{
								IP:         "192.168.1.110",
								IPFamily:   corev1.IPv4Protocol,
								Gateway:    "192.168.1.1",
								SubnetMask: "255.255.255.0",
							},
							{
								IP:         "fd1a:6c85:79fe:7c98:0000:0000:0000:000f",
								IPFamily:   corev1.IPv6Protocol,
								Gateway:    "fd1a:6c85:79fe:7c98:0000:0000:0000:0001",
								SubnetMask: "ffff:ffff:ffff:ff00:0000:0000:0000:0000",
							},
						}
						netInterface.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
							{
								Type:   netopv1alpha1.NetworkInterfaceReady,
								Status: corev1.ConditionTrue,
							},
						}
						Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(BeEmpty())
					Expect(dev.ExternalID).To(BeEmpty())
					Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
					Expect(dev.Backing).ToNot(BeNil())
					Expect(dev.Backing.Reference()).To(Equal(ctx.GetNetwork(0).Backing.Reference()))
					Expect(dev.InterfaceName).To(Equal(interfaceName))

					bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
					Expect(err).ToNot(HaveOccurred())
					bs := bootstraps[0]
					Expect(bs.GuestDeviceName).To(Equal(interfaceName))

					Expect(bs.IPConfigs).To(HaveLen(2))
					ipConfig := bs.IPConfigs[0]
					Expect(ipConfig.IPCIDR).To(Equal("192.168.1.110/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[1]
					Expect(ipConfig.IPCIDR).To(Equal("fd1a:6c85:79fe:7c98::f/56"))
					Expect(ipConfig.IsIPv4).To(BeFalse())
					Expect(ipConfig.Gateway).To(Equal("fd1a:6c85:79fe:7c98:0000:0000:0000:0001"))
				})
			})
		})

		Context("Standard Portgroup", func() {
			BeforeEach(func() {
				testConfig.WithNetworkEnv = ""
				testConfig.WithNetworkConfig = []builder.VCSimNetworkConfig{
					{Provider: pkgcfg.NetworkProviderTypeVDS, StandardPortGroup: true},
				}

				pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
					config.Features.PerNamespaceNetworkProvider = true
				})

				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName,
						Network: &common.PartialObjectRef{
							TypeMeta: netOPNetworkTypeMeta,
							Name:     networkName,
						},
					},
				}
			})

			simulateReady := func() {
				netInterface := &netopv1alpha1.NetworkInterface{
					ObjectMeta: metav1.ObjectMeta{
						Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
						Namespace: vm.Namespace,
					},
				}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
				Expect(netInterface.Spec.NetworkName).To(Equal(networkName))

				netInterface.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
				netInterface.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
					{
						Type:   netopv1alpha1.NetworkInterfaceReady,
						Status: corev1.ConditionTrue,
					},
				}
				Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
			}

			When("PerNamespaceNetworkProvider is enabled", func() {
				It("resolves to a standard Network backing", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NetOP reconcile", simulateReady)

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
					Expect(dev.Backing).ToNot(BeNil())

					backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
					Expect(err).ToNot(HaveOccurred())
					backingInfo, ok := backing.(*vimtypes.VirtualEthernetCardNetworkBackingInfo)
					Expect(ok).To(BeTrue())

					expectedBacking, err := ctx.GetNetwork(0).Backing.EthernetCardBackingInfo(ctx)
					Expect(err).ToNot(HaveOccurred())
					expectedBackingInfo, ok := expectedBacking.(*vimtypes.VirtualEthernetCardNetworkBackingInfo)
					Expect(ok).To(BeTrue())
					Expect(backingInfo.DeviceName).To(Equal(expectedBackingInfo.DeviceName))
				})
			})

			When("PerNamespaceNetworkProvider is disabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
						config.Features.PerNamespaceNetworkProvider = false
					})
				})

				It("returns an error", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NetOP reconcile", simulateReady)

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceBackingNotSupported))
					Expect(devices).To(BeEmpty())
				})
			})
		})

		Context("IPAMModes", func() {
			// IPFamilyPolicy is a WorkloadIPv6 capability feature; enable it for all
			// sub-contexts that verify the field is properly propagated to NetOP.
			BeforeEach(func() {
				testConfig.WithWorkloadIPv6 = true
			})

			Context("WorkloadIPv6 capability disabled", func() {
				BeforeEach(func() {
					testConfig.WithWorkloadIPv6 = false
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: interfaceName,
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
						},
					}
				})

				It("does not set IPFamilyPolicy on NetworkInterface CR", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify NetworkInterface CR does not have IPFamilyPolicy set", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(netInterface.Spec.IPFamilyPolicy).To(Equal(netopv1alpha1.NetworkInterfaceIPFamilyPolicy("")))
					})
				})
			})

			Context("IPv4Only policy", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: interfaceName,
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
						},
					}
				})

				It("creates NetworkInterface CR with IPv4Only policy", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify NetworkInterface CR has IPv4Only policy", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(netInterface.Spec.IPFamilyPolicy).To(Equal(netopv1alpha1.NetworkInterfaceIPFamilyPolicyIPv4Only))
					})
				})
			})

			Context("IPv6Only policy", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: interfaceName,
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
						},
					}
				})

				It("creates NetworkInterface CR with IPv6Only policy", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify NetworkInterface CR has IPv6Only policy", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(netInterface.Spec.IPFamilyPolicy).To(Equal(netopv1alpha1.NetworkInterfaceIPFamilyPolicyIPv6Only))
					})
				})
			})

			Context("DualStack policy", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: interfaceName,
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{
								corev1.IPv4Protocol,
								corev1.IPv6Protocol,
							},
						},
					}
				})

				It("creates NetworkInterface CR with DualStack policy", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify NetworkInterface CR has DualStack policy", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(netInterface.Spec.IPFamilyPolicy).To(Equal(netopv1alpha1.NetworkInterfaceIPFamilyPolicyDualStack))
					})
				})
			})

			Context("optional field not specified", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: interfaceName,
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							// IPAMModes not set
						},
					}
				})

				It("creates NetworkInterface CR without IPFamilyPolicy set", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify NetworkInterface CR does not have NetOP IPFamilyPolicy set", func() {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, interfaceName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						// IPFamilyPolicy should be empty string when not specified
						Expect(netInterface.Spec.IPFamilyPolicy).To(Equal(netopv1alpha1.NetworkInterfaceIPFamilyPolicy("")))
					})
				})
			})

			Context("multiple interfaces with different policies", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: "eth0",
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
						},
						{
							Name: "eth1",
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
						},
						{
							Name: "eth2",
							Network: &common.PartialObjectRef{
								TypeMeta: netOPNetworkTypeMeta,
								Name:     networkName,
							},
							IPAMModes: []corev1.IPFamily{
								corev1.IPv4Protocol,
								corev1.IPv6Protocol,
							},
						},
					}
				})

				It("creates NetworkInterface CRs with correct policies for each interface", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					expectedPolicies := map[string]netopv1alpha1.NetworkInterfaceIPFamilyPolicy{
						"eth0": netopv1alpha1.NetworkInterfaceIPFamilyPolicyIPv4Only,
						"eth1": netopv1alpha1.NetworkInterfaceIPFamilyPolicyIPv6Only,
						"eth2": netopv1alpha1.NetworkInterfaceIPFamilyPolicyDualStack,
					}

					By("simulate successful NetOP reconcile for each interface", func() {
						for ifName := range expectedPolicies {
							netInterface := &netopv1alpha1.NetworkInterface{
								ObjectMeta: metav1.ObjectMeta{
									Name:      network.NetOPCRName(vm.Name, networkName, ifName, false),
									Namespace: vm.Namespace,
								},
							}
							err := ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)
							if apierrors.IsNotFound(err) {
								// First call bailed before creating this one; create it now.
								netInterface.Spec.NetworkName = networkName
								Expect(ctx.Client.Create(ctx, netInterface)).To(Succeed())
							} else {
								Expect(err).ToNot(HaveOccurred())
							}
							netInterface.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
							netInterface.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
								{
									Type:   netopv1alpha1.NetworkInterfaceReady,
									Status: corev1.ConditionTrue,
								},
							}
							Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
						}
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())
					Expect(devices).To(HaveLen(3))

					for ifName, expectedPolicy := range expectedPolicies {
						netInterface := &netopv1alpha1.NetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NetOPCRName(vm.Name, networkName, ifName, false),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(netInterface.Spec.IPFamilyPolicy).To(Equal(expectedPolicy), "interface %q", ifName)
					}
				})
			})
		})
	})

	Context("NCP", func() {
		const (
			interfaceName = "eth0"
			interfaceID   = "my-interface-id"
			networkName   = "my-ncp-network"
		)

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvNSXT
		})

		Context("Simulate workflow", func() {
			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName,
						Network: &common.PartialObjectRef{
							TypeMeta: nsxtNetworkTypeMeta,
							Name:     networkName,
						},
					},
				}
			})

			It("returns success", func() {
				// Assert test env is what we expect.
				Expect(ctx.GetNetwork(0).Backing.Reference().Type).To(Equal("DistributedVirtualPortgroup"))

				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("simulate successful NCP reconcile", func() {
					netInterface := &ncpv1alpha1.VirtualNetworkInterface{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.NCPCRName(vm.Name, networkName, interfaceName, false),
							Namespace: vm.Namespace,
						},
					}
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
					Expect(metav1.IsControlledBy(netInterface, vm)).To(BeTrue())
					Expect(netInterface.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
					Expect(netInterface.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
					Expect(netInterface.Spec.VirtualNetwork).To(Equal(networkName))

					netInterface.Status.InterfaceID = interfaceID
					netInterface.Status.MacAddress = macAddress
					netInterface.Status.ProviderStatus = &ncpv1alpha1.VirtualNetworkInterfaceProviderStatus{
						NsxLogicalSwitchID: ctx.GetNetwork(0).LogicalSwitchUUID,
					}
					netInterface.Status.IPAddresses = []ncpv1alpha1.VirtualNetworkInterfaceIP{
						{
							IP:         "192.168.1.110",
							Gateway:    "192.168.1.1",
							SubnetMask: "255.255.255.0",
						},
						{
							IP:         "fd1a:6c85:79fe:7c98:0000:0000:0000:000f",
							Gateway:    "fd1a:6c85:79fe:7c98:0000:0000:0000:0001",
							SubnetMask: "ffff:ffff:ffff:ff00:0000:0000:0000:0000",
						},
					}
					netInterface.Status.Conditions = []ncpv1alpha1.VirtualNetworkCondition{
						{
							Type:   "Ready",
							Status: "True",
						},
					}
					Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())

				Expect(devices).To(HaveLen(1))
				dev := devices[0]
				Expect(dev.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeNSXT))
				Expect(dev.MacAddress).To(Equal(expectedMACAddress))
				Expect(dev.ExternalID).To(Equal(interfaceID))
				Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
				Expect(dev.InterfaceName).To(Equal(interfaceName))

				Expect(dev.Backing).ToNot(BeNil())
				backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueNetwork, ok := backing.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(opaqueNetwork.OpaqueNetworkId).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))

				bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
				Expect(err).ToNot(HaveOccurred())
				bs := bootstraps[0]
				Expect(bs.IPConfigs).To(HaveLen(2))
				ipConfig := bs.IPConfigs[0]
				Expect(ipConfig.IPCIDR).To(Equal("192.168.1.110/24"))
				Expect(ipConfig.IsIPv4).To(BeTrue())
				Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
				ipConfig = bs.IPConfigs[1]
				Expect(ipConfig.IPCIDR).To(Equal("fd1a:6c85:79fe:7c98::f/56"))
				Expect(ipConfig.IsIPv4).To(BeFalse())
				Expect(ipConfig.Gateway).To(Equal("fd1a:6c85:79fe:7c98:0000:0000:0000:0001"))

				By("Returns DVPG backing when CCR is provided", func() {
					clusterMoRef := ctx.GetFirstClusterFromFirstZone().Reference()
					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						&clusterMoRef,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					Expect(devices[0].Backing).ToNot(BeNil())
					Expect(devices[0].Backing.Reference()).To(Equal(ctx.GetNetwork(0).Backing.Reference()))
				})
			})

			When("v1a1 NCP network interface exists", func() {
				BeforeEach(func() {
					vnetIf := &ncpv1alpha1.VirtualNetworkInterface{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.NCPCRName(vm.Name, networkName, interfaceName, true),
							Namespace: vm.Namespace,
						},
						Spec: ncpv1alpha1.VirtualNetworkInterfaceSpec{
							VirtualNetwork: networkName,
						},
					}

					initObjects = append(initObjects, vnetIf)
				})

				It("returns success", func() {
					// Assert test env is what we expect.
					Expect(ctx.GetNetwork(0).Backing.Reference().Type).To(Equal("DistributedVirtualPortgroup"))

					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NCP reconcile", func() {
						netInterface := &ncpv1alpha1.VirtualNetworkInterface{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.NCPCRName(vm.Name, networkName, interfaceName, true),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
						Expect(metav1.IsControlledBy(netInterface, vm)).To(BeTrue())
						Expect(netInterface.Spec.VirtualNetwork).To(Equal(networkName))

						netInterface.Status.InterfaceID = interfaceID
						netInterface.Status.MacAddress = macAddress
						netInterface.Status.ProviderStatus = &ncpv1alpha1.VirtualNetworkInterfaceProviderStatus{
							NsxLogicalSwitchID: ctx.GetNetwork(0).LogicalSwitchUUID,
						}
						netInterface.Status.IPAddresses = []ncpv1alpha1.VirtualNetworkInterfaceIP{
							{
								IP:         "192.168.1.110",
								Gateway:    "192.168.1.1",
								SubnetMask: "255.255.255.0",
							},
							{
								IP:         "fd1a:6c85:79fe:7c98:0000:0000:0000:000f",
								Gateway:    "fd1a:6c85:79fe:7c98:0000:0000:0000:0001",
								SubnetMask: "ffff:ffff:ffff:ff00:0000:0000:0000:0000",
							},
						}
						netInterface.Status.Conditions = []ncpv1alpha1.VirtualNetworkCondition{
							{
								Type:   "Ready",
								Status: "True",
							},
						}
						Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(Equal(expectedMACAddress))
					Expect(dev.ExternalID).To(Equal(interfaceID))
					Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
					Expect(dev.InterfaceName).To(Equal(interfaceName))

					Expect(dev.Backing).ToNot(BeNil())
					backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
					Expect(err).ToNot(HaveOccurred())
					opaqueNetwork, ok := backing.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
					Expect(ok).To(BeTrue())
					Expect(opaqueNetwork.OpaqueNetworkId).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))

					bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
					Expect(err).ToNot(HaveOccurred())
					bs := bootstraps[0]
					Expect(bs.IPConfigs).To(HaveLen(2))
					ipConfig := bs.IPConfigs[0]
					Expect(ipConfig.IPCIDR).To(Equal("192.168.1.110/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[1]
					Expect(ipConfig.IPCIDR).To(Equal("fd1a:6c85:79fe:7c98::f/56"))
					Expect(ipConfig.IsIPv4).To(BeFalse())
					Expect(ipConfig.Gateway).To(Equal("fd1a:6c85:79fe:7c98:0000:0000:0000:0001"))

					By("Returns DVPG backing when CCR is provided", func() {
						clusterMoRef := ctx.GetFirstClusterFromFirstZone().Reference()
						devices, err = network.CreateAndWaitForNetworkInterfaces(
							vmCtx,
							ctx.Client,
							ctx.VCClient.Client,
							ctx.Finder,
							&clusterMoRef,
							networkSpec)
						Expect(err).ToNot(HaveOccurred())

						Expect(devices).To(HaveLen(1))
						Expect(devices[0].Backing).ToNot(BeNil())
						Expect(devices[0].Backing.Reference()).To(Equal(ctx.GetNetwork(0).Backing.Reference()))
					})
				})
			})
		})
	})

	Context("VPC", func() {
		const (
			interfaceName = "eth0"
			interfaceID   = "my-interface-id"
			networkName   = "my-vpc-network"
		)

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvVPC
		})

		Context("Simulate workflow", func() {
			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName,
						Network: &common.PartialObjectRef{
							TypeMeta: vpcNetworkTypeMeta,
							Name:     networkName,
						},
					},
				}
			})

			It("returns success", func() {
				// Assert test env is what we expect.
				Expect(ctx.GetNetwork(0).Backing.Reference().Type).To(Equal("DistributedVirtualPortgroup"))

				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("simulate successful NSX Operator reconcile", func() {
					subnetPort := &vpcv1alpha1.SubnetPort{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
							Namespace: vm.Namespace,
						},
					}
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
					Expect(metav1.IsControlledBy(subnetPort, vm)).To(BeTrue())
					Expect(subnetPort.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
					Expect(subnetPort.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
					annotationVal := "virtualmachine/" + vm.Name + "/" + interfaceName
					Expect(subnetPort.Annotations).To(HaveKeyWithValue(pkgconst.VPCAttachmentRef, annotationVal))
					Expect(subnetPort.Spec.SubnetSet).To(Equal(networkName))
					Expect(subnetPort.Spec.Subnet).To(BeEmpty())

					subnetPort.Status.Attachment.ID = interfaceID
					subnetPort.Status.NetworkInterfaceConfig.MACAddress = macAddress
					subnetPort.Status.NetworkInterfaceConfig.LogicalSwitchUUID = ctx.GetNetwork(0).LogicalSwitchUUID
					subnetPort.Status.NetworkInterfaceConfig.IPAddresses = []vpcv1alpha1.NetworkInterfaceIPAddress{
						{
							IPAddress: "192.168.1.110/24",
							Gateway:   "192.168.1.1",
						},
						{
							IPAddress: "fd1a:6c85:79fe:7c98::f/56",
							Gateway:   "fd1a:6c85:79fe:7c98:0000:0000:0000:0001",
						},
					}
					subnetPort.Status.Conditions = []vpcv1alpha1.Condition{
						{
							Type:   vpcv1alpha1.Ready,
							Status: corev1.ConditionTrue,
						},
					}
					Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())

				Expect(devices).To(HaveLen(1))
				dev := devices[0]
				Expect(dev.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVPC))
				Expect(dev.MacAddress).To(Equal(expectedMACAddress))
				Expect(dev.ExternalID).To(Equal(interfaceID))
				Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
				Expect(dev.InterfaceName).To(Equal(interfaceName))

				Expect(dev.Backing).ToNot(BeNil())
				backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueNetwork, ok := backing.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(opaqueNetwork.OpaqueNetworkId).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))

				bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
				Expect(err).ToNot(HaveOccurred())
				bs := bootstraps[0]
				Expect(bs.IPConfigs).To(HaveLen(2))
				ipConfig := bs.IPConfigs[0]
				Expect(ipConfig.IPCIDR).To(Equal("192.168.1.110/24"))
				Expect(ipConfig.IsIPv4).To(BeTrue())
				Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
				ipConfig = bs.IPConfigs[1]
				Expect(ipConfig.IPCIDR).To(Equal("fd1a:6c85:79fe:7c98::f/56"))
				Expect(ipConfig.IsIPv4).To(BeFalse())
				Expect(ipConfig.Gateway).To(Equal("fd1a:6c85:79fe:7c98:0000:0000:0000:0001"))

				By("Returns DVPG backing when CCR is provided", func() {
					clusterMoRef := ctx.GetFirstClusterFromFirstZone().Reference()
					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						&clusterMoRef,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					Expect(devices[0].Backing).ToNot(BeNil())
					Expect(devices[0].Backing.Reference()).To(Equal(ctx.GetNetwork(0).Backing.Reference()))
				})
			})

			When("interfaceSpec provides IP/MAC address", func() {
				const ipAddr = "192.168.1.220"
				const ipCIDR = ipAddr + "/24"

				BeforeEach(func() {
					networkSpec.Interfaces[0].MACAddr = macAddress
					networkSpec.Interfaces[0].Addresses = []string{ipCIDR}
				})

				It("returns success with expected MAC address", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NSX Operator reconcile", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())

						Expect(subnetPort.Spec.AddressBindings).To(HaveLen(1))
						Expect(subnetPort.Spec.AddressBindings[0].IPAddress).To(Equal(ipAddr))
						Expect(subnetPort.Spec.AddressBindings[0].MACAddress).To(Equal(expectedMACAddress))

						subnetPort.Status.Attachment.ID = interfaceID
						subnetPort.Status.NetworkInterfaceConfig.LogicalSwitchUUID = ctx.GetNetwork(0).LogicalSwitchUUID
						subnetPort.Status.NetworkInterfaceConfig.MACAddress = macAddress
						subnetPort.Status.NetworkInterfaceConfig.IPAddresses = []vpcv1alpha1.NetworkInterfaceIPAddress{
							{
								IPAddress: ipCIDR,
								Gateway:   "192.168.1.1",
							},
						}
						subnetPort.Status.Conditions = []vpcv1alpha1.Condition{
							{
								Type:   vpcv1alpha1.Ready,
								Status: corev1.ConditionTrue,
							},
						}
						Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(Equal(expectedMACAddress))

					bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
					Expect(err).ToNot(HaveOccurred())
					bs := bootstraps[0]
					Expect(bs.IPConfigs).To(HaveLen(1))
					ipConfig := bs.IPConfigs[0]
					Expect(ipConfig.IPCIDR).To(Equal(ipCIDR))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
				})
			})

			When("interfaceSpec provides multiple IP addresses", func() {
				const (
					ipAddr1 = "192.168.1.220"
					ipAddr2 = "192.168.1.221"
					ipAddr3 = "fd1a:6c85:79fe:7c98::1"
					ipCIDR1 = ipAddr1 + "/24"
					ipCIDR2 = ipAddr2 + "/24"
					ipCIDR3 = ipAddr3 + "/64"
				)

				BeforeEach(func() {
					networkSpec.Interfaces[0].MACAddr = macAddress
					networkSpec.Interfaces[0].Addresses = []string{ipCIDR1, ipCIDR2, ipCIDR3}
				})

				It("returns success with multiple IP addresses", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NSX Operator reconcile", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())

						// NSX currently only supports 1 IP in the SubnetPort.
						Expect(subnetPort.Spec.AddressBindings).To(HaveLen(1))
						Expect(subnetPort.Spec.AddressBindings[0].IPAddress).To(Equal(ipAddr1))
						Expect(subnetPort.Spec.AddressBindings[0].MACAddress).To(Equal(expectedMACAddress))
						/*
							Expect(subnetPort.Spec.AddressBindings[1].IPAddress).To(Equal(ipAddr2))
							Expect(subnetPort.Spec.AddressBindings[1].MACAddress).To(Equal(expectedMACAddress))
							Expect(subnetPort.Spec.AddressBindings[2].IPAddress).To(Equal(ipAddr3))
							Expect(subnetPort.Spec.AddressBindings[2].MACAddress).To(Equal(expectedMACAddress))
						*/

						subnetPort.Status.Attachment.ID = interfaceID
						subnetPort.Status.NetworkInterfaceConfig.LogicalSwitchUUID = ctx.GetNetwork(0).LogicalSwitchUUID
						subnetPort.Status.NetworkInterfaceConfig.MACAddress = macAddress
						subnetPort.Status.NetworkInterfaceConfig.IPAddresses = []vpcv1alpha1.NetworkInterfaceIPAddress{
							{
								IPAddress: ipCIDR1,
								Gateway:   "192.168.1.1",
							},
							{
								IPAddress: ipCIDR2,
								Gateway:   "192.168.1.1",
							},
							{
								IPAddress: ipCIDR3,
								Gateway:   "fd1a:6c85:79fe:7c98:0000:0000:0000:0001",
							},
						}
						subnetPort.Status.Conditions = []vpcv1alpha1.Condition{
							{
								Type:   vpcv1alpha1.Ready,
								Status: corev1.ConditionTrue,
							},
						}
						Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(Equal(expectedMACAddress))

					bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
					Expect(err).ToNot(HaveOccurred())
					bs := bootstraps[0]
					Expect(bs.IPConfigs).To(HaveLen(3))
					ipConfig := bs.IPConfigs[0]
					Expect(ipConfig.IPCIDR).To(Equal(ipCIDR1))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[1]
					Expect(ipConfig.IPCIDR).To(Equal(ipCIDR2))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[2]
					Expect(ipConfig.IPCIDR).To(Equal(ipCIDR3))
					Expect(ipConfig.IsIPv4).To(BeFalse())
					Expect(ipConfig.Gateway).To(Equal("fd1a:6c85:79fe:7c98:0000:0000:0000:0001"))
				})
			})

			When("interfaceSpec provides only invalid IP addresses", func() {
				BeforeEach(func() {
					networkSpec.Interfaces[0].MACAddr = macAddress
					networkSpec.Interfaces[0].Gateway4 = "192.168.200.1"
					networkSpec.Interfaces[0].Addresses = []string{
						"256.256.256.256/24", // Invalid IP - out of range (logged as "invalid CIDR address")
						"0.0.0.0/24",         // Invalid IP - unspecified (logged as "unspecified")
						"127.0.0.1/24",       // Invalid IP - loopback (logged as "loopback")
						"169.254.1.1/24",     // Invalid IP - link local unicast (logged as "link local unicast")
						"224.0.0.1/24",       // Invalid IP - link local multicast (logged as "link local multicast")
						"192.168.1.300/24",   // Invalid IP - malformed (logged as "invalid CIDR address")
					}
				})

				It("creates SubnetPort with only MAC address when all IPs are invalid", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NSX Operator reconcile", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())

						// Should have no address bindings since all IPs were invalid
						Expect(subnetPort.Spec.AddressBindings).To(BeEmpty())

						subnetPort.Status.Attachment.ID = interfaceID
						subnetPort.Status.NetworkInterfaceConfig.LogicalSwitchUUID = ctx.GetNetwork(0).LogicalSwitchUUID
						subnetPort.Status.NetworkInterfaceConfig.MACAddress = macAddress
						subnetPort.Status.NetworkInterfaceConfig.IPAddresses = []vpcv1alpha1.NetworkInterfaceIPAddress{
							{
								Gateway: "192.168.1.1",
							},
						}
						subnetPort.Status.Conditions = []vpcv1alpha1.Condition{
							{
								Type:   vpcv1alpha1.Ready,
								Status: corev1.ConditionTrue,
							},
						}
						Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(Equal(expectedMACAddress))

					bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
					Expect(err).ToNot(HaveOccurred())
					bs := bootstraps[0]
					Expect(bs.IPConfigs).To(HaveLen(4))

					// NOTE: Since SubnetPort does not have an IP, we will ignore the
					// Gateway. We need to do that for NoIPAM.
					ipConfig := bs.IPConfigs[0]
					Expect(ipConfig.IPCIDR).To(Equal("0.0.0.0/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.200.1"))
					ipConfig = bs.IPConfigs[1]
					Expect(ipConfig.IPCIDR).To(Equal("127.0.0.1/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.200.1"))
					ipConfig = bs.IPConfigs[2]
					Expect(ipConfig.IPCIDR).To(Equal("169.254.1.1/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.200.1"))
					ipConfig = bs.IPConfigs[3]
					Expect(ipConfig.IPCIDR).To(Equal("224.0.0.1/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.200.1"))
				})
			})

			When("interfaceSpec provides mixed valid and invalid IP addresses with logging", func() {
				BeforeEach(func() {
					networkSpec.Interfaces[0].MACAddr = macAddress
					networkSpec.Interfaces[0].Addresses = []string{
						"256.256.256.256/24", // Invalid IP - out of range (logged as "invalid CIDR address")
						"0.0.0.0/24",         // Invalid IP - unspecified (logged as "unspecified")
						"127.0.0.1/24",       // Invalid IP - loopback (logged as "loopback")
						"169.254.1.1/24",     // Invalid IP - link local unicast (logged as "link local unicast")
						"224.0.0.1/24",       // Invalid IP - link local multicast (logged as "link local multicast")
						"192.168.1.300/24",   // Invalid IP - malformed (logged as "invalid CIDR address")
						"192.168.1.100/24",   // Valid IP
						"192.168.1.200/24",   // Valid IP
						"192.168.1.250/24",   // Valid IP
					}
				})

				It("processes valid IPs and logs skipped invalid ones", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					By("simulate successful NSX Operator reconcile", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())

						// Should only have 3 valid IP addresses (192.168.1.100, 192.168.1.200, 192.168.1.250)
						// BUT NSX currently only supports 1 IP in the SubnetPort.
						Expect(subnetPort.Spec.AddressBindings).To(HaveLen(1))
						Expect(subnetPort.Spec.AddressBindings[0].IPAddress).To(Equal("192.168.1.100"))
						Expect(subnetPort.Spec.AddressBindings[0].MACAddress).To(Equal(expectedMACAddress))
						/*
							Expect(subnetPort.Spec.AddressBindings[1].IPAddress).To(Equal("192.168.1.200"))
							Expect(subnetPort.Spec.AddressBindings[1].MACAddress).To(Equal(expectedMACAddress))
							Expect(subnetPort.Spec.AddressBindings[2].IPAddress).To(Equal("192.168.1.250"))
							Expect(subnetPort.Spec.AddressBindings[2].MACAddress).To(Equal(expectedMACAddress))
						*/

						subnetPort.Status.Attachment.ID = interfaceID
						subnetPort.Status.NetworkInterfaceConfig.LogicalSwitchUUID = ctx.GetNetwork(0).LogicalSwitchUUID
						subnetPort.Status.NetworkInterfaceConfig.MACAddress = macAddress
						subnetPort.Status.NetworkInterfaceConfig.IPAddresses = []vpcv1alpha1.NetworkInterfaceIPAddress{
							{
								IPAddress: "192.168.1.100/24",
								Gateway:   "192.168.1.1",
							},
							/*
								{
									IPAddress: "192.168.1.200/24",
									Gateway:   "192.168.1.1",
								},
								{
									IPAddress: "192.168.1.250/24",
									Gateway:   "192.168.1.1",
								},

							*/
						}
						subnetPort.Status.Conditions = []vpcv1alpha1.Condition{
							{
								Type:   vpcv1alpha1.Ready,
								Status: corev1.ConditionTrue,
							},
						}
						Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
					})

					devices, err = network.CreateAndWaitForNetworkInterfaces(
						vmCtx,
						ctx.Client,
						ctx.VCClient.Client,
						ctx.Finder,
						nil,
						networkSpec)
					Expect(err).ToNot(HaveOccurred())

					Expect(devices).To(HaveLen(1))
					dev := devices[0]
					Expect(dev.MacAddress).To(Equal(expectedMACAddress))

					bootstraps, err := network.BuildBootstraps(vmCtx, vm, devices)
					Expect(err).ToNot(HaveOccurred())
					bs := bootstraps[0]
					Expect(bs.IPConfigs).To(HaveLen(7))
					ipConfig := bs.IPConfigs[0]
					Expect(ipConfig.IPCIDR).To(Equal("0.0.0.0/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[1]
					Expect(ipConfig.IPCIDR).To(Equal("127.0.0.1/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[2]
					Expect(ipConfig.IPCIDR).To(Equal("169.254.1.1/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[3]
					Expect(ipConfig.IPCIDR).To(Equal("224.0.0.1/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[4]
					Expect(ipConfig.IPCIDR).To(Equal("192.168.1.100/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[5]
					Expect(ipConfig.IPCIDR).To(Equal("192.168.1.200/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
					ipConfig = bs.IPConfigs[6]
					Expect(ipConfig.IPCIDR).To(Equal("192.168.1.250/24"))
					Expect(ipConfig.IsIPv4).To(BeTrue())
					Expect(ipConfig.Gateway).To(Equal("192.168.1.1"))
				})
			})
		})

		Context("InterfaceIPType and StaticIPAllocationType", func() {
			// InterfaceIPType and StaticIPAllocationType are WorkloadIPv6 capability
			// features; enable them for all sub-contexts that verify proper propagation.
			BeforeEach(func() {
				testConfig.WithWorkloadIPv6 = true
			})

			Context("WorkloadIPv6 capability disabled", func() {
				BeforeEach(func() {
					testConfig.WithWorkloadIPv6 = false
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:      interfaceName,
							Network:   &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
							IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
						},
					}
				})

				It("does not set InterfaceIPType on SubnetPort", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify SubnetPort does not have InterfaceIPType set", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressType("")))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationType("")))
					})
				})
			})

			Context("IPv4 only", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:      interfaceName,
							Network:   &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
							IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
						},
					}
				})

				It("sets InterfaceIPType to IPv4", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify SubnetPort has InterfaceIPType IPv4", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressTypeIPv4))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationType("")))
					})
				})
			})

			Context("IPv6 only", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:      interfaceName,
							Network:   &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
							IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
						},
					}
				})

				It("sets InterfaceIPType to IPv6", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify SubnetPort has InterfaceIPType IPv6", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressTypeIPv6))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationType("")))
					})
				})
			})

			Context("dual stack", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:      interfaceName,
							Network:   &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
							IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol, corev1.IPv6Protocol},
						},
					}
				})

				It("sets InterfaceIPType to IPv4IPv6", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify SubnetPort has InterfaceIPType IPv4IPv6", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressTypeIPv4IPv6))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationType("")))
					})
				})
			})

			Context("DHCP6=false with IPv6 mode", func() {
				BeforeEach(func() {
					networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:      interfaceName,
							Network:   &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
							IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
							DHCP6:     ptr.To(false),
						},
					}
				})

				It("sets StaticIPAllocationType to IPv6", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					By("verify SubnetPort has StaticIPAllocationType IPv6", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressTypeIPv6))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationTypeIPv6))
					})
				})
			})

			Context("SubnetPort already has fields backfilled by NSX Operator", func() {
				// NSX Operator backfills InterfaceIPType/StaticIPAllocationType on the
				// SubnetPort in some cases. Our reconcile of the SubnetPort must not
				// clear a previously backfilled value when the interfaceSpec does not
				// itself derive a new, non-empty value for that field.
				BeforeEach(func() {
					initObjects = append(initObjects, &vpcv1alpha1.SubnetPort{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
							Namespace: vm.Namespace,
						},
						Spec: vpcv1alpha1.SubnetPortSpec{
							SubnetSet:              networkName,
							InterfaceIPType:        vpcv1alpha1.IPAddressTypeIPv4IPv6,
							StaticIPAllocationType: vpcv1alpha1.StaticIPAllocationTypeIPv4IPv6,
						},
					})
				})

				When("interfaceSpec has no IPAM modes or DHCP overrides", func() {
					BeforeEach(func() {
						networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name:    interfaceName,
								Network: &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
							},
						}
					})

					It("does not clear the already-set InterfaceIPType and StaticIPAllocationType", func() {
						Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressTypeIPv4IPv6))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationTypeIPv4IPv6))
					})
				})

				When("interfaceSpec derives a new InterfaceIPType but no StaticIPAllocationType", func() {
					BeforeEach(func() {
						networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name:      interfaceName,
								Network:   &common.PartialObjectRef{Name: networkName, TypeMeta: vpcNetworkTypeMeta},
								IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
							},
						}
					})

					It("updates InterfaceIPType but preserves the already-set StaticIPAllocationType", func() {
						Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

						subnetPort := &vpcv1alpha1.SubnetPort{
							ObjectMeta: metav1.ObjectMeta{
								Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
								Namespace: vm.Namespace,
							},
						}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
						Expect(subnetPort.Spec.InterfaceIPType).To(Equal(vpcv1alpha1.IPAddressTypeIPv4))
						Expect(subnetPort.Spec.StaticIPAllocationType).To(Equal(vpcv1alpha1.StaticIPAllocationTypeIPv4IPv6))
					})
				})
			})
		})

		Context("VPC PortSettingName", func() {
			const portSettingName = "my-port-setting"

			getSubnetPort := func() *vpcv1alpha1.SubnetPort {
				subnetPort := &vpcv1alpha1.SubnetPort{
					ObjectMeta: metav1.ObjectMeta{
						Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
						Namespace: vm.Namespace,
					},
				}
				ExpectWithOffset(1, ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
				return subnetPort
			}

			reconcileNetworkInterfaces := func() {
				_, err := network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				ExpectWithOffset(1, err).To(MatchError(network.ErrNetworkInterfaceNotReady))
			}

			BeforeEach(func() {
				networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:    interfaceName,
						Network: &common.PartialObjectRef{Name: networkName, TypeMeta: vpcSubnetNetworkTypeMeta},
					},
				}
			})

			When("interfaceSpec has a PortSettingName", func() {
				BeforeEach(func() {
					networkSpec.Interfaces[0].PortSettingName = portSettingName
				})

				It("sets PortSettingName on the SubnetPort", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

					subnetPort := getSubnetPort()
					Expect(subnetPort.Spec.Subnet).To(Equal(networkName))
					Expect(subnetPort.Spec.PortSettingName).To(Equal(portSettingName))
				})
			})

			When("interfaceSpec has no PortSettingName", func() {
				It("leaves PortSettingName unset on the SubnetPort", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(getSubnetPort().Spec.PortSettingName).To(BeEmpty())
				})
			})

			When("the SubnetPort already has a different PortSettingName", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, &vpcv1alpha1.SubnetPort{
						ObjectMeta: metav1.ObjectMeta{
							Name:      network.VPCCRName(vm.Name, networkName, interfaceName),
							Namespace: vm.Namespace,
						},
						Spec: vpcv1alpha1.SubnetPortSpec{
							Subnet:          networkName,
							PortSettingName: "old-port-setting",
						},
					})
				})

				When("interfaceSpec has a PortSettingName", func() {
					BeforeEach(func() {
						networkSpec.Interfaces[0].PortSettingName = portSettingName
					})

					It("updates PortSettingName on the SubnetPort", func() {
						Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
						Expect(getSubnetPort().Spec.PortSettingName).To(Equal(portSettingName))
					})
				})

				When("interfaceSpec has no PortSettingName", func() {
					It("clears PortSettingName on the SubnetPort", func() {
						Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
						Expect(getSubnetPort().Spec.PortSettingName).To(BeEmpty())
					})
				})
			})

			When("interfaceSpec is changed after the SubnetPort is created", func() {
				It("follows the interface through set, change and removal", func() {
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(getSubnetPort().Spec.PortSettingName).To(BeEmpty())

					networkSpec.Interfaces[0].PortSettingName = portSettingName
					reconcileNetworkInterfaces()
					Expect(getSubnetPort().Spec.PortSettingName).To(Equal(portSettingName))

					networkSpec.Interfaces[0].PortSettingName = "other-port-setting"
					reconcileNetworkInterfaces()
					Expect(getSubnetPort().Spec.PortSettingName).To(Equal("other-port-setting"))

					networkSpec.Interfaces[0].PortSettingName = ""
					reconcileNetworkInterfaces()
					Expect(getSubnetPort().Spec.PortSettingName).To(BeEmpty())
				})
			})
		})
	})

	Context("External VDS NetworkInterface", func() {
		const (
			interfaceName  = "eth0"
			interfaceID    = "my-interface-id"
			netInterfaceCR = "my-network-interface"
		)

		var netInterface *netopv1alpha1.NetworkInterface

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvVDS
			pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnNetworkInterface = true
			})

			netInterface = &netopv1alpha1.NetworkInterface{
				ObjectMeta: metav1.ObjectMeta{
					Name:      netInterfaceCR,
					Namespace: vm.Namespace,
					Labels: map[string]string{
						"my-label": "my-value",
					},
				},
				Spec: netopv1alpha1.NetworkInterfaceSpec{
					NetworkName: "my-vds-network",
				},
			}

			networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
				{
					Name: interfaceName,
					ExternalRef: &common.LocalObjectRef{
						APIVersion: netopv1alpha1.SchemeGroupVersion.String(),
						Kind:       "NetworkInterface",
						Name:       netInterfaceCR,
					},
				},
			}
		})

		When("NetworkInterface does not exist", func() {
			It("returns not found error", func() {
				Expect(err).To(HaveOccurred())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(devices).To(BeEmpty())

				var list netopv1alpha1.NetworkInterfaceList
				Expect(ctx.Client.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(BeEmpty())
			})
		})

		When("NetworkInterface is associated with another VM", func() {
			BeforeEach(func() {
				netInterface.Labels[pkgconst.NetworkInterfaceVMNameLabel] = "other-vm"
				initObjects = append(initObjects, netInterface)
			})

			It("returns error", func() {
				Expect(err).To(MatchError(ContainSubstring(
					"external network interface my-network-interface is associated with VM other-vm")))
				Expect(devices).To(BeEmpty())
			})
		})

		When("NetworkInterface is owned by another VM", func() {
			BeforeEach(func() {
				netInterface.OwnerReferences = []metav1.OwnerReference{{
					APIVersion: vmopv1.GroupVersion.String(),
					Kind:       "VirtualMachine",
					Name:       "other-vm",
					UID:        "other-vm-uid",
				}}
				initObjects = append(initObjects, netInterface)
			})

			It("returns error", func() {
				Expect(err).To(MatchError(ContainSubstring(
					"external network interface my-network-interface is owned by VM other-vm")))
				Expect(devices).To(BeEmpty())
			})
		})

		When("NetworkInterface is owned by this VM", func() {
			BeforeEach(func() {
				netInterface.OwnerReferences = []metav1.OwnerReference{{
					APIVersion: vmopv1.GroupVersion.String(),
					Kind:       "VirtualMachine",
					Name:       vm.Name,
					UID:        vm.UID,
				}}
				initObjects = append(initObjects, netInterface)
			})

			It("keeps the owner reference", func() {
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))

				obj := &netopv1alpha1.NetworkInterface{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), obj)).To(Succeed())
				Expect(obj.OwnerReferences).To(HaveLen(1))
				Expect(obj.OwnerReferences[0].UID).To(Equal(vm.UID))
				Expect(network.IsExternalNetworkInterface(obj)).To(BeTrue())
			})
		})

		When("NetworkInterface exists", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, netInterface)
			})

			It("returns success", func() {
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("sets the VM association on the NetworkInterface", func() {
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
					Expect(netInterface.OwnerReferences).To(BeEmpty())
					Expect(netInterface.Labels).To(HaveKeyWithValue("my-label", "my-value"))
					Expect(netInterface.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
					Expect(netInterface.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
					Expect(netInterface.Annotations).To(HaveKey(pkgconst.ExternalNetworkInterfaceAnnotation))
					Expect(netInterface.Annotations).ToNot(HaveKey(pkgconst.VPCAttachmentRef))
					Expect(netInterface.Spec.NetworkName).To(Equal("my-vds-network"))
				})

				By("simulate successful NetOP reconcile", func() {
					netInterface.Status.ExternalID = interfaceID
					netInterface.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
					netInterface.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
						{
							Type:   netopv1alpha1.NetworkInterfaceReady,
							Status: corev1.ConditionTrue,
						},
					}
					Expect(ctx.Client.Status().Update(ctx, netInterface)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())

				Expect(devices).To(HaveLen(1))
				dev := devices[0]
				Expect(dev.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVDS))
				Expect(dev.ExternalID).To(Equal(interfaceID))
				Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
				Expect(dev.InterfaceName).To(Equal(interfaceName))

				var list netopv1alpha1.NetworkInterfaceList
				Expect(ctx.Client.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(HaveLen(1))
			})

			When("BringYourOwnNetworkInterface is disabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnNetworkInterface = false
					})
				})

				It("returns error", func() {
					Expect(err).To(MatchError(ContainSubstring("external network interfaces are not enabled")))
					Expect(devices).To(BeEmpty())

					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(netInterface), netInterface)).To(Succeed())
					Expect(netInterface.Labels).ToNot(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
				})
			})
		})
	})

	Context("External NSX-T VirtualNetworkInterface", func() {
		const (
			interfaceName = "eth0"
			interfaceID   = "my-interface-id"
			vnetIfName    = "my-virtual-network-interface"
		)

		var vnetIf *ncpv1alpha1.VirtualNetworkInterface

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvNSXT
			pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnNetworkInterface = true
			})

			vnetIf = &ncpv1alpha1.VirtualNetworkInterface{
				ObjectMeta: metav1.ObjectMeta{
					Name:      vnetIfName,
					Namespace: vm.Namespace,
					Labels: map[string]string{
						"my-label": "my-value",
					},
				},
				Spec: ncpv1alpha1.VirtualNetworkInterfaceSpec{
					VirtualNetwork: "my-ncp-network",
				},
			}

			networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
				{
					Name: interfaceName,
					ExternalRef: &common.LocalObjectRef{
						APIVersion: ncpv1alpha1.SchemeGroupVersion.String(),
						Kind:       "VirtualNetworkInterface",
						Name:       vnetIfName,
					},
				},
			}
		})

		When("VirtualNetworkInterface does not exist", func() {
			It("returns not found error", func() {
				Expect(err).To(HaveOccurred())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(devices).To(BeEmpty())

				var list ncpv1alpha1.VirtualNetworkInterfaceList
				Expect(ctx.Client.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(BeEmpty())
			})
		})

		When("VirtualNetworkInterface is associated with another VM", func() {
			BeforeEach(func() {
				vnetIf.Labels[pkgconst.NetworkInterfaceVMNameLabel] = "other-vm"
				initObjects = append(initObjects, vnetIf)
			})

			It("returns error", func() {
				Expect(err).To(MatchError(ContainSubstring(
					"external network interface my-virtual-network-interface is associated with VM other-vm")))
				Expect(devices).To(BeEmpty())
			})
		})

		When("VirtualNetworkInterface exists", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, vnetIf)
			})

			It("returns success", func() {
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("sets the VM association on the VirtualNetworkInterface", func() {
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vnetIf), vnetIf)).To(Succeed())
					Expect(vnetIf.OwnerReferences).To(BeEmpty())
					Expect(vnetIf.Labels).To(HaveKeyWithValue("my-label", "my-value"))
					Expect(vnetIf.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
					Expect(vnetIf.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
					Expect(vnetIf.Annotations).To(HaveKey(pkgconst.ExternalNetworkInterfaceAnnotation))
					Expect(vnetIf.Annotations).ToNot(HaveKey(pkgconst.VPCAttachmentRef))
					Expect(vnetIf.Spec.VirtualNetwork).To(Equal("my-ncp-network"))
				})

				By("simulate successful NCP reconcile", func() {
					vnetIf.Status.InterfaceID = interfaceID
					vnetIf.Status.MacAddress = macAddress
					vnetIf.Status.ProviderStatus = &ncpv1alpha1.VirtualNetworkInterfaceProviderStatus{
						NsxLogicalSwitchID: ctx.GetNetwork(0).LogicalSwitchUUID,
					}
					vnetIf.Status.Conditions = []ncpv1alpha1.VirtualNetworkCondition{
						{
							Type:   "Ready",
							Status: "True",
						},
					}
					Expect(ctx.Client.Status().Update(ctx, vnetIf)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())

				Expect(devices).To(HaveLen(1))
				dev := devices[0]
				Expect(dev.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeNSXT))
				Expect(dev.MacAddress).To(Equal(expectedMACAddress))
				Expect(dev.ExternalID).To(Equal(interfaceID))
				Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
				Expect(dev.InterfaceName).To(Equal(interfaceName))

				var list ncpv1alpha1.VirtualNetworkInterfaceList
				Expect(ctx.Client.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(HaveLen(1))
			})

			When("BringYourOwnNetworkInterface is disabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnNetworkInterface = false
					})
				})

				It("returns error", func() {
					Expect(err).To(MatchError(ContainSubstring("external network interfaces are not enabled")))
					Expect(devices).To(BeEmpty())

					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vnetIf), vnetIf)).To(Succeed())
					Expect(vnetIf.Labels).ToNot(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
				})
			})
		})
	})

	Context("External VPC SubnetPort", func() {
		const (
			interfaceName  = "eth0"
			interfaceID    = "my-interface-id"
			subnetPortName = "my-subnetport"
		)

		var (
			subnetPort *vpcv1alpha1.SubnetPort
		)

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvVPC
			pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnNetworkInterface = true
			})

			subnetPort = &vpcv1alpha1.SubnetPort{
				ObjectMeta: metav1.ObjectMeta{
					Name:      subnetPortName,
					Namespace: vm.Namespace,
					Labels: map[string]string{
						"my-label": "my-value",
					},
				},
				Spec: vpcv1alpha1.SubnetPortSpec{
					Subnet: "my-subnet",
				},
			}

			networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
				{
					Name: interfaceName,
					ExternalRef: &common.LocalObjectRef{
						APIVersion: vpcv1alpha1.SchemeGroupVersion.String(),
						Kind:       "SubnetPort",
						Name:       subnetPortName,
					},
				},
			}
		})

		When("SubnetPort does not exist", func() {
			It("returns not found error", func() {
				Expect(err).To(HaveOccurred())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(devices).To(BeEmpty())

				var list vpcv1alpha1.SubnetPortList
				Expect(ctx.Client.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(BeEmpty())
			})
		})

		When("SubnetPort is associated with another VM", func() {
			BeforeEach(func() {
				subnetPort.Labels[pkgconst.NetworkInterfaceVMNameLabel] = "other-vm"
				initObjects = append(initObjects, subnetPort)
			})

			It("returns error", func() {
				Expect(err).To(MatchError(ContainSubstring(
					"external network interface my-subnetport is associated with VM other-vm")))
				Expect(devices).To(BeEmpty())
			})
		})

		When("SubnetPort exists", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, subnetPort)
			})

			It("returns success", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("sets the VM association on the SubnetPort", func() {
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
					Expect(subnetPort.OwnerReferences).To(BeEmpty())
					Expect(subnetPort.Labels).To(HaveKeyWithValue("my-label", "my-value"))
					Expect(subnetPort.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
					Expect(subnetPort.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName))
					annotationVal := "virtualmachine/" + vm.Name + "/" + interfaceName
					Expect(subnetPort.Annotations).To(HaveKeyWithValue(pkgconst.VPCAttachmentRef, annotationVal))
					Expect(subnetPort.Annotations).To(HaveKey(pkgconst.ExternalNetworkInterfaceAnnotation))
					Expect(subnetPort.Spec.Subnet).To(Equal("my-subnet"))
				})

				By("simulate successful NSX Operator reconcile", func() {
					subnetPort.Status.Attachment.ID = interfaceID
					subnetPort.Status.NetworkInterfaceConfig.MACAddress = macAddress
					subnetPort.Status.NetworkInterfaceConfig.LogicalSwitchUUID = ctx.GetNetwork(0).LogicalSwitchUUID
					subnetPort.Status.Conditions = []vpcv1alpha1.Condition{
						{
							Type:   vpcv1alpha1.Ready,
							Status: corev1.ConditionTrue,
						},
					}
					Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())

				Expect(devices).To(HaveLen(1))
				dev := devices[0]
				Expect(dev.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVPC))
				Expect(dev.MacAddress).To(Equal(expectedMACAddress))
				Expect(dev.ExternalID).To(Equal(interfaceID))
				Expect(dev.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
				Expect(dev.InterfaceName).To(Equal(interfaceName))

				var list vpcv1alpha1.SubnetPortList
				Expect(ctx.Client.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(HaveLen(1))
			})

			When("BringYourOwnNetworkInterface is disabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnNetworkInterface = false
					})
				})

				It("returns error", func() {
					Expect(err).To(MatchError(ContainSubstring("external network interfaces are not enabled")))
					Expect(devices).To(BeEmpty())

					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(subnetPort), subnetPort)).To(Succeed())
					Expect(subnetPort.Labels).ToNot(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
				})
			})
		})
	})

	Context("Mixed VDS and VPC", func() {
		const (
			ifaceName0 = "eth0"
			ifaceName1 = "eth1"
			netName0   = "my-vds-net"
			netName1   = "my-vpc-net"
			ifaceID0   = "my-vds-external-id"
			ifaceID1   = "my-vpc-external-id"
			macAddr0   = "01:02:03:04:05:06"
			macAddr1   = "aa:bb:cc:dd:ee:ff"
		)

		BeforeEach(func() {
			testConfig.NumNetworks = 0
			testConfig.WithNetworkConfig = []builder.VCSimNetworkConfig{
				{Provider: pkgcfg.NetworkProviderTypeVDS},
				{Provider: pkgcfg.NetworkProviderTypeVPC},
			}
			networkSpec.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
				{
					Name: ifaceName0,
					Network: &common.PartialObjectRef{
						TypeMeta: netOPNetworkTypeMeta,
						Name:     netName0,
					},
				},
				{
					Name: ifaceName1,
					Network: &common.PartialObjectRef{
						TypeMeta: vpcNetworkTypeMeta,
						Name:     netName1,
					},
				},
			}
		})

		Context("Simulate workflow", func() {
			It("returns results with correct ObjectProviderType for each interface", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				netopKey := client.ObjectKey{
					Name:      network.NetOPCRName(vm.Name, netName0, ifaceName0, false),
					Namespace: vm.Namespace,
				}
				subnetKey := client.ObjectKey{
					Name:      network.VPCCRName(vm.Name, netName1, ifaceName1),
					Namespace: vm.Namespace,
				}

				By("verify network interface CRs created", func() {
					By("NetworkInterface", func() {
						netIf := &netopv1alpha1.NetworkInterface{}
						Expect(ctx.Client.Get(ctx, netopKey, netIf)).To(Succeed())
						Expect(metav1.IsControlledBy(netIf, vm)).To(BeTrue())
						Expect(netIf.Spec.NetworkName).To(Equal(netName0))
					})

					By("SubnetPort", func() {
						subnetPort := &vpcv1alpha1.SubnetPort{}
						Expect(ctx.Client.Get(ctx, subnetKey, subnetPort)).To(Succeed())
						Expect(metav1.IsControlledBy(subnetPort, vm)).To(BeTrue())
						Expect(subnetPort.Spec.SubnetSet).To(Equal(netName1))
					})
				})

				By("simulate VDS interface ready", func() {
					netIf := &netopv1alpha1.NetworkInterface{}
					Expect(ctx.Client.Get(ctx, netopKey, netIf)).To(Succeed())
					netIf.Status.NetworkID = ctx.GetNetwork(0).Backing.Reference().Value
					netIf.Status.MacAddress = macAddr0
					netIf.Status.ExternalID = ifaceID0
					netIf.Status.Conditions = []netopv1alpha1.NetworkInterfaceCondition{
						{
							Type:   netopv1alpha1.NetworkInterfaceReady,
							Status: corev1.ConditionTrue,
						},
					}
					Expect(ctx.Client.Status().Update(ctx, netIf)).To(Succeed())
				})

				By("simulate VPC interface ready", func() {
					subnetPort := &vpcv1alpha1.SubnetPort{}
					Expect(ctx.Client.Get(ctx, subnetKey, subnetPort)).To(Succeed())
					subnetPort.Status = vpcv1alpha1.SubnetPortStatus{
						Attachment: vpcv1alpha1.PortAttachment{ID: ifaceID1},
						NetworkInterfaceConfig: vpcv1alpha1.NetworkInterfaceConfig{
							LogicalSwitchUUID: ctx.GetNetwork(1).LogicalSwitchUUID,
							MACAddress:        macAddr1,
						},
						Conditions: []vpcv1alpha1.Condition{
							{
								Type:   vpcv1alpha1.Ready,
								Status: corev1.ConditionTrue,
							},
						},
					}
					Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
				})

				devices, err = network.CreateAndWaitForNetworkInterfaces(
					vmCtx,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder,
					nil,
					networkSpec)
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(2))

				dev0 := devices[0]
				Expect(dev0.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVDS))
				Expect(dev0.InterfaceName).To(Equal(ifaceName0))
				Expect(dev0.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
				Expect(dev0.MacAddress).To(Equal(macAddr0))
				Expect(dev0.ExternalID).To(Equal(ifaceID0))
				Expect(dev0.Backing).ToNot(BeNil())

				backing0, err := dev0.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				dvpBacking0, ok := backing0.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(dvpBacking0.Port.PortgroupKey).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))

				dev1 := devices[1]
				Expect(dev1.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVPC))
				Expect(dev1.InterfaceName).To(Equal(ifaceName1))
				Expect(dev1.NetworkID).To(Equal(ctx.GetNetwork(1).LogicalSwitchUUID))
				Expect(dev1.MacAddress).To(Equal(macAddr1))
				Expect(dev1.ExternalID).To(Equal(ifaceID1))
				Expect(dev1.Backing).ToNot(BeNil())

				backing1, err := dev1.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueBacking, ok := backing1.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue(), "VPC device should have opaque network backing")
				Expect(opaqueBacking.OpaqueNetworkId).To(Equal(dev1.NetworkID))
			})
		})
	})
})

var _ = Describe("SetNetworkInterfaceOwnerRef", func() {
	var (
		vm     *vmopv1.VirtualMachine
		netIf  *netopv1alpha1.NetworkInterface
		client client.Client
	)

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-vm",
				Namespace: "my-ns",
				UID:       "my-vm-uid",
			},
		}
		netIf = &netopv1alpha1.NetworkInterface{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-interface",
				Namespace: vm.Namespace,
			},
		}

		client = builder.NewFakeClient()
	})

	When("Network interface has VM owner ref", func() {
		It("owner ref gets upgraded to controller ref", func() {
			Expect(controllerutil.SetOwnerReference(vm, netIf, client.Scheme())).To(Succeed())

			err := network.SetNetworkInterfaceOwnerRef(vm, netIf, client.Scheme())
			Expect(err).ToNot(HaveOccurred())
			Expect(netIf.OwnerReferences).To(HaveLen(1))
			Expect(metav1.IsControlledBy(netIf, vm)).To(BeTrue())
		})
	})

	When("Network interface already has a controller ref", func() {
		It("VM is added as owner ref", func() {
			cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "my-cm", Namespace: vm.Namespace, UID: "my-cm-uid"}}
			Expect(controllerutil.SetControllerReference(cm, netIf, client.Scheme())).To(Succeed())

			err := network.SetNetworkInterfaceOwnerRef(vm, netIf, client.Scheme())
			Expect(err).ToNot(HaveOccurred())
			Expect(netIf.OwnerReferences).To(HaveLen(2))
			Expect(netIf.OwnerReferences[0].Name).To(Equal(cm.Name))
			Expect(netIf.OwnerReferences[1].Name).To(Equal(vm.Name))
			Expect(metav1.IsControlledBy(netIf, cm)).To(BeTrue())
		})
	})

	When("Network interface already has a controller ref that is a VM", func() {
		It("New VM is not added as owner ref", func() {
			ownerVM := &vmopv1.VirtualMachine{ObjectMeta: metav1.ObjectMeta{Name: "my-vm-1", Namespace: vm.Namespace}}
			Expect(controllerutil.SetControllerReference(ownerVM, netIf, client.Scheme())).To(Succeed())

			err := network.SetNetworkInterfaceOwnerRef(vm, netIf, client.Scheme())
			Expect(err).To(HaveOccurred())
			Expect(netIf.OwnerReferences).To(HaveLen(1))
			Expect(metav1.IsControlledBy(netIf, ownerVM)).To(BeTrue())
		})
	})
})

var _ = Describe("CreateNetworkDevices", Label(testlabels.VCSim), func() {

	const (
		interfaceName0 = "eth0"
		interfaceName1 = "eth1"
		networkName0   = "my-network"
		networkName1   = "my-network-1"
		macAddress0    = "01:02:03:04:aa:BB"
		macAddress1    = "00:AA:BB:CC:DD:FF"
		externalID0    = "my-external-id"
		externalID1    = "my-external-id-1"
	)

	var (
		ctx         *builder.TestContextForVCSim
		testConfig  builder.VCSimTestConfig
		initObjects []client.Object

		vm            *vmopv1.VirtualMachine
		interfaceKey0 client.ObjectKey
		interfaceKey1 client.ObjectKey
		devices       []network.Device
		err           error

		expectedMACAddress0 = strings.ToLower(macAddress0)
		expectedMACAddress1 = strings.ToLower(macAddress1)
	)

	BeforeEach(func() {
		testConfig = builder.VCSimTestConfig{}

		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "create-net-dev-vm",
				Namespace: "create-net-dev-ns",
				UID:       "create-net-dev-uid",
			},
		}
	})

	JustBeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(testConfig, initObjects...)

		devices, err = network.CreateNetworkDevices(
			ctx,
			vm,
			ctx.Client,
			ctx.VCClient.Client,
			ctx.Finder)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
	})

	netOPReconcile := func(objKey client.ObjectKey, r func(s *netopv1alpha1.NetworkInterfaceStatus)) {
		netIf := &netopv1alpha1.NetworkInterface{}
		Expect(ctx.Client.Get(ctx, objKey, netIf)).To(Succeed())
		r(&netIf.Status)
		Expect(ctx.Client.Status().Update(ctx, netIf)).To(Succeed())
	}

	ncpReconcile := func(k client.ObjectKey, r func(s *ncpv1alpha1.VirtualNetworkInterfaceStatus)) {
		vnetIf := &ncpv1alpha1.VirtualNetworkInterface{}
		Expect(ctx.Client.Get(ctx, k, vnetIf)).To(Succeed())
		r(&vnetIf.Status)
		Expect(ctx.Client.Status().Update(ctx, vnetIf)).To(Succeed())
	}

	vpcReconcile := func(objKey client.ObjectKey, r func(s *vpcv1alpha1.SubnetPortStatus)) {
		subnetPort := &vpcv1alpha1.SubnetPort{}
		Expect(ctx.Client.Get(ctx, objKey, subnetPort)).To(Succeed())
		r(&subnetPort.Status)
		Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
	}

	Context("network spec is nil", func() {
		It("returns nil devices and no error", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(devices).To(BeNil())
		})
	})

	Context("network spec is disabled", func() {
		BeforeEach(func() {
			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Disabled: true,
			}
		})

		It("returns nil devices and no error", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(devices).To(BeNil())
		})
	})

	Context("Named Network", func() {
		// Use network vcsim automatically creates.
		const networkName = "DC0_DVPG0"

		BeforeEach(func() {
			testConfig.NumNetworks = 0
			testConfig.WithNetworkEnv = builder.NetworkEnvNamed

			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:    interfaceName0,
						Network: &common.PartialObjectRef{Name: networkName},
					},
				},
			}
		})

		It("returns success with backing", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(devices).To(HaveLen(1))

			dev := devices[0]
			Expect(dev.Backing).ToNot(BeNil())
			backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
			Expect(err).ToNot(HaveOccurred())
			backingInfo, ok := backing.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
			Expect(ok).To(BeTrue())
			dvpg, err := ctx.Finder.Network(ctx, networkName)
			Expect(err).ToNot(HaveOccurred())
			Expect(backingInfo.Port.PortgroupKey).To(Equal(dvpg.Reference().Value))
		})

		Context("Named Network with MAC address", func() {
			BeforeEach(func() {
				vm.Spec.Network.Interfaces[0].MACAddr = macAddress0
			})

			It("returns device with MAC address", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(1))
				Expect(devices[0].MacAddress).To(Equal(expectedMACAddress0))
			})
		})
		Context("Named Network with unit number", func() {
			BeforeEach(func() {
				vm.Spec.Network.Interfaces[0].UnitNumber = ptr.To(int32(9))
			})

			It("returns device without unit number when the feature is disabled", func() {
				// The JustBeforeEach call runs with the default config: the
				// VMNetworkUnitNumbers feature is off.
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(1))
				Expect(devices[0].UnitNumber).To(BeNil())
			})

			It("returns device with the spec unit number when the feature is enabled", func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMNetworkUnitNumbers = true
				})

				devices, err = network.CreateNetworkDevices(
					ctx,
					vm,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder)
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(1))
				Expect(devices[0].UnitNumber).To(Equal(ptr.To(int32(9))))
			})
		})
	})

	Context("VDS", func() {

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvVDS
			testConfig.NumNetworks = 2

			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName0,
						Network: &common.PartialObjectRef{
							TypeMeta: netOPNetworkTypeMeta,
							Name:     networkName0,
						},
					},
					{
						Name: interfaceName1,
						Network: &common.PartialObjectRef{
							TypeMeta: netOPNetworkTypeMeta,
							Name:     networkName1,
						},
					},
				},
			}

			interfaceKey0 = client.ObjectKey{
				Name:      network.NetOPCRName(vm.Name, networkName0, interfaceName0, false),
				Namespace: vm.Namespace,
			}

			interfaceKey1 = client.ObjectKey{
				Name:      network.NetOPCRName(vm.Name, networkName1, interfaceName1, false),
				Namespace: vm.Namespace,
			}
		})

		Context("interface is not ready", func() {
			It("returns not-ready error and creates the interface", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(err).To(MatchError(
					"interface \"eth0\": network interface is not ready\n" +
						"interface \"eth1\": network interface is not ready"))
				Expect(devices).To(BeEmpty())

				netIf := &netopv1alpha1.NetworkInterface{}
				Expect(ctx.Client.Get(ctx, interfaceKey0, netIf)).To(Succeed())
				Expect(metav1.IsControlledBy(netIf, vm)).To(BeTrue())
				Expect(netIf.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(netIf.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName0))
				Expect(netIf.Spec.NetworkName).To(Equal(networkName0))

				Expect(ctx.Client.Get(ctx, interfaceKey1, netIf)).To(Succeed())
				Expect(metav1.IsControlledBy(netIf, vm)).To(BeTrue())
				Expect(netIf.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(netIf.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName1))
				Expect(netIf.Spec.NetworkName).To(Equal(networkName1))
			})

			DescribeTableSubtree("interface spec with IPAMModes",
				func(modes []corev1.IPFamily, expected netopv1alpha1.NetworkInterfaceIPFamilyPolicy) {
					BeforeEach(func() {
						testConfig.WithWorkloadIPv6 = true
						vm.Spec.Network.Interfaces[0].IPAMModes = modes
					})

					It("interface IPFamilyPolicy is set", func() {
						Expect(err).To(HaveOccurred())
						Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
						Expect(devices).To(BeEmpty())

						netIf := &netopv1alpha1.NetworkInterface{}
						Expect(ctx.Client.Get(ctx, interfaceKey0, netIf)).To(Succeed())
						Expect(netIf.Spec.IPFamilyPolicy).To(Equal(expected))
					})
				},
				Entry("None", []corev1.IPFamily{}, netopv1alpha1.NetworkInterfaceIPFamilyPolicy("")),
				Entry("IPv4", []corev1.IPFamily{corev1.IPv4Protocol}, netopv1alpha1.NetworkInterfaceIPFamilyPolicyIPv4Only),
				Entry("IPv6", []corev1.IPFamily{corev1.IPv6Protocol}, netopv1alpha1.NetworkInterfaceIPFamilyPolicyIPv6Only),
				Entry("Dual", []corev1.IPFamily{corev1.IPv4Protocol, corev1.IPv6Protocol}, netopv1alpha1.NetworkInterfaceIPFamilyPolicyDualStack),
			)
		})

		Context("interfaces become ready", func() {
			It("returns success with backing", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("Mark interfaces as ready", func() {
					netOPReconcile(interfaceKey0, func(s *netopv1alpha1.NetworkInterfaceStatus) {
						*s = netopv1alpha1.NetworkInterfaceStatus{
							NetworkID:  ctx.GetNetwork(0).Backing.Reference().Value,
							MacAddress: macAddress0,
							ExternalID: externalID0,
							Conditions: []netopv1alpha1.NetworkInterfaceCondition{
								{
									Type:   netopv1alpha1.NetworkInterfaceReady,
									Status: corev1.ConditionTrue,
								},
							},
						}
					})

					netOPReconcile(interfaceKey1, func(s *netopv1alpha1.NetworkInterfaceStatus) {
						*s = netopv1alpha1.NetworkInterfaceStatus{
							NetworkID:  ctx.GetNetwork(1).Backing.Reference().Value,
							MacAddress: macAddress1,
							ExternalID: externalID1,
							Conditions: []netopv1alpha1.NetworkInterfaceCondition{
								{
									Type:   netopv1alpha1.NetworkInterfaceReady,
									Status: corev1.ConditionTrue,
								},
							},
						}
					})
				})

				devices, err = network.CreateNetworkDevices(
					ctx,
					vm,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder)
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(2))

				dev0 := devices[0]
				Expect(dev0.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVDS))
				Expect(dev0.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
				Expect(dev0.Backing).ToNot(BeNil())
				Expect(dev0.MacAddress).To(Equal(expectedMACAddress0))
				Expect(dev0.ExternalID).To(Equal(externalID0))

				backing0, err := dev0.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				dvpBacking0, ok := backing0.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(dvpBacking0.Port.PortgroupKey).To(Equal(dev0.NetworkID))

				dev1 := devices[1]
				Expect(dev1.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVDS))
				Expect(dev1.NetworkID).To(Equal(ctx.GetNetwork(1).Backing.Reference().Value))
				Expect(dev1.Backing).ToNot(BeNil())
				Expect(dev1.MacAddress).To(Equal(expectedMACAddress1))
				Expect(dev1.ExternalID).To(Equal(externalID1))

				backing1, err := dev1.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				dvpBacking1, ok := backing1.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(dvpBacking1.Port.PortgroupKey).To(Equal(dev1.NetworkID))
			})
		})

		Context("interface has failure condition", func() {
			BeforeEach(func() {
				netIf0 := &netopv1alpha1.NetworkInterface{
					ObjectMeta: metav1.ObjectMeta{
						Name:      interfaceKey0.Name,
						Namespace: interfaceKey0.Namespace,
					},
					Status: netopv1alpha1.NetworkInterfaceStatus{
						Conditions: []netopv1alpha1.NetworkInterfaceCondition{
							{
								Type:    netopv1alpha1.NetworkInterfaceFailure,
								Status:  corev1.ConditionTrue,
								Reason:  "SomeReason",
								Message: "something went wrong",
							},
						},
					},
				}

				netIf1 := &netopv1alpha1.NetworkInterface{
					ObjectMeta: metav1.ObjectMeta{
						Name:      interfaceKey1.Name,
						Namespace: interfaceKey1.Namespace,
					},
					Status: netopv1alpha1.NetworkInterfaceStatus{
						NetworkID:  "dvportgroup-42",
						MacAddress: macAddress1,
						ExternalID: externalID1,
						Conditions: []netopv1alpha1.NetworkInterfaceCondition{
							{
								Type:   netopv1alpha1.NetworkInterfaceReady,
								Status: corev1.ConditionTrue,
							},
						},
					},
				}

				initObjects = append(initObjects, netIf0, netIf1)
			})

			It("returns failure error", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(err).To(MatchError("interface \"eth0\": network interface is not ready: failure - SomeReason: something went wrong"))
			})
		})
	})

	Context("NSXT", func() {

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvNSXT
			testConfig.NumNetworks = 2

			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName0,
						Network: &common.PartialObjectRef{
							TypeMeta: nsxtNetworkTypeMeta,
							Name:     networkName0,
						},
					},
					{
						Name: interfaceName1,
						Network: &common.PartialObjectRef{
							TypeMeta: nsxtNetworkTypeMeta,
							Name:     networkName1,
						},
					},
				},
			}

			interfaceKey0 = client.ObjectKey{
				Name:      network.NCPCRName(vm.Name, networkName0, interfaceName0, false),
				Namespace: vm.Namespace,
			}

			interfaceKey1 = client.ObjectKey{
				Name:      network.NCPCRName(vm.Name, networkName1, interfaceName1, false),
				Namespace: vm.Namespace,
			}
		})

		Context("interface is not ready", func() {
			It("returns not-ready error and creates the interface", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(err).To(MatchError(
					"interface \"eth0\": network interface is not ready\n" +
						"interface \"eth1\": network interface is not ready"))
				Expect(devices).To(BeEmpty())

				vnetIf := &ncpv1alpha1.VirtualNetworkInterface{}
				Expect(ctx.Client.Get(ctx, interfaceKey0, vnetIf)).To(Succeed())
				Expect(metav1.IsControlledBy(vnetIf, vm)).To(BeTrue())
				Expect(vnetIf.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(vnetIf.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName0))
				Expect(vnetIf.Spec.VirtualNetwork).To(Equal(networkName0))

				Expect(ctx.Client.Get(ctx, interfaceKey1, vnetIf)).To(Succeed())
				Expect(metav1.IsControlledBy(vnetIf, vm)).To(BeTrue())
				Expect(vnetIf.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(vnetIf.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName1))
				Expect(vnetIf.Spec.VirtualNetwork).To(Equal(networkName1))
			})
		})

		Context("interfaces become ready", func() {
			It("returns success with backing and identifiers", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("Mark interfaces as ready", func() {
					ncpReconcile(interfaceKey0, func(s *ncpv1alpha1.VirtualNetworkInterfaceStatus) {
						*s = ncpv1alpha1.VirtualNetworkInterfaceStatus{
							InterfaceID: externalID0,
							MacAddress:  macAddress0,
							ProviderStatus: &ncpv1alpha1.VirtualNetworkInterfaceProviderStatus{
								NsxLogicalSwitchID: ctx.GetNetwork(0).LogicalSwitchUUID,
							},
							Conditions: []ncpv1alpha1.VirtualNetworkCondition{
								{
									Type:   "Ready",
									Status: "True",
								},
							},
						}
					})

					ncpReconcile(interfaceKey1, func(s *ncpv1alpha1.VirtualNetworkInterfaceStatus) {
						*s = ncpv1alpha1.VirtualNetworkInterfaceStatus{
							InterfaceID: externalID1,
							MacAddress:  macAddress1,
							ProviderStatus: &ncpv1alpha1.VirtualNetworkInterfaceProviderStatus{
								NsxLogicalSwitchID: ctx.GetNetwork(1).LogicalSwitchUUID,
							},
							Conditions: []ncpv1alpha1.VirtualNetworkCondition{
								{
									Type:   "Ready",
									Status: "True",
								},
							},
						}
					})
				})

				devices, err = network.CreateNetworkDevices(
					ctx,
					vm,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder)
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(2))

				dev0 := devices[0]
				Expect(dev0.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeNSXT))
				Expect(dev0.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
				Expect(dev0.Backing).ToNot(BeNil())
				Expect(dev0.ExternalID).To(Equal(externalID0))
				Expect(dev0.MacAddress).To(Equal(expectedMACAddress0))

				backing0, err := dev0.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueNetwork0, ok := backing0.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(opaqueNetwork0.OpaqueNetworkId).To(Equal(dev0.NetworkID))

				dev1 := devices[1]
				Expect(dev1.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeNSXT))
				Expect(dev1.NetworkID).To(Equal(ctx.GetNetwork(1).LogicalSwitchUUID))
				Expect(dev1.Backing).ToNot(BeNil())
				Expect(dev1.MacAddress).To(Equal(expectedMACAddress1))
				Expect(dev1.ExternalID).To(Equal(externalID1))

				backing1, err := dev1.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueNetwork1, ok := backing1.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(opaqueNetwork1.OpaqueNetworkId).To(Equal(dev1.NetworkID))
			})
		})

		Context("interface is not ready", func() {
			BeforeEach(func() {
				vnetIf := &ncpv1alpha1.VirtualNetworkInterface{
					ObjectMeta: metav1.ObjectMeta{
						Name:      interfaceKey0.Name,
						Namespace: interfaceKey0.Namespace,
					},
					Status: ncpv1alpha1.VirtualNetworkInterfaceStatus{
						Conditions: []ncpv1alpha1.VirtualNetworkCondition{
							{
								Type:    "Ready",
								Status:  "False",
								Reason:  "ProvisioningFailed",
								Message: "subnet not found",
							},
						},
					},
				}
				initObjects = append(initObjects, vnetIf)
			})

			It("returns not-ready error with reason", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(err.Error()).To(ContainSubstring("network interface is not ready: ProvisioningFailed - subnet not found"))
			})
		})

		Context("interface is ready but missing provider status", func() {
			BeforeEach(func() {
				vnetIf := &ncpv1alpha1.VirtualNetworkInterface{
					ObjectMeta: metav1.ObjectMeta{
						Name:      interfaceKey0.Name,
						Namespace: interfaceKey0.Namespace,
					},
					Status: ncpv1alpha1.VirtualNetworkInterfaceStatus{
						Conditions: []ncpv1alpha1.VirtualNetworkCondition{
							{
								Type:   "Ready",
								Status: "True",
							},
						},
					},
				}
				initObjects = append(initObjects, vnetIf)
			})

			It("returns error about missing provider status", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("interface \"eth0\": waiting for network interface status"))
			})
		})
	})

	Context("VPC", func() {

		BeforeEach(func() {
			testConfig.WithNetworkEnv = builder.NetworkEnvVPC
			testConfig.NumNetworks = 2

			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName0,
						Network: &common.PartialObjectRef{
							TypeMeta: vpcNetworkTypeMeta,
							Name:     networkName0,
						},
					},
					{
						Name: interfaceName1,
						Network: &common.PartialObjectRef{
							TypeMeta: vpcNetworkTypeMeta,
							Name:     networkName1,
						},
					},
				},
			}

			interfaceKey0 = client.ObjectKey{
				Name:      network.VPCCRName(vm.Name, networkName0, interfaceName0),
				Namespace: vm.Namespace,
			}

			interfaceKey1 = client.ObjectKey{
				Name:      network.VPCCRName(vm.Name, networkName1, interfaceName1),
				Namespace: vm.Namespace,
			}
		})

		Context("interface is not ready", func() {
			It("returns not-ready error and creates the interface", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(err).To(MatchError(
					"interface \"eth0\": network interface is not ready\n" +
						"interface \"eth1\": network interface is not ready"))
				Expect(devices).To(BeEmpty())

				subnetPort := &vpcv1alpha1.SubnetPort{}
				Expect(ctx.Client.Get(ctx, interfaceKey0, subnetPort)).To(Succeed())
				Expect(metav1.IsControlledBy(subnetPort, vm)).To(BeTrue())
				Expect(subnetPort.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(subnetPort.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName0))
				Expect(subnetPort.Spec.SubnetSet).To(Equal(networkName0))

				Expect(ctx.Client.Get(ctx, interfaceKey1, subnetPort)).To(Succeed())
				Expect(metav1.IsControlledBy(subnetPort, vm)).To(BeTrue())
				Expect(subnetPort.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(subnetPort.Labels).To(HaveKeyWithValue(network.VMInterfaceNameLabel, interfaceName1))
				Expect(subnetPort.Spec.SubnetSet).To(Equal(networkName1))
			})

			DescribeTableSubtree("interface spec with addresses",
				func(addresses []string, macAddress string, expectedIP string) {
					BeforeEach(func() {
						vm.Spec.Network.Interfaces[0].Addresses = addresses
						vm.Spec.Network.Interfaces[0].MACAddr = macAddress
					})

					It("SubnetPort AddressBindings are set correctly", func() {
						Expect(err).To(HaveOccurred())
						Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
						Expect(devices).To(BeEmpty())

						subnetPort := &vpcv1alpha1.SubnetPort{}
						Expect(ctx.Client.Get(ctx, interfaceKey0, subnetPort)).To(Succeed())

						if expectedIP != "" {
							Expect(subnetPort.Spec.AddressBindings).To(HaveLen(1))
							Expect(subnetPort.Spec.AddressBindings[0].IPAddress).To(Equal(expectedIP))
							Expect(subnetPort.Spec.AddressBindings[0].MACAddress).To(Equal(strings.ToLower(macAddress)))
						} else if macAddress != "" {
							Expect(subnetPort.Spec.AddressBindings).To(HaveLen(1))
							Expect(subnetPort.Spec.AddressBindings[0].IPAddress).To(BeEmpty())
							Expect(subnetPort.Spec.AddressBindings[0].MACAddress).To(Equal(strings.ToLower(macAddress)))
						} else {
							Expect(subnetPort.Spec.AddressBindings).To(BeEmpty())
						}
					})
				},
				Entry("No addresses or MAC", []string{}, "", ""),
				Entry("IPv4 address with MAC", []string{"192.168.1.100/24"}, macAddress0, "192.168.1.100"),
				Entry("IPv6 address with MAC", []string{"2001:db8::100/64"}, macAddress0, "2001:db8::100"),
				Entry("Multiple addresses (only first is used)", []string{"192.168.1.100/24", "192.168.1.101/24"}, macAddress0, "192.168.1.100"),
				Entry("Only MAC address", []string{}, macAddress0, ""),
				Entry("Invalid IP address skipped", []string{"256.256.256.256/24", "192.168.1.100/24"}, macAddress0, "192.168.1.100"),
			)

			Context("Default to SubnetSet", func() {
				BeforeEach(func() {
					vm.Spec.Network.Interfaces[0].Network.Kind = ""
				})

				It("interface is created with SubnetSet set", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					subnetPort := &vpcv1alpha1.SubnetPort{}
					Expect(ctx.Client.Get(ctx, interfaceKey0, subnetPort)).To(Succeed())
					Expect(subnetPort.Spec.SubnetSet).To(Equal(networkName0))
				})
			})

			Context("Subnet", func() {
				BeforeEach(func() {
					vm.Spec.Network.Interfaces[0].Network.Kind = "Subnet"
				})

				It("interface is created with Subnet assigned", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
					Expect(devices).To(BeEmpty())

					subnetPort := &vpcv1alpha1.SubnetPort{}
					Expect(ctx.Client.Get(ctx, interfaceKey0, subnetPort)).To(Succeed())
					Expect(subnetPort.Spec.Subnet).To(Equal(networkName0))
				})
			})
		})

		Context("interfaces become ready", func() {
			It("returns success with backing", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("Mark interfaces as ready", func() {
					vpcReconcile(interfaceKey0, func(s *vpcv1alpha1.SubnetPortStatus) {
						*s = vpcv1alpha1.SubnetPortStatus{
							Attachment: vpcv1alpha1.PortAttachment{
								ID: externalID0,
							},
							NetworkInterfaceConfig: vpcv1alpha1.NetworkInterfaceConfig{
								LogicalSwitchUUID: ctx.GetNetwork(0).LogicalSwitchUUID,
								MACAddress:        macAddress0,
							},
							Conditions: []vpcv1alpha1.Condition{
								{
									Type:   vpcv1alpha1.Ready,
									Status: corev1.ConditionTrue,
								},
							},
						}
					})

					vpcReconcile(interfaceKey1, func(s *vpcv1alpha1.SubnetPortStatus) {
						*s = vpcv1alpha1.SubnetPortStatus{
							Attachment: vpcv1alpha1.PortAttachment{
								ID: externalID1,
							},
							NetworkInterfaceConfig: vpcv1alpha1.NetworkInterfaceConfig{
								LogicalSwitchUUID: ctx.GetNetwork(1).LogicalSwitchUUID,
								MACAddress:        macAddress1,
							},
							Conditions: []vpcv1alpha1.Condition{
								{
									Type:   vpcv1alpha1.Ready,
									Status: corev1.ConditionTrue,
								},
							},
						}
					})
				})

				devices, err = network.CreateNetworkDevices(
					ctx,
					vm,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder)
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(2))

				dev0 := devices[0]
				Expect(dev0.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVPC))
				Expect(dev0.NetworkID).To(Equal(ctx.GetNetwork(0).LogicalSwitchUUID))
				Expect(dev0.Backing).ToNot(BeNil())
				Expect(dev0.MacAddress).To(Equal(expectedMACAddress0))
				Expect(dev0.ExternalID).To(Equal(externalID0))

				backing0, err := dev0.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueNetwork0, ok := backing0.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(opaqueNetwork0.OpaqueNetworkId).To(Equal(dev0.NetworkID))

				dev1 := devices[1]
				Expect(dev1.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVPC))
				Expect(dev1.NetworkID).To(Equal(ctx.GetNetwork(1).LogicalSwitchUUID))
				Expect(dev1.Backing).ToNot(BeNil())
				Expect(dev1.MacAddress).To(Equal(expectedMACAddress1))
				Expect(dev1.ExternalID).To(Equal(externalID1))

				backing1, err := dev1.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueNetwork1, ok := backing1.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue())
				Expect(opaqueNetwork1.OpaqueNetworkId).To(Equal(dev1.NetworkID))
			})
		})
	})

	Context("Mixed VDS and VCP providers interfaces", func() {

		BeforeEach(func() {
			testConfig.NumNetworks = 0
			testConfig.WithNetworkConfig = []builder.VCSimNetworkConfig{
				{Provider: pkgcfg.NetworkProviderTypeVDS},
				{Provider: pkgcfg.NetworkProviderTypeVPC},
			}
			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: interfaceName0,
						Network: &common.PartialObjectRef{
							TypeMeta: netOPNetworkTypeMeta,
							Name:     networkName0,
						},
					},
					{
						Name: interfaceName1,
						Network: &common.PartialObjectRef{
							TypeMeta: vpcNetworkTypeMeta,
							Name:     networkName1,
						},
					},
				},
			}

			interfaceKey0 = client.ObjectKey{
				Name:      network.NetOPCRName(vm.Name, networkName0, interfaceName0, false),
				Namespace: vm.Namespace,
			}

			interfaceKey1 = client.ObjectKey{
				Name:      network.VPCCRName(vm.Name, networkName1, interfaceName1),
				Namespace: vm.Namespace,
			}
		})

		Context("interfaces not ready", func() {
			It("creates a NetOP CR for the VDS interface and a SubnetPort for the VPC interface", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				netIf := &netopv1alpha1.NetworkInterface{}
				Expect(ctx.Client.Get(ctx, interfaceKey0, netIf)).To(Succeed())
				Expect(metav1.IsControlledBy(netIf, vm)).To(BeTrue())
				Expect(netIf.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(netIf.Spec.NetworkName).To(Equal(networkName0))

				subnetPort := &vpcv1alpha1.SubnetPort{}
				Expect(ctx.Client.Get(ctx, interfaceKey1, subnetPort)).To(Succeed())
				Expect(metav1.IsControlledBy(subnetPort, vm)).To(BeTrue())
				Expect(subnetPort.Labels).To(HaveKeyWithValue(pkgconst.NetworkInterfaceVMNameLabel, vm.Name))
				Expect(subnetPort.Spec.SubnetSet).To(Equal(networkName1))
			})
		})

		Context("interfaces become ready", func() {
			It("returns devices with correct ProviderType for each interface", func() {
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				By("Mark VDS interface ready", func() {
					netOPReconcile(interfaceKey0, func(s *netopv1alpha1.NetworkInterfaceStatus) {
						*s = netopv1alpha1.NetworkInterfaceStatus{
							NetworkID:  ctx.GetNetwork(0).Backing.Reference().Value,
							MacAddress: macAddress0,
							ExternalID: externalID0,
							Conditions: []netopv1alpha1.NetworkInterfaceCondition{
								{
									Type:   netopv1alpha1.NetworkInterfaceReady,
									Status: corev1.ConditionTrue,
								},
							},
						}
					})
				})

				By("Mark VPC interface ready", func() {
					vpcReconcile(interfaceKey1, func(s *vpcv1alpha1.SubnetPortStatus) {
						*s = vpcv1alpha1.SubnetPortStatus{
							Attachment: vpcv1alpha1.PortAttachment{
								ID: externalID1,
							},
							NetworkInterfaceConfig: vpcv1alpha1.NetworkInterfaceConfig{
								LogicalSwitchUUID: ctx.GetNetwork(1).LogicalSwitchUUID,
								MACAddress:        macAddress1,
							},
							Conditions: []vpcv1alpha1.Condition{
								{
									Type:   vpcv1alpha1.Ready,
									Status: corev1.ConditionTrue,
								},
							},
						}
					})
				})

				devices, err = network.CreateNetworkDevices(
					ctx,
					vm,
					ctx.Client,
					ctx.VCClient.Client,
					ctx.Finder)
				Expect(err).ToNot(HaveOccurred())
				Expect(devices).To(HaveLen(2))

				dev0 := devices[0]
				Expect(dev0.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVDS))
				Expect(dev0.NetworkID).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))
				Expect(dev0.Backing).ToNot(BeNil())
				Expect(dev0.MacAddress).To(Equal(expectedMACAddress0))
				Expect(dev0.ExternalID).To(Equal(externalID0))

				backing0, err := dev0.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				dvpBacking, ok := backing0.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
				Expect(ok).To(BeTrue(), "VDS device should have DVPort backing")
				Expect(dvpBacking.Port.PortgroupKey).To(Equal(ctx.GetNetwork(0).Backing.Reference().Value))

				dev1 := devices[1]
				Expect(dev1.ProviderType).To(Equal(pkgcfg.NetworkProviderTypeVPC))
				Expect(dev1.NetworkID).To(Equal(ctx.GetNetwork(1).LogicalSwitchUUID))
				Expect(dev1.Backing).ToNot(BeNil())
				Expect(dev1.MacAddress).To(Equal(expectedMACAddress1))
				Expect(dev1.ExternalID).To(Equal(externalID1))

				backing1, err := dev1.Backing.EthernetCardBackingInfo(ctx)
				Expect(err).ToNot(HaveOccurred())
				opaqueBacking, ok := backing1.(*vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo)
				Expect(ok).To(BeTrue(), "VPC device should have opaque network backing")
				Expect(opaqueBacking.OpaqueNetworkId).To(Equal(dev1.NetworkID))
			})
		})

		Context("partial readiness", func() {
			markVDSReady := func() {
				netIf := &netopv1alpha1.NetworkInterface{}
				Expect(ctx.Client.Get(ctx, interfaceKey0, netIf)).To(Succeed())
				netIf.Status = netopv1alpha1.NetworkInterfaceStatus{
					NetworkID:  ctx.GetNetwork(0).Backing.Reference().Value,
					MacAddress: macAddress0,
					ExternalID: externalID0,
					Conditions: []netopv1alpha1.NetworkInterfaceCondition{
						{
							Type:   netopv1alpha1.NetworkInterfaceReady,
							Status: corev1.ConditionTrue,
						},
					},
				}
				Expect(ctx.Client.Status().Update(ctx, netIf)).To(Succeed())
			}

			markVPCReady := func() {
				subnetPort := &vpcv1alpha1.SubnetPort{}
				Expect(ctx.Client.Get(ctx, interfaceKey1, subnetPort)).To(Succeed())
				subnetPort.Status = vpcv1alpha1.SubnetPortStatus{
					Attachment: vpcv1alpha1.PortAttachment{ID: externalID1},
					NetworkInterfaceConfig: vpcv1alpha1.NetworkInterfaceConfig{
						LogicalSwitchUUID: ctx.GetNetwork(1).LogicalSwitchUUID,
						MACAddress:        macAddress1,
					},
					Conditions: []vpcv1alpha1.Condition{
						{
							Type:   vpcv1alpha1.Ready,
							Status: corev1.ConditionTrue,
						},
					},
				}
				Expect(ctx.Client.Status().Update(ctx, subnetPort)).To(Succeed())
			}

			It("returns ErrNetworkInterfaceNotReady when only the VDS interface is ready", func() {
				// First call creates both CRs but neither is ready yet.
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				markVDSReady()

				// VPC SubnetPort still unready — the call must report not-ready.
				devices, err = network.CreateNetworkDevices(
					ctx, vm, ctx.Client, ctx.VCClient.Client, ctx.Finder)
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())
			})

			It("returns ErrNetworkInterfaceNotReady when only the VPC interface is ready", func() {
				// First call creates both CRs but neither is ready yet.
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())

				markVPCReady()

				// NetOP NetworkInterface still unready — the call must report not-ready.
				devices, err = network.CreateNetworkDevices(
					ctx, vm, ctx.Client, ctx.VCClient.Client, ctx.Finder)
				Expect(err).To(MatchError(network.ErrNetworkInterfaceNotReady))
				Expect(devices).To(BeEmpty())
			})
		})
	})
})

var _ = Describe("ReleaseExternalNetworkInterface", func() {
	var (
		ctx        context.Context
		vm         *vmopv1.VirtualMachine
		subnetPort *vpcv1alpha1.SubnetPort
		k8sClient  client.Client
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContextWithDefaultConfig()

		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-vm",
				Namespace: "my-ns",
				UID:       "my-vm-uid",
			},
		}

		subnetPort = &vpcv1alpha1.SubnetPort{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-subnetport",
				Namespace: vm.Namespace,
				Labels: map[string]string{
					"my-label":                           "my-value",
					pkgconst.NetworkInterfaceVMNameLabel: vm.Name,
					network.VMInterfaceNameLabel:         "eth0",
				},
				Annotations: map[string]string{
					pkgconst.VPCAttachmentRef:                   "virtualmachine/my-vm/eth0",
					pkgconst.ExternalNetworkInterfaceAnnotation: "true",
				},
			},
		}
	})

	JustBeforeEach(func() {
		k8sClient = builder.NewFakeClient(subnetPort)
	})

	It("removes the association metadata", func() {
		Expect(network.ReleaseExternalNetworkInterface(ctx, k8sClient, subnetPort)).To(Succeed())

		obj := &vpcv1alpha1.SubnetPort{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(subnetPort), obj)).To(Succeed())
		Expect(obj.Labels).To(HaveKeyWithValue("my-label", "my-value"))
		Expect(obj.Labels).ToNot(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
		Expect(obj.Labels).ToNot(HaveKey(network.VMInterfaceNameLabel))
		Expect(obj.Annotations).ToNot(HaveKey(pkgconst.VPCAttachmentRef))
		Expect(obj.Annotations).ToNot(HaveKey(pkgconst.ExternalNetworkInterfaceAnnotation))
	})

	When("there is nothing to release", func() {
		BeforeEach(func() {
			subnetPort.Labels = map[string]string{"my-label": "my-value"}
			subnetPort.Annotations = nil
		})

		It("does not patch the SubnetPort", func() {
			var patched bool
			k8sClient = builder.NewFakeClientWithInterceptors(
				interceptor.Funcs{
					Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
						patched = true
						return nil
					},
				}, subnetPort)

			Expect(network.ReleaseExternalNetworkInterface(ctx, k8sClient, subnetPort)).To(Succeed())
			Expect(patched).To(BeFalse())
		})
	})

	Describe("IsExternalNetworkInterface", func() {
		It("is false without the external annotation, even when the VM is an owner", func() {
			delete(subnetPort.Annotations, pkgconst.ExternalNetworkInterfaceAnnotation)
			Expect(network.IsExternalNetworkInterface(subnetPort)).To(BeFalse())

			Expect(controllerutil.SetOwnerReference(vm, subnetPort, k8sClient.Scheme())).To(Succeed())
			Expect(network.IsExternalNetworkInterface(subnetPort)).To(BeFalse())
		})

		It("is true with the external annotation, even when the VM is an owner", func() {
			subnetPort.Annotations[pkgconst.ExternalNetworkInterfaceAnnotation] = "true"
			Expect(network.IsExternalNetworkInterface(subnetPort)).To(BeTrue())

			Expect(controllerutil.SetOwnerReference(vm, subnetPort, k8sClient.Scheme())).To(Succeed())
			Expect(network.IsExternalNetworkInterface(subnetPort)).To(BeTrue())
		})
	})
})

var _ = Describe("ReleaseAllExternalNetworkInterfaces", func() {

	DescribeTable("releases the external network interfaces of the cluster providers",
		func(providerType pkgcfg.NetworkProviderType, newObj func(metav1.ObjectMeta) client.Object) {
			ctx := pkgcfg.NewContextWithDefaultConfig()
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.ClusterNetworkProviderTypes = pkgcfg.SliceToString([]string{string(providerType)})
				config.Features.BringYourOwnNetworkInterface = true
				// The cluster's provider types are used instead of the
				// namespace's NetworkSettings, so this works while the
				// namespace is being deleted.
				config.Features.PerNamespaceNetworkProvider = true
			})

			vm := &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "my-vm",
					Namespace: "my-ns",
				},
			}

			objMeta := func(name string, external bool) metav1.ObjectMeta {
				m := metav1.ObjectMeta{
					Name:      name,
					Namespace: vm.Namespace,
					Labels: map[string]string{
						pkgconst.NetworkInterfaceVMNameLabel: vm.Name,
						network.VMInterfaceNameLabel:         "eth0",
					},
					Annotations: map[string]string{},
				}
				if external {
					m.Annotations[pkgconst.ExternalNetworkInterfaceAnnotation] = "true"
					m.Annotations[pkgconst.VPCAttachmentRef] = "virtualmachine/my-vm/eth0"
				}
				return m
			}

			external := newObj(objMeta("my-external", true))
			// An interface created by VM Operator is not released.
			managed := newObj(objMeta("my-managed", false))

			// Interfaces of providers that are not enabled are not considered.
			var other client.Object
			if providerType == pkgcfg.NetworkProviderTypeVPC {
				other = &netopv1alpha1.NetworkInterface{ObjectMeta: objMeta("my-other", true)}
			} else {
				other = &vpcv1alpha1.SubnetPort{ObjectMeta: objMeta("my-other", true)}
			}

			k8sClient := builder.NewFakeClient(external, managed, other)
			Expect(network.ReleaseAllExternalNetworkInterfaces(ctx, vm, k8sClient)).To(Succeed())

			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(external), external)).To(Succeed())
			Expect(external.GetLabels()).ToNot(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
			Expect(external.GetLabels()).ToNot(HaveKey(network.VMInterfaceNameLabel))
			Expect(external.GetAnnotations()).ToNot(HaveKey(pkgconst.VPCAttachmentRef))
			Expect(external.GetAnnotations()).ToNot(HaveKey(pkgconst.ExternalNetworkInterfaceAnnotation))

			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(managed), managed)).To(Succeed())
			Expect(managed.GetLabels()).To(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))

			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(other), other)).To(Succeed())
			Expect(other.GetLabels()).To(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
			Expect(other.GetAnnotations()).To(HaveKey(pkgconst.ExternalNetworkInterfaceAnnotation))
		},
		Entry("VDS", pkgcfg.NetworkProviderTypeVDS,
			func(m metav1.ObjectMeta) client.Object { return &netopv1alpha1.NetworkInterface{ObjectMeta: m} }),
		Entry("NSX-T", pkgcfg.NetworkProviderTypeNSXT,
			func(m metav1.ObjectMeta) client.Object { return &ncpv1alpha1.VirtualNetworkInterface{ObjectMeta: m} }),
		Entry("VPC", pkgcfg.NetworkProviderTypeVPC,
			func(m metav1.ObjectMeta) client.Object { return &vpcv1alpha1.SubnetPort{ObjectMeta: m} }),
	)

	It("is a no-op when the capability is disabled", func() {
		ctx := pkgcfg.NewContextWithDefaultConfig()
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.NetworkProviderType = pkgcfg.NetworkProviderTypeVPC
			config.Features.BringYourOwnNetworkInterface = false
		})

		obj := &vpcv1alpha1.SubnetPort{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-external",
				Namespace: "my-ns",
				Labels: map[string]string{
					pkgconst.NetworkInterfaceVMNameLabel: "my-vm",
				},
				Annotations: map[string]string{
					pkgconst.ExternalNetworkInterfaceAnnotation: "true",
				},
			},
		}
		vm := &vmopv1.VirtualMachine{ObjectMeta: metav1.ObjectMeta{Name: "my-vm", Namespace: "my-ns"}}

		k8sClient := builder.NewFakeClient(obj)
		Expect(network.ReleaseAllExternalNetworkInterfaces(ctx, vm, k8sClient)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
		Expect(obj.GetLabels()).To(HaveKey(pkgconst.NetworkInterfaceVMNameLabel))
	})
})
