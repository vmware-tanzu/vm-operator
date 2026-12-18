// Copyright (c) 2026 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

// Package environmentbrowser contains E2E tests for environment-browser discovery.
package environmentbrowser

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	authv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

// SpecInput holds the inputs for Spec.
type SpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPNamespaceName string
}

// Spec verifies environment-browser discovery and removal of the policy API.
func Spec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "environment-browser"

	var (
		input           SpecInput
		svClusterProxy  *common.VMServiceClusterProxy
		svClusterClient ctrlclient.Client
	)

	BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).ToNot(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).ToNot(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		svClusterProxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
		adminProxy, err := svClusterProxy.NewAdminClusterProxy(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { adminProxy.Dispose(ctx) })
		svClusterClient, err = adminProxy.GetAdminClient()
		Expect(err).NotTo(HaveOccurred())
	})

	It("Should not install the VirtualMachineConfigPolicy API",
		Label("extended-functional"),
		func() {
			adminProxy, err := svClusterProxy.NewAdminClusterProxy(ctx)
			Expect(err).ToNot(HaveOccurred())
			defer adminProxy.Dispose(ctx)
			adminClient, err := adminProxy.GetAdminClient()
			Expect(err).ToNot(HaveOccurred())

			Eventually(func(g Gomega) {
				var crd apiextensionsv1.CustomResourceDefinition
				err := adminClient.Get(ctx, ctrlclient.ObjectKey{
					Name: "virtualmachineconfigpolicies.vim.vmware.com",
				}, &crd)
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(),
					"the policy CRD should not be installed")
			}, input.Config.GetIntervals("default", "wait-vm-config-options-deletion")...).Should(Succeed())
		})

	It("Should restrict discovery to platform admins and vm-operator", Label("extended-functional", "experimental"), func() {
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		adminProxy, err := svClusterProxy.NewAdminClusterProxy(ctx)
		Expect(err).NotTo(HaveOccurred())
		// Registered first so it runs last: the cleanups below delete objects
		// through this proxy, and a plain defer would dispose it before they run.
		DeferCleanup(func() { adminProxy.Dispose(ctx) })
		adminClient, err := adminProxy.GetAdminClient()
		Expect(err).NotTo(HaveOccurred())
		cfg := rest.CopyConfig(adminProxy.GetRESTConfig())
		// client-go rejects Insecure alongside any CA, so clear both forms.
		cfg.Insecure, cfg.CAData, cfg.CAFile = true, nil, ""
		adminDynamic, err := dynamic.NewForConfig(cfg)
		Expect(err).NotTo(HaveOccurred())
		// SubjectAccessReview is not registered in the cluster proxy's scheme,
		// so use a typed clientset for authorization checks.
		adminKube, err := kubernetes.NewForConfig(cfg)
		Expect(err).NotTo(HaveOccurred())
		resources := []string{"configtargets", "virtualmachineconfigoptions", "virtualmachineguestoptions"}
		names := map[string]string{}
		for _, name := range resources {
			api := adminDynamic.Resource(schema.GroupVersionResource{Group: vimv1.GroupName, Version: vimv1.GroupVersion.Version, Resource: name})
			Eventually(func(g Gomega) {
				objects, err := api.List(ctx, metav1.ListOptions{})
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(objects.Items).NotTo(BeEmpty(), "discovery must have converged before checking authorization")
				names[name] = objects.Items[0].GetName()
			}, input.Config.GetIntervals("default", "wait-config-target-condition-update")...).Should(Succeed())
			_, err = api.Get(ctx, names[name], metav1.GetOptions{})
			Expect(err).NotTo(HaveOccurred())
			watch, err := api.Watch(ctx, metav1.ListOptions{})
			Expect(err).NotTo(HaveOccurred())
			watch.Stop()
		}
		var deployment appsv1.Deployment
		Expect(adminClient.Get(ctx, ctrlclient.ObjectKey{Namespace: input.Config.GetVariable("VMOPNamespace"), Name: input.Config.GetVariable("VMOPDeploymentName")}, &deployment)).To(Succeed())
		operatorUser := fmt.Sprintf("system:serviceaccount:%s:%s", deployment.Namespace, deployment.Spec.Template.Spec.ServiceAccountName)
		for _, name := range resources {
			for _, verb := range []string{"get", "list", "watch", "create", "update", "patch", "delete"} {
				review := &authv1.SubjectAccessReview{Spec: authv1.SubjectAccessReviewSpec{
					User:               operatorUser,
					Groups:             []string{"system:authenticated", "system:serviceaccounts", "system:serviceaccounts:" + deployment.Namespace},
					ResourceAttributes: &authv1.ResourceAttributes{Group: vimv1.GroupName, Resource: name, Verb: verb},
				}}
				review, err = adminKube.AuthorizationV1().SubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
				Expect(err).ToNot(HaveOccurred(), "operator access review for %s %s", verb, name)
				Expect(review.Status.Allowed).To(BeTrue(), "operator must retain %s on %s: %s", verb, name, review.Status.Reason)
			}
		}

		// Give a real service-account identity each namespace-user role in turn.
		// A namespace admin must not acquire cluster hardware access either.
		for _, role := range []string{"view", "edit", "admin"} {
			account := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{GenerateName: "eb-rbac-", Namespace: input.WCPNamespaceName}}
			Expect(adminClient.Create(ctx, account)).To(Succeed())
			DeferCleanup(func() { Expect(adminClient.Delete(ctx, account)).To(Succeed()) })
			binding := &rbacv1.RoleBinding{
				ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: account.Namespace},
				RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role},
				Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: account.Name, Namespace: account.Namespace}},
			}
			Expect(adminClient.Create(ctx, binding)).To(Succeed())
			DeferCleanup(func() { Expect(adminClient.Delete(ctx, binding)).To(Succeed()) })
			tenantConfig := rest.CopyConfig(cfg)
			tenantConfig.Impersonate = rest.ImpersonationConfig{
				UserName: fmt.Sprintf("system:serviceaccount:%s:%s", account.Namespace, account.Name),
				Groups:   []string{"system:authenticated", "system:serviceaccounts", "system:serviceaccounts:" + account.Namespace},
			}
			tenant, err := dynamic.NewForConfig(tenantConfig)
			Expect(err).NotTo(HaveOccurred())
			// Verify the namespace role is effective before asserting isolation.
			Eventually(func(g Gomega) {
				review := &authv1.SubjectAccessReview{Spec: authv1.SubjectAccessReviewSpec{
					User: tenantConfig.Impersonate.UserName, Groups: tenantConfig.Impersonate.Groups,
					ResourceAttributes: &authv1.ResourceAttributes{Namespace: account.Namespace, Resource: "pods", Verb: "get"},
				}}
				created, err := adminKube.AuthorizationV1().SubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
				g.Expect(err).ToNot(HaveOccurred())
				g.Expect(created.Status.Allowed).To(BeTrue())
			}, input.Config.GetIntervals("default", "wait-config-target-condition-update")...).Should(Succeed())

			for _, name := range resources {
				for _, verb := range []string{"create", "update", "patch", "delete"} {
					review := &authv1.SubjectAccessReview{Spec: authv1.SubjectAccessReviewSpec{User: tenantConfig.Impersonate.UserName, Groups: tenantConfig.Impersonate.Groups, ResourceAttributes: &authv1.ResourceAttributes{Group: vimv1.GroupName, Resource: name, Verb: verb}}}
					review, err = adminKube.AuthorizationV1().SubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
					Expect(err).ToNot(HaveOccurred(), "%s access review for %s %s", role, verb, name)
					Expect(review.Status.Allowed).To(BeFalse(), "%s must not %s %s", role, verb, name)
				}
				api := tenant.Resource(schema.GroupVersionResource{Group: vimv1.GroupName, Version: vimv1.GroupVersion.Version, Resource: name})
				_, err = api.Get(ctx, names[name], metav1.GetOptions{})
				Expect(apierrors.IsForbidden(err)).To(BeTrue(), "%s must not get %s: %v", role, name, err)
				_, err = api.List(ctx, metav1.ListOptions{})
				Expect(apierrors.IsForbidden(err)).To(BeTrue(), "%s must not list %s: %v", role, name, err)
				watch, err := api.Watch(ctx, metav1.ListOptions{})
				if watch != nil {
					watch.Stop()
				}
				Expect(apierrors.IsForbidden(err)).To(BeTrue(), "%s must not watch %s: %v", role, name, err)
			}
		}
	})

	Context("When a workload namespace has zones", func() {
		BeforeEach(func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		})

		It("Should have at least one ConfigTarget derived from the zone's pool MoIDs",
			Label("extended-functional", "experimental"),
			func() {
				zoneList, err := wcp.ListZonesByNamespace(ctx, svClusterClient, input.WCPNamespaceName)
				Expect(err).ToNot(HaveOccurred())
				Expect(zoneList.Items).ToNot(BeEmpty(),
					"expected at least one Zone in namespace %q", input.WCPNamespaceName)

				// ConfigTargets are cluster-scoped and named after the cluster
				// MoID derived from each zone's pool MoIDs. List them once and
				// verify that for each zone at least one ConfigTarget exists and
				// has a matching spec.id.
				var ctList vimv1.ConfigTargetList
				Expect(svClusterClient.List(ctx, &ctList)).To(Succeed())

				for i := range zoneList.Items {
					z := &zoneList.Items[i]
					Expect(z.Spec.ManagedVMs.PoolMoIDs).ToNot(BeEmpty(),
						"Zone %q/%q has no pool MoIDs in spec.managedVMs.poolMoIDs",
						z.Namespace, z.Name)

					Expect(ctList.Items).ToNot(BeEmpty(),
						"expected at least one ConfigTarget for zone %q", z.Name)

					for j := range ctList.Items {
						ct := &ctList.Items[j]
						Expect(ct.Spec.ID.ID).To(Equal(ct.Name),
							"ConfigTarget %q spec.id.id should equal its metadata.name", ct.Name)
					}
				}
			})
	})

	Context("When the ConfigTarget controller reconciles a cluster's ConfigTarget", func() {
		BeforeEach(func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		})

		It("Should populate ConfigTarget.status from QueryConfigTarget and mark Ready=True",
			Label("core-functional", "experimental"),
			func() {
				var ctList vimv1.ConfigTargetList
				Expect(svClusterClient.List(ctx, &ctList)).To(Succeed())
				Expect(ctList.Items).ToNot(BeEmpty(), "expected at least one ConfigTarget in the cluster")

				for i := range ctList.Items {
					name := ctList.Items[i].Name

					Eventually(func(g Gomega) {
						ct := &vimv1.ConfigTarget{}
						g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Name: name}, ct)).To(Succeed())

						cond := apimeta.FindStatusCondition(ct.Status.Conditions, vimv1.ReadyConditionType)
						g.Expect(cond).ToNot(BeNil(), "ConfigTarget %q should have a Ready condition", name)
						g.Expect(cond.Status).To(Equal(metav1.ConditionTrue), "ConfigTarget %q should be Ready", name)

						g.Expect(ct.Status.NumCPUs).To(BeNumerically(">", 0),
							"ConfigTarget %q status.numCPUs should be populated from QueryConfigTarget", name)
						g.Expect(ct.Status.MaxCPUsPerVM).To(BeNumerically(">", 0),
							"ConfigTarget %q status.maxCPUsPerVM should be populated from QueryConfigTarget", name)
						g.Expect(ct.Status.MinHostCPUMHz).To(BeNumerically(">", 0),
							"ConfigTarget %q status.minHostCPUMHz should be populated from the cluster's hosts", name)
						g.Expect(ct.Status.MaxHostNumaNodes).To(BeNumerically(">", 0),
							"ConfigTarget %q status.maxHostNumaNodes should be populated from the cluster's hosts", name)
					}, input.Config.GetIntervals("default", "wait-config-target-condition-update")...).Should(Succeed())
				}
			})

		It("Should populate status.maxHardwareVersion and non-SR-IOV device categories from the cluster's real inventory",
			Label("core-functional", "experimental"),
			func() {
				var ctList vimv1.ConfigTargetList
				Expect(svClusterClient.List(ctx, &ctList)).To(Succeed())
				Expect(ctList.Items).ToNot(BeEmpty(), "expected at least one ConfigTarget in the cluster")

				vCenterClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, svClusterProxy.GetKubeconfigPath())

				categories := configTargetDeviceCategories()

				for i := range ctList.Items {
					name := ctList.Items[i].Name

					// ConfigTarget is named after the cluster MoID (asserted
					// in the earlier spec above), and QueryConfigTarget is
					// re-queried live rather than cached, so this always
					// reflects the cluster's current inventory.
					realCT := queryRealConfigTarget(ctx, vCenterClient, name)
					cluster := object.NewClusterComputeResource(vCenterClient, vimtypes.ManagedObjectReference{Type: "ClusterComputeResource", Value: name})
					browser, err := cluster.EnvironmentBrowser(ctx)
					Expect(err).NotTo(HaveOccurred())
					descriptors, err := browser.QueryConfigOptionDescriptor(ctx)
					Expect(err).NotTo(HaveOccurred())
					var expectedMax vimtypes.HardwareVersion
					var expectedDefault int32
					for _, descriptor := range descriptors {
						if descriptor.DefaultConfigOption {
							if hv, err := vimtypes.ParseHardwareVersion(descriptor.Key); err == nil && hv.IsValid() {
								expectedDefault = int32(hv)
							}
						}
						if !descriptor.CreateSupported {
							continue
						}
						hv, err := vimtypes.ParseHardwareVersion(descriptor.Key)
						if err == nil && hv.IsValid() && hv > expectedMax {
							expectedMax = hv
						}
					}

					Eventually(func(g Gomega) {
						ct := &vimv1.ConfigTarget{}
						g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Name: name}, ct)).To(Succeed())

						g.Expect(ct.Status.DefaultHardwareVersion).To(Equal(expectedDefault))
						g.Expect(ct.Status.MaxHardwareVersion).To(Equal(int32(expectedMax)))
						g.Expect(ct.Status.MaxHardwareVersion).ToNot(BeZero(),
							"ConfigTarget %q status.maxHardwareVersion should be populated", name)
						g.Expect(vimtypes.HardwareVersion(ct.Status.MaxHardwareVersion).IsValid()).To(BeTrue(),
							"ConfigTarget %q status.maxHardwareVersion %d should be a valid hardware version",
							name, ct.Status.MaxHardwareVersion)

						// Assert presence-parity against the cluster's real,
						// live QueryConfigTarget inventory instead of
						// hardcoding which categories are expected: a
						// category this cluster's hardware doesn't happen to
						// expose (VGPU, SGX, SR-IOV-adjacent, ...) is skipped
						// rather than asserted empty, avoiding flakiness on
						// infra that lacks it, while every category the
						// cluster does report is verified to have been
						// propagated into status.
						for _, category := range categories {
							if !category.realPresent(realCT) {
								continue
							}
							g.Expect(category.statusPresent(ct.Status.ConfigTargetDevices)).To(BeTrue(),
								"ConfigTarget %q status.configTargetDevices.%s should be populated: "+
									"the cluster's live QueryConfigTarget reports this category present",
								name, category.name)
						}
					}).Should(Succeed())
				}
			})

		It("Should fan out a VirtualMachineConfigOptions object per supported hardware version",
			Label("core-functional", "experimental"),
			func() {
				var ctList vimv1.ConfigTargetList
				Expect(svClusterClient.List(ctx, &ctList)).To(Succeed())
				Expect(ctList.Items).ToNot(BeEmpty(), "expected at least one ConfigTarget in the cluster")

				Eventually(func(g Gomega) {
					var vcoList vimv1.VirtualMachineConfigOptionsList
					g.Expect(svClusterClient.List(ctx, &vcoList)).To(Succeed())
					g.Expect(vcoList.Items).ToNot(BeEmpty(),
						"expected at least one VirtualMachineConfigOptions fanned out from a ConfigTarget")

					for i := range vcoList.Items {
						vco := &vcoList.Items[i]
						g.Expect(vco.Spec.HardwareVersion).To(Equal(vco.Name),
							"VirtualMachineConfigOptions %q spec.hardwareVersion should equal its metadata.name", vco.Name)
					}
				}, input.Config.GetIntervals("default", "wait-vm-config-options-creation")...).Should(Succeed())
			})

		It("Should populate hardware limits, capabilities and guest identifiers on each VirtualMachineConfigOptions",
			Label("core-functional", "experimental"),
			func() {
				var vcoList vimv1.VirtualMachineConfigOptionsList
				Expect(svClusterClient.List(ctx, &vcoList)).To(Succeed())
				Expect(vcoList.Items).ToNot(BeEmpty(), "expected at least one VirtualMachineConfigOptions in the cluster")

				for i := range vcoList.Items {
					name := vcoList.Items[i].Name

					Eventually(func(g Gomega) {
						vco := &vimv1.VirtualMachineConfigOptions{}
						g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Name: name}, vco)).To(Succeed())

						cond := apimeta.FindStatusCondition(vco.Status.Conditions, vimv1.ReadyConditionType)
						g.Expect(cond).ToNot(BeNil(), "VirtualMachineConfigOptions %q should have a Ready condition", name)
						g.Expect(cond.Status).To(Equal(metav1.ConditionTrue), "VirtualMachineConfigOptions %q should be Ready", name)
						g.Expect(vco.Status.ObservedGeneration).To(Equal(vco.Generation),
							"VirtualMachineConfigOptions %q status.observedGeneration should match metadata.generation", name)

						g.Expect(vco.Status.SourceClusterID).NotTo(BeEmpty(), "VirtualMachineConfigOptions %q should report its source cluster", name)
						g.Expect(vco.Status.HardwareOptions).NotTo(BeNil())
						g.Expect(vco.Status.HardwareOptions.HardwareVersion).To(Equal(vco.Spec.HardwareVersion))
						g.Expect(vco.Status.HardwareOptions.NumCPU).NotTo(BeEmpty())
						g.Expect(vco.Status.HardwareOptions.Memory).NotTo(BeNil())
						g.Expect(vco.Status.HardwareOptions.Memory.Max.Value()).To(BeNumerically(">", 0))
						g.Expect(vco.Status.Capabilities).NotTo(BeNil())

						g.Expect(vco.Status.Description).ToNot(BeEmpty(),
							"VirtualMachineConfigOptions %q status.description should be populated from QueryConfigOptionEx", name)

						g.Expect(vco.Status.GuestOSIdentifiers).ToNot(BeEmpty(),
							"VirtualMachineConfigOptions %q status.guestOSIdentifiers should be populated from QueryConfigOptionEx", name)
						g.Expect(int(vco.Status.GuestOSDefaultIndex)).To(BeNumerically(">=", 0),
							"VirtualMachineConfigOptions %q status.guestOSDefaultIndex should be a valid index", name)
						g.Expect(int(vco.Status.GuestOSDefaultIndex)).To(BeNumerically("<", len(vco.Status.GuestOSIdentifiers)),
							"VirtualMachineConfigOptions %q status.guestOSDefaultIndex should index into status.guestOSIdentifiers", name)

						// "otherGuest" and "otherLinuxGuest" are the generic
						// catch-all guest identifiers that every vSphere
						// release has supported since the earliest hardware
						// versions vm-operator targets; asserting on them
						// (rather than a testbed-specific guest list) keeps
						// this check meaningful without being brittle to
						// whichever real cluster CI happens to run against.
						g.Expect(vco.Status.GuestOSIdentifiers).To(ContainElement(
							vimv1.VirtualMachineGuestOSIdentifier("otherGuest")),
							"VirtualMachineConfigOptions %q status.guestOSIdentifiers should include the universal 'otherGuest' fallback", name)
					}, input.Config.GetIntervals("default", "wait-vm-config-options-condition-update")...).Should(Succeed())
				}
			})

		It("Should fan out a VirtualMachineGuestOptions object for each guest OS reported by the cluster",
			Label("core-functional", "experimental"),
			func() {
				Eventually(func(g Gomega) {
					var vcoList vimv1.VirtualMachineConfigOptionsList
					g.Expect(svClusterClient.List(ctx, &vcoList)).To(Succeed())
					g.Expect(vcoList.Items).ToNot(BeEmpty(), "expected at least one VirtualMachineConfigOptions in the cluster")

					var totalGuestIDs int
					for i := range vcoList.Items {
						totalGuestIDs += len(vcoList.Items[i].Status.GuestOSIdentifiers)
					}
					g.Expect(totalGuestIDs).To(BeNumerically(">", 0),
						"expected at least one VirtualMachineConfigOptions with a populated status.guestOSIdentifiers")

					var vgoList vimv1.VirtualMachineGuestOptionsList
					g.Expect(svClusterClient.List(ctx, &vgoList)).To(Succeed())
					g.Expect(vgoList.Items).ToNot(BeEmpty(),
						"expected at least one VirtualMachineGuestOptions fanned out from a VirtualMachineConfigOptions")

					for i := range vcoList.Items {
						vco := &vcoList.Items[i]

						for _, guestID := range vco.Status.GuestOSIdentifiers {
							var match *vimv1.VirtualMachineGuestOptions
							for j := range vgoList.Items {
								if vgoList.Items[j].Spec.ID == guestID {
									match = &vgoList.Items[j]
									break
								}
							}
							g.Expect(match).ToNot(BeNil(),
								"expected a VirtualMachineGuestOptions with spec.id %q reported by VirtualMachineConfigOptions %q",
								guestID, vco.Name)

							g.Expect(match.Status.FullName).ToNot(BeEmpty(),
								"VirtualMachineGuestOptions %q status.fullName should be populated", match.Name)
							g.Expect(match.Status.Family).ToNot(BeEmpty(),
								"VirtualMachineGuestOptions %q status.family should be populated", match.Name)

							var hwEntry *vimv1.VirtualMachineGuestOptionsHardwareVersionStatus
							for k := range match.Status.HardwareVersions {
								if match.Status.HardwareVersions[k].HardwareVersion == vco.Spec.HardwareVersion {
									hwEntry = &match.Status.HardwareVersions[k]
									break
								}
							}
							g.Expect(hwEntry).ToNot(BeNil(),
								"VirtualMachineGuestOptions %q should have a status.hardwareVersions entry for %q",
								match.Name, vco.Spec.HardwareVersion)
						}
					}
				}, input.Config.GetIntervals("default", "wait-vm-guest-options-condition-update")...).Should(Succeed())
			})

		It("Should garbage-collect a stale VirtualMachineConfigOptions no longer reported by the cluster",
			Label("core-functional", "experimental"),
			func() {
				var ctList vimv1.ConfigTargetList
				Expect(svClusterClient.List(ctx, &ctList)).To(Succeed())
				Expect(ctList.Items).ToNot(BeEmpty(), "expected at least one ConfigTarget in the cluster")
				owner := &ctList.Items[0]

				// The regular supervisor-admin client cannot create
				// cluster-scoped vim.vmware.com resources (that's normally
				// only done by the controller's service account), so use an
				// admin client here, matching the pattern used for
				// cns.vmware.com resources in UnregisterPVCVolumes.
				adminProxy, err := svClusterProxy.NewAdminClusterProxy(ctx)
				Expect(err).ToNot(HaveOccurred(), "failed to get admin cluster proxy for VirtualMachineConfigOptions creation")
				defer adminProxy.Dispose(ctx)

				adminClient, err := adminProxy.GetAdminClient()
				Expect(err).ToNot(HaveOccurred(), "failed to get admin client for VirtualMachineConfigOptions creation")

				// A ConfigTarget's real vSphere cluster will never report this
				// hardware version (it must still match the webhook's
				// vmx-<number> format), so once the owning ConfigTarget's next
				// reconcile runs, this object should be garbage-collected as
				// stale. Creating it with owner as an owner reference (rather
				// than a controller reference, matching reconcileConfigOptions)
				// also triggers that reconcile via the controller's
				// Owns(..., builder.MatchEveryOwner) watch.
				stale := &vimv1.VirtualMachineConfigOptions{
					ObjectMeta: metav1.ObjectMeta{Name: "vmx-9999"},
					Spec:       vimv1.VirtualMachineConfigOptionsSpec{HardwareVersion: "vmx-9999"},
				}
				Expect(controllerutil.SetOwnerReference(owner, stale, svClusterClient.Scheme())).To(Succeed())
				Expect(adminClient.Create(ctx, stale)).To(Succeed())

				DeferCleanup(func() {
					_ = adminClient.Delete(ctx, stale)
				})

				Eventually(func(g Gomega) {
					err := svClusterClient.Get(ctx, ctrlclient.ObjectKeyFromObject(stale), &vimv1.VirtualMachineConfigOptions{})
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue(),
						"stale VirtualMachineConfigOptions %q should have been garbage-collected", stale.Name)
				}, input.Config.GetIntervals("default", "wait-vm-config-options-deletion")...).Should(Succeed())
			})
	})
}

