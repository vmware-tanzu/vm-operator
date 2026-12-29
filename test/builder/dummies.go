// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package builder

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"time"

	"github.com/google/uuid"
	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"
	imgregv1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha2"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	DummyVMIName                   = "vmi-0123456789"
	DummyCVMIName                  = "vmi-9876543210"
	DummyImageName                 = "dummy-image-name"
	DummyClassName                 = "dummyClassName"
	DummyVolumeName                = "dummy-volume-name"
	DummyPVCName                   = "dummyPVCName"
	DummyDistroVersion             = "dummyDistroVersion"
	DummyOSType                    = "centosGuest"
	DummyStorageClassName          = "dummy-storage-class"
	DummyVolumeAttributesClassName = "dummy-vac"
	DummyResourceQuotaName         = "dummy-resource-quota"
	DummyZoneName                  = "dummy-zone"
	DummyNamespaceName             = "dummy-ns"
	DummyVMGroupName               = "dummy-vm-group"
	DummyVMGroupPublishRequestName = "dummy-vm-group-publish-request"
	DummyContentLibraryName        = "dummy-cl"
	DummyVirtualMachineName        = "dummy-vm"
	DummyClusterModule             = "dummy-cluster-module"
)

const (
	vmiKind  = "VirtualMachineImage"
	cvmiKind = "Cluster" + vmiKind
)

func DummyStorageClass() *storagev1.StorageClass {
	return DummyStorageClassWithID("id42")
}

func DummyStorageClassWithID(policyID string) *storagev1.StorageClass {
	return &storagev1.StorageClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: DummyStorageClassName,
		},
		Provisioner: "foo",
		Parameters: map[string]string{
			"storagePolicyID": policyID,
		},
	}
}

func DummyStorageClassWithoutPolicyID() *storagev1.StorageClass {
	return &storagev1.StorageClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: DummyStorageClassName,
		},
		Provisioner: "foo",
	}
}

func DummyVolumeAttributesClass() *storagev1.VolumeAttributesClass {
	return DummyVolumeAttributesClassWithID("id42-vac")
}

func DummyVolumeAttributesClassWithID(policyID string) *storagev1.VolumeAttributesClass {
	return &storagev1.VolumeAttributesClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: DummyVolumeAttributesClassName,
		},
		Parameters: map[string]string{
			"storagePolicyID": policyID,
		},
	}
}

func DummyResourceQuota(namespace string, rlNames ...string) *corev1.ResourceQuota {
	obj := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{
			Name:      DummyResourceQuotaName,
			Namespace: namespace,
		},
		Spec: corev1.ResourceQuotaSpec{
			Hard: corev1.ResourceList{},
		},
	}
	for i := range rlNames {
		obj.Spec.Hard[corev1.ResourceName(rlNames[i])] = resource.MustParse("1")
	}
	return obj
}

func DummyAvailabilityZone() *topologyv1.AvailabilityZone {
	return DummyNamedAvailabilityZone(DummyZoneName)
}

func DummyNamedAvailabilityZone(name string) *topologyv1.AvailabilityZone {
	return &topologyv1.AvailabilityZone{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
		},
		Spec: topologyv1.AvailabilityZoneSpec{
			ClusterComputeResourceMoIDs: []string{"cluster"},
			Namespaces:                  map[string]topologyv1.NamespaceInfo{},
		},
	}
}

// DummyZone uses the same name with AZ.
func DummyZone(namespace string) *topologyv1.Zone {
	return &topologyv1.Zone{
		ObjectMeta: metav1.ObjectMeta{
			Name:      DummyZoneName,
			Namespace: namespace,
		},
		Spec: topologyv1.ZoneSpec{},
	}
}

func DummyPersistentVolumeClaim() *corev1.PersistentVolumeClaim {
	var storageClass = "dummy-storage-class"
	return &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "validate-webhook-pvc",
			Labels: make(map[string]string),
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: resource.MustParse("5Gi"),
				},
			},
			StorageClassName: &storageClass,
		},
	}
}

