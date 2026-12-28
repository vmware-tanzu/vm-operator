// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	capv1 "github.com/vmware-tanzu/vm-operator/external/capabilities/api/v1alpha1"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/config/capabilities"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

const trueString = "true"

var _ = Describe("UpdateCapabilities", func() {
	var (
		ctx     context.Context
		client  ctrlclient.Client
		err     error
		changed bool
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		ctx = logr.NewContext(ctx, logf.Log)
		client = builder.NewFakeClient()
	})

	JustBeforeEach(func() {
		changed, err = capabilities.UpdateCapabilities(ctx, client)
	})

	Context("corev1.ConfigMap", func() {
		When("the resource does not exist", func() {
			Specify("an error should occur", func() {
				Expect(err).To(HaveOccurred())
				Expect(changed).To(BeFalse())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
			})
		})
		When("the resource exists", func() {
			BeforeEach(func() {
				obj := corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: capabilities.ConfigMapNamespace,
						Name:      capabilities.ConfigMapName,
					},
					Data: map[string]string{
						capabilities.CapabilityKeyBringYourOwnKeyProvider:     trueString,
						capabilities.CapabilityKeyTKGMultipleContentLibraries: trueString,
						capabilities.CapabilityKeyWorkloadIsolation:           trueString,
					},
				}
				Expect(client.Create(ctx, &obj)).To(Succeed())
			})

			When("the capabilities are not different", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnEncryptionKey = true
						config.Features.TKGMultipleCL = true
						config.Features.WorkloadDomainIsolation = true
					})
				})
				Specify("capabilities did not change", func() {
					Expect(changed).To(BeFalse())
				})
				Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
					Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeTrue())
				})
				Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
					Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
				})
				Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
					Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
				})
			})

			When("the capabilities are different", func() {
				Specify("capabilities changed", func() {
					Expect(changed).To(BeTrue())
				})
				Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
					Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeFalse())
				})
				Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
					Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
				})
				Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
					Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
				})
			})
		})
	})

	Context("capv1.Capabilities", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.SVAsyncUpgrade = true
			})
		})
		When("the resource does not exist", func() {
			Specify("an error should occur", func() {
				Expect(err).To(HaveOccurred())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(changed).To(BeFalse())
			})
		})
		When("the resource exists", func() {

			Context("with true capabilities", func() {
				BeforeEach(func() {
					obj := capv1.Capabilities{
						ObjectMeta: metav1.ObjectMeta{
							Name: capabilities.CapabilitiesName,
						},
					}
					Expect(client.Create(ctx, &obj)).To(Succeed())

					objPatch := ctrlclient.MergeFrom(obj.DeepCopy())
					obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
						capabilities.CapabilityKeyBringYourOwnKeyProvider: {
							Activated: true,
						},
						capabilities.CapabilityKeyTKGMultipleContentLibraries: {
							Activated: true,
						},
						capabilities.CapabilityKeyWorkloadIsolation: {
							Activated: true,
						},
						capabilities.CapabilityKeyMutableNetworks: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMGroups: {
							Activated: true,
						},
						capabilities.CapabilityKeyImmutableClasses: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMSnapshots: {
							Activated: true,
						},
						capabilities.CapabilityKeyInventoryContentLibrary: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMPlacementPolicies: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMWaitForFirstConsumerPVC: {
							Activated: true,
						},
						capabilities.CapabilityKeySharedDisks: {
							Activated: true,
						},
						capabilities.CapabilityKeyMultiwriterDiskVMotion: {
							Activated: true,
						},
						capabilities.CapabilityKeyGuestCustomizationVCDParity: {
							Activated: true,
						},
						capabilities.CapabilityKeyVSpherePolicies: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMAffinityDuringExecution: {
							Activated: true,
						},
						capabilities.CapabilityKeyStoragePolicyMutability: {
							Activated: true,
						},
						capabilities.CapabilityKeyVlanSubinterface: {
							Activated: true,
						},
						capabilities.CapabilityKeyPerNamespaceNetworkProvider: {
							Activated: true,
						},
						capabilities.CapabilityKeyWorkloadIPv6: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMServiceClasslessVM: {
							Activated: true,
						},
						capabilities.CapabilityKeyWorkloadNetworkConfiguration: {
							Activated: true,
						},
						capabilities.CapabilityKeyVMEviction: {
							Activated: true,
						},
						capabilities.CapabilityKeyControlledRebalancingPolicy: {
							Activated: true,
						},
						capabilities.CapabilityKeyCSIBackupAPI: {
							Activated: true,
						},
						capabilities.CapabilityKeyLifecycleHooks: {
							Activated: true,
						},
						capabilities.CapabilityKeyHostLocalStorage: {
							Activated: true,
						},
						capabilities.CapabilityKeyPodVMV2: {
							Activated: true,
						},
					}
					Expect(client.Status().Patch(ctx, &obj, objPatch)).To(Succeed())
				})
				When("the capabilities are not different", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.BringYourOwnEncryptionKey = true
							config.Features.TKGMultipleCL = true
							config.Features.WorkloadDomainIsolation = true
							config.Features.MutableNetworks = true
							config.Features.VMGroups = true
							config.Features.ImmutableClasses = true
							config.Features.VMSnapshots = true
							config.Features.InventoryContentLibrary = true
							config.Features.VMPlacementPolicies = true
							config.Features.VMWaitForFirstConsumerPVC = true
							config.Features.VMSharedDisks = true
							config.Features.MultiwriterDiskVMotion = true
							config.Features.GuestCustomizationVCDParity = true
							config.Features.VSpherePolicies = true
							config.Features.VMAffinityDuringExecution = true
							config.Features.StoragePolicyMutability = true
							config.Features.VMVlanSubinterface = true
							config.Features.PerNamespaceNetworkProvider = true
							config.Features.WorkloadIPv6 = true
							config.Features.VMServiceClasslessVM = true
							config.Features.WorkloadNetworkConfiguration = true
							config.Features.VMEviction = true
							config.Features.ControlledRebalancingPolicy = true
							config.Features.CSIBackupAPI = true
							config.Features.LifecycleHooks = true
							config.Features.HostLocalStorage = true
							config.Features.PodVMV2 = true
						})
					})
					Specify("capabilities did not change", func() {
						Expect(changed).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
						Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyMutableNetworks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMGroups, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyImmutableClasses, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMSnapshots, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyInventoryContentLibrary, func() {
						Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMPlacementPolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeySharedDisks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
						Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVSpherePolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyStoragePolicyMutability, func() {
						Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVlanSubinterface, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyWorkloadIPv6, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMEviction, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyCSIBackupAPI, func() {
						Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyLifecycleHooks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyHostLocalStorage, func() {
						Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyPodVMV2, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PodVMV2).To(BeTrue())
					})
				})

				When("the capabilities are different", func() {
					Specify("capabilities changed", func() {
						Expect(changed).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
						Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyMutableNetworks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMGroups, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyImmutableClasses, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMSnapshots, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyInventoryContentLibrary, func() {
						Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMPlacementPolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeySharedDisks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
						Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVSpherePolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyStoragePolicyMutability, func() {
						Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVlanSubinterface, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyWorkloadIPv6, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyVMEviction, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyCSIBackupAPI, func() {
						Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyLifecycleHooks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyHostLocalStorage, func() {
						Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyPodVMV2, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PodVMV2).To(BeTrue())
					})
				})
			})

			Context("with false capabilities", func() {
				BeforeEach(func() {
					obj := capv1.Capabilities{
						ObjectMeta: metav1.ObjectMeta{
							Name: capabilities.CapabilitiesName,
						},
					}
					Expect(client.Create(ctx, &obj)).To(Succeed())

					objPatch := ctrlclient.MergeFrom(obj.DeepCopy())
					obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
						capabilities.CapabilityKeyBringYourOwnKeyProvider: {
							Activated: false,
						},
						capabilities.CapabilityKeyTKGMultipleContentLibraries: {
							Activated: false,
						},
						capabilities.CapabilityKeyWorkloadIsolation: {
							Activated: false,
						},
						capabilities.CapabilityKeyMutableNetworks: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMGroups: {
							Activated: false,
						},
						capabilities.CapabilityKeyImmutableClasses: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMSnapshots: {
							Activated: false,
						},
						capabilities.CapabilityKeyInventoryContentLibrary: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMPlacementPolicies: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMWaitForFirstConsumerPVC: {
							Activated: false,
						},
						capabilities.CapabilityKeySharedDisks: {
							Activated: false,
						},
						capabilities.CapabilityKeyMultiwriterDiskVMotion: {
							Activated: false,
						},
						capabilities.CapabilityKeyGuestCustomizationVCDParity: {
							Activated: false,
						},
						capabilities.CapabilityKeyVSpherePolicies: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMAffinityDuringExecution: {
							Activated: false,
						},
						capabilities.CapabilityKeyStoragePolicyMutability: {
							Activated: false,
						},
						capabilities.CapabilityKeyVlanSubinterface: {
							Activated: false,
						},
						capabilities.CapabilityKeyPerNamespaceNetworkProvider: {
							Activated: false,
						},
						capabilities.CapabilityKeyWorkloadIPv6: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMServiceClasslessVM: {
							Activated: false,
						},
						capabilities.CapabilityKeyWorkloadNetworkConfiguration: {
							Activated: false,
						},
						capabilities.CapabilityKeyVMEviction: {
							Activated: false,
						},
						capabilities.CapabilityKeyControlledRebalancingPolicy: {
							Activated: false,
						},
						capabilities.CapabilityKeyCSIBackupAPI: {
							Activated: false,
						},
						capabilities.CapabilityKeyLifecycleHooks: {
							Activated: false,
						},
						capabilities.CapabilityKeyHostLocalStorage: {
							Activated: false,
						},
						capabilities.CapabilityKeyPodVMV2: {
							Activated: false,
						},
					}
					Expect(client.Status().Patch(ctx, &obj, objPatch)).To(Succeed())
				})
				When("the capabilities are not different", func() {
					Specify("capabilities did not change", func() {
						Expect(changed).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
						Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyMutableNetworks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMGroups, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyImmutableClasses, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMSnapshots, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyInventoryContentLibrary, func() {
						Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMPlacementPolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeySharedDisks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
						Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVSpherePolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyStoragePolicyMutability, func() {
						Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVlanSubinterface, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyWorkloadIPv6, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMEviction, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyCSIBackupAPI, func() {
						Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyLifecycleHooks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyHostLocalStorage, func() {
						Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyPodVMV2, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PodVMV2).To(BeFalse())
					})
				})

				When("the capabilities are different", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.BringYourOwnEncryptionKey = true
							config.Features.TKGMultipleCL = true
							config.Features.WorkloadDomainIsolation = true
							config.Features.MutableNetworks = true
							config.Features.VMGroups = true
							config.Features.VMWaitForFirstConsumerPVC = true
							config.Features.VMSharedDisks = true
							config.Features.MultiwriterDiskVMotion = true
							config.Features.GuestCustomizationVCDParity = true
							config.Features.StoragePolicyMutability = true
							config.Features.VMVlanSubinterface = true
							config.Features.WorkloadIPv6 = true
							config.Features.PodVMV2 = true
						})
					})
					Specify("capabilities changed", func() {
						Expect(changed).To(BeTrue())
					})
					Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
						Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyMutableNetworks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMGroups, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyImmutableClasses, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMSnapshots, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyInventoryContentLibrary, func() {
						Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMPlacementPolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeySharedDisks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
						Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
						Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVSpherePolicies, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyStoragePolicyMutability, func() {
						Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVlanSubinterface, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyWorkloadIPv6, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
						Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyVMEviction, func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
						Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyCSIBackupAPI, func() {
						Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyLifecycleHooks, func() {
						Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyHostLocalStorage, func() {
						Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeFalse())
					})
					Specify(capabilities.CapabilityKeyPodVMV2, func() {
						Expect(pkgcfg.FromContext(ctx).Features.PodVMV2).To(BeFalse())
					})
				})
			})
		})
	})
})

