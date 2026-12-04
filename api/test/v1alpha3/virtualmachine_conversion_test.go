// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha3_test

import (
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1cloudinit "github.com/vmware-tanzu/vm-operator/api/v1alpha6/cloudinit"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	vmopv1sysprep "github.com/vmware-tanzu/vm-operator/api/v1alpha6/sysprep"
)

func TestVirtualMachineConversion(t *testing.T) {

	t.Run("hub-spoke-hub", func(t *testing.T) {
		testCases := []struct {
			name string
			hub  ctrlconversion.Hub
		}{
			{
				name: "spec",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Image: &vmopv1.VirtualMachineImageRef{
							Name: "my-name",
						},
						ImageName: "my-name",
						ClassName: "my-class",
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							VTPMMode: vmopv1.VirtualMachineCryptoVTPMModeClone,
						},
						StorageClass:              "my-storage-class",
						VolumeAttributesClassName: "my-volume-attributes-class",
						Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								CloudConfig: &vmopv1cloudinit.CloudConfig{
									Timezone: "my-tz",
									Users: []vmopv1cloudinit.User{
										{
											Name: "not-root",
										},
									},
								},
								RawCloudConfig: &vmopv1common.SecretKeySelector{
									Name: "cloud-init-secret",
									Key:  "user-data",
								},
								SSHAuthorizedKeys:               []string{"my-ssh-key"},
								UseGlobalNameserversAsDefault:   ptrOf(true),
								UseGlobalSearchDomainsAsDefault: ptrOf(true),
								WaitOnNetwork4:                  ptrOf(true),
								WaitOnNetwork6:                  ptrOf(false),
							},
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{
								HardwareClockIsUTC:           ptrOf(true),
								TimeZone:                     "my-tz",
								ExpirePasswordAfterNextLogin: true,
								Password: &vmopv1common.PasswordSecretKeySelector{
									Name: "my-password-secret",
									Key:  "my-password-key",
								},
								ScriptText: &vmopv1common.ValueOrSecretKeySelector{
									From: &vmopv1common.SecretKeySelector{
										Name: "my-text-secret",
										Key:  "my-text-key",
									},
									Value: ptrOf("my-inline-script"),
								},
								CustomizeAtNextPowerOn: ptrOf(true),
							},
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &vmopv1sysprep.Sysprep{
									GUIRunOnce: &vmopv1sysprep.GUIRunOnce{
										Commands: []string{"echo", "hello"},
									},
									GUIUnattended: &vmopv1sysprep.GUIUnattended{
										AutoLogon: true,
									},
									Identification: &vmopv1sysprep.Identification{
										DomainAdmin: "my-admin",
										DomainOU:    "my-ou",
									},
									UserData: vmopv1sysprep.UserData{
										FullName: "vmware",
									},
									ExpirePasswordAfterNextLogin: true,
									ScriptText: &vmopv1common.ValueOrSecretKeySelector{
										From: &vmopv1common.SecretKeySelector{
											Name: "my-text-secret",
											Key:  "my-text-key",
										},
										Value: ptrOf("my-inline-script"),
									},
								},
								CustomizeAtNextPowerOn: ptrOf(true),
							},
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
								Properties: []vmopv1common.KeyValueOrSecretKeySelectorPair{
									{
										Key: "my-key",
										Value: vmopv1common.ValueOrSecretKeySelector{
											Value: ptrOf("my-value"),
										},
									},
								},
								RawProperties: "my-secret",
							},
							Disabled: true,
						},
						Network: &vmopv1.VirtualMachineNetworkSpec{
							DomainName:    "my-domain.com",
							HostName:      "my-test-vm",
							Disabled:      true,
							Nameservers:   []string{"10.11.12.13", "9.9.9.9"},
							SearchDomains: []string{"foo.local", "bar.local"},
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "vds-interface",
									Network: &vmopv1common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											Kind:       "Network",
											APIVersion: "netoperator.vmware.com/v1alpha1",
										},
										Name: "primary",
									},
									GuestDeviceName: "eth10",
									MACAddr:         "00:11:22:33:44:55",
								},
								{
									Name: "ncp-interface",
									Network: &vmopv1common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											Kind:       "VirtualNetwork",
											APIVersion: "vmware.com/v1alpha1",
										},
										Name: "segment1",
									},
									GuestDeviceName: "eth20",
								},
								{
									Name: "nsx-vpc-subnet-interface",
									Network: &vmopv1common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											Kind:       "Subnet",
											APIVersion: "crd.nsx.vmware.com/v1alpha1",
										},
										Name: "segment-subnet",
									},
									GuestDeviceName: "eth30",
									MACAddr:         "00:11:22:33:44:56",
								},
								{
									Name: "nsx-vpc-subnetset-interface",
									Network: &vmopv1common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											Kind:       "SubnetSet",
											APIVersion: "crd.nsx.vmware.com/v1alpha1",
										},
										Name: "segment-subnetset",
									},
									MACAddr: "00:11:22:33:44:57",
								},
								{
									Name: "my-interface",
									Network: &vmopv1common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											Kind:       "Network",
											APIVersion: "netoperator.vmware.com/v1alpha1",
										},
										Name: "secondary",
									},
									GuestDeviceName: "eth40",
									MACAddr:         "00:11:22:33:44:58",
									Addresses:       []string{"1.1.1.11", "2.2.2.22"},
									DHCP4:           ptrOf(true),
									DHCP6:           ptrOf(true),
									Gateway4:        "1.1.1.1",
									Gateway6:        "2.2.2.2",
									MTU:             ptrOf[int64](9000),
									Nameservers:     []string{"9.9.9.9"},
									Routes: []vmopv1.VirtualMachineNetworkRouteSpec{
										{
											To:     "3.3.3.3",
											Via:    "1.1.1.111",
											Metric: 42,
										},
									},
									SearchDomains: []string{"vmware.com"},
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100",
									ID:   100,
									Link: "my-interface",
								},
								{
									Name: "vlan200",
									ID:   200,
									Link: "my-interface",
								},
							},
						},
						PowerState:      vmopv1.VirtualMachinePowerStateOff,
						PowerOffMode:    vmopv1.VirtualMachinePowerOpModeHard,
						SuspendMode:     vmopv1.VirtualMachinePowerOpModeTrySoft,
						NextRestartTime: "tomorrow",
						RestartMode:     vmopv1.VirtualMachinePowerOpModeSoft,
						Hardware: &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "cdrom1",
									Image: vmopv1.VirtualMachineImageRef{
										Name: "my-cdrom-image",
										Kind: "VirtualMachineImage",
									},
									AllowGuestControl: ptrOf(true),
									Connected:         ptrOf(true),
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
							NVMEControllers: []vmopv1.NVMEControllerSpec{
								{
									BusNumber:   0,
									SharingMode: vmopv1.VirtualControllerSharingModeNone,
								},
								{
									BusNumber:   1,
									SharingMode: vmopv1.VirtualControllerSharingModePhysical,
								},
								{
									BusNumber:   2,
									SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
								},
								{
									BusNumber:   3,
									SharingMode: vmopv1.VirtualControllerSharingModeNone,
								},
							},
							SATAControllers: []vmopv1.SATAControllerSpec{
								{
									BusNumber: 0,
								},
								{
									BusNumber: 1,
								},
								{
									BusNumber: 2,
								},
								{
									BusNumber: 3,
								},
							},
							SCSIControllers: []vmopv1.SCSIControllerSpec{
								{
									BusNumber:   0,
									SharingMode: vmopv1.VirtualControllerSharingModeNone,
									Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								},
								{
									BusNumber:   1,
									SharingMode: vmopv1.VirtualControllerSharingModePhysical,
									Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								},
								{
									BusNumber:   2,
									SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
									Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								},
								{
									BusNumber:   3,
									SharingMode: vmopv1.VirtualControllerSharingModeNone,
									Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								},
							},
						},
						Volumes: []vmopv1.VirtualMachineVolume{
							{
								Name: "my-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: ptrOf(vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "my-claim",
										},
									}),
								},
								ApplicationType:     vmopv1.VolumeApplicationTypeOracleRAC,
								ControllerBusNumber: &[]int32{1}[0],
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								SharingMode:         vmopv1.VolumeSharingModeMultiWriter,
								UnitNumber:          &[]int32{2}[0],
								Removable:           ptrOf(true),
							},
							{
								Name: "my-volume-2",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: ptrOf(vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "my-claim-2",
										},
										InstanceVolumeClaim: &vmopv1.InstanceVolumeClaimVolumeSource{
											StorageClass: "instance-storage-class",
											Size:         resource.MustParse("2048k"),
										},
									}),
								},
								Removable: ptrOf(false),
							},
							{
								Name: "my-volume-3",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: ptrOf(vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "my-claim-3",
										},
									}),
								},
							},
						},
						ReadinessProbe: &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket: &vmopv1.TCPSocketAction{
								Host: "some-host",
								Port: intstr.FromString("https"),
							},
							GuestHeartbeat: &vmopv1.GuestHeartbeatAction{
								ThresholdStatus: vmopv1.RedHeartbeatStatus,
							},
							GuestInfo: []vmopv1.GuestInfoAction{
								{
									Key:   "guest-key",
									Value: "guest-value",
								},
							},
							TimeoutSeconds: 100,
							PeriodSeconds:  200,
						},
						Advanced: &vmopv1.VirtualMachineAdvancedSpec{
							BootDiskCapacity:              ptrOf(resource.MustParse("1024k")),
							DefaultVolumeProvisioningMode: vmopv1.VolumeProvisioningModeThickEagerZero,
							ChangeBlockTracking:           ptrOf(true),
						},
						Reserved: &vmopv1.VirtualMachineReservedSpec{
							ResourcePolicyName: "my-resource-policy",
						},
						MinHardwareVersion:  42,
						InstanceUUID:        uuid.NewString(),
						BiosUUID:            uuid.NewString(),
						GuestID:             "my-guest-id",
						CurrentSnapshotName: "my-snapshot-name",
						GroupName:           "my-group",
						PromoteDisksMode:    vmopv1.VirtualMachinePromoteDisksModeOffline,
						BootOptions: &vmopv1.VirtualMachineBootOptions{
							Firmware:  vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI,
							BootDelay: &metav1.Duration{Duration: time.Second * 10},
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
							},
							BootRetry:           vmopv1.VirtualMachineBootOptionsBootRetryDisabled,
							BootRetryDelay:      &metav1.Duration{Duration: time.Second * 10},
							EFISecureBoot:       vmopv1.VirtualMachineBootOptionsEFISecureBootDisabled,
							NetworkBootProtocol: vmopv1.VirtualMachineBootOptionsNetworkBootProtocolIP4,
						},
					},
				},
			},
			{
				name: "spec.bootstrap.disabled",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
							Disabled: true,
						},
					},
				},
			},
			{
				name: "spec.bootstrap.cloudInit.waitOnNetwork4",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								WaitOnNetwork4: ptrOf(true),
							},
						},
					},
				},
			},
			{
				name: "spec.bootstrap.cloudInit.waitOnNetwork6",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								WaitOnNetwork6: ptrOf(true),
							},
						},
					},
				},
			},
			{
				name: "spec.groupName",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						GroupName: "my-group",
					},
				},
			},
			{
				name: "spec.affinity",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Affinity: &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"foo": "bar",
											},
										},
										TopologyKey: "topology.kubernetes.io/abc",
									},
								},
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "trivia",
											},
										},
										TopologyKey: "topology.kubernetes.io/xyz",
									},
								},
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "hard-affinity",
											},
										},
										TopologyKey: "topology.kubernetes.io/jkl",
									},
								},
							},
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "chess",
											},
										},
										TopologyKey: "topology.kubernetes.io/def",
									},
								},
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "football",
											},
										},
										TopologyKey: "topology.kubernetes.io/ghi",
									},
								},
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "hard-anti-affinity",
											},
										},
										TopologyKey: "topology.kubernetes.io/mno",
									},
								},
							},
						},
					},
				},
			},
			{
				name: "spec.advanced new fields",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Advanced: &vmopv1.VirtualMachineAdvancedSpec{
							PreferHTEnabled:                    ptrOf(true),
							HugePages1GEnabled:                 ptrOf(true),
							TimeTrackerLowLatencyEnabled:       ptrOf(true),
							CPUAffinityExclusiveNoStatsEnabled: ptrOf(true),
							VMXSwapEnabled:                     ptrOf(false),
							PNUMANodeAffinity:                  []int32{0, 1},
							ExtraConfig: []vmopv1common.KeyValuePair{
								{Key: "somekey", Value: "somevalue"},
							},
						},
					},
				},
			},
			{
				name: "spec.network.interfaces new fields",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Network: &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:        "eth0",
									Type:        vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
									VNUMANodeID: ptrOf(int32(1)),
									UnitNumber:  ptrOf(int32(9)),
									VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
										UPTv2Enabled: ptrOf(true),
									},
									AdvancedProperties: []vmopv1common.KeyValuePair{
										{Key: "test-key", Value: "test-val"},
									},
								},
							},
						},
					},
				},
			},
			{
				name: "spec.network.interfaces legacy NIC type",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Network: &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Type: vmopv1.VirtualMachineNetworkInterfaceTypeE1000e,
								},
							},
						},
					},
				},
			},
			{
				name: "spec.resources.size",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Resources: &vmopv1.VirtualMachineResourcesSpec{
							Size: &vmopv1.VirtualMachineResourceQuantity{
								CPU:    ptrOf(resource.MustParse("4")),
								Memory: ptrOf(resource.MustParse("8Gi")),
							},
						},
					},
				},
			},
			{
				name: "spec.resources.requests",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Resources: &vmopv1.VirtualMachineResourcesSpec{
							Requests: &vmopv1.VirtualMachineResourceQuantity{
								CPU:    ptrOf(resource.MustParse("2000")),
								Memory: ptrOf(resource.MustParse("4Gi")),
							},
						},
					},
				},
			},
			{
				name: "spec.resources.limits",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Resources: &vmopv1.VirtualMachineResourcesSpec{
							Limits: &vmopv1.VirtualMachineResourceQuantity{
								CPU:    ptrOf(resource.MustParse("4000")),
								Memory: ptrOf(resource.MustParse("8Gi")),
							},
						},
					},
				},
			},
			{
				name: "spec.resources full",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Resources: &vmopv1.VirtualMachineResourcesSpec{
							Size: &vmopv1.VirtualMachineResourceQuantity{
								CPU:    ptrOf(resource.MustParse("8")),
								Memory: ptrOf(resource.MustParse("16Gi")),
							},
							Requests: &vmopv1.VirtualMachineResourceQuantity{
								CPU:    ptrOf(resource.MustParse("2000")),
								Memory: ptrOf(resource.MustParse("8Gi")),
							},
							Limits: &vmopv1.VirtualMachineResourceQuantity{
								CPU:    ptrOf(resource.MustParse("4000")),
								Memory: ptrOf(resource.MustParse("16Gi")),
							},
						},
					},
				},
			},
			{
				name: "spec.cpuAdvanced full",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						CPUAdvanced: &vmopv1.VirtualMachineCPUAdvancedSpec{
							LatencySensitivity: ptrOf(vmopv1.VirtualMachineLatencySensitivityHigh),
							Topology: &vmopv1.VirtualMachineCPUTopologySpec{
								CoresPerSocket: ptrOf(int32(4)),
								VNUMANodeCount: ptrOf(int32(8)),
							},
							HotAddEnabled:                       ptrOf(false),
							IOMMUEnabled:                        ptrOf(true),
							NestedHardwareVirtualizationEnabled: ptrOf(true),
							PerformanceCountersEnabled:          ptrOf(true),
						},
					},
				},
			},
			{
				name: "spec.memoryAdvanced full",
				hub: &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						MemoryAdvanced: &vmopv1.VirtualMachineMemoryAdvancedSpec{
							HotAddEnabled:          ptrOf(true),
							ReservationLockedToMax: ptrOf(true),
						},
					},
				},
			},
			{
				name: "status.network.interfaces[].vnumaNodeID and vmxnet3",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Network: &vmopv1.VirtualMachineNetworkStatus{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceStatus{
								{
									Name:        "eth0",
									VNUMANodeID: ptrOf(int32(2)),
									UnitNumber:  ptrOf(int32(3)),
									VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Status{
										UPTv2Enabled:             ptrOf(true),
										UPTv2Active:              ptrOf(false),
										UPTv2InactiveReasonVM:    []string{"vm-reason"},
										UPTv2InactiveReasonOther: []string{"other-reason"},
									},
								},
							},
						},
					},
				},
			},
		}

		for i := range testCases {
			tc := testCases[i]
			t.Run(tc.name, func(t *testing.T) {
				g := NewWithT(t)

				after := &vmopv1.VirtualMachine{}
				spoke := &vmopv1a3.VirtualMachine{}

				// First convert hub to spoke
				g.Expect(spoke.ConvertFrom(tc.hub)).To(Succeed())

				// Convert spoke back to hub.
				g.Expect(spoke.ConvertTo(after)).To(Succeed())

				// Check that everything is equal.
				g.Expect(apiequality.Semantic.DeepEqual(tc.hub, after)).To(BeTrue(), cmp.Diff(tc.hub, after))
			})
		}
	})

	t.Run("hub-spoke", func(t *testing.T) {

		testCases := []struct {
			name string
			hub  ctrlconversion.Hub
			exp  ctrlconversion.Convertible
		}{
			{
				name: "status.storage=nil",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Storage: nil,
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Storage: nil,
					},
				},
			},
			{
				name: "status.storage=empty",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Storage: &vmopv1.VirtualMachineStorageStatus{},
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Storage: &vmopv1a3.VirtualMachineStorageStatus{},
					},
				},
			},
			{
				name: "status.storage.requested=empty",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Storage: &vmopv1.VirtualMachineStorageStatus{
							Requested: &vmopv1.VirtualMachineStorageStatusRequested{},
						},
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Storage: &vmopv1a3.VirtualMachineStorageStatus{},
					},
				},
			},
			{
				name: "status.storage.used=empty",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Storage: &vmopv1.VirtualMachineStorageStatus{
							Used: &vmopv1.VirtualMachineStorageStatusUsed{},
						},
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Storage: &vmopv1a3.VirtualMachineStorageStatus{},
					},
				},
			},
			{
				name: "status.storage.total",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Storage: &vmopv1.VirtualMachineStorageStatus{
							Total: ptrOf(resource.MustParse("5.5Gi"))},
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Storage: &vmopv1a3.VirtualMachineStorageStatus{
							Usage: &vmopv1a3.VirtualMachineStorageStatusUsage{
								Total: ptrOf(resource.MustParse("5.5Gi")),
							},
						},
					},
				},
			},
			{
				name: "status.storage",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Storage: &vmopv1.VirtualMachineStorageStatus{
							Total: ptrOf(resource.MustParse("5.5Gi")),
							Requested: &vmopv1.VirtualMachineStorageStatusRequested{
								Disks: ptrOf(resource.MustParse("5Gi")),
							},
							Used: &vmopv1.VirtualMachineStorageStatusUsed{
								Disks: ptrOf(resource.MustParse("2Gi")),
								Other: ptrOf(resource.MustParse("512Mi")),
							},
						},
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Storage: &vmopv1a3.VirtualMachineStorageStatus{
							Usage: &vmopv1a3.VirtualMachineStorageStatusUsage{
								Total: ptrOf(resource.MustParse("5.5Gi")),
								Disks: ptrOf(resource.MustParse("5Gi")),
								Other: ptrOf(resource.MustParse("512Mi")),
							},
						},
					},
				},
			},
			{
				name: "status.network.interfaces[].vnumaNodeID and vmxnet3 dropped",
				hub: &vmopv1.VirtualMachine{
					Status: vmopv1.VirtualMachineStatus{
						Network: &vmopv1.VirtualMachineNetworkStatus{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceStatus{
								{
									Name:        "eth0",
									VNUMANodeID: ptrOf(int32(2)),
									VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Status{
										UPTv2Active:              ptrOf(false),
										UPTv2InactiveReasonVM:    []string{"vm-reason"},
										UPTv2InactiveReasonOther: []string{"other-reason"},
									},
								},
							},
						},
					},
				},
				exp: &vmopv1a3.VirtualMachine{
					Status: vmopv1a3.VirtualMachineStatus{
						Network: &vmopv1a3.VirtualMachineNetworkStatus{
							Interfaces: []vmopv1a3.VirtualMachineNetworkInterfaceStatus{
								{Name: "eth0"},
							},
						},
					},
				},
			},
		}

		for i := range testCases {
			tc := testCases[i]
			t.Run(tc.name, func(t *testing.T) {
				g := NewWithT(t)

				spoke := &vmopv1a3.VirtualMachine{}

				// First convert hub to spoke
				g.Expect(spoke.ConvertFrom(tc.hub)).To(Succeed())

				// Remove spoke's annotations.
				spoke.Annotations = nil

				// Check that everything is equal.
				g.Expect(apiequality.Semantic.DeepEqual(tc.exp, spoke)).To(BeTrue(), cmp.Diff(tc.exp, spoke))
			})
		}
	})

	t.Run("VirtualMachine and spec.crypto", func(t *testing.T) {

		hubSpokeHub := func(g *WithT, hub, hubAfter ctrlconversion.Hub, spoke ctrlconversion.Convertible) {
			hubBefore := hub.DeepCopyObject().(ctrlconversion.Hub)

			// First convert hub to spoke
			dstCopy := spoke.DeepCopyObject().(ctrlconversion.Convertible)
			g.Expect(dstCopy.ConvertFrom(hubBefore)).To(Succeed())

			// Convert spoke back to hub and check if the resulting hub is equal to the hub before the round trip
			g.Expect(dstCopy.ConvertTo(hubAfter)).To(Succeed())

			g.Expect(apiequality.Semantic.DeepEqual(hubBefore, hubAfter)).To(BeTrue(), cmp.Diff(hubBefore, hubAfter))
		}

		t.Run("hub-spoke-hub", func(t *testing.T) {

			t.Run("spec.crypto is nil", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{}
				hubSpokeHub(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a3.VirtualMachine{})
			})

			t.Run("spec.crypto is empty", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a3.VirtualMachine{})
			})

			t.Run("spec.crypto.className is non-empty", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							EncryptionClassName: "fake",
						},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a3.VirtualMachine{})
			})

			t.Run("spec.crypto.useDefaultKeyProvider is true", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							UseDefaultKeyProvider: &[]bool{true}[0],
						},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a3.VirtualMachine{})
			})

			t.Run("spec.crypto.useDefaultKeyProvider is false", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							UseDefaultKeyProvider: &[]bool{false}[0],
						},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a3.VirtualMachine{})
			})

			t.Run("spec.crypto.vTPMMode is clone", func(t *testing.T) {
				g := NewWithT(t)
				hubBefore := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							EncryptionClassName: "my-class-1",
							VTPMMode:            vmopv1.VirtualMachineCryptoVTPMModeClone,
						},
					},
				}

				// First convert hub to spoke
				var spoke vmopv1a3.VirtualMachine
				g.Expect(spoke.ConvertFrom(&hubBefore)).To(Succeed())

				spoke.Spec.Crypto.EncryptionClassName = "my-class-2"

				var hubAfter vmopv1.VirtualMachine
				g.Expect(spoke.ConvertTo(&hubAfter)).To(Succeed())

				g.Expect(hubAfter.Spec.Crypto).ToNot(BeNil())
				g.Expect(hubAfter.Spec.Crypto.EncryptionClassName).To(Equal("my-class-2"))
				g.Expect(hubAfter.Spec.Crypto.VTPMMode).To(Equal(vmopv1.VirtualMachineCryptoVTPMModeClone))
			})

			t.Run("spec.crypto is completely filled out", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							EncryptionClassName:   "fake",
							UseDefaultKeyProvider: &[]bool{false}[0],
						},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a3.VirtualMachine{})
			})
		})
	})

	t.Run("spec.network.interfaces unitNumber restored by name across interface removal and re-add", func(t *testing.T) {
		// An old-version UPDATE that removes an interface and adds a different
		// one reusing the same name must not wipe the hub-only unitNumber
		// (k8s#111703): the annotation-based restore re-attaches the saved
		// value by name. This is safe because, once set, the unit number is
		// the interface's identity for the hardware at that slot, and the
		// reconciler replaces the device at that slot to converge the new
		// interface's desired state (spec G12).
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Network: &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:       "eth0",
							Type:       vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
							UnitNumber: ptrOf(int32(9)),
						},
					},
				},
			},
		}

		// Down-convert hub -> spoke (stores hub data in the annotation).
		var spoke vmopv1a3.VirtualMachine
		g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())

		// Simulate the old-version UPDATE: remove eth0 and add a different
		// interface that reuses the name.
		spoke.Spec.Network.Interfaces = []vmopv1a3.VirtualMachineNetworkInterfaceSpec{
			{
				Name: "eth0",
			},
		}

		// Up-convert spoke -> hub: unitNumber must be re-attached by name.
		var hubAfter vmopv1.VirtualMachine
		g.Expect(spoke.ConvertTo(&hubAfter)).To(Succeed())
		g.Expect(hubAfter.Spec.Network.Interfaces).To(HaveLen(1))
		g.Expect(hubAfter.Spec.Network.Interfaces[0].Name).To(Equal("eth0"))
		g.Expect(hubAfter.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptrOf(int32(9))))
	})

	t.Run("spec.network.interfaces.gateway-none", func(t *testing.T) {
		testCases := []struct {
			name     string
			gateway4 string
			gateway6 string
			dhcp4    bool
			dhcp6    bool
		}{
			{name: "IPv4", gateway4: "None", dhcp4: true},
			{name: "IPv6", gateway6: "None", dhcp6: true},
			{name: "dual-stack", gateway4: "None", gateway6: "None", dhcp4: true, dhcp6: true},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				g := NewWithT(t)
				hub := &vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						},
						Network: &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:     "eth0",
									Gateway4: tc.gateway4,
									Gateway6: tc.gateway6,
									DHCP4:    ptrOf(tc.dhcp4),
									DHCP6:    ptrOf(tc.dhcp6),
								},
							},
						},
					},
				}

				spoke := &vmopv1a3.VirtualMachine{}
				g.Expect(spoke.ConvertFrom(hub)).To(Succeed())
				g.Expect(spoke.Spec.Network).NotTo(BeNil())
				g.Expect(spoke.Spec.Network.Interfaces).To(HaveLen(1))
				iface := spoke.Spec.Network.Interfaces[0]
				g.Expect(iface.Gateway4).To(Equal(tc.gateway4))
				g.Expect(iface.Gateway6).To(Equal(tc.gateway6))
				g.Expect(iface.DHCP4).To(Equal(tc.dhcp4))
				g.Expect(iface.DHCP6).To(Equal(tc.dhcp6))

				after := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(after)).To(Succeed())
				g.Expect(apiequality.Semantic.DeepEqual(hub, after)).To(BeTrue(), cmp.Diff(hub, after))

				// Verify a v1alpha3 request preserves "None" without conversion annotations.
				spoke.Annotations = nil
				after = &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(after)).To(Succeed())
				g.Expect(after.Spec.Network).NotTo(BeNil())
				g.Expect(after.Spec.Network.Interfaces).To(HaveLen(1))
				g.Expect(after.Spec.Network.Interfaces[0].Gateway4).To(Equal(tc.gateway4))
				g.Expect(after.Spec.Network.Interfaces[0].Gateway6).To(Equal(tc.gateway6))
			})
		}
	})

	t.Run("spec.network.interfaces.dhcp-spoke-override", func(t *testing.T) {
		// Verify that when hub has DHCP4=*false the spoke user can override it
		// to true and the up-conversion produces *true, not *false.
		// The restore guard must not overwrite a spoke-expressed true with the
		// annotation's false.
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Network: &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", DHCP4: ptrOf(false), DHCP6: ptrOf(false)},
					},
				},
			},
		}

		var spoke vmopv1a3.VirtualMachine
		g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())

		// Spoke reflects down-conversion: both are false (zero value).
		g.Expect(spoke.Spec.Network.Interfaces[0].DHCP4).To(BeFalse())
		g.Expect(spoke.Spec.Network.Interfaces[0].DHCP6).To(BeFalse())

		// Spoke user explicitly enables DHCP.
		spoke.Spec.Network.Interfaces[0].DHCP4 = true
		spoke.Spec.Network.Interfaces[0].DHCP6 = true

		var hubAfter vmopv1.VirtualMachine
		g.Expect(spoke.ConvertTo(&hubAfter)).To(Succeed())

		// Hub must reflect the spoke user's intent (*true), not the annotation's *false.
		iface := hubAfter.Spec.Network.Interfaces[0]
		g.Expect(iface.DHCP4).NotTo(BeNil(), "DHCP4 must not be nil")
		g.Expect(*iface.DHCP4).To(BeTrue(), "DHCP4 must be *true after spoke override")
		g.Expect(iface.DHCP6).NotTo(BeNil(), "DHCP6 must not be nil")
		g.Expect(*iface.DHCP6).To(BeTrue(), "DHCP6 must be *true after spoke override")
	})

	t.Run("spec.network.interfaces externalRef restored by name", func(t *testing.T) {
		// The hub-only externalRef is restored by interface name from the
		// annotation, so an old-version UPDATE that reorders interfaces keeps
		// each reference with its interface.
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Network: &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: "eth0",
							ExternalRef: &vmopv1common.LocalObjectRef{
								APIVersion: "crd.nsx.vmware.com/v1alpha1",
								Kind:       "SubnetPort",
								Name:       "my-subnetport",
							},
						},
						{
							Name: "eth1",
							Network: &vmopv1common.PartialObjectRef{
								Name: "my-network",
							},
						},
					},
				},
			},
		}

		// Down-convert hub -> spoke (stores hub data in the annotation).
		var spoke vmopv1a3.VirtualMachine
		g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())

		// Simulate the old-version UPDATE: reorder the interfaces.
		ifaces := spoke.Spec.Network.Interfaces
		ifaces[0], ifaces[1] = ifaces[1], ifaces[0]

		// Up-convert spoke -> hub: externalRef must follow eth0.
		var hubAfter vmopv1.VirtualMachine
		g.Expect(spoke.ConvertTo(&hubAfter)).To(Succeed())
		g.Expect(hubAfter.Spec.Network.Interfaces).To(HaveLen(2))
		g.Expect(hubAfter.Spec.Network.Interfaces[0].Name).To(Equal("eth1"))
		g.Expect(hubAfter.Spec.Network.Interfaces[0].ExternalRef).To(BeNil())
		g.Expect(hubAfter.Spec.Network.Interfaces[1].Name).To(Equal("eth0"))
		g.Expect(hubAfter.Spec.Network.Interfaces[1].ExternalRef).To(Equal(hub.Spec.Network.Interfaces[0].ExternalRef))
		g.Expect(hubAfter.Spec.Network.Interfaces[1].Network).To(BeNil())
	})

	t.Run("spec.network.interfaces portSettingName restored by name", func(t *testing.T) {
		// The hub-only portSettingName is restored by interface name from the
		// annotation, so an old-version UPDATE that reorders interfaces keeps
		// each value with its interface, and an interface without a value
		// remains unset.
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Network: &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name:            "eth0",
							PortSettingName: "my-port-setting",
						},
						{
							Name: "eth1",
						},
					},
				},
			},
		}

		// Down-convert hub -> spoke (stores hub data in the annotation).
		var spoke vmopv1a3.VirtualMachine
		g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())

		// Simulate the old-version UPDATE: reorder the interfaces.
		ifaces := spoke.Spec.Network.Interfaces
		ifaces[0], ifaces[1] = ifaces[1], ifaces[0]

		// Up-convert spoke -> hub: portSettingName must follow eth0.
		var hubAfter vmopv1.VirtualMachine
		g.Expect(spoke.ConvertTo(&hubAfter)).To(Succeed())
		g.Expect(hubAfter.Spec.Network.Interfaces).To(HaveLen(2))
		g.Expect(hubAfter.Spec.Network.Interfaces[0].Name).To(Equal("eth1"))
		g.Expect(hubAfter.Spec.Network.Interfaces[0].PortSettingName).To(BeEmpty())
		g.Expect(hubAfter.Spec.Network.Interfaces[1].Name).To(Equal("eth0"))
		g.Expect(hubAfter.Spec.Network.Interfaces[1].PortSettingName).To(Equal("my-port-setting"))
	})
}