func DummyDefaultContentLibrary(name, namespace, uuid string) *imgregv1a1.ContentLibrary {
	dummyCL := DummyContentLibrary(name, namespace, uuid)
	dummyCL.Labels = map[string]string{"imageregistry.vmware.com/default": ""}
	return dummyCL
}

func DummyContentLibrary(name, namespace, uuid string) *imgregv1a1.ContentLibrary {
	return &imgregv1a1.ContentLibrary{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: imgregv1a1.ContentLibrarySpec{
			BaseContentLibrarySpec: imgregv1a1.BaseContentLibrarySpec{
				UUID: types.UID(uuid),
			},
			Writable: true,
		},
		Status: imgregv1a1.ContentLibraryStatus{
			Conditions: []imgregv1a1.Condition{
				{
					Type:               imgregv1a1.ReadyCondition,
					Status:             corev1.ConditionTrue,
					LastTransitionTime: metav1.Now(),
				},
			},
		},
	}
}

func DummyContentLibraryV1A2(name, namespace, id string) *imgregv1.ContentLibrary {
	return &imgregv1.ContentLibrary{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: imgregv1.ContentLibrarySpec{
			BaseContentLibrarySpec: imgregv1.BaseContentLibrarySpec{
				ID:   id,
				Type: imgregv1.LibraryTypeInventory,
			},
			AllowPublish: true,
		},
		Status: imgregv1.ContentLibraryStatus{
			Conditions: []metav1.Condition{
				{
					Type:               imgregv1.ReadyCondition,
					Status:             metav1.ConditionTrue,
					Reason:             string(metav1.ConditionTrue),
					LastTransitionTime: metav1.Now(),
				},
			},
		},
	}
}

func DummyClusterContentLibrary(name, uuid string) *imgregv1a1.ClusterContentLibrary {
	return &imgregv1a1.ClusterContentLibrary{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
		},
		Spec: imgregv1a1.ClusterContentLibrarySpec{
			BaseContentLibrarySpec: imgregv1a1.BaseContentLibrarySpec{
				UUID: types.UID(uuid),
			},
		},
	}
}

func DummyStoragePolicyQuota(name, namespace, policyID string) *spqv1.StoragePolicyQuota {
	return &spqv1.StoragePolicyQuota{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: spqv1.StoragePolicyQuotaSpec{
			StoragePolicyId: policyID,
		},
	}
}

func DummyWebConsoleRequest(namespace, wcrName, vmName, pubKey string) *vmopv1a1.WebConsoleRequest {
	return &vmopv1a1.WebConsoleRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      wcrName,
			Namespace: namespace,
		},
		Spec: vmopv1a1.WebConsoleRequestSpec{
			VirtualMachineName: vmName,
			PublicKey:          pubKey,
		},
	}
}

func WebConsoleRequestKeyPair() (privateKey *rsa.PrivateKey, publicKeyPem string) {
	privateKey, _ = rsa.GenerateKey(rand.Reader, 2048)
	publicKey := privateKey.PublicKey
	publicKeyPem = string(pem.EncodeToMemory(
		&pem.Block{
			Type:  "PUBLIC KEY",
			Bytes: x509.MarshalPKCS1PublicKey(&publicKey),
		},
	))
	return privateKey, publicKeyPem
}

// DummyVirtualMachineClass returns a class that a VM may use. It carries the
// zone backfill stamp that the class mutation webhook sets, which tests that
// create classes without that webhook would otherwise lack.
func DummyVirtualMachineClass(name string) *vmopv1.VirtualMachineClass {
	return &vmopv1.VirtualMachineClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Annotations: map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: pkgconst.ClassZoneBackfillVersion,
			},
		},
		Spec: vmopv1.VirtualMachineClassSpec{
			CPU:    &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2"))},
			Memory: &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("4Gi"))},
			Resources: vmopv1.VirtualMachineClassResources{
				Requests: vmopv1.VirtualMachineClassResourcePolicy{
					CPUFrequency: &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("1GHz"))},
					Memory:       &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Gi"))},
				},
				Limits: vmopv1.VirtualMachineClassResourcePolicy{
					CPUFrequency: &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2GHz"))},
					Memory:       &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("4Gi"))},
				},
			},
		},
	}
}

