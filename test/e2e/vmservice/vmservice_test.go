// Copyright (c) 2020-2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package vmservicee2e

import (
	"context"

	. "github.com/onsi/ginkgo/v2"

	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/backuprestore"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/computepolicies"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/devops"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/environmentbrowser"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/flexvmclasses"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/persistentvolumeclaim"
	tagcr "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/tag"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/viadmin"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/virtualmachinereplicaset"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice/virtualmachineservice"
)

var _ = Describe("Testing VM Services", Label("devops"), Label("viadmin"), Label("virtualmachine"), Label("vmservice"), func() {
	Context("FLEX-VM-CLASSES", Label(flexvmclasses.FeatureLabel), func() {
		// Each spec registers its own BeforeEach, so give each one its own
		// container; otherwise a BeforeEach that skips (such as the staged
		// upgrade one) would apply to every sibling.
		Context("VM-API", func() {
			flexvmclasses.VMAPISpec(context.TODO(), func() flexvmclasses.SpecInput {
				return flexvmclasses.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})
	})
	Context("VI-ADMIN-VM-CLASS", func() {
		viadmin.VIAdminVMClassSpec(context.TODO(), func() viadmin.VIAdminVMClassSpecInput {
			return viadmin.VIAdminVMClassSpecInput{
				ClusterProxy: svClusterProxy,
				Config:       config,
				WCPClient:    wcpClient,
			}
		})
	})

	Context("VI-ADMIN-CL", func() {
		viadmin.VIAdminCLSpec(context.TODO(), func() viadmin.VIAdminCLSpecInput {
			return viadmin.VIAdminCLSpecInput{
				ClusterProxy:   svClusterProxy,
				Config:         config,
				WCPClient:      wcpClient,
				ArtifactFolder: artifactFolder,
				SkipCleanup:    skipCleanup,
			}
		})
	})

	Context("VI-ADMIN-NS-ROLE", func() {
		viadmin.VIAdminNamespaceRoleSpec(context.TODO(), func() viadmin.VIAdminNamespaceRoleSpecInput {
			return viadmin.VIAdminNamespaceRoleSpecInput{
				ClusterProxy:   svClusterProxy,
				Config:         config,
				WCPClient:      wcpClient,
				ArtifactFolder: artifactFolder,
				SkipCleanup:    skipCleanup,
			}
		})
	})

	Context("VI-ADMIN-RegisterVM", func() {
		viadmin.VIAdminRegisterVMSpec(context.TODO(), func() viadmin.VIAdminRegisterVMSpecInput {
			return viadmin.VIAdminRegisterVMSpecInput{
				ClusterProxy:     svClusterProxy,
				Config:           config,
				WCPClient:        wcpClient,
				WCPNamespaceName: wcpNamespaceName,
				LinuxVMName:      linuxVMName,
			}
		})
	})

	// Backup and restore with a real Veeam Backup & Replication server. These
	// tests run only in the dedicated "backup-restore" suite; every other
	// suite's label filter excludes this label.
	//
	// TODO: Temporarily disabled (marked pending via XContext). Change back to
	// Context to re-enable the vm-operator-e2e-backuprestore-vds suite.
	Context("BACKUP-RESTORE", Label("backup-restore"), func() {
		backuprestore.VeeamBackupRestoreSpec(context.TODO(), func() backuprestore.SpecInput {
			return backuprestore.SpecInput{
				ClusterProxy:     svClusterProxy,
				Config:           config,
				WCPClient:        wcpClient,
				WCPNamespaceName: wcpNamespaceName,
			}
		})
	})

	Context("VI-ADMIN-STORAGE-POLICY", func() {
		viadmin.VIAdminStoragePolicySpec(context.TODO(), func() viadmin.VIAdminStoragePolicySpecInput {
			return viadmin.VIAdminStoragePolicySpecInput{
				ClusterProxy: svClusterProxy,
				Config:       config,
			}
		})
	})

	Context("DEVOPS-NS", func() {
		devops.DevOpsSpec(context.TODO(), func() devops.DevOpsSpecInput {
			return devops.DevOpsSpecInput{
				ClusterProxy:     svClusterProxy,
				Config:           config,
				WCPClient:        wcpClient,
				WCPNamespaceName: wcpNamespaceName,
				LinuxVMName:      linuxVMName,
			}
		})
	})

	Context("VIRTUAL-MACHINE", func() {
		Context("VM-LCM", func() {
			virtualmachine.VMSpec(context.TODO(), func() virtualmachine.VMSpecInput {
				return virtualmachine.VMSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
					LinuxVMName:      linuxVMName,
				}
			})
		})

		Context("VM-LONGEVITY", func() {
			virtualmachine.VMLongevitySpec(context.TODO(), func() virtualmachine.VMLongevityInput {
				return virtualmachine.VMLongevityInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		// Introduce vGPU in the context description so that we can skip vGPU related tests in TEST_SKIP

		Context("VM-GUEST-CUSTOMIZATION", func() {
			virtualmachine.VMGOSCSpec(context.TODO(), func() virtualmachine.VMGOSCSpecInput {
				return virtualmachine.VMGOSCSpecInput{
					ClusterProxy:              svClusterProxy,
					Config:                    config,
					WCPClient:                 wcpClient,
					ArtifactFolder:            artifactFolder,
					WCPNamespaceName:          wcpNamespaceName,
					LinuxVMName:               linuxVMName,
					WindowsServerVMName:       windowsServerVMName,
					WindowsInlineServerVMName: windowsInlineServerVMName,
				}
			})
		})

		Context("VM-MULTIPLE-CLUSTER", func() {
			virtualmachine.VMMultipleClusterSpec(context.TODO(), func() virtualmachine.VMMultipleClusterInput {
				return virtualmachine.VMMultipleClusterInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-PUBLISH-REQUEST", func() {
			virtualmachine.VMPublishRequestSpec(context.TODO(), func() virtualmachine.VMPublishRequestSpecInput {
				return virtualmachine.VMPublishRequestSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
					LinuxVMName:      linuxVMName,
				}
			})
		})

		Context("VM-GROUP-PUBLISH-REQUEST", func() {
			virtualmachine.VMGroupPublishRequestSpec(context.TODO(), func() virtualmachine.VMGroupPublishRequestSpecInput {
				return virtualmachine.VMGroupPublishRequestSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-WEB-CONSOLE-REQUEST", func() {
			virtualmachine.VMWebConsoleRequestSpec(context.TODO(), func() virtualmachine.VMWebConsoleRequestSpecInput {
				return virtualmachine.VMWebConsoleRequestSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
					LinuxVMName:      linuxVMName,
				}
			})
		})

		Context("VM-VPC", func() {
			virtualmachine.VMVPCSpec(context.TODO(), func() virtualmachine.VMVPCSpecInput {
				return virtualmachine.VMVPCSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-ENCRYPTION", func() {
			virtualmachine.VMEncryptionSpec(context.TODO(), func() virtualmachine.VMEncryptionInput {
				return virtualmachine.VMEncryptionInput{
					ClusterProxy:   svClusterProxy,
					Config:         config,
					WCPClient:      wcpClient,
					ArtifactFolder: artifactFolder,
				}
			})
		})

		Context("VM-NETWORKING", func() {
			virtualmachine.VMNetworkSpec(context.TODO(), func() virtualmachine.VMNetworkSpecInput {
				return virtualmachine.VMNetworkSpecInput{
					SkipCleanup:      skipCleanup,
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-GROUP", func() {
			virtualmachine.VMGroupSpec(context.TODO(), func() virtualmachine.VMGroupSpecInput {
				return virtualmachine.VMGroupSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-HOSTLOCAL-STORAGE", func() {
			virtualmachine.VMHostLocalStorageSpec(context.TODO(), func() virtualmachine.VMHostLocalStorageSpecInput {
				return virtualmachine.VMHostLocalStorageSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-SNAPSHOT", func() {
			virtualmachine.VMSnapshotSpec(context.TODO(), func() virtualmachine.VMSnapshotSpecInput {
				return virtualmachine.VMSnapshotSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-HARDWARE", func() {
			virtualmachine.VMHardwareSpec(context.TODO(), func() virtualmachine.VMHardwareSpecInput {
				return virtualmachine.VMHardwareSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("FLEX-VM-CLASSES", Label(flexvmclasses.FeatureLabel), func() {
			input := func() flexvmclasses.SpecInput {
				return flexvmclasses.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					WCPNamespaceName: wcpNamespaceName,
				}
			}
			// Each spec registers its own BeforeEach, so give each one its own
			// container; otherwise the staged upgrade BeforeEach (which skips
			// when FLEX_UPGRADE_PHASE is unset) would apply to every sibling.
			Context("CLASS-RESOURCES", func() {
				flexvmclasses.ClassResourcesSpec(context.TODO(), input)
			})
			Context("CLASS-SCHEMA", func() {
				flexvmclasses.ClassSchemaSpec(context.TODO(), input)
			})
			Context("CLASS-DEVICES", func() {
				flexvmclasses.ClassDevicesSpec(context.TODO(), input)
			})
			Context("CLASS-STATUS", func() {
				flexvmclasses.ClassStatusSpec(context.TODO(), input)
			})
			Context("STAGED-UPGRADE", func() {
				flexvmclasses.UpgradeSpec(context.TODO(), input)
			})
		})

		Context("ENVIRONMENT-BROWSER", func() {
			environmentbrowser.Spec(context.TODO(), func() environmentbrowser.SpecInput {
				return environmentbrowser.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-EVICTION-POLICY", func() {
			computepolicies.Spec(context.TODO(), func() computepolicies.SpecInput {
				return computepolicies.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("CONTROLLED-REBALANCING-POLICY", func() {
			computepolicies.ControlledRebalancingSpec(context.TODO(), func() computepolicies.SpecInput {
				return computepolicies.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-LOCATION", func() {
			virtualmachine.VMLocationSpec(context.TODO(), func() virtualmachine.VMLocationSpecInput {
				return virtualmachine.VMLocationSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-SET-RESOURCE-POLICY", func() {
			virtualmachine.VMSetResourcePolicySpec(context.TODO(), func() virtualmachine.VMSetResourcePolicySpecInput {
				return virtualmachine.VMSetResourcePolicySpecInput{
					ClusterProxy:   svClusterProxy,
					Config:         config,
					ArtifactFolder: artifactFolder,
				}
			})
		})

		Context("VM-EXTRACONFIG", func() {
			virtualmachine.VMExtraConfigSpec(context.TODO(), func() virtualmachine.VMExtraConfigSpecInput {
				return virtualmachine.VMExtraConfigSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-BLOB-CACHE", func() {
			virtualmachine.VMBlobCacheSpec(context.TODO(), func() virtualmachine.VMSpecInput {
				return virtualmachine.VMSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
					LinuxVMName:      linuxVMName,
				}
			})
		})

		Context("VM-FASTDEPLOY", func() {
			virtualmachine.VMFastDeployDisksSpec(context.TODO(), func() virtualmachine.VMFastDeployDisksSpecInput {
				return virtualmachine.VMFastDeployDisksSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-COMPUTE-CONFIG", func() {
			virtualmachine.VMComputeConfigSpec(context.TODO(), func() virtualmachine.VMComputeConfigSpecInput {
				return virtualmachine.VMComputeConfigSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("TAG-CR", func() {
			tagcr.Spec(context.TODO(), func() tagcr.SpecInput {
				return tagcr.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("PVC-INSTANCE-STORAGE-WEBHOOK", func() {
			persistentvolumeclaim.Spec(context.TODO(), func() persistentvolumeclaim.SpecInput {
				return persistentvolumeclaim.SpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPNamespaceName: wcpNamespaceName,
					StorageClassName: config.InfraConfig.ManagementClusterConfig.Resources.StorageClassName,
				}
			})
		})

		Context("VM-NIC-UNIT-NUMBERS", func() {
			virtualmachine.VMNICUnitNumbersSpec(context.TODO(), func() virtualmachine.VMNICUnitNumbersSpecInput {
				return virtualmachine.VMNICUnitNumbersSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					ArtifactFolder:   artifactFolder,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})

		Context("VM-NIC-EXTRA-CONFIG", func() {
			virtualmachine.VMNICExtraConfigSpec(context.TODO(), func() virtualmachine.VMNICExtraConfigSpecInput {
				return virtualmachine.VMNICExtraConfigSpecInput{
					ClusterProxy:     svClusterProxy,
					Config:           config,
					WCPClient:        wcpClient,
					ArtifactFolder:   artifactFolder,
					SkipCleanup:      skipCleanup,
					WCPNamespaceName: wcpNamespaceName,
				}
			})
		})
	})

	Context("VIRTUAL-MACHINE-REPLICASET", func() {
		virtualmachinereplicaset.Spec(context.TODO(), func() virtualmachinereplicaset.SpecInput {
			return virtualmachinereplicaset.SpecInput{
				ClusterProxy:     svClusterProxy,
				Config:           config,
				ArtifactFolder:   artifactFolder,
				WCPNamespaceName: wcpNamespaceName,
			}
		})
	})

	Context("VIRTUAL-MACHINE-SERVICE", func() {
		virtualmachineservice.VirtualMachineServiceSpec(context.TODO(), func() virtualmachineservice.SpecInput {
			return virtualmachineservice.SpecInput{
				ClusterProxy:     svClusterProxy,
				Config:           config,
				ArtifactFolder:   artifactFolder,
				WCPNamespaceName: wcpNamespaceName,
			}
		})
	})
})
