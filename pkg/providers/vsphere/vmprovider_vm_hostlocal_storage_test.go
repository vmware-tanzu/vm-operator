// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/cns"
	cnstypes "github.com/vmware/govmomi/cns/types"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/soap"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

// fakeCNSVolumePaths maps the ID of each volume the fake CNS endpoint knows to
// the datastore path of its backing disk.
var fakeCNSVolumePaths sync.Map

// The fake CNS endpoint answers CnsQueryVolume with the backing disk path of
// each known volume, so the provider can resolve a Bound PVC's disk path.
// govmomi's CNS simulator cannot be used for this: CnsVolume's
// backingObjectDetails field is not marked to carry its xsi:type, so the
// client decodes only the base type, which has no disk path.
func init() {
	simulator.RegisterEndpoint(func(s *simulator.Service, r *simulator.Registry) {
		if r.IsVPX() {
			reg := simulator.NewRegistry()
			reg.Namespace = cns.Namespace
			reg.Path = cns.Path
			reg.Put(&fakeCNSVolumeManager{
				ManagedObjectReference: cns.CnsVolumeManagerInstance,
			})
			s.RegisterSDK(reg)
		}
	})
}

type fakeCNSVolumeManager struct {
	vimtypes.ManagedObjectReference
}

type fakeCNSQueryVolumeBody struct {
	Res       *fakeCNSQueryVolumeResponse `xml:"urn:vsan CnsQueryVolumeResponse,omitempty"`
	SOAPFault *soap.Fault                 `xml:"http://schemas.xmlsoap.org/soap/envelope/ Fault,omitempty"`
}

func (b *fakeCNSQueryVolumeBody) Fault() *soap.Fault { return b.SOAPFault }

type fakeCNSQueryVolumeResponse struct {
	Returnval fakeCNSQueryResult `xml:"returnval"`
}

type fakeCNSQueryResult struct {
	Volumes []fakeCNSVolume `xml:"volumes,omitempty"`
}

type fakeCNSVolume struct {
	VolumeID             cnstypes.CnsVolumeId                 `xml:"volumeId"`
	BackingObjectDetails cnstypes.BaseCnsBackingObjectDetails `xml:"backingObjectDetails,omitempty,typeattr"` //nolint:staticcheck // typeattr is an option of govmomi's XML encoder.
}

func (m *fakeCNSVolumeManager) CnsQueryVolume(
	_ context.Context,
	req *cnstypes.CnsQueryVolume) soap.HasFault {

	var volumes []fakeCNSVolume
	for _, id := range req.Filter.GetCnsQueryFilter().VolumeIds {
		if p, ok := fakeCNSVolumePaths.Load(id.Id); ok {
			volumes = append(volumes, fakeCNSVolume{
				VolumeID: id,
				BackingObjectDetails: &cnstypes.CnsBlockBackingDetails{
					BackingDiskId:   id.Id,
					BackingDiskPath: p.(string),
				},
			})
		}
	}

	return &fakeCNSQueryVolumeBody{
		Res: &fakeCNSQueryVolumeResponse{
			Returnval: fakeCNSQueryResult{Volumes: volumes},
		},
	}
}