func DummyVirtualMachineClassGenName() *vmopv1.VirtualMachineClass {
	class := DummyVirtualMachineClass("")
	class.GenerateName = "test-"
	return class
}

func DummyInstanceStorage() vmopv1.InstanceStorage {
	return vmopv1.InstanceStorage{
		StorageClass: DummyStorageClassName,
		Volumes: []vmopv1.InstanceStorageVolume{
			{
				Size: resource.MustParse("256Gi"),
			},
			{
				Size: resource.MustParse("512Gi"),
			},
		},
	}
}

// DummyInstanceStoragePolicy returns an instance storage policy whose default
// is DummyInstanceStorage.
func DummyInstanceStoragePolicy() *vmopv1.InstanceStoragePolicy {
	is := DummyInstanceStorage()
	return &vmopv1.InstanceStoragePolicy{Default: &is}
}

func DummyInstanceStorageVirtualMachineVolumes() []vmopv1.VirtualMachineVolume {
	return []vmopv1.VirtualMachineVolume{
		{
			Name: "instance-pvc-1",
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "instance-pvc-1",
					},
					InstanceVolumeClaim: &vmopv1.InstanceVolumeClaimVolumeSource{
						StorageClass: DummyStorageClassName,
						Size:         resource.MustParse("256Gi"),
					},
				},
			},
		},
		{
			Name: "instance-pvc-2",
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "instance-pvc-2",
					},
					InstanceVolumeClaim: &vmopv1.InstanceVolumeClaimVolumeSource{
						StorageClass: DummyStorageClassName,
						Size:         resource.MustParse("512Gi"),
					},
				},
			},
		},
	}
}

func DummyPVCVirtualMachineVolume(
	name string,
	claimName string,
	controllerType vmopv1.VirtualControllerType,
	controllerBusNumber *int32,
	unitNumber *int32) vmopv1.VirtualMachineVolume {
	return vmopv1.VirtualMachineVolume{
		Name: name,
		VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
			PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
				PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: claimName,
				},
			},
		},
		ControllerType:      controllerType,
		ControllerBusNumber: controllerBusNumber,
		UnitNumber:          unitNumber,
	}
}

func DummyBasicVirtualMachine(name, namespace string) *vmopv1.VirtualMachine {
	return &vmopv1.VirtualMachine{
		TypeMeta: metav1.TypeMeta{
			Kind:       "VirtualMachine",
			APIVersion: vmopv1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   namespace,
			Labels:      map[string]string{},
			Annotations: map[string]string{},
		},
		Spec: vmopv1.VirtualMachineSpec{
			InstanceUUID: uuid.NewString(),
			Image: &vmopv1.VirtualMachineImageRef{
				Kind: vmiKind,
				Name: DummyVMIName,
			},
			ImageName:    DummyImageName,
			ClassName:    DummyClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOn,
			PowerOffMode: vmopv1.VirtualMachinePowerOpModeHard,
			SuspendMode:  vmopv1.VirtualMachinePowerOpModeHard,
		},
	}
}