func TestVirtualMachineConversionStatusAffinity(t *testing.T) {
	newHub := func() *vmopv1.VirtualMachine {
		return &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{Name: "vm", Namespace: "ns"},
			Status: vmopv1.VirtualMachineStatus{
				Affinity: &vmopv1.VirtualMachineAffinityStatus{
					Policies: []vmopv1.VirtualMachineAffinityPolicyStatus{
						{
							Type: vmopv1.VirtualMachineAffinityPolicyTypeAffinity,
							Strictness: vmopv1.
								VirtualMachineAffinityPolicyStrictnessRequiredDuringSchedulingRequiredDuringExecution,
							TopologyKey: "topology.kubernetes.io/zone",
							Targets: []vmopv1.VirtualMachineAffinityLabel{
								{Key: "app", Value: "db"},
								{Key: "tier", Value: "backend"},
							},
							PolicyID:   "policy-1",
							Compliance: vmopv1.VirtualMachineAffinityComplianceCompliant,
							Origin:     vmopv1.VirtualMachineAffinityPolicyOriginSelf,
						},
						{
							Type: vmopv1.VirtualMachineAffinityPolicyTypeAntiAffinity,
							Strictness: vmopv1.
								VirtualMachineAffinityPolicyStrictnessPreferredDuringSchedulingPreferredDuringExecution,
							TopologyKey: "kubernetes.io/hostname",
							Compliance:  vmopv1.VirtualMachineAffinityCompliancePending,
							Origin:      vmopv1.VirtualMachineAffinityPolicyOriginPeer,
						},
					},
				},
			},
		}
	}

	t.Run("status.affinity is restored from the annotation", func(t *testing.T) {
		g := NewWithT(t)
		hub := newHub()

		spoke := &vmopv1a3.VirtualMachine{}
		g.Expect(spoke.ConvertFrom(hub)).To(Succeed())

		after := &vmopv1.VirtualMachine{}
		g.Expect(spoke.ConvertTo(after)).To(Succeed())
		g.Expect(apiequality.Semantic.DeepEqual(hub.Status.Affinity, after.Status.Affinity)).
			To(BeTrue(), cmp.Diff(hub.Status.Affinity, after.Status.Affinity))
	})

	t.Run("status.affinity nil stays nil", func(t *testing.T) {
		g := NewWithT(t)
		hub := newHub()
		hub.Status.Affinity = nil

		spoke := &vmopv1a3.VirtualMachine{}
		g.Expect(spoke.ConvertFrom(hub)).To(Succeed())

		after := &vmopv1.VirtualMachine{}
		g.Expect(spoke.ConvertTo(after)).To(Succeed())
		g.Expect(after.Status.Affinity).To(BeNil())
	})
}
