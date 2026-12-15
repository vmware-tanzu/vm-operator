// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/vim25/mo"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func vmHostLocalStorageTests() {

	const (
		hostLocalStorageClassName          = "host-local-storage-class"
		hostLocalImmediateStorageClassName = "host-local-immediate-storage-class"
		sharedImmediateStorageClassName    = "shared-immediate-storage-class"
		volumeName                         = "hostlocal-volume-1"
		pvcName                            = "hostlocal-pvc-1"
	)

	var (
		parentCtx   context.Context
		initObjects []ctrlclient.Object
		testConfig  builder.VCSimTestConfig
		ctx         *builder.TestContextForVCSim
		vmProvider  providers.VirtualMachineProviderInterface
		nsInfo      builder.WorkloadNamespaceInfo

		vm      *vmopv1.VirtualMachine
		vmClass *vmopv1.VirtualMachineClass

		// hostMoID is the first host of the first zone, which the tests that
		// pin a specific host refer to, and hostNodeName is its Node's name.
		hostMoID     string
		hostNodeName string
	)

	BeforeEach(func() {
		parentCtx = newVMTestParentContext()
		pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
			config.Features.HostLocalStorage = true
		})
		testConfig = newVMTestConfig()

		vmClass, vm = newVMTestObjects("test-vm")

		// These tests only assert placement (which host the VM lands on);
		// powering on would additionally require the host-local volume to
		// be attached, which is outside this feature's scope.
		vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
	})

	JustBeforeEach(func() {
		ctx, vmProvider, nsInfo = setupVMTest(
			parentCtx, testConfig, vmClass, vm, initObjects...)

		ccrs := ctx.GetAZClusterComputes(ctx.GetFirstZoneName())
		Expect(ccrs).ToNot(BeEmpty())
		hosts, err := ccrs[0].Hosts(ctx)
		Expect(err).ToNot(HaveOccurred())
		Expect(hosts).ToNot(BeEmpty())
		hostMoID = hosts[0].Reference().Value
		hostNodeName = ctx.NodeNameForHost[hostMoID]
		Expect(hostNodeName).ToNot(BeEmpty())

		// Host-local is detected from the storage policy's StorageLocality SPBM
		// capability, which the storagepolicy controller surfaces on the
		// StoragePolicy's status. vcsim does not synthesize that capability,
		// so mark the test context's StoragePolicy as host-local directly.
		hostLocalPolicy := &infrav1.StoragePolicy{}
		Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKey{
			Namespace: pkgcfg.FromContext(ctx).PodNamespace,
			Name:      kubeutil.GetStoragePolicyObjectName(ctx.StorageProfileID),
		}, hostLocalPolicy)).To(Succeed())
		hostLocalPolicy.Status.HostLocal = new(true)
		Expect(ctx.Client.Status().Update(ctx, hostLocalPolicy)).To(Succeed())

		Expect(ctx.Client.Create(ctx, &storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: hostLocalStorageClassName,
			},
			Provisioner:       "csi.vsphere.vmware.com",
			VolumeBindingMode: ptr.To(storagev1.VolumeBindingWaitForFirstConsumer),
			Parameters: map[string]string{
				"storagePolicyID": ctx.StorageProfileID,
			},
		})).To(Succeed())

		// An Immediate class for a policy that is not host-local.
		sharedPolicyID := "shared-immediate-policy-id"
		sharedPolicy := &infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: pkgcfg.FromContext(ctx).PodNamespace,
				Name:      kubeutil.GetStoragePolicyObjectName(sharedPolicyID),
			},
			Spec: infrav1.StoragePolicySpec{ID: sharedPolicyID},
		}
		Expect(ctx.Client.Create(ctx, sharedPolicy)).To(Succeed())
		sharedPolicy.Status.HostLocal = new(false)
		Expect(ctx.Client.Status().Update(ctx, sharedPolicy)).To(Succeed())
		Expect(ctx.Client.Create(ctx, &storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: sharedImmediateStorageClassName,
			},
			Provisioner:       "csi.vsphere.vmware.com",
			VolumeBindingMode: ptr.To(storagev1.VolumeBindingImmediate),
			Parameters: map[string]string{
				"storagePolicyID": sharedPolicyID,
			},
		})).To(Succeed())

		// The same host-local policy, but provisioned immediately rather than
		// waiting for a consumer.
		Expect(ctx.Client.Create(ctx, &storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: hostLocalImmediateStorageClassName,
			},
			Provisioner:       "csi.vsphere.vmware.com",
			VolumeBindingMode: ptr.To(storagev1.VolumeBindingImmediate),
			Parameters: map[string]string{
				"storagePolicyID": ctx.StorageProfileID,
			},
		})).To(Succeed())
	})

	AfterEach(func() {
		vmTestAfterEach(ctx, vm)

		vmClass = nil
		vm = nil

		ctx = nil
		initObjects = nil
		vmProvider = nil
		nsInfo = builder.WorkloadNamespaceInfo{}
		hostMoID = ""
		hostNodeName = ""
	})

	addHostLocalVolume := func(pvc *corev1.PersistentVolumeClaim) {
		Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())
		vm.Spec.Volumes = append(vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
			Name: volumeName,
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: pvc.Name,
					},
				},
			},
		})
	}

	It("creates a VM with a Bound host-local PVC", func() {
		addHostLocalVolume(&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pvcName,
				Namespace: nsInfo.Namespace,
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(hostLocalStorageClassName),
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimBound,
			},
		})

		vcVM, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
		Expect(err).ToNot(HaveOccurred())

		// Nothing about the host is recorded on the VM.
		for k := range vm.Annotations {
			Expect(k).ToNot(ContainSubstring("hostlocal"))
		}

		// Which host DRS returns is its own decision, derived from the datastore
		// path of the volume in the placement ConfigSpec. vcsim has no CNS
		// volumes to resolve a path from and does not model
		// datastore-to-host reachability, so it cannot exercise that choice;
		// only that placement produced a host is asserted here.
		var moVM mo.VirtualMachine
		Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"runtime.host"}, &moVM)).To(Succeed())
		Expect(moVM.Runtime.Host).ToNot(BeNil())
		Expect(moVM.Runtime.Host.Value).ToNot(BeEmpty())
	})

	It("waits for a host-local PVC that has a selected node but is not Bound", func() {
		// The PVC has already been told which host to provision on, but has no
		// datastore yet, so placement has nothing to derive the host from and
		// DRS could pick a different one. Placement must wait for CNS to bind
		// rather than risk placing the VM away from its volume.
		addHostLocalVolume(&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pvcName,
				Namespace: nsInfo.Namespace,
				Annotations: map[string]string{
					storagehelpers.AnnSelectedNode:               hostNodeName,
					constants.CNSSelectedNodeIsZoneAnnotationKey: "false",
				},
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(hostLocalStorageClassName),
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		})

		// The VirtualMachine controller watches the VM's PVCs, so the VM is
		// reconciled again when the PVC binds and does not need a requeue.
		_, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
		Expect(err).To(MatchError(ContainSubstring(
			"has a selected node but is not bound yet")))
		Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
	})

	It("creates a VM with a pending host-local PVC and records its host in the VM's status", func() {
		// The host is published to the PVC by the volume controllers, which
		// take it from the VM's status once the VM exists on that host.
		addHostLocalVolume(&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pvcName,
				Namespace: nsInfo.Namespace,
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(hostLocalStorageClassName),
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		})

		vcVM, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
		Expect(err).ToNot(HaveOccurred())

		var moVM mo.VirtualMachine
		Expect(vcVM.Properties(
			ctx, vcVM.Reference(), []string{"runtime.host"}, &moVM)).To(Succeed())
		Expect(moVM.Runtime.Host).ToNot(BeNil())
		Expect(vm.Status.Provider.HostID).To(Equal(moVM.Runtime.Host.Value))
		Expect(ctx.NodeNameForHost).To(HaveKey(vm.Status.Provider.HostID))

		// The provider itself does not touch the PVC.
		var pvc corev1.PersistentVolumeClaim
		Expect(ctx.Client.Get(
			ctx,
			ctrlclient.ObjectKey{Namespace: nsInfo.Namespace, Name: pvcName},
			&pvc)).To(Succeed())
		Expect(pvc.Annotations).ToNot(HaveKey(storagehelpers.AnnSelectedNode))
	})

	It("waits for a pending Immediate host-local PVC to bind", func() {
		// CNS provisions an Immediate volume without waiting to be told a
		// node, so it picks its own host and there is nothing to publish.
		// Placing the VM while such a PVC is unbound could pick a host that
		// cannot reach where the volume ends up, so the VM waits for CNS
		// rather than the other way round.
		addHostLocalVolume(&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pvcName,
				Namespace: nsInfo.Namespace,
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(hostLocalImmediateStorageClassName),
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		})

		_, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
		Expect(err).To(MatchError(ContainSubstring("is not bound")))

		var pvc corev1.PersistentVolumeClaim
		Expect(ctx.Client.Get(
			ctx,
			ctrlclient.ObjectKey{Namespace: nsInfo.Namespace, Name: pvcName},
			&pvc)).To(Succeed())
		Expect(pvc.Annotations).ToNot(HaveKey(storagehelpers.AnnSelectedNode))
	})

	It("returns an ordinary error while a PVC's StoragePolicy has not been reconciled", func() {
		addHostLocalVolume(&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pvcName,
				Namespace: nsInfo.Namespace,
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(hostLocalStorageClassName),
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		})

		policy := &infrav1.StoragePolicy{}
		Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKey{
			Namespace: pkgcfg.FromContext(ctx).PodNamespace,
			Name:      kubeutil.GetStoragePolicyObjectName(ctx.StorageProfileID),
		}, policy)).To(Succeed())
		policy.Status.HostLocal = nil
		Expect(ctx.Client.Status().Update(ctx, policy)).To(Succeed())

		// This is not about the PVC itself, so a PVC change may never come.
		// It fails before placement with an ordinary error, which is retried
		// with backoff.
		err := createOrUpdateVM(ctx, vmProvider, vm)
		Expect(err).To(MatchError(ContainSubstring("has not been reconciled yet")))
		Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
	})

	Context("when the VM is a VirtualMachineGroup member", func() {
		var vmg *vmopv1.VirtualMachineGroup

		BeforeEach(func() {
			pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
				config.Features.VMGroups = true
			})
		})

		JustBeforeEach(func() {
			vmg = &vmopv1.VirtualMachineGroup{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "vmg",
					Namespace: nsInfo.Namespace,
				},
				Spec: vmopv1.VirtualMachineGroupSpec{
					BootOrder: []vmopv1.VirtualMachineGroupBootOrderGroup{
						{
							Members: []vmopv1.GroupMember{
								{Kind: "VirtualMachine", Name: vm.Name},
							},
						},
					},
				},
			}
			Expect(ctx.Client.Create(ctx, vmg)).To(Succeed())
			vm.Spec.GroupName = vmg.Name
		})

		AfterEach(func() {
			vmg = nil
		})

		addBoundHostLocalVolume := func() {
			addHostLocalVolume(&corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name:      pvcName,
					Namespace: nsInfo.Namespace,
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: ptr.To(hostLocalStorageClassName),
				},
				Status: corev1.PersistentVolumeClaimStatus{
					Phase: corev1.ClaimBound,
				},
			})
		}

		addPendingHostLocalVolumeWithSelectedNode := func() {
			addHostLocalVolume(&corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name:      pvcName,
					Namespace: nsInfo.Namespace,
					Annotations: map[string]string{
						storagehelpers.AnnSelectedNode:               hostNodeName,
						constants.CNSSelectedNodeIsZoneAnnotationKey: "false",
					},
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: ptr.To(hostLocalStorageClassName),
				},
				Status: corev1.PersistentVolumeClaimStatus{
					Phase: corev1.ClaimPending,
				},
			})
		}

		Context("group placement", func() {
			placeGroup := func() error {
				return vmProvider.PlaceVirtualMachineGroup(ctx, vmg,
					[]providers.VMGroupPlacement{
						{
							VMGroup:   vmg,
							VMMembers: []*vmopv1.VirtualMachine{vm},
						},
					})
			}

			It("recommends a host for a member with a Bound host-local PVC", func() {
				addBoundHostLocalVolume()

				Expect(placeGroup()).To(Succeed())

				Expect(vmg.Status.Members).To(HaveLen(1))
				ms := vmg.Status.Members[0]
				Expect(ms.Placement).ToNot(BeNil())
				Expect(ms.Placement.Node).ToNot(BeEmpty())
			})

			It("waits for a host-local PVC that has a selected node but is not Bound", func() {
				// The same guard as for a VM placed on its own: the PVC has no
				// datastore yet, so DRS could pick a different host than the
				// one CNS was already given.
				addPendingHostLocalVolumeWithSelectedNode()

				// The VirtualMachineGroup controller does not watch PVCs, so
				// this is an ordinary error that is retried with backoff.
				err := placeGroup()
				Expect(err).To(MatchError(vsphere.ErrVMGroupPlacementConfigSpec))
				Expect(err).To(MatchError(ContainSubstring(
					"has a selected node but is not bound yet")))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())

				Expect(vmg.Status.Members).To(HaveLen(1))
				Expect(vmg.Status.Members[0].Placement).To(BeNil())
			})

			// An Immediate PVC that is not Bound yet is being provisioned on a
			// datastore of CSI's choosing, so group placement waits for it, the
			// same as for a VM placed on its own, whatever its storage class.
			DescribeTable("waits for a pending Immediate PVC to bind",
				func(storageClassName func() string) {
					addHostLocalVolume(&corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      pvcName,
							Namespace: nsInfo.Namespace,
						},
						Spec: corev1.PersistentVolumeClaimSpec{
							StorageClassName: ptr.To(storageClassName()),
						},
						Status: corev1.PersistentVolumeClaimStatus{
							Phase: corev1.ClaimPending,
						},
					})

					err := placeGroup()
					Expect(err).To(MatchError(vsphere.ErrVMGroupPlacementConfigSpec))
					Expect(err).To(MatchError(ContainSubstring(
						"PVC " + pvcName + " is not bound")))

					Expect(vmg.Status.Members).To(HaveLen(1))
					Expect(vmg.Status.Members[0].Placement).To(BeNil())
				},
				Entry("when the PVC is host-local",
					func() string { return hostLocalImmediateStorageClassName }),
				Entry("when the PVC is on shared storage",
					func() string { return sharedImmediateStorageClassName }),
			)

			// Every PVC in the VM's spec is included in placement, and a Bound
			// PVC's disk is named by its datastore path, whatever its storage
			// class and whether or not host-local storage is supported. This is
			// the same for a VM placed on its own. vcsim cannot return a CNS
			// volume's path, so this asserts the path is resolved by having the
			// PVC name a PV that does not exist.
			DescribeTable("resolves the disk path of a Bound PVC",
				func(hostLocalStorage bool) {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.HostLocalStorage = hostLocalStorage
					})

					addHostLocalVolume(&corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      pvcName,
							Namespace: nsInfo.Namespace,
						},
						Spec: corev1.PersistentVolumeClaimSpec{
							StorageClassName: ptr.To(ctx.StorageClassName),
							VolumeName:       "missing-pv",
						},
						Status: corev1.PersistentVolumeClaimStatus{
							Phase: corev1.ClaimBound,
						},
					})

					err := placeGroup()
					Expect(err).To(MatchError(vsphere.ErrVMGroupPlacementConfigSpec))
					Expect(err).To(MatchError(ContainSubstring(
						"failed to get PV missing-pv for PVC " + pvcName)))
				},
				Entry("when host-local storage is supported", true),
				Entry("when host-local storage is not supported", false),
			)
		})

		Context("VM creation from the group's placement", func() {
			setMemberPlacement := func(node string) {
				GinkgoHelper()

				zoneName := ctx.GetFirstZoneName()
				nsRP := ctx.GetResourcePoolForNamespace(nsInfo.Namespace, zoneName, "")
				Expect(nsRP).ToNot(BeNil())

				vmg.Status.Members = []vmopv1.VirtualMachineGroupMemberStatus{
					{
						Name: vm.Name,
						Kind: "VirtualMachine",
						UID:  vm.UID,
						Conditions: []metav1.Condition{
							{
								Type:               vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
								Status:             metav1.ConditionTrue,
								Reason:             string(metav1.ConditionTrue),
								LastTransitionTime: metav1.Now(),
							},
						},
						Placement: &vmopv1.VirtualMachinePlacementStatus{
							Zone:       zoneName,
							Node:       node,
							Pool:       nsRP.Reference().Value,
							Datastores: ctx.GroupPlacementDatastores(),
						},
					},
				}
				Expect(ctx.Client.Status().Update(ctx, vmg)).To(Succeed())
			}

			It("creates the VM on the host its group recommended", func() {
				addBoundHostLocalVolume()
				setMemberPlacement(hostMoID)

				vcVM, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
				Expect(err).ToNot(HaveOccurred())

				vmHost, err := vcVM.HostSystem(ctx)
				Expect(err).ToNot(HaveOccurred())
				Expect(vmHost.Reference().Value).To(Equal(hostMoID))
			})

			It("fails when the group's placement has no host", func() {
				addBoundHostLocalVolume()
				setMemberPlacement("")

				err := createOrUpdateVM(ctx, vmProvider, vm)
				Expect(err).To(MatchError(ContainSubstring(
					"placement result missing host required for host-local storage")))
			})

			It("waits for a host-local PVC that has a selected node but is not Bound", func() {
				addPendingHostLocalVolumeWithSelectedNode()
				setMemberPlacement(hostMoID)

				err := createOrUpdateVM(ctx, vmProvider, vm)
				Expect(err).To(MatchError(ContainSubstring(
					"has a selected node but is not bound yet")))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
			})
		})
	})
}