func DummyVirtualMachine() *vmopv1.VirtualMachine {
	return &vmopv1.VirtualMachine{
		TypeMeta: metav1.TypeMeta{
			Kind: "VirtualMachine",
		},
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "test-",
			Labels:       map[string]string{},
			Annotations:  map[string]string{},
		},
		Spec: vmopv1.VirtualMachineSpec{
			Image: &vmopv1.VirtualMachineImageRef{
				Kind: vmiKind,
				Name: DummyVMIName,
			},
			ImageName:          DummyImageName,
			ClassName:          DummyClassName,
			PowerState:         vmopv1.VirtualMachinePowerStateOn,
			PowerOffMode:       vmopv1.VirtualMachinePowerOpModeHard,
			SuspendMode:        vmopv1.VirtualMachinePowerOpModeHard,
			MinHardwareVersion: 13,
			Volumes: []vmopv1.VirtualMachineVolume{
				{
					Name: DummyVolumeName,
					VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
						PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
							PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
								ClaimName: DummyPVCName,
							},
						},
					},
				},
			},
			Network: &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: "eth0",
					},
				},
			},
			Hardware: &vmopv1.VirtualMachineHardwareSpec{
				Cdrom: []vmopv1.VirtualMachineCdromSpec{
					{
						Name:                "cdrom1",
						ControllerType:      vmopv1.VirtualControllerTypeIDE,
						ControllerBusNumber: ptr.To(int32(0)),
						UnitNumber:          ptr.To(int32(0)),
						Image: vmopv1.VirtualMachineImageRef{
							Kind: vmiKind,
							Name: DummyVMIName,
						},
						Connected:         ptr.To(true),
						AllowGuestControl: ptr.To(true),
					},
					{
						Name:                "cdrom2",
						ControllerType:      vmopv1.VirtualControllerTypeIDE,
						ControllerBusNumber: ptr.To(int32(0)),
						UnitNumber:          ptr.To(int32(1)),
						Image: vmopv1.VirtualMachineImageRef{
							Kind: cvmiKind,
							Name: DummyCVMIName,
						},
						Connected:         ptr.To(true),
						AllowGuestControl: ptr.To(true),
					},
				},
				IDEControllers: []vmopv1.IDEControllerSpec{
					{
						BusNumber: 0,
					},
					{
						BusNumber: 1,
					},
				},
			},
			GuestID: string(vimtypes.VirtualMachineGuestOsIdentifierCentosGuest),
		},
	}
}

func DummyVirtualMachineReplicaSet() *vmopv1.VirtualMachineReplicaSet {
	return &vmopv1.VirtualMachineReplicaSet{
		TypeMeta: metav1.TypeMeta{
			Kind: "VirtualMachineReplicaSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "test-",
			Labels:       map[string]string{},
			Annotations:  map[string]string{},
		},
		Spec: vmopv1.VirtualMachineReplicaSetSpec{
			Replicas: ptr.To(int32(1)),
			Selector: &metav1.LabelSelector{
				MatchLabels: make(map[string]string),
			},
			Template: vmopv1.VirtualMachineTemplateSpec{
				ObjectMeta: vmopv1common.ObjectMeta{
					Labels:      make(map[string]string),
					Annotations: make(map[string]string),
				},
				Spec: vmopv1.VirtualMachineSpec{
					Image: &vmopv1.VirtualMachineImageRef{
						Kind: vmiKind,
						Name: DummyVMIName,
					},
					ImageName:  DummyImageName,
					ClassName:  DummyClassName,
					PowerState: vmopv1.VirtualMachinePowerStateOn,
					Network: &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
							},
						},
					},
				},
			},
		},
	}
}

func AddDummyInstanceStorageVolume(vm *vmopv1.VirtualMachine) {
	vm.Spec.Volumes = append(vm.Spec.Volumes, DummyInstanceStorageVirtualMachineVolumes()...)
}

func DummyVirtualMachineService() *vmopv1.VirtualMachineService {
	return &vmopv1.VirtualMachineService{
		ObjectMeta: metav1.ObjectMeta{
			// Using image.GenerateName causes problems with unit tests
			Name: fmt.Sprintf("test-%s", uuid.New()),
		},
		Spec: vmopv1.VirtualMachineServiceSpec{
			Type: vmopv1.VirtualMachineServiceTypeLoadBalancer,
			Ports: []vmopv1.VirtualMachineServicePort{
				{
					Name:       "dummy-port",
					Protocol:   "TCP",
					Port:       42,
					TargetPort: 4242,
				},
			},
			Selector: map[string]string{
				"foo": "bar",
			},
		},
	}
}