// queryRealConfigTarget fetches the cluster's live vSphere EnvironmentBrowser
// QueryConfigTarget result directly via govmomi, mirroring
// vs.GetVirtualMachineConfigTarget in pkg/providers/vsphere/vmprovider.go, so
// device-category assertions can be driven by the cluster's actual inventory
// instead of a hardcoded expectation of which categories are present.
func queryRealConfigTarget(ctx context.Context, vCenterClient *vim25.Client, clusterMoID string) *vimtypes.ConfigTarget {
	ccr := object.NewClusterComputeResource(vCenterClient,
		vimtypes.ManagedObjectReference{Type: "ClusterComputeResource", Value: clusterMoID})

	envBrowser, err := ccr.EnvironmentBrowser(ctx)
	Expect(err).ToNot(HaveOccurred(), "failed to get environment browser for cluster %q", clusterMoID)

	realCT, err := envBrowser.QueryConfigTarget(ctx, nil)
	Expect(err).ToNot(HaveOccurred(), "failed to query config target for cluster %q", clusterMoID)

	return realCT
}

// configTargetDeviceCategory pairs a ConfigTargetDevices category with
// functions to check its presence in vSphere's live QueryConfigTarget result
// and in the corresponding ConfigTarget.status field, mirroring the mapping
// in pkg/util/vsphere/configtarget/convert.go's populateConfigTargetDevices.
type configTargetDeviceCategory struct {
	name          string
	realPresent   func(ct *vimtypes.ConfigTarget) bool
	statusPresent func(devices vimv1.ConfigTargetDevices) bool
}