var _ = Describe("UpdateCapabilitiesFeatures", func() {
	var (
		ctx  context.Context
		ok   bool
		diff string
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		ctx = logr.NewContext(ctx, logf.Log)

		ok, diff = false, ""
	})

	When("obj is map[string]string", func() {
		var (
			obj map[string]string
		)
		BeforeEach(func() {
			obj = map[string]string{}
		})
		JustBeforeEach(func() {
			diff, ok = capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		})
		Context(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeFalse())
				obj[capabilities.CapabilityKeyTKGMultipleContentLibraries] = trueString
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("TKGMultipleCL=true"))
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
			})
		})

		Context("SVAsyncUpgrade is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.SVAsyncUpgrade = true
				})
			})
			Context(capabilities.CapabilityKeyWorkloadIsolation, func() {
				BeforeEach(func() {
					Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
					obj[capabilities.CapabilityKeyWorkloadIsolation] = trueString
				})
				Specify("Enabled", func() {
					Expect(ok).To(BeTrue())
					Expect(diff).To(Equal("WorkloadDomainIsolation=true"))
					Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
				})
			})
		})
	})

	When("obj is corev1.ConfigMap", func() {
		var (
			obj corev1.ConfigMap
		)
		BeforeEach(func() {
			obj.Data = map[string]string{}
		})
		JustBeforeEach(func() {
			diff, ok = capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		})
		Context(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeFalse())
				obj.Data[capabilities.CapabilityKeyTKGMultipleContentLibraries] = trueString
			})
			Specify("Enabled", func() {
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
			})
		})

		Context("SVAsyncUpgrade is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.SVAsyncUpgrade = true
				})
			})
			Context(capabilities.CapabilityKeyWorkloadIsolation, func() {
				BeforeEach(func() {
					Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
					obj.Data[capabilities.CapabilityKeyWorkloadIsolation] = trueString
				})
				Specify("Enabled", func() {
					Expect(ok).To(BeTrue())
					Expect(diff).To(Equal("WorkloadDomainIsolation=true"))
					Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
				})
			})
		})
	})

	When("obj is capv1.Capabilities", func() {
		var (
			obj capv1.Capabilities
		)
		BeforeEach(func() {
			obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{}
		})
		JustBeforeEach(func() {
			diff, ok = capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		})
		Context(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyBringYourOwnKeyProvider] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("BringYourOwnEncryptionKey=true"))
				Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyTKGMultipleContentLibraries] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("TKGMultipleCL=true"))
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyWorkloadIsolation, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyWorkloadIsolation] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("WorkloadDomainIsolation=true"))
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyMutableNetworks, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyMutableNetworks] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("MutableNetworks=true"))
				Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMGroups, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMGroups] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMGroups=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyImmutableClasses, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyImmutableClasses] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("ImmutableClasses=true"))
				Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMSnapshots, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMSnapshots] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMSnapshots=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyInventoryContentLibrary, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyInventoryContentLibrary] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("InventoryContentLibrary=true"))
				Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMPlacementPolicies, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMPlacementPolicies] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMPlacementPolicies=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMWaitForFirstConsumerPVC] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMWaitForFirstConsumerPVC=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeySharedDisks, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeySharedDisks] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMSharedDisks=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyMultiwriterDiskVMotion] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("MultiwriterDiskVMotion=true"))
				Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyGuestCustomizationVCDParity] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("GuestCustomizationVCDParity=true"))
				Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVSpherePolicies, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVSpherePolicies] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VSpherePolicies=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMAffinityDuringExecution] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMAffinityDuringExecution=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyStoragePolicyMutability, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyStoragePolicyMutability] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("StoragePolicyMutability=true"))
				Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVlanSubinterface, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVlanSubinterface] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMVlanSubinterface=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyPerNamespaceNetworkProvider] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("PerNamespaceNetworkProvider=true"))
				Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyWorkloadIPv6, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyWorkloadIPv6] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("WorkloadIPv6=true"))
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMServiceClasslessVM] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMServiceClasslessVM=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyWorkloadNetworkConfiguration] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("WorkloadNetworkConfiguration=true"))
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyExtensionCompatConstraint, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.ExtensionCompatConstraint).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyExtensionCompatConstraint] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("ExtensionCompatConstraint=true"))
				Expect(pkgcfg.FromContext(ctx).Features.ExtensionCompatConstraint).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMHardAffinityDuringExecution, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.TaggingAPI).To(BeFalse())
				Expect(pkgcfg.FromContext(ctx).Features.VMHardAffinityDuringExecution).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMHardAffinityDuringExecution] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("TaggingAPI=true,VMHardAffinityDuringExecution=true"))
				Expect(pkgcfg.FromContext(ctx).Features.TaggingAPI).To(BeTrue())
				Expect(pkgcfg.FromContext(ctx).Features.VMHardAffinityDuringExecution).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMEviction, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMEviction] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMEviction=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyControlledRebalancingPolicy] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("ControlledRebalancingPolicy=true"))
				Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyVMServiceNetworkInterfaceUnitNumbers, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMNetworkUnitNumbers).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyVMServiceNetworkInterfaceUnitNumbers] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("VMNetworkUnitNumbers=true"))
				Expect(pkgcfg.FromContext(ctx).Features.VMNetworkUnitNumbers).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyCSIBackupAPI, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyCSIBackupAPI] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("CSIBackupAPI=true"))
				Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyLifecycleHooks, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyLifecycleHooks] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("LifecycleHooks=true"))
				Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeTrue())
			})
		})
		Context(capabilities.CapabilityKeyHostLocalStorage, func() {
			BeforeEach(func() {
				Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeFalse())
				obj.Status.Supervisor[capabilities.CapabilityKeyHostLocalStorage] = capv1.CapabilityStatus{
					Activated: true,
				}
			})
			Specify("Enabled", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("HostLocalStorage=true"))
				Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeTrue())
			})
		})
	})
})