func DummyVirtualMachineSetResourcePolicy() *vmopv1.VirtualMachineSetResourcePolicy {
	return &vmopv1.VirtualMachineSetResourcePolicy{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "test-",
		},
		Spec: vmopv1.VirtualMachineSetResourcePolicySpec{
			ResourcePool: vmopv1.ResourcePoolSpec{
				Name: "dummy-resource-pool",
				Reservations: vmopv1.VirtualMachineResourceSpec{
					CPU:    resource.MustParse("1Gi"),
					Memory: resource.MustParse("2Gi"),
				},
				Limits: vmopv1.VirtualMachineResourceSpec{
					CPU:    resource.MustParse("2Gi"),
					Memory: resource.MustParse("4Gi"),
				},
			},
			Folder:              "dummy-folder",
			ClusterModuleGroups: []string{DummyClusterModule},
		},
	}
}

func DummyVirtualMachineSetResourcePolicy2(name, namespace string) *vmopv1.VirtualMachineSetResourcePolicy {
	return &vmopv1.VirtualMachineSetResourcePolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: vmopv1.VirtualMachineSetResourcePolicySpec{
			ResourcePool: vmopv1.ResourcePoolSpec{
				Name: name,
			},
			Folder: name,
		},
	}
}

func DummyVirtualMachinePublishRequest(name, namespace, sourceName, itemName, clName string) *vmopv1.VirtualMachinePublishRequest {
	return &vmopv1.VirtualMachinePublishRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  namespace,
			Finalizers: []string{"vmoperator.vmware.com/virtualmachinepublishrequest"},
		},
		Spec: vmopv1.VirtualMachinePublishRequestSpec{
			BackoffLimit: 3,
			Source: vmopv1.VirtualMachinePublishRequestSource{
				Name:       sourceName,
				APIVersion: "vmoperator.vmware.com/v1alpha2",
				Kind:       "VirtualMachine",
			},
			Target: vmopv1.VirtualMachinePublishRequestTarget{
				Item: vmopv1.VirtualMachinePublishRequestTargetItem{
					Name: itemName,
				},
				Location: vmopv1.VirtualMachinePublishRequestTargetLocation{
					Name:       clName,
					APIVersion: "imageregistry.vmware.com/v1alpha1",
					Kind:       "ContentLibrary",
				},
			},
		},
	}
}

func DummyVirtualMachineGroupPublishRequest(name, namespace string, vms []string) *vmopv1.VirtualMachineGroupPublishRequest {
	return &vmopv1.VirtualMachineGroupPublishRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: vmopv1.VirtualMachineGroupPublishRequestSpec{
			Source:          DummyVMGroupName,
			Target:          DummyContentLibraryName,
			VirtualMachines: vms,
		},
	}
}

func DummyVirtualMachineImage(imageName string) *vmopv1.VirtualMachineImage {
	return &vmopv1.VirtualMachineImage{
		ObjectMeta: metav1.ObjectMeta{
			Name: imageName,
		},
		Status: vmopv1.VirtualMachineImageStatus{
			Name: imageName,
			ProductInfo: vmopv1.VirtualMachineImageProductInfo{
				FullVersion: DummyDistroVersion,
			},
			OSInfo: vmopv1.VirtualMachineImageOSInfo{
				Type: DummyOSType,
			},
		},
	}
}

func DummyClusterVirtualMachineImage(imageName string) *vmopv1.ClusterVirtualMachineImage {
	return &vmopv1.ClusterVirtualMachineImage{
		ObjectMeta: metav1.ObjectMeta{
			Name: imageName,
		},
		Status: vmopv1.VirtualMachineImageStatus{
			Name: imageName,
			ProductInfo: vmopv1.VirtualMachineImageProductInfo{
				FullVersion: DummyDistroVersion,
			},
			OSInfo: vmopv1.VirtualMachineImageOSInfo{
				Type: DummyOSType,
			},
		},
	}
}

func DummyVirtualMachineWebConsoleRequest(namespace, wcrName, vmName, pubKey string) *vmopv1.VirtualMachineWebConsoleRequest {
	return &vmopv1.VirtualMachineWebConsoleRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      wcrName,
			Namespace: namespace,
		},
		Spec: vmopv1.VirtualMachineWebConsoleRequestSpec{
			Name:      vmName,
			PublicKey: pubKey,
		},
	}
}