func vmHostLocalStorageTests() {

	const (
		hostLocalStorageClassName          = "host-local-storage-class"
		hostLocalImmediateStorageClassName = "host-local-immediate-storage-class"
		sharedImmediateStorageClassName    = "shared-immediate-storage-class"
		sharedWFFCStorageClassName         = "shared-wffc-storage-class"
		hostLocalVACName                   = "host-local-vac"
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

		// otherHost is another host in the same cluster as hostMoID.
		otherHost *object.HostSystem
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
		Expect(len(hosts)).To(BeNumerically(">", 1))
		otherHost = hosts[1]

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
				Name: sharedWFFCStorageClassName,
			},
			Provisioner:       "csi.vsphere.vmware.com",
			VolumeBindingMode: ptr.To(storagev1.VolumeBindingWaitForFirstConsumer),
			Parameters: map[string]string{
				"storagePolicyID": sharedPolicyID,
			},
		})).To(Succeed())
		// A VolumeAttributesClass for the host-local policy, which supersedes
		// a PVC's StorageClass policy under StoragePolicyMutability.
		Expect(ctx.Client.Create(ctx, &storagev1.VolumeAttributesClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: hostLocalVACName,
			},
			DriverName: "csi.vsphere.vmware.com",
			Parameters: map[string]string{
				"storagePolicyID": ctx.StorageProfileID,
			},
		})).To(Succeed())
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
		otherHost = nil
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

	// sharedDatastore is the name of a datastore mounted on every host.
	const sharedDatastore = "LocalDS_0"

	// otherHostDatastore creates a datastore mounted only on otherHost and
	// returns its name.
	otherHostDatastore := func() string {
		GinkgoHelper()

		const name = "other-host-local-ds"
		dss, err := otherHost.ConfigManager().DatastoreSystem(ctx)
		Expect(err).ToNot(HaveOccurred())
		_, err = dss.CreateLocalDatastore(ctx, name, GinkgoT().TempDir())
		Expect(err).ToNot(HaveOccurred())
		return name
	}

	// createCNSVolume adds a volume on the named datastore to the fake CNS
	// endpoint and returns its ID.
	createCNSVolume := func(datastoreName string) string {
		id := uuid.NewString()
		fakeCNSVolumePaths.Store(id, fmt.Sprintf("[%s] fcd/%s.vmdk", datastoreName, id))
		DeferCleanup(func() { fakeCNSVolumePaths.Delete(id) })
		return id
	}

	// newBoundPVC returns a Bound PVC of the host-local StorageClass whose PV
	// names the CNS volume with the given ID.
	newBoundPVC := func(volumeID string) *corev1.PersistentVolumeClaim {
		GinkgoHelper()

		pv := &corev1.PersistentVolume{
			ObjectMeta: metav1.ObjectMeta{
				Name: pvcName + "-pv",
			},
			Spec: corev1.PersistentVolumeSpec{
				PersistentVolumeSource: corev1.PersistentVolumeSource{
					CSI: &corev1.CSIPersistentVolumeSource{
						Driver:       "csi.vsphere.vmware.com",
						VolumeHandle: volumeID,
					},
				},
			},
		}
		Expect(ctx.Client.Create(ctx, pv)).To(Succeed())

		return &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pvcName,
				Namespace: nsInfo.Namespace,
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(hostLocalStorageClassName),
				VolumeName:       pv.Name,
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimBound,
			},
		}
	}

	It("creates a VM with a Bound host-local PVC", func() {
		addHostLocalVolume(newBoundPVC(createCNSVolume(sharedDatastore)))

		vcVM, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
		Expect(err).ToNot(HaveOccurred())

		// Nothing about the host is recorded on the VM.
		for k := range vm.Annotations {
			Expect(k).ToNot(ContainSubstring("hostlocal"))
		}

		// Which host DRS returns is its own decision, derived from the datastore
		// path of the volume in the placement ConfigSpec. vcsim does not model
		// datastore-to-host reachability in placement, so it cannot exercise
		// that choice; only that placement produced a host is asserted here.
		var moVM mo.VirtualMachine
		Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"runtime.host"}, &moVM)).To(Succeed())
		Expect(moVM.Runtime.Host).ToNot(BeNil())
		Expect(moVM.Runtime.Host.Value).ToNot(BeEmpty())
	})

	It("fails when a Bound host-local PVC's disk path cannot be resolved", func() {
		// Placing the volume as a new disk would drop its only constraint, and
		// DRS could pick a host that cannot reach it.
		addHostLocalVolume(newBoundPVC("no-such-volume"))

		err := createOrUpdateVM(ctx, vmProvider, vm)
		Expect(err).To(MatchError(ContainSubstring(
			`failed to find the disk path of host-local PVC "` + pvcName + `"`)))
		Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
	})

	It("classifies a PVC by its VolumeAttributesClass's storage policy", func() {
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.StoragePolicyMutability = true
		})

		// The StorageClass's policy is shared, but the VolumeAttributesClass's
		// policy, which supersedes it, is host-local. So the PVC holds up
		// placement as a host-local PVC that has a host but is not Bound.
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
				StorageClassName:          ptr.To(sharedWFFCStorageClassName),
				VolumeAttributesClassName: ptr.To(hostLocalVACName),
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		})

		err := createOrUpdateVM(ctx, vmProvider, vm)
		Expect(err).To(MatchError(ContainSubstring(
			"has a selected node but is not bound yet")))
	})

	It("does not exclude a PVC whose data source is another VM", func() {
		// Only a PVC whose data source is this VM is one of its own disks. A
		// PVC registered from another VM's disk is an ordinary volume here, so
		// it is classified, and holds up placement until it binds.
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
				DataSourceRef: &corev1.TypedObjectReference{
					APIGroup: ptr.To(vmopv1.GroupVersion.Group),
					Kind:     "VirtualMachine",
					Name:     "some-other-vm",
				},
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		})

		err := createOrUpdateVM(ctx, vmProvider, vm)
		Expect(err).To(MatchError(ContainSubstring(
			"has a selected node but is not bound yet")))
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

		// The VM no longer reports its storage as ready.
		Expect(pkgcond.IsFalse(vm, vmopv1.VirtualMachineConditionStorageReady)).To(BeTrue())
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
			addHostLocalVolume(newBoundPVC(createCNSVolume(sharedDatastore)))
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

			// When host-local storage is supported, every PVC in the VM's spec
			// is included in placement, and a Bound PVC's disk is named by its
			// datastore path, whatever its storage class. Without that support,
			// which also means a vCenter older than 9.2, PVCs are left out of
			// placement as before. This is the same for a VM placed on its own.
			// Whether the path is resolved is asserted by having the PVC name a
			// PV that does not exist.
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
					if !hostLocalStorage {
						Expect(err).ToNot(HaveOccurred())
						return
					}
					Expect(err).To(MatchError(vsphere.ErrVMGroupPlacementConfigSpec))
					Expect(err).To(MatchError(ContainSubstring(
						"failed to get PV missing-pv for PVC " + pvcName)))
				},
				Entry("when host-local storage is supported", true),
				Entry("not when host-local storage is not supported", false),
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

			// The member's volumes changed after its group was placed, to a
			// volume that is Bound on a host the group's placement did not
			// choose.
			It("requests a new group placement when its host cannot reach a Bound host-local PVC", func() {
				addHostLocalVolume(newBoundPVC(createCNSVolume(otherHostDatastore())))
				setMemberPlacement(hostMoID)

				err := createOrUpdateVM(ctx, vmProvider, vm)
				Expect(err).To(MatchError(ContainSubstring(
					`cannot reach host-local PVC "` + pvcName + `"`)))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())

				// The group controller places a member again once its
				// PlacementReady condition is no longer true.
				Expect(ctx.Client.Get(
					ctx, ctrlclient.ObjectKeyFromObject(vmg), vmg)).To(Succeed())
				Expect(vmg.Status.Members).To(HaveLen(1))
				c := pkgcond.Get(
					&vmg.Status.Members[0],
					vmopv1.VirtualMachineGroupMemberConditionPlacementReady)
				Expect(c).ToNot(BeNil())
				Expect(c.Status).To(Equal(metav1.ConditionFalse))
				Expect(c.Reason).To(Equal("HostLocalVolumeNotReachable"))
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

			// These apply to any PVC, so they do not depend on the capability.
			for _, hostLocalStorage := range []bool{true, false} {
				Context(fmt.Sprintf("PVC zones when HostLocalStorage is %t", hostLocalStorage), func() {
					const (
						accessibleTopology = "csi.vsphere.volume-accessible-topology"
						requestedTopology  = "csi.vsphere.volume-requested-topology"
					)

					var placedZone, otherZone string

					JustBeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.HostLocalStorage = hostLocalStorage
						})

						placedZone = ctx.GetFirstZoneName()
						otherZone = ""
						for _, zone := range ctx.ZoneNames {
							if zone != placedZone {
								otherZone = zone
								break
							}
						}
						Expect(otherZone).ToNot(BeEmpty())
					})

					newPVC := func(
						name, storageClassName string,
						phase corev1.PersistentVolumeClaimPhase,
						topologyKey, zone string) *corev1.PersistentVolumeClaim {

						pvc := &corev1.PersistentVolumeClaim{
							ObjectMeta: metav1.ObjectMeta{
								Name:      name,
								Namespace: nsInfo.Namespace,
							},
							Spec: corev1.PersistentVolumeClaimSpec{
								StorageClassName: ptr.To(storageClassName),
							},
							Status: corev1.PersistentVolumeClaimStatus{Phase: phase},
						}
						if zone != "" {
							pvc.Annotations = map[string]string{
								topologyKey: fmt.Sprintf(`[{"topology.kubernetes.io/zone":%q}]`, zone),
							}
						}
						return pvc
					}

					placementReady := func() *metav1.Condition {
						GinkgoHelper()
						Expect(ctx.Client.Get(
							ctx, ctrlclient.ObjectKeyFromObject(vmg), vmg)).To(Succeed())
						Expect(vmg.Status.Members).To(HaveLen(1))
						c := pkgcond.Get(
							&vmg.Status.Members[0],
							vmopv1.VirtualMachineGroupMemberConditionPlacementReady)
						Expect(c).ToNot(BeNil())
						return c
					}

					expectCreatedIn := func(zone string) {
						GinkgoHelper()
						_, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
						Expect(err).ToNot(HaveOccurred())
						Expect(vm.Status.Zone).To(Equal(zone))
					}

					It("waits for an Immediate PVC to bind, then creates the VM from the same placement", func() {
						pvc := newPVC(pvcName, sharedImmediateStorageClassName, corev1.ClaimPending, "", "")
						addHostLocalVolume(pvc)
						setMemberPlacement(hostMoID)

						err := createOrUpdateVM(ctx, vmProvider, vm)
						Expect(err).To(MatchError(ContainSubstring(
							"PVC " + pvcName + " is not bound")))
						Expect(vm.Status.UniqueID).To(BeEmpty())
						Expect(placementReady().Status).To(Equal(metav1.ConditionTrue))

						pvc.Annotations = map[string]string{
							accessibleTopology: fmt.Sprintf(`[{"topology.kubernetes.io/zone":%q}]`, placedZone),
						}
						Expect(ctx.Client.Update(ctx, pvc)).To(Succeed())
						pvc.Status.Phase = corev1.ClaimBound
						Expect(ctx.Client.Status().Update(ctx, pvc)).To(Succeed())

						expectCreatedIn(placedZone)
					})

					DescribeTable("requests a new group placement when a PVC does not allow the placed zone",
						func(phase corev1.PersistentVolumeClaimPhase, topologyKey string) {
							addHostLocalVolume(newPVC(
								pvcName, sharedWFFCStorageClassName, phase, topologyKey, otherZone))
							setMemberPlacement(hostMoID)

							err := createOrUpdateVM(ctx, vmProvider, vm)
							Expect(err).To(MatchError(ContainSubstring("requested a new group placement")))
							Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
							Expect(vm.Status.UniqueID).To(BeEmpty())

							c := placementReady()
							Expect(c.Status).To(Equal(metav1.ConditionFalse))
							Expect(c.Reason).To(Equal("VolumeNotAccessibleFromZone"))
							Expect(c.Message).To(And(
								ContainSubstring(placedZone), ContainSubstring(otherZone)))
						},
						Entry("Bound and accessible from another zone",
							corev1.ClaimBound, accessibleTopology),
						Entry("pending WaitForFirstConsumer that requests another zone",
							corev1.ClaimPending, requestedTopology),
					)

					It("creates the VM in the PVC's zone after its group is placed again", func() {
						addHostLocalVolume(newPVC(
							pvcName, sharedWFFCStorageClassName, corev1.ClaimBound, accessibleTopology, otherZone))
						setMemberPlacement(hostMoID)
						Expect(createOrUpdateVM(ctx, vmProvider, vm)).To(MatchError(
							ContainSubstring("requested a new group placement")))
						Expect(placementReady().Status).To(Equal(metav1.ConditionFalse))

						Expect(vmProvider.PlaceVirtualMachineGroup(ctx, vmg,
							[]providers.VMGroupPlacement{{
								VMGroup:   vmg,
								VMMembers: []*vmopv1.VirtualMachine{vm},
							}})).To(Succeed())
						Expect(vmg.Status.Members[0].Placement.Zone).To(Equal(otherZone))
						Expect(ctx.Client.Status().Update(ctx, vmg)).To(Succeed())

						expectCreatedIn(otherZone)
						Expect(placementReady().Status).To(Equal(metav1.ConditionTrue))
					})

					It("creates the VM when a pending WaitForFirstConsumer PVC requests no zone", func() {
						addHostLocalVolume(newPVC(
							pvcName, sharedWFFCStorageClassName, corev1.ClaimPending, "", ""))
						setMemberPlacement(hostMoID)
						expectCreatedIn(placedZone)
					})

					It("keeps the placement when no zone satisfies all of the PVCs", func() {
						for _, zone := range []string{placedZone, otherZone} {
							pvc := newPVC("pvc-"+zone, sharedWFFCStorageClassName, corev1.ClaimBound, accessibleTopology, zone)
							addHostLocalVolume(pvc)
							vm.Spec.Volumes[len(vm.Spec.Volumes)-1].Name = pvc.Name
						}
						setMemberPlacement(hostMoID)

						Expect(createOrUpdateVM(ctx, vmProvider, vm)).To(MatchError(
							ContainSubstring("no allowed zones remaining")))
						Expect(placementReady().Status).To(Equal(metav1.ConditionTrue))
					})

					It("keeps the placement when the VM's zone label is not a zone the PVC allows", func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						metav1.SetMetaDataLabel(&vm.ObjectMeta, corev1.LabelTopologyZone, placedZone)
						addHostLocalVolume(newPVC(
							pvcName, sharedWFFCStorageClassName, corev1.ClaimBound, accessibleTopology, otherZone))
						setMemberPlacement(hostMoID)

						Expect(createOrUpdateVM(ctx, vmProvider, vm)).To(MatchError(
							ContainSubstring("VM zone label")))
						Expect(placementReady().Status).To(Equal(metav1.ConditionTrue))
					})

					It("ignores a PVC whose data source is the VM", func() {
						pvc := newPVC(pvcName, sharedImmediateStorageClassName, corev1.ClaimPending, "", "")
						pvc.Spec.DataSourceRef = &corev1.TypedObjectReference{
							APIGroup: ptr.To(vmopv1.GroupVersion.Group),
							Kind:     "VirtualMachine",
							Name:     vm.Name,
						}
						addHostLocalVolume(pvc)
						setMemberPlacement(hostMoID)
						expectCreatedIn(placedZone)
					})
				})
			}
		})
	})
}