var _ = Describe("WouldUpdateCapabilitiesFeatures", func() {
	var (
		ctx context.Context
		obj capv1.Capabilities

		ok   bool
		diff string
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		ctx = logr.NewContext(ctx, logf.Log)
		obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
			capabilities.CapabilityKeyBringYourOwnKeyProvider: {
				Activated: true,
			},
			capabilities.CapabilityKeyTKGMultipleContentLibraries: {
				Activated: true,
			},
			capabilities.CapabilityKeyWorkloadIsolation: {
				Activated: true,
			},
			capabilities.CapabilityKeyMutableNetworks: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMGroups: {
				Activated: true,
			},
			capabilities.CapabilityKeyImmutableClasses: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMSnapshots: {
				Activated: true,
			},
			capabilities.CapabilityKeyInventoryContentLibrary: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMPlacementPolicies: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMWaitForFirstConsumerPVC: {
				Activated: true,
			},
			capabilities.CapabilityKeySharedDisks: {
				Activated: true,
			},
			capabilities.CapabilityKeyMultiwriterDiskVMotion: {
				Activated: true,
			},
			capabilities.CapabilityKeyGuestCustomizationVCDParity: {
				Activated: true,
			},
			capabilities.CapabilityKeyVSpherePolicies: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMAffinityDuringExecution: {
				Activated: true,
			},
			capabilities.CapabilityKeyStoragePolicyMutability: {
				Activated: true,
			},
			capabilities.CapabilityKeyVlanSubinterface: {
				Activated: true,
			},
			capabilities.CapabilityKeyPerNamespaceNetworkProvider: {
				Activated: true,
			},
			capabilities.CapabilityKeyWorkloadIPv6: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMServiceClasslessVM: {
				Activated: true,
			},
			capabilities.CapabilityKeyWorkloadNetworkConfiguration: {
				Activated: true,
			},
			capabilities.CapabilityKeyExtensionCompatConstraint: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMEviction: {
				Activated: true,
			},
			capabilities.CapabilityKeyControlledRebalancingPolicy: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMServiceNetworkInterfaceUnitNumbers: {
				Activated: true,
			},
			capabilities.CapabilityKeyVMHardAffinityDuringExecution: {
				Activated: true,
			},
			capabilities.CapabilityKeyCSIBackupAPI: {
				Activated: true,
			},
			capabilities.CapabilityKeyLifecycleHooks: {
				Activated: true,
			},
			capabilities.CapabilityKeyHostLocalStorage: {
				Activated: true,
			},
		}

		ok, diff = false, ""
	})

	JustBeforeEach(func() {
		diff, ok = capabilities.WouldUpdateCapabilitiesFeatures(ctx, obj)
	})

	When("the resource exists", func() {
		When("the capabilities are not different", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.BringYourOwnEncryptionKey = true
					config.Features.TKGMultipleCL = true
					config.Features.WorkloadDomainIsolation = true
					config.Features.MutableNetworks = true
					config.Features.VMGroups = true
					config.Features.ImmutableClasses = true
					config.Features.VMSnapshots = true
					config.Features.InventoryContentLibrary = true
					config.Features.VMPlacementPolicies = true
					config.Features.VMWaitForFirstConsumerPVC = true
					config.Features.VMSharedDisks = true
					config.Features.MultiwriterDiskVMotion = true
					config.Features.GuestCustomizationVCDParity = true
					config.Features.VSpherePolicies = true
					config.Features.VMAffinityDuringExecution = true
					config.Features.StoragePolicyMutability = true
					config.Features.VMVlanSubinterface = true
					config.Features.PerNamespaceNetworkProvider = true
					config.Features.WorkloadIPv6 = true
					config.Features.VMServiceClasslessVM = true
					config.Features.WorkloadNetworkConfiguration = true
					config.Features.ExtensionCompatConstraint = true
					config.Features.VMEviction = true
					config.Features.ControlledRebalancingPolicy = true
					config.Features.VMNetworkUnitNumbers = true
					config.Features.TaggingAPI = true
					config.Features.VMHardAffinityDuringExecution = true
					config.Features.CSIBackupAPI = true
					config.Features.LifecycleHooks = true
					config.Features.HostLocalStorage = true
				})
			})
			Specify("capabilities did not change", func() {
				Expect(ok).To(BeFalse())
				Expect(diff).To(BeEmpty())
			})
			Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
				Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyMutableNetworks, func() {
				Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMGroups, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyImmutableClasses, func() {
				Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMSnapshots, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyInventoryContentLibrary, func() {
				Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMPlacementPolicies, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeySharedDisks, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
				Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
				Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVSpherePolicies, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyStoragePolicyMutability, func() {
				Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVlanSubinterface, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
				Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyWorkloadIPv6, func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyExtensionCompatConstraint, func() {
				Expect(pkgcfg.FromContext(ctx).Features.ExtensionCompatConstraint).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMEviction, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
				Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMServiceNetworkInterfaceUnitNumbers, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMNetworkUnitNumbers).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyVMHardAffinityDuringExecution, func() {
				Expect(pkgcfg.FromContext(ctx).Features.TaggingAPI).To(BeTrue())
				Expect(pkgcfg.FromContext(ctx).Features.VMHardAffinityDuringExecution).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyCSIBackupAPI, func() {
				Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyLifecycleHooks, func() {
				Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeTrue())
			})
			Specify(capabilities.CapabilityKeyHostLocalStorage, func() {
				Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeTrue())
			})
		})

		When("the capabilities are different", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.BringYourOwnEncryptionKey = false
					config.Features.TKGMultipleCL = false
					config.Features.WorkloadDomainIsolation = false
					config.Features.MutableNetworks = false
					config.Features.VMGroups = false
					config.Features.ImmutableClasses = false
					config.Features.InventoryContentLibrary = false
					config.Features.VMWaitForFirstConsumerPVC = false
					config.Features.VMSharedDisks = false
					config.Features.MultiwriterDiskVMotion = false
					config.Features.GuestCustomizationVCDParity = false
					config.Features.VSpherePolicies = false
					config.Features.VMAffinityDuringExecution = false
					config.Features.StoragePolicyMutability = false
					config.Features.VMVlanSubinterface = false
					config.Features.PerNamespaceNetworkProvider = false
					config.Features.WorkloadIPv6 = false
					config.Features.VMServiceClasslessVM = false
					config.Features.WorkloadNetworkConfiguration = false
					config.Features.ExtensionCompatConstraint = false
					config.Features.VMEviction = false
					config.Features.VMNetworkUnitNumbers = false
					config.Features.TaggingAPI = false
					config.Features.VMHardAffinityDuringExecution = false
					config.Features.CSIBackupAPI = false
					config.Features.LifecycleHooks = false
					config.Features.HostLocalStorage = false
				})
			})
			Specify("capabilities changed", func() {
				Expect(ok).To(BeTrue())
				Expect(diff).To(Equal("BringYourOwnEncryptionKey=true,CSIBackupAPI=true,ControlledRebalancingPolicy=true,ExtensionCompatConstraint=true,GuestCustomizationVCDParity=true,HostLocalStorage=true,ImmutableClasses=true,InventoryContentLibrary=true,LifecycleHooks=true,MultiwriterDiskVMotion=true,MutableNetworks=true,PerNamespaceNetworkProvider=true,StoragePolicyMutability=true,TKGMultipleCL=true,TaggingAPI=true,VMAffinityDuringExecution=true,VMEviction=true,VMGroups=true,VMHardAffinityDuringExecution=true,VMNetworkUnitNumbers=true,VMPlacementPolicies=true,VMServiceClasslessVM=true,VMSharedDisks=true,VMSnapshots=true,VMVlanSubinterface=true,VMWaitForFirstConsumerPVC=true,VSpherePolicies=true,WorkloadDomainIsolation=true,WorkloadIPv6=true,WorkloadNetworkConfiguration=true"))
			})
			Specify(capabilities.CapabilityKeyBringYourOwnKeyProvider, func() {
				Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyTKGMultipleContentLibraries, func() {
				Expect(pkgcfg.FromContext(ctx).Features.TKGMultipleCL).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyWorkloadIsolation, func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyMutableNetworks, func() {
				Expect(pkgcfg.FromContext(ctx).Features.MutableNetworks).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMGroups, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMGroups).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyImmutableClasses, func() {
				Expect(pkgcfg.FromContext(ctx).Features.ImmutableClasses).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMSnapshots, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyInventoryContentLibrary, func() {
				Expect(pkgcfg.FromContext(ctx).Features.InventoryContentLibrary).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMPlacementPolicies, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMPlacementPolicies).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMWaitForFirstConsumerPVC, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeySharedDisks, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMSharedDisks).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyMultiwriterDiskVMotion, func() {
				Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyGuestCustomizationVCDParity, func() {
				Expect(pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVSpherePolicies, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VSpherePolicies).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMAffinityDuringExecution, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMAffinityDuringExecution).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyStoragePolicyMutability, func() {
				Expect(pkgcfg.FromContext(ctx).Features.StoragePolicyMutability).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVlanSubinterface, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMVlanSubinterface).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyPerNamespaceNetworkProvider, func() {
				Expect(pkgcfg.FromContext(ctx).Features.PerNamespaceNetworkProvider).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyWorkloadIPv6, func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadIPv6).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMServiceClasslessVM, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyWorkloadNetworkConfiguration, func() {
				Expect(pkgcfg.FromContext(ctx).Features.WorkloadNetworkConfiguration).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyExtensionCompatConstraint, func() {
				Expect(pkgcfg.FromContext(ctx).Features.ExtensionCompatConstraint).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMEviction, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMEviction).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyControlledRebalancingPolicy, func() {
				Expect(pkgcfg.FromContext(ctx).Features.ControlledRebalancingPolicy).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMServiceNetworkInterfaceUnitNumbers, func() {
				Expect(pkgcfg.FromContext(ctx).Features.VMNetworkUnitNumbers).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyVMHardAffinityDuringExecution, func() {
				Expect(pkgcfg.FromContext(ctx).Features.TaggingAPI).To(BeFalse())
				Expect(pkgcfg.FromContext(ctx).Features.VMHardAffinityDuringExecution).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyCSIBackupAPI, func() {
				Expect(pkgcfg.FromContext(ctx).Features.CSIBackupAPI).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyLifecycleHooks, func() {
				Expect(pkgcfg.FromContext(ctx).Features.LifecycleHooks).To(BeFalse())
			})
			Specify(capabilities.CapabilityKeyHostLocalStorage, func() {
				Expect(pkgcfg.FromContext(ctx).Features.HostLocalStorage).To(BeFalse())
			})
		})
	})
})

var _ = Describe("Classless VM capability", func() {
	DescribeTable("updates the classless VM feature state",
		func(initial, activated bool) {
			ctx := pkgcfg.NewContext()
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = initial
			})
			obj := capv1.Capabilities{}
			obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
				capabilities.CapabilityKeyVMServiceClasslessVM: {Activated: activated},
				"supports_telco_vm_service_api":                {Activated: !activated},
				"supports_vm_service_vm_config_policy":         {Activated: !activated},
			}
			_, changed := capabilities.UpdateCapabilitiesFeatures(ctx, obj)
			Expect(changed).To(Equal(initial != activated))
			Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(Equal(activated))
		},
		Entry("enable", false, true),
		Entry("disable despite legacy keys", true, false),
		Entry("already enabled", true, true),
		Entry("already disabled despite legacy keys", false, false),
	)

	It("does not enable the feature from the retired keys alone", func() {
		ctx := pkgcfg.NewContext()
		obj := capv1.Capabilities{}
		obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
			"supports_telco_vm_service_api":        {Activated: true},
			"supports_vm_service_vm_config_policy": {Activated: true},
		}
		_, changed := capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		Expect(changed).To(BeFalse())
		Expect(pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM).To(BeFalse())
	})
})