func DummyVirtualMachineSnapshot(namespace, name, vmName string) *vmopv1.VirtualMachineSnapshot {
	return &vmopv1.VirtualMachineSnapshot{
		TypeMeta: metav1.TypeMeta{
			Kind:       "VirtualMachineSnapshot",
			APIVersion: vmopv1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Finalizers: []string{
				"vmoperator.vmware.com/virtualmachinesnapshot",
			},
			Annotations: map[string]string{},
			Labels: map[string]string{
				vmopv1.VMNameForSnapshotLabel: vmName,
			},
		},
		Spec: vmopv1.VirtualMachineSnapshotSpec{
			VMName: vmName,
			Quiesce: &vmopv1.QuiesceSpec{
				Timeout: &metav1.Duration{
					Duration: 10 * time.Minute,
				},
			},
		},
	}
}

func DummyVirtualMachineSnapshotWithMemory(namespace, name, vmName string) *vmopv1.VirtualMachineSnapshot {
	return &vmopv1.VirtualMachineSnapshot{
		TypeMeta: metav1.TypeMeta{
			Kind:       "VirtualMachineSnapshot",
			APIVersion: "vmoperator.vmware.com/v1alpha5",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Finalizers: []string{
				"vmoperator.vmware.com/virtualmachinesnapshot",
			},
			Annotations: map[string]string{},
		},
		Spec: vmopv1.VirtualMachineSnapshotSpec{
			VMName: vmName,
			Memory: true,
			Quiesce: &vmopv1.QuiesceSpec{
				Timeout: &metav1.Duration{
					Duration: 10 * time.Minute,
				},
			},
		},
	}
}

func DummyImageAndItemObjectsForCdromBacking(
	name, ns, kind, storageURI, libItemUUID string,
	imgReady, imgCached bool, imgSize resource.Quantity, imgHasProviderRef, itemObjExists bool,
	itemType imgregv1a1.ContentLibraryItemType) []ctrlclient.Object {
	var imageObj, itemObj ctrlclient.Object

	// Populate minimal fields in image and content library item objects to
	// be able to sync and retrieve CD-ROM backing file name.
	imgSpec := vmopv1.VirtualMachineImageSpec{}
	if imgHasProviderRef {
		imgSpec.ProviderRef = &vmopv1common.LocalObjectRef{
			Name: name,
		}
	}

	imgStatus := vmopv1.VirtualMachineImageStatus{
		Type:           string(itemType),
		ProviderItemID: libItemUUID,
	}
	if imgReady {
		imgStatus.Conditions = []metav1.Condition{
			{
				Type:   vmopv1.ReadyConditionType,
				Status: metav1.ConditionTrue,
			},
		}
	}

	itemSpec := imgregv1a1.ContentLibraryItemSpec{
		UUID: types.UID(libItemUUID),
	}

	itemStatus := imgregv1a1.ContentLibraryItemStatus{
		Type:        itemType,
		Cached:      imgCached,
		SizeInBytes: imgSize,
		FileInfo: []imgregv1a1.FileInfo{
			{
				StorageURI:  storageURI,
				Cached:      imgCached,
				SizeInBytes: imgSize,
			},
		},
	}

	if kind == vmiKind {
		if imgSpec.ProviderRef != nil {
			imgSpec.ProviderRef.Kind = "ContentLibraryItem"
		}

		imageObj = &vmopv1.VirtualMachineImage{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: ns,
			},
			Spec:   imgSpec,
			Status: imgStatus,
		}

		itemObj = &imgregv1a1.ContentLibraryItem{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: ns,
			},
			Spec:   itemSpec,
			Status: itemStatus,
		}
	} else {

		if imgSpec.ProviderRef != nil {
			imgSpec.ProviderRef.Kind = "ClusterContentLibraryItem"
		}

		imageObj = &vmopv1.ClusterVirtualMachineImage{
			ObjectMeta: metav1.ObjectMeta{
				Name: name,
			},
			Spec:   imgSpec,
			Status: imgStatus,
		}

		itemObj = &imgregv1a1.ClusterContentLibraryItem{
			ObjectMeta: metav1.ObjectMeta{
				Name: name,
			},
			Spec:   itemSpec,
			Status: itemStatus,
		}
	}

	if itemObjExists {
		return []ctrlclient.Object{imageObj, itemObj}
	}

	return []ctrlclient.Object{imageObj}
}