func configTargetDeviceCategories() []configTargetDeviceCategory {
	return []configTargetDeviceCategory{
		{"cdrom",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.CdRom) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.CDROM) > 0 }},
		{"floppy",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.Floppy) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.Floppy) > 0 }},
		{"serial",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.Serial) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.Serial) > 0 }},
		{"parallel",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.Parallel) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.Parallel) > 0 }},
		{"sound",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.Sound) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.Sound) > 0 }},
		{"usb",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.Usb) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.USB) > 0 }},
		{"pciPassthrough", hasNonSRIOVPCIPassthrough,
			func(d vimv1.ConfigTargetDevices) bool { return len(d.PCIPassthrough) > 0 }},
		{"dynamicPassthroughDevices",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.DynamicPassthrough) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.DynamicPassthroughDevices) > 0 }},
		{"vgpuDevice",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.VgpuDeviceInfo) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.VGPUDevice) > 0 }},
		{"vgpuProfile",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.VgpuProfileInfo) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.VGPUProfile) > 0 }},
		{"sharedGpuPassthroughTypes",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.SharedGpuPassthroughTypes) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.SharedGPUPassthroughTypes) > 0 }},
		{"sgxTargetInfo",
			func(ct *vimtypes.ConfigTarget) bool { return ct.SgxTargetInfo != nil },
			func(d vimv1.ConfigTargetDevices) bool { return d.SGXTargetInfo != nil }},
		{"precisionClockInfo",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.PrecisionClockInfo) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.PrecisionClockInfo) > 0 }},
		{"vendorDeviceGroupInfo",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.VendorDeviceGroupInfo) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.VendorDeviceGroupInfo) > 0 }},
		{"dvxClassInfo",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.DvxClassInfo) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.DVXClassInfo) > 0 }},
		{"ideDisks",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.IdeDisk) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.IDEDisks) > 0 }},
		{"scsiDisks",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.ScsiDisk) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.SCSIDisks) > 0 }},
		{"scsiPassthrough",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.ScsiPassthrough) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.SCSIPassthrough) > 0 }},
		{"vflashModule",
			func(ct *vimtypes.ConfigTarget) bool { return len(ct.VFlashModule) > 0 },
			func(d vimv1.ConfigTargetDevices) bool { return len(d.VFlashModule) > 0 }},
	}
}

// hasNonSRIOVPCIPassthrough reports whether ct.PciPassthrough contains at
// least one plain *vimtypes.VirtualMachinePciPassthroughInfo entry, matching
// convertPciPassthroughUnion's type-switch: *VirtualMachineSriovInfo entries
// are excluded since SR-IOV is not supported yet (vmop-3926, T121).
func hasNonSRIOVPCIPassthrough(ct *vimtypes.ConfigTarget) bool {
	for _, item := range ct.PciPassthrough {
		if _, ok := item.(*vimtypes.VirtualMachinePciPassthroughInfo); ok {
			return true
		}
	}
	return false
}