var _ = Describe("BringYourOwnNetworkInterface capability", func() {
	It("defaults off and clears an inactive capability", func() {
		ctx := pkgcfg.NewContext()
		obj := capv1.Capabilities{}
		capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnNetworkInterface).To(BeFalse())
		obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
			capabilities.CapabilityKeyBringYourOwnNetworkInterface: {Activated: true},
		}
		capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnNetworkInterface).To(BeTrue())
		obj.Status.Supervisor[capabilities.CapabilityKeyBringYourOwnNetworkInterface] = capv1.CapabilityStatus{}
		capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		Expect(pkgcfg.FromContext(ctx).Features.BringYourOwnNetworkInterface).To(BeFalse())
	})
})

var _ = Describe("MultiwriterDiskVMotion capability", func() {
	It("reports a change so the capability controllers restart the operator", func() {
		ctx := pkgcfg.NewContext()
		obj := capv1.Capabilities{}
		obj.Status.Supervisor = map[capv1.CapabilityName]capv1.CapabilityStatus{
			capabilities.CapabilityKeyMultiwriterDiskVMotion: {Activated: true},
		}
		diff, ok := capabilities.WouldUpdateCapabilitiesFeatures(ctx, obj)
		Expect(ok).To(BeTrue())
		Expect(diff).To(Equal("MultiwriterDiskVMotion=true"))
		Expect(pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion).To(BeFalse())

		capabilities.UpdateCapabilitiesFeatures(ctx, obj)
		_, ok = capabilities.WouldUpdateCapabilitiesFeatures(ctx, obj)
		Expect(ok).To(BeFalse())
	})
})