func DummyCdromDevice(key, controllerKey, unitNumber int32, fileName string) *vimtypes.VirtualCdrom {
	return &vimtypes.VirtualCdrom{
		VirtualDevice: vimtypes.VirtualDevice{
			Key:           key,
			ControllerKey: controllerKey,
			UnitNumber:    &unitNumber,
			Backing: &vimtypes.VirtualCdromIsoBackingInfo{
				VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
					FileName: fileName,
				},
			},
		},
	}
}

func DummyIDEController(key, busNumber int32, devices []int32) *vimtypes.VirtualIDEController {
	return &vimtypes.VirtualIDEController{
		VirtualController: vimtypes.VirtualController{
			VirtualDevice: vimtypes.VirtualDevice{
				Key: key,
			},
			BusNumber: busNumber,
			Device:    devices,
		},
	}
}

func DummySATAController(key, busNumber int32, devices []int32) *vimtypes.VirtualAHCIController {
	return &vimtypes.VirtualAHCIController{
		VirtualSATAController: vimtypes.VirtualSATAController{
			VirtualController: vimtypes.VirtualController{
				VirtualDevice: vimtypes.VirtualDevice{
					Key: key,
				},
				BusNumber: busNumber,
				Device:    devices,
			},
		},
	}
}

func DummySCSIController(key, busNumber int32) *vimtypes.VirtualSCSIController {
	return &vimtypes.VirtualSCSIController{
		VirtualController: vimtypes.VirtualController{
			VirtualDevice: vimtypes.VirtualDevice{
				Key: key,
			},
			BusNumber: busNumber,
		},
	}
}

func DummyNVMEController(key, busNumber int32) *vimtypes.VirtualNVMEController {
	return &vimtypes.VirtualNVMEController{
		VirtualController: vimtypes.VirtualController{
			VirtualDevice: vimtypes.VirtualDevice{
				Key: key,
			},
			BusNumber: busNumber,
		},
	}
}

func DummyVirtualMachineConfigInfo(devices ...vimtypes.BaseVirtualDevice) *vimtypes.VirtualMachineConfigInfo {
	return &vimtypes.VirtualMachineConfigInfo{
		Hardware: vimtypes.VirtualHardware{
			Device: devices,
		},
	}
}

func DummyVirtualDisk(key, controllerKey int32, unitNumber *int32, uuid, fileName string) *vimtypes.VirtualDisk {
	if fileName == "" {
		fileName = "/vmfs/volumes/datastore1/vm/disk.vmdk"
	}
	return &vimtypes.VirtualDisk{
		VirtualDevice: vimtypes.VirtualDevice{
			Key:           key,
			ControllerKey: controllerKey,
			UnitNumber:    unitNumber,
			Backing: &vimtypes.VirtualDiskSeSparseBackingInfo{
				VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
					FileName: fileName,
				},
				Uuid: uuid,
			},
		},
	}
}

func DummyCdromSpec(
	name string,
	imageName string,
	imageKind string,
	controllerType vmopv1.VirtualControllerType,
	controllerBusNumber *int32,
	unitNumber *int32,
	allowGuestControl *bool,
	connected *bool) vmopv1.VirtualMachineCdromSpec {

	return vmopv1.VirtualMachineCdromSpec{
		Name: name,
		Image: vmopv1.VirtualMachineImageRef{
			Name: imageName,
			Kind: imageKind,
		},
		ControllerType:      controllerType,
		ControllerBusNumber: controllerBusNumber,
		UnitNumber:          unitNumber,
		AllowGuestControl:   allowGuestControl,
		Connected:           connected,
	}
}

