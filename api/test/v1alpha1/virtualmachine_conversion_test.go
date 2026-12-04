// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha1_test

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

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1cloudinit "github.com/vmware-tanzu/vm-operator/api/v1alpha6/cloudinit"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	vmopv1sysprep "github.com/vmware-tanzu/vm-operator/api/v1alpha6/sysprep"
)

func TestVirtualMachineConversion(t *testing.T) {

	hubSpokeHub := func(g *WithT, hub ctrlconversion.Hub, spoke ctrlconversion.Convertible) {
		hubBefore := hub.DeepCopyObject().(ctrlconversion.Hub)

		// First convert hub to spoke
		dstCopy := spoke.DeepCopyObject().(ctrlconversion.Convertible)
		g.Expect(dstCopy.ConvertFrom(hubBefore)).To(Succeed())

		// Convert spoke back to hub and check if the resulting hub is equal to the hub before the round trip
		hubAfter := hub.DeepCopyObject().(ctrlconversion.Hub)
		g.Expect(dstCopy.ConvertTo(hubAfter)).To(Succeed())

		g.Expect(apiequality.Semantic.DeepEqual(hubBefore, hubAfter)).To(BeTrue(), cmp.Diff(hubBefore, hubAfter))
	}

	hubSpokeHubEx := func(g *WithT, hub, hubAfter ctrlconversion.Hub, spoke ctrlconversion.Convertible) {
		hubBefore := hub.DeepCopyObject().(ctrlconversion.Hub)

		// First convert hub to spoke
		dstCopy := spoke.DeepCopyObject().(ctrlconversion.Convertible)
		g.Expect(dstCopy.ConvertFrom(hubBefore)).To(Succeed())

		// Convert spoke back to hub and check if the resulting hub is equal to the hub before the round trip
		g.Expect(dstCopy.ConvertTo(hubAfter)).To(Succeed())

		g.Expect(apiequality.Semantic.DeepEqual(hubBefore, hubAfter)).To(BeTrue(), cmp.Diff(hubBefore, hubAfter))
	}

	spokeHubSpoke := func(g *WithT, spoke ctrlconversion.Convertible, hub ctrlconversion.Hub) {
		spokeBefore := spoke.DeepCopyObject().(ctrlconversion.Convertible)

		// First convert spoke to hub
		hubCopy := hub.DeepCopyObject().(ctrlconversion.Hub)
		g.Expect(spokeBefore.ConvertTo(hubCopy)).To(Succeed())

		// Convert hub back to spoke and check if the resulting spoke is equal to the spoke before the round trip
		spokeAfter := spoke.DeepCopyObject().(ctrlconversion.Convertible)
		g.Expect(spokeAfter.ConvertFrom(hubCopy)).To(Succeed())

		metaAfter := spokeAfter.(metav1.Object)
		delete(metaAfter.GetAnnotations(), utilconversion.AnnotationKey)

		g.Expect(apiequality.Semantic.DeepEqual(spokeBefore, spokeAfter)).To(BeTrue(), cmp.Diff(spokeBefore, spokeAfter))
	}

	t.Run("VirtualMachine hub-spoke-hub", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image: &vmopv1.VirtualMachineImageRef{
					Name: "my-name",
				},
				ImageName:                 "my-name",
				ClassName:                 "my-class",
				StorageClass:              "my-storage-class",
				VolumeAttributesClassName: "my-volume-attributes-class",
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						RawCloudConfig: &vmopv1common.SecretKeySelector{
							Name: "cloud-init-secret",
							Key:  "user-data",
						},
						SSHAuthorizedKeys:               []string{"my-ssh-key"},
						UseGlobalNameserversAsDefault:   ptrOf(true),
						UseGlobalSearchDomainsAsDefault: ptrOf(true),
						WaitOnNetwork4:                  ptrOf(true),
						WaitOnNetwork6:                  ptrOf(true),
					},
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
							MACAddr:         "00:11:22:33:44:56",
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
							MACAddr:         "00:11:22:33:44:57",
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
							MACAddr: "00:11:22:33:44:58",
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
							MACAddr:         "00:11:22:33:44:59",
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
						Name:                "my-volume-3",
						ControllerType:      vmopv1.VirtualControllerTypeSATA,
						ControllerBusNumber: ptrOf[int32](0),
						UnitNumber:          ptrOf[int32](0),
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
					BootRetry:           vmopv1.VirtualMachineBootOptionsBootRetryEnabled,
					BootRetryDelay:      &metav1.Duration{Duration: time.Second * 10},
					EFISecureBoot:       vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
					NetworkBootProtocol: vmopv1.VirtualMachineBootOptionsNetworkBootProtocolIP4,
				},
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
					},
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with CloudInit", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						RawCloudConfig: &vmopv1common.SecretKeySelector{
							Name: "cloudinit-secret",
							Key:  "my-key",
						},
						SSHAuthorizedKeys:               []string{"my-ssh-key"},
						UseGlobalNameserversAsDefault:   ptrOf(true),
						UseGlobalSearchDomainsAsDefault: ptrOf(false),
						WaitOnNetwork4:                  ptrOf(true),
						WaitOnNetwork6:                  ptrOf(false),
					},
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with inlined CloudInit", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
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
						SSHAuthorizedKeys:               []string{"my-ssh-key"},
						UseGlobalNameserversAsDefault:   ptrOf(false),
						UseGlobalSearchDomainsAsDefault: ptrOf(true),
						WaitOnNetwork4:                  ptrOf(true),
						WaitOnNetwork6:                  ptrOf(false),
					},
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with CloudInit w/ just SSHAuthorizedKeys", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						SSHAuthorizedKeys: []string{"my-ssh-key"},
					},
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with CloudInit w/ just the UseGlobal...AsDefaults", func(t *testing.T) {
		g := NewWithT(t)

		hub1 := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						UseGlobalNameserversAsDefault: ptrOf(true),
					},
				},
			},
		}
		hubSpokeHub(g, &hub1, &vmopv1a1.VirtualMachine{})

		hub2 := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						UseGlobalSearchDomainsAsDefault: ptrOf(true),
					},
				},
			},
		}
		hubSpokeHub(g, &hub2, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with WaitOnNetwork", func(t *testing.T) {
		g := NewWithT(t)

		hub1 := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						WaitOnNetwork4: ptrOf(true),
					},
				},
			},
		}
		hubSpokeHub(g, &hub1, &vmopv1a1.VirtualMachine{})

		hub2 := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						WaitOnNetwork6: ptrOf(true),
					},
				},
			},
		}
		hubSpokeHub(g, &hub2, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with LinuxPrep", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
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
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with LinuxPrep and vAppConfig", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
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
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with Sysprep", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
						RawSysprep: &vmopv1common.SecretKeySelector{
							Name: "sysprep-secret",
							Key:  "my-key",
						},
						CustomizeAtNextPowerOn: ptrOf(true),
					},
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with inlined Sysprep", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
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
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine and partial inline sysprep", func(t *testing.T) {
		t.Run("hub-spoke-hub", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
						Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
							Sysprep: &vmopv1sysprep.Sysprep{
								UserData: vmopv1sysprep.UserData{
									FullName: "test-user",
									OrgName:  "test-org",
									ProductID: &vmopv1sysprep.ProductIDSecretKeySelector{
										Key:  "product_id",
										Name: "vm-w9w4mn9xr2",
									},
								},
							},
						},
					},
				},
			}
			hubSpokeHubEx(g, &hub, &vmopv1.VirtualMachine{}, &vmopv1a1.VirtualMachine{})
		})
	})

	t.Run("VirtualMachine hub-spoke-hub with Sysprep and vAppConfig", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
						RawSysprep: &vmopv1common.SecretKeySelector{
							Name: "sysprep-secret",
							Key:  "my-key",
						},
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
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with vAppConfig", func(t *testing.T) {
		g := NewWithT(t)

		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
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
				},
			},
		}

		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with bootstrap disabled", func(t *testing.T) {
		g := NewWithT(t)
		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					Disabled: true,
				},
			},
		}
		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with CloudInit and bootstrap disabled ", func(t *testing.T) {
		g := NewWithT(t)
		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						RawCloudConfig: &vmopv1common.SecretKeySelector{
							Name: "my-secret",
							Key:  "user-data",
						},
					},
					Disabled: true,
				},
			},
		}
		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke Status", func(t *testing.T) {
		g := NewWithT(t)

		now := time.Now()
		hub := vmopv1.VirtualMachine{
			Status: vmopv1.VirtualMachineStatus{
				NodeName:   "my-host",
				PowerState: vmopv1.VirtualMachinePowerStateOn,
				Conditions: []metav1.Condition{
					{
						Type:   vmopv1.VirtualMachineConditionCreated,
						Status: metav1.ConditionTrue,
					},
				},
				Network: &vmopv1.VirtualMachineNetworkStatus{
					PrimaryIP4: "192.168.1.10",
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceStatus{
						{
							Name: "eth0",
							IP: &vmopv1.VirtualMachineNetworkInterfaceIPStatus{
								Addresses: []vmopv1.VirtualMachineNetworkInterfaceIPAddrStatus{
									{
										Address: "my-ip",
									},
								},
								MACAddr: "my-mac",
							},
							DNS: &vmopv1.VirtualMachineNetworkDNSStatus{
								DHCP:          true,
								DomainName:    "vmware.com",
								HostName:      "my-host",
								Nameservers:   []string{"8.8.8.8"},
								SearchDomains: []string{"broadcom.com"},
							},
						},
					},
				},
				UniqueID:     "my-unique-id",
				BiosUUID:     "my-bios-uuid",
				InstanceUUID: "my-inst-id",
				Volumes: []vmopv1.VirtualMachineVolumeStatus{
					{
						Name:     "my-disk",
						Attached: true,
						DiskUUID: "my-disk-uuid",
						Error:    "my-disk-error",
					},
				},
				ChangeBlockTracking: ptrOf(true),
				Zone:                "my-zone",
				LastRestartTime:     ptrOf(metav1.NewTime(now)),
				HardwareVersion:     42,
			},
		}

		spoke := &vmopv1a1.VirtualMachine{}
		g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())

		g.Expect(spoke.Status.Host).To(Equal(hub.Status.NodeName))
		g.Expect(spoke.Status.PowerState).To(Equal(vmopv1a1.VirtualMachinePoweredOn))
		g.Expect(spoke.Status.VmIp).To(Equal(hub.Status.Network.PrimaryIP4))
		g.Expect(spoke.Status.NetworkInterfaces[0].MacAddress).To(Equal("my-mac"))
		g.Expect(spoke.Status.NetworkInterfaces[0].IpAddresses).To(Equal([]string{"my-ip"}))
		g.Expect(spoke.Status.Phase).To(Equal(vmopv1a1.Created))
		g.Expect(spoke.Status.UniqueID).To(Equal(hub.Status.UniqueID))
		g.Expect(spoke.Status.BiosUUID).To(Equal(hub.Status.BiosUUID))
		g.Expect(spoke.Status.InstanceUUID).To(Equal(hub.Status.InstanceUUID))
		g.Expect(spoke.Status.Volumes).To(HaveLen(1))
		g.Expect(spoke.Status.Volumes[0].Name).To(Equal(hub.Status.Volumes[0].Name))
		g.Expect(spoke.Status.Volumes[0].Attached).To(Equal(hub.Status.Volumes[0].Attached))
		g.Expect(spoke.Status.Volumes[0].DiskUuid).To(Equal(hub.Status.Volumes[0].DiskUUID))
		g.Expect(spoke.Status.Volumes[0].Error).To(Equal(hub.Status.Volumes[0].Error))
		g.Expect(spoke.Status.ChangeBlockTracking).To(Equal(ptrOf(true)))
		g.Expect(spoke.Status.Zone).To(Equal(hub.Status.Zone))
		g.Expect(spoke.Status.LastRestartTime).To(Equal(hub.Status.LastRestartTime))
		g.Expect(spoke.Status.HardwareVersion).To(Equal(hub.Status.HardwareVersion))
	})

	t.Run("VirtualMachine spoke-hub Status", func(t *testing.T) {
		g := NewWithT(t)

		now := time.Now()
		spoke := vmopv1a1.VirtualMachine{
			Status: vmopv1a1.VirtualMachineStatus{
				Host:       "my-host",
				PowerState: vmopv1a1.VirtualMachinePoweredOff,
				Phase:      vmopv1a1.Created,
				Conditions: []vmopv1a1.Condition{
					{
						Type:   "Cond",
						Status: corev1.ConditionTrue,
					},
				},
				VmIp:         "192.168.1.11",
				UniqueID:     "my-unique-id",
				BiosUUID:     "my-bios-uuid",
				InstanceUUID: "my-inst-id",
				Volumes: []vmopv1a1.VirtualMachineVolumeStatus{
					{
						Name:     "my-disk",
						Attached: true,
						DiskUuid: "my-disk-uuid",
						Error:    "my-disk-error",
					},
				},
				ChangeBlockTracking: ptrOf(true),
				NetworkInterfaces: []vmopv1a1.NetworkInterfaceStatus{
					{
						Connected:   true,
						MacAddress:  "my-mac",
						IpAddresses: []string{"172.42.99.10"},
					},
				},
				Zone:            "my-zone",
				LastRestartTime: ptrOf(metav1.NewTime(now)),
				HardwareVersion: 42,
			},
		}

		hub := &vmopv1.VirtualMachine{}
		g.Expect(spoke.ConvertTo(hub)).To(Succeed())

		g.Expect(hub.Status.NodeName).To(Equal(spoke.Status.Host))
		g.Expect(hub.Status.PowerState).To(Equal(vmopv1.VirtualMachinePowerStateOff))
		g.Expect(hub.Status.Conditions).To(HaveLen(1))
		g.Expect(hub.Status.Conditions[0].Type).To(Equal("Cond"))
		g.Expect(hub.Status.Conditions[0].Status).To(Equal(metav1.ConditionTrue))
		g.Expect(hub.Status.Conditions[0].Reason).To(Equal(string(metav1.ConditionTrue)))
		g.Expect(hub.Status.Network).ToNot(BeNil())
		g.Expect(hub.Status.Network.PrimaryIP4).To(Equal(spoke.Status.VmIp))
		g.Expect(hub.Status.Network.Interfaces).To(HaveLen(1))
		g.Expect(hub.Status.Network.Interfaces[0].IP).ToNot(BeNil())
		g.Expect(hub.Status.Network.Interfaces[0].IP.MACAddr).To(Equal(spoke.Status.NetworkInterfaces[0].MacAddress))
		g.Expect(hub.Status.Network.Interfaces[0].IP.Addresses).To(HaveLen(1))
		g.Expect(hub.Status.Network.Interfaces[0].IP.Addresses[0].Address).To(Equal(spoke.Status.NetworkInterfaces[0].IpAddresses[0]))
		g.Expect(hub.Status.UniqueID).To(Equal(spoke.Status.UniqueID))
		g.Expect(hub.Status.BiosUUID).To(Equal(spoke.Status.BiosUUID))
		g.Expect(hub.Status.InstanceUUID).To(Equal(spoke.Status.InstanceUUID))
		g.Expect(hub.Status.Volumes).To(HaveLen(1))
		g.Expect(hub.Status.Volumes[0].Name).To(Equal(spoke.Status.Volumes[0].Name))
		g.Expect(hub.Status.UniqueID).To(Equal(spoke.Status.UniqueID))
		g.Expect(hub.Status.BiosUUID).To(Equal(spoke.Status.BiosUUID))
		g.Expect(hub.Status.InstanceUUID).To(Equal(spoke.Status.InstanceUUID))
		g.Expect(hub.Status.Volumes).To(HaveLen(1))
		g.Expect(hub.Status.Volumes[0].Name).To(Equal(spoke.Status.Volumes[0].Name))
		g.Expect(hub.Status.Volumes[0].Attached).To(Equal(spoke.Status.Volumes[0].Attached))
		g.Expect(hub.Status.Volumes[0].DiskUUID).To(Equal(spoke.Status.Volumes[0].DiskUuid))
		g.Expect(hub.Status.Volumes[0].Error).To(Equal(spoke.Status.Volumes[0].Error))
		g.Expect(hub.Status.ChangeBlockTracking).To(Equal(ptrOf(true)))
		g.Expect(hub.Status.Zone).To(Equal(spoke.Status.Zone))
		g.Expect(hub.Status.LastRestartTime).To(Equal(spoke.Status.LastRestartTime))
		g.Expect(hub.Status.HardwareVersion).To(Equal(spoke.Status.HardwareVersion))
	})

	t.Run("VirtualMachine hub-spoke Status Conditions", func(t *testing.T) {
		loc, err := time.LoadLocation("UTC")
		NewWithT(t).Expect(err).ToNot(HaveOccurred())
		now := metav1.Date(2000, time.January, 1, 0, 0, 0, 0, loc)

		vmClassCond := metav1.Condition{
			Type:               vmopv1.VirtualMachineConditionClassReady,
			Status:             metav1.ConditionTrue,
			LastTransitionTime: metav1.NewTime(now.AddDate(1, 0, 0)),
		}
		vmImageCond := metav1.Condition{
			Type:               vmopv1.VirtualMachineConditionImageReady,
			Status:             metav1.ConditionTrue,
			LastTransitionTime: metav1.NewTime(now.AddDate(2, 0, 0)),
		}
		vmSetRPCond := metav1.Condition{
			Type:               vmopv1.VirtualMachineConditionVMSetResourcePolicyReady,
			Status:             metav1.ConditionTrue,
			LastTransitionTime: metav1.NewTime(now.AddDate(3, 0, 0)),
		}
		vmBSCond := metav1.Condition{
			Type:               vmopv1.VirtualMachineConditionBootstrapReady,
			Status:             metav1.ConditionTrue,
			LastTransitionTime: metav1.NewTime(now.AddDate(4, 0, 0)),
		}

		findCond := func(conditions []vmopv1a1.Condition, t vmopv1a1.ConditionType) *vmopv1a1.Condition {
			for _, c := range conditions {
				if c.Type == t {
					return &c
				}
			}
			return nil
		}

		t.Run("Prereqs are ready", func(t *testing.T) {

			t.Run("Class and Image Conditions", func(t *testing.T) {
				g := NewWithT(t)

				hub := vmopv1.VirtualMachine{}
				hub.Status.Conditions = []metav1.Condition{vmClassCond, vmImageCond}

				spoke := &vmopv1a1.VirtualMachine{}
				g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
				g.Expect(spoke.Status.Conditions).To(HaveLen(len(hub.Status.Conditions) + 1))

				c := findCond(spoke.Status.Conditions, vmopv1a1.VirtualMachinePrereqReadyCondition)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Status).To(Equal(corev1.ConditionTrue))
				g.Expect(c.Reason).To(BeEmpty())
				g.Expect(c.Message).To(BeEmpty())
				g.Expect(c.LastTransitionTime).To(Equal(vmImageCond.LastTransitionTime))
			})

			t.Run("All Prereq Conditions", func(t *testing.T) {
				g := NewWithT(t)

				hub := vmopv1.VirtualMachine{}
				hub.Status.Conditions = []metav1.Condition{vmClassCond, vmImageCond, vmSetRPCond, vmBSCond}

				spoke := &vmopv1a1.VirtualMachine{}
				g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
				g.Expect(spoke.Status.Conditions).To(HaveLen(len(hub.Status.Conditions) + 1))

				c := findCond(spoke.Status.Conditions, vmopv1a1.VirtualMachinePrereqReadyCondition)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Status).To(Equal(corev1.ConditionTrue))
				g.Expect(c.Reason).To(BeEmpty())
				g.Expect(c.Message).To(BeEmpty())
				g.Expect(c.LastTransitionTime).To(Equal(vmImageCond.LastTransitionTime))
			})

			t.Run("Existing PrereqReady is in spoke", func(t *testing.T) {
				g := NewWithT(t)

				hub := vmopv1.VirtualMachine{}
				hub.Status.Conditions = []metav1.Condition{vmClassCond, vmImageCond, vmSetRPCond, vmBSCond}

				spoke := &vmopv1a1.VirtualMachine{
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								Reason:             "should be updated",
								LastTransitionTime: metav1.NewTime(now.AddDate(1000, 0, 0)),
							},
						},
					},
				}

				g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
				g.Expect(spoke.Status.Conditions).To(HaveLen(len(hub.Status.Conditions) + 1))

				c := findCond(spoke.Status.Conditions, vmopv1a1.VirtualMachinePrereqReadyCondition)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Status).To(Equal(corev1.ConditionTrue))
				g.Expect(c.Reason).To(BeEmpty())
				g.Expect(c.Message).To(BeEmpty())
				g.Expect(c.LastTransitionTime).To(Equal(vmImageCond.LastTransitionTime))
			})
		})

		t.Run("Prereqs are not ready", func(t *testing.T) {

			t.Run("Class not ready", func(t *testing.T) {
				g := NewWithT(t)

				notReadyC := vmClassCond
				notReadyC.Status = metav1.ConditionFalse
				notReadyC.Message = "foobar"

				hub := vmopv1.VirtualMachine{}
				hub.Status.Conditions = []metav1.Condition{notReadyC}

				spoke := &vmopv1a1.VirtualMachine{}
				g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
				g.Expect(spoke.Status.Conditions).To(HaveLen(len(hub.Status.Conditions) + 1))

				c := findCond(spoke.Status.Conditions, vmopv1a1.VirtualMachinePrereqReadyCondition)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Status).To(Equal(corev1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineClassNotFoundReason))
				g.Expect(c.Message).To(Equal("foobar"))
				g.Expect(c.LastTransitionTime).To(Equal(notReadyC.LastTransitionTime))
			})

			t.Run("Image not ready", func(t *testing.T) {
				g := NewWithT(t)

				notReadyC := vmImageCond
				notReadyC.Status = metav1.ConditionFalse
				notReadyC.Message = "foobar"

				hub := vmopv1.VirtualMachine{}
				hub.Status.Conditions = []metav1.Condition{vmClassCond, notReadyC}

				spoke := &vmopv1a1.VirtualMachine{}
				g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
				g.Expect(spoke.Status.Conditions).To(HaveLen(len(hub.Status.Conditions) + 1))

				c := findCond(spoke.Status.Conditions, vmopv1a1.VirtualMachinePrereqReadyCondition)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Status).To(Equal(corev1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineImageNotFoundReason))
				g.Expect(c.Message).To(Equal("foobar"))
				g.Expect(c.LastTransitionTime).To(Equal(notReadyC.LastTransitionTime))

				t.Run("Existing PrereqReady in spoke", func(t *testing.T) {
					spoke := &vmopv1a1.VirtualMachine{
						Status: vmopv1a1.VirtualMachineStatus{
							Conditions: []vmopv1a1.Condition{
								{
									Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
									Status:             corev1.ConditionFalse,
									Reason:             "should be updated",
									LastTransitionTime: metav1.NewTime(now.AddDate(1000, 0, 0)),
								},
							},
						},
					}

					g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
					g.Expect(spoke.Status.Conditions).To(HaveLen(len(hub.Status.Conditions) + 1))

					c := findCond(spoke.Status.Conditions, vmopv1a1.VirtualMachinePrereqReadyCondition)
					g.Expect(c).ToNot(BeNil())
					g.Expect(c.Status).To(Equal(corev1.ConditionFalse))
					g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineImageNotFoundReason))
					g.Expect(c.Message).To(Equal("foobar"))
					g.Expect(c.LastTransitionTime).To(Equal(notReadyC.LastTransitionTime))
				})
			})
		})
	})

	t.Run("VirtualMachine spoke-hub Status Conditions", func(t *testing.T) {

		findCond := func(conditions []metav1.Condition, ConditionType string) *metav1.Condition {
			for _, c := range conditions {
				if c.Type == ConditionType {
					return &c
				}
			}
			return nil
		}

		t.Run("Converts Condition", func(t *testing.T) {
			g := NewWithT(t)

			now := metav1.Now()
			spoke := vmopv1a1.VirtualMachine{
				Status: vmopv1a1.VirtualMachineStatus{
					Conditions: []vmopv1a1.Condition{
						{
							Type:               vmopv1a1.GuestCustomizationCondition,
							Status:             corev1.ConditionFalse,
							LastTransitionTime: now,
							Reason:             "Reason",
							Message:            "Message",
						},
					},
				},
			}

			hub := &vmopv1.VirtualMachine{}
			g.Expect(spoke.ConvertTo(hub)).To(Succeed())
			g.Expect(hub.Status.Conditions).To(HaveLen(1))

			c := hub.Status.Conditions[0]
			g.Expect(c.Type).To(Equal(vmopv1.GuestCustomizationCondition))
			g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
			g.Expect(c.LastTransitionTime).To(Equal(now))
			g.Expect(c.Reason).To(Equal("Reason"))
			g.Expect(c.Message).To(Equal("Message"))
		})

		t.Run("Converts PrereqReady Condition", func(t *testing.T) {
			t.Run("PrereqReady is True with no prior nextver conditions", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady is True with no vmMetadata or resource policy set", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(2))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with VMClass not Found reason", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.VirtualMachineClassNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineClassNotFoundReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady is False because VMClass not found, with no vmMetadata or resource policy in spec", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.VirtualMachineClassNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(2))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineClassNotFoundReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with VMClass Binding not Found reason", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.VirtualMachineClassBindingNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineClassBindingNotFoundReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with VMImage not Found reason", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.VirtualMachineImageNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineImageNotFoundReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with VMImage not Ready reason", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.VirtualMachineImageNotReadyReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.VirtualMachineImageNotReadyReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with ContentSourceBinding Found reason", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.ContentSourceBindingNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.ContentSourceBindingNotFoundReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with ContentLibraryProvider not found reason", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.ContentLibraryProviderNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(4))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(vmopv1a1.ContentLibraryProviderNotFoundReason))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[3]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionBootstrapReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionUnknown))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionUnknown)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is True with prior nextver conditions", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
							},
							{
								Type:               vmopv1.VirtualMachineConditionClassReady,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
								Reason:             string(corev1.ConditionTrue),
							},
							{
								Type:               vmopv1.VirtualMachineConditionImageReady,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
								Reason:             string(corev1.ConditionTrue),
							},
							{
								Type:               vmopv1.VirtualMachineConditionVMSetResourcePolicyReady,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
								Reason:             string(corev1.ConditionTrue),
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(3))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})

			t.Run("PrereqReady Condition is False with prior nextver conditions", func(t *testing.T) {
				g := NewWithT(t)

				now := metav1.Now()
				spoke := vmopv1a1.VirtualMachine{
					Spec: vmopv1a1.VirtualMachineSpec{
						VmMetadata: &vmopv1a1.VirtualMachineMetadata{
							Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
							SecretName: "my-secret",
						},
						ResourcePolicyName: "my-policy",
					},
					Status: vmopv1a1.VirtualMachineStatus{
						Conditions: []vmopv1a1.Condition{
							{
								Type:               vmopv1a1.VirtualMachinePrereqReadyCondition,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             vmopv1a1.VirtualMachineClassNotFoundReason,
								Severity:           vmopv1a1.ConditionSeverityError,
							},
							{
								Type:               vmopv1.VirtualMachineConditionClassReady,
								Status:             corev1.ConditionFalse,
								LastTransitionTime: now,
								Reason:             string(corev1.ConditionFalse),
							},
							{
								Type:               vmopv1.VirtualMachineConditionImageReady,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
								Reason:             string(corev1.ConditionTrue),
							},
							{
								Type:               vmopv1.VirtualMachineConditionVMSetResourcePolicyReady,
								Status:             corev1.ConditionTrue,
								LastTransitionTime: now,
								Reason:             string(corev1.ConditionTrue),
							},
						},
					},
				}

				hub := &vmopv1.VirtualMachine{}
				g.Expect(spoke.ConvertTo(hub)).To(Succeed())
				p := findCond(hub.Status.Conditions, string(vmopv1a1.VirtualMachinePrereqReadyCondition))
				g.Expect(p).To(BeNil())

				g.Expect(hub.Status.Conditions).To(HaveLen(3))

				c := hub.Status.Conditions[0]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionClassReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionFalse)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[1]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionImageReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))

				c = hub.Status.Conditions[2]
				g.Expect(c.Type).To(Equal(vmopv1.VirtualMachineConditionVMSetResourcePolicyReady))
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(string(metav1.ConditionTrue)))
				g.Expect(c.LastTransitionTime).To(Equal(now))
			})
		})
	})

	t.Run("VirtualMachine spoke-hub-spoke with TKG CP", func(t *testing.T) {
		g := NewWithT(t)

		spoke := vmopv1a1.VirtualMachine{
			Spec: vmopv1a1.VirtualMachineSpec{
				ClassName: "best-effort-small",
				ImageName: "vmi-d5973af773e94c1d8",
				NetworkInterfaces: []vmopv1a1.VirtualMachineNetworkInterface{
					{
						NetworkName: "primary",
						NetworkType: "vsphere-distributed",
					},
				},
				PowerOffMode: vmopv1a1.VirtualMachinePowerOpModeHard,
				PowerState:   vmopv1a1.VirtualMachinePoweredOn,
				ReadinessProbe: &vmopv1a1.Probe{
					TCPSocket: &vmopv1a1.TCPSocketAction{
						Port: intstr.FromInt(6443),
						Host: "10.1.1.10",
					},
				},
				ResourcePolicyName: "tkg1",
				RestartMode:        vmopv1a1.VirtualMachinePowerOpModeHard,
				StorageClass:       "wcpglobal-storage-profile",
				SuspendMode:        vmopv1a1.VirtualMachinePowerOpModeHard,
				VmMetadata: &vmopv1a1.VirtualMachineMetadata{
					SecretName: "tkg1-pg4ct-mvqgx",
					Transport:  vmopv1a1.VirtualMachineMetadataCloudInitTransport,
				},
				Volumes: []vmopv1a1.VirtualMachineVolume{
					{
						Name: "my-volume",
						PersistentVolumeClaim: &vmopv1a1.PersistentVolumeClaimVolumeSource{
							PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
								ClaimName: "my-claim",
							},
						},
					},
				},
			},
			Status: vmopv1a1.VirtualMachineStatus{
				Phase: vmopv1a1.Unknown,
			},
		}

		spokeHubSpoke(g, &spoke, &vmopv1.VirtualMachine{})
	})

	t.Run("VirtualMachine spoke-hub-spoke with empty NetworkName and NetworkType", func(t *testing.T) {
		g := NewWithT(t)

		// Test the edge case where both NetworkName and NetworkType are empty strings.
		// This is valid in v1alpha1 and should not cause a nil pointer dereference.
		spoke := vmopv1a1.VirtualMachine{
			Spec: vmopv1a1.VirtualMachineSpec{
				ClassName: "best-effort-small",
				ImageName: "vmi-d5973af773e94c1d8",
				NetworkInterfaces: []vmopv1a1.VirtualMachineNetworkInterface{
					{
						NetworkName: "",
						NetworkType: "",
					},
				},
			},
			Status: vmopv1a1.VirtualMachineStatus{
				Phase: vmopv1a1.Unknown,
			},
		}

		spokeHubSpoke(g, &spoke, &vmopv1.VirtualMachine{})
	})

	t.Run("VirtualMachine spoke-hub-spoke with ExtraConfig", func(t *testing.T) {
		g := NewWithT(t)

		// This transport is really old and probably never used.
		spoke := vmopv1a1.VirtualMachine{
			Spec: vmopv1a1.VirtualMachineSpec{
				VmMetadata: &vmopv1a1.VirtualMachineMetadata{
					Transport:  vmopv1a1.VirtualMachineMetadataExtraConfigTransport,
					SecretName: "my-secret",
				},
			},
			Status: vmopv1a1.VirtualMachineStatus{
				Phase: vmopv1a1.Unknown,
			},
		}

		spokeHubSpoke(g, &spoke, &vmopv1.VirtualMachine{})
	})

	t.Run("VirtualMachine spoke-hub-spoke with ConfigMapName", func(t *testing.T) {
		g := NewWithT(t)

		spoke := vmopv1a1.VirtualMachine{
			Spec: vmopv1a1.VirtualMachineSpec{
				VmMetadata: &vmopv1a1.VirtualMachineMetadata{
					Transport:     vmopv1a1.VirtualMachineMetadataCloudInitTransport,
					ConfigMapName: "my-configMap",
				},
			},
			Status: vmopv1a1.VirtualMachineStatus{
				Phase: vmopv1a1.Unknown,
			},
		}

		spokeHubSpoke(g, &spoke, &vmopv1.VirtualMachine{})
	})

	t.Run("VirtualMachine spoke-hub with ConfigMapName", func(t *testing.T) {
		g := NewWithT(t)

		spoke := vmopv1a1.VirtualMachine{
			Spec: vmopv1a1.VirtualMachineSpec{
				VmMetadata: &vmopv1a1.VirtualMachineMetadata{
					Transport:     vmopv1a1.VirtualMachineMetadataCloudInitTransport,
					ConfigMapName: "my-configMap",
				},
			},
			Status: vmopv1a1.VirtualMachineStatus{
				Phase: vmopv1a1.Unknown,
			},
		}

		var hub vmopv1.VirtualMachine
		g.Expect(spoke.ConvertTo(&hub)).To(Succeed())
		anno := hub.GetAnnotations()
		g.Expect(anno).ToNot(BeNil())
		g.Expect(anno).Should(HaveKeyWithValue(vmopv1.V1alpha1ConfigMapTransportAnnotation, "true"))
	})

	t.Run("VirtualMachine hub-spoke-hub with spec.image", func(t *testing.T) {
		g := NewWithT(t)
		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image: &vmopv1.VirtualMachineImageRef{
					Kind: "VirtualMachineImage",
					Name: "vmi-123",
				},
				ClassName:    "my-class",
				StorageClass: "my-storage-class",
			},
		}
		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine spoke-hub with image name", func(t *testing.T) {

		t.Run("generation == 0", func(t *testing.T) {
			g := NewWithT(t)

			spoke := vmopv1a1.VirtualMachine{
				Spec: vmopv1a1.VirtualMachineSpec{
					ImageName: "vmi-123",
				},
			}

			var hub vmopv1.VirtualMachine
			g.Expect(spoke.ConvertTo(&hub)).To(Succeed())
			g.Expect(hub.Spec.Image).To(BeNil())
			g.Expect(hub.Spec.ImageName).To(Equal(spoke.Spec.ImageName))
		})

		t.Run("generation > 0", func(t *testing.T) {
			g := NewWithT(t)

			spoke := vmopv1a1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Generation: 1,
				},
				Spec: vmopv1a1.VirtualMachineSpec{
					ImageName: "vmi-123",
				},
			}

			var hub vmopv1.VirtualMachine
			g.Expect(spoke.ConvertTo(&hub)).To(Succeed())
			g.Expect(hub.Spec.Image).ToNot(BeNil())
			g.Expect(hub.Spec.Image.Kind).To(BeEmpty())
			g.Expect(hub.Spec.Image.Name).To(Equal(spoke.Spec.ImageName))
			g.Expect(hub.Spec.ImageName).To(Equal(spoke.Spec.ImageName))
		})
	})

	t.Run("VirtualMachine hub-spoke with empty image name", func(t *testing.T) {
		g := NewWithT(t)
		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image: &vmopv1.VirtualMachineImageRef{
					Kind: "VirtualMachineImage",
					Name: "vmi-123",
				},
			},
		}
		var spoke vmopv1a1.VirtualMachine
		g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
		g.Expect(spoke.Spec.ImageName).To(Equal("vmi-123"))
	})

	t.Run("VirtualMachine hub-spoke-hub with bios UUID", func(t *testing.T) {
		g := NewWithT(t)
		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				BiosUUID: "123",
			},
		}
		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine hub-spoke-hub with cloud-init instance ID", func(t *testing.T) {
		g := NewWithT(t)
		hub := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						InstanceID: "123",
					},
				},
			},
		}
		hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
	})

	t.Run("VirtualMachine status.storage", func(t *testing.T) {
		t.Run("hub-spoke-hub", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Status: vmopv1.VirtualMachineStatus{
					Storage: &vmopv1.VirtualMachineStorageStatus{
						Total: ptrOf(resource.MustParse("60Gi")),
						Requested: &vmopv1.VirtualMachineStorageStatusRequested{
							Disks: ptrOf(resource.MustParse("50Gi")),
						},
						Used: &vmopv1.VirtualMachineStorageStatusUsed{
							Disks: ptrOf(resource.MustParse("10Gi")),
							Other: ptrOf(resource.MustParse("10Gi")),
						},
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})
	})

	t.Run("VirtualMachine status.volumes", func(t *testing.T) {
		t.Run("hub-spoke-hub", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Status: vmopv1.VirtualMachineStatus{
					Volumes: []vmopv1.VirtualMachineVolumeStatus{
						{
							Name: "vol1",
							Type: vmopv1.VolumeTypeManaged,
						},
						{
							Name: "vol2",
							Type: vmopv1.VolumeTypeClassic,
						},
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})
		t.Run("hub-spoke", func(t *testing.T) {
			hub := vmopv1.VirtualMachine{
				Status: vmopv1.VirtualMachineStatus{
					Volumes: []vmopv1.VirtualMachineVolumeStatus{
						{
							Name: "vol1",
							Type: vmopv1.VolumeTypeManaged,
						},
						{
							Name: "vol2",
							Type: vmopv1.VolumeTypeClassic,
						},
					},
				},
			}

			expectedSpoke := vmopv1a1.VirtualMachine{
				Status: vmopv1a1.VirtualMachineStatus{
					Phase: vmopv1a1.Unknown,
					Volumes: []vmopv1a1.VirtualMachineVolumeStatus{
						{
							Name: "vol1",
						},
					},
				},
			}

			g := NewWithT(t)
			g.Expect(utilconversion.MarshalData(&hub, &expectedSpoke)).To(Succeed())

			var spoke vmopv1a1.VirtualMachine
			g.Expect(spoke.ConvertFrom(hub.DeepCopy())).To(Succeed())
			g.Expect(apiequality.Semantic.DeepEqual(spoke, expectedSpoke)).To(BeTrue(), cmp.Diff(spoke, expectedSpoke))
		})

		t.Run("spoke-hub", func(t *testing.T) {

			spoke := vmopv1a1.VirtualMachine{
				Status: vmopv1a1.VirtualMachineStatus{
					Volumes: []vmopv1a1.VirtualMachineVolumeStatus{
						{
							Name: "vol1",
						},
					},
				},
			}

			expectedHub := vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Annotations: map[string]string{},
				},
				Status: vmopv1.VirtualMachineStatus{
					Volumes: []vmopv1.VirtualMachineVolumeStatus{
						{
							Name: "vol1",
							Type: vmopv1.VolumeTypeManaged,
						},
					},
				},
			}

			g := NewWithT(t)
			var hub vmopv1.VirtualMachine
			g.Expect(spoke.ConvertTo(&hub)).To(Succeed())
			g.Expect(apiequality.Semantic.DeepEqual(hub, expectedHub)).To(BeTrue(), cmp.Diff(hub, expectedHub))
		})
	})

	t.Run("VirtualMachine and spec.crypto", func(t *testing.T) {

		t.Run("hub-spoke-hub", func(t *testing.T) {

			t.Run("spec.crypto is nil", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{}
				hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
			})

			t.Run("spec.crypto is empty", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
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
				hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
			})

			t.Run("spec.crypto.useDefaultKeyProvider is &true", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							UseDefaultKeyProvider: &[]bool{true}[0],
						},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
			})

			t.Run("spec.crypto.useDefaultKeyProvider is &false", func(t *testing.T) {
				g := NewWithT(t)
				hub := vmopv1.VirtualMachine{
					Spec: vmopv1.VirtualMachineSpec{
						Crypto: &vmopv1.VirtualMachineCryptoSpec{
							UseDefaultKeyProvider: &[]bool{false}[0],
						},
					},
				}
				hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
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
				hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
			})
		})
	})

	t.Run("VirtualMachine pauseAnnotation rename", func(t *testing.T) {
		t.Run("VirtualMachine hub-spoke-hub after pauseAnnotation rename", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Annotations: map[string]string{vmopv1.PauseAnnotation: "true"},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("VirtualMachine hub-spoke-hub with advanced config fields", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					Advanced: &vmopv1.VirtualMachineAdvancedSpec{
						ChangeBlockTracking:                ptrOf(true),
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
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("VirtualMachine hub-spoke-hub with NIC advanced fields", func(t *testing.T) {
			g := NewWithT(t)
			ctxPerDev := vmopv1.TxContextThreadingModePerDevice
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					Network: &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name:        "eth0",
								Type:        vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
								VNUMANodeID: ptrOf(int32(1)),
								VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
									UPTv2Enabled: ptrOf(true),
									CtxPerDev:    &ctxPerDev,
								},
								AdvancedProperties: []vmopv1common.KeyValuePair{
									{Key: "test-key", Value: "test-val"},
								},
							},
						},
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("VirtualMachine hub-spoke-hub with legacy NIC type", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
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
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("spec.resources.size", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					Resources: &vmopv1.VirtualMachineResourcesSpec{
						Size: &vmopv1.VirtualMachineResourceQuantity{
							CPU:    ptrOf(resource.MustParse("4")),
							Memory: ptrOf(resource.MustParse("8Gi")),
						},
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("spec.resources.requests", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					Resources: &vmopv1.VirtualMachineResourcesSpec{
						Requests: &vmopv1.VirtualMachineResourceQuantity{
							CPU:    ptrOf(resource.MustParse("2000")),
							Memory: ptrOf(resource.MustParse("4Gi")),
						},
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("spec.resources.limits", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					Resources: &vmopv1.VirtualMachineResourcesSpec{
						Limits: &vmopv1.VirtualMachineResourceQuantity{
							CPU:    ptrOf(resource.MustParse("4000")),
							Memory: ptrOf(resource.MustParse("8Gi")),
						},
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("spec.resources full", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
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
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("spec.cpuAdvanced full", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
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
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("spec.memoryAdvanced full", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				Spec: vmopv1.VirtualMachineSpec{
					MemoryAdvanced: &vmopv1.VirtualMachineMemoryAdvancedSpec{
						HotAddEnabled:          ptrOf(true),
						ReservationLockedToMax: ptrOf(true),
					},
				},
			}
			hubSpokeHub(g, &hub, &vmopv1a1.VirtualMachine{})
		})

		t.Run("VirtualMachine hub-spoke pauseAnnotation rename", func(t *testing.T) {
			g := NewWithT(t)
			hub := vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Annotations: map[string]string{vmopv1.PauseAnnotation: "true"},
				},
			}

			var spoke vmopv1a1.VirtualMachine
			g.Expect(spoke.ConvertFrom(&hub)).To(Succeed())
			anno := hub.GetAnnotations()
			g.Expect(anno).ToNot(BeNil())
			g.Expect(anno).Should(HaveKeyWithValue(vmopv1a1.PauseAnnotation, "true"))
			g.Expect(anno).ShouldNot(HaveKey(vmopv1.PauseAnnotation))
		})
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

		spoke := &vmopv1a1.VirtualMachine{}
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

		spoke := &vmopv1a1.VirtualMachine{}
		g.Expect(spoke.ConvertFrom(hub)).To(Succeed())

		after := &vmopv1.VirtualMachine{}
		g.Expect(spoke.ConvertTo(after)).To(Succeed())
		g.Expect(after.Status.Affinity).To(BeNil())
	})
}