func DummyParaVirtualSCSIController(key, busNumber int32) *vimtypes.ParaVirtualSCSIController {
	return &vimtypes.ParaVirtualSCSIController{
		VirtualSCSIController: vimtypes.VirtualSCSIController{
			VirtualController: vimtypes.VirtualController{
				VirtualDevice: vimtypes.VirtualDevice{
					Key: key,
				},
				BusNumber: busNumber,
			},
			SharedBus: vimtypes.VirtualSCSISharingNoSharing,
		},
	}
}

func DummyVirtualDiskWithCapacity(key, controllerKey, unitNumber int32, fileName, diskUUID string, capacityInBytes int64) *vimtypes.VirtualDisk {
	disk := &vimtypes.VirtualDisk{
		VirtualDevice: vimtypes.VirtualDevice{
			Key:           key,
			ControllerKey: controllerKey,
			UnitNumber:    &unitNumber,
			Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
				VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
					FileName: fileName,
				},
			},
		},
		CapacityInBytes: capacityInBytes,
	}
	if diskUUID != "" {
		disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo).Uuid = diskUUID
	}
	return disk
}

func DummyPVCVolume(name, claimName string) vmopv1.VirtualMachineVolume {
	return vmopv1.VirtualMachineVolume{
		Name: name,
		VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
			PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
				PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: claimName,
				},
			},
		},
	}
}

func DummyCnsNodeVMAttachment(name, namespace, nodeUUID, volumeName, diskUUID string, attached bool) *cnsv1alpha1.CnsNodeVmAttachment {
	return &cnsv1alpha1.CnsNodeVmAttachment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: cnsv1alpha1.CnsNodeVmAttachmentSpec{
			NodeUUID:   nodeUUID,
			VolumeName: volumeName,
		},
		Status: cnsv1alpha1.CnsNodeVmAttachmentStatus{
			Attached: attached,
			AttachmentMetadata: map[string]string{
				cnsv1alpha1.AttributeFirstClassDiskUUID: diskUUID,
			},
		},
	}
}

// DummyVirtualMachineConfigOptions returns a dummy VirtualMachineConfigOptions
// with the given name and hardwareVersion.
func DummyVirtualMachineConfigOptions(name, hardwareVersion string) *vimv1.VirtualMachineConfigOptions {
	return &vimv1.VirtualMachineConfigOptions{
		TypeMeta: metav1.TypeMeta{
			Kind:       "VirtualMachineConfigOptions",
			APIVersion: vimv1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
		},
		Spec: vimv1.VirtualMachineConfigOptionsSpec{
			HardwareVersion: hardwareVersion,
		},
	}
}

// DummyVirtualMachineGuestOptions returns a dummy VirtualMachineGuestOptions
// with the given name and spec.id.
func DummyVirtualMachineGuestOptions(name, id string) *vimv1.VirtualMachineGuestOptions {
	return &vimv1.VirtualMachineGuestOptions{
		TypeMeta: metav1.TypeMeta{
			Kind:       "VirtualMachineGuestOptions",
			APIVersion: vimv1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
		},
		Spec: vimv1.VirtualMachineGuestOptionsSpec{
			ID: vimv1.VirtualMachineGuestOSIdentifier(id),
		},
	}
}

// DummyClassicVirtualMachineVolume returns a dummy VirtualMachineVolume for a classic disk.
// Classic disks have controller placement information but no PersistentVolumeClaim source.
func DummyClassicVirtualMachineVolume(
	name string,
	controllerType vmopv1.VirtualControllerType,
	controllerBusNumber *int32,
	unitNumber *int32) vmopv1.VirtualMachineVolume {
	return vmopv1.VirtualMachineVolume{
		Name: name,
		VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
			// Classic disks do not have a PersistentVolumeClaim source
			PersistentVolumeClaim: nil,
		},
		ControllerType:      controllerType,
		ControllerBusNumber: controllerBusNumber,
		UnitNumber:          unitNumber,
		DiskMode:            vmopv1.VolumeDiskModePersistent,
		SharingMode:         vmopv1.VolumeSharingModeNone,
	}
}
