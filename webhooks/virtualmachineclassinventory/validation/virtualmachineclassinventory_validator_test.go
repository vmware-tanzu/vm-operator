// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

const specNotAllowed = "spec: Forbidden: only VM Operator sets the spec of an inventory"

func newInventory(namespace string) *vmopv1.VirtualMachineClassInventory {
	return &vmopv1.VirtualMachineClassInventory{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "zone-a"},
		Spec: vmopv1.VirtualMachineClassInventorySpec{
			Source: vmopv1.VirtualMachineClassInventorySourceInventory,
			Zone:   "zone-a",
		},
	}
}

func unitTests() {
	Describe("Validate",
		Label(
			testlabels.Create,
			testlabels.Update,
			testlabels.Delete,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidate)
}

func intgTests() {
	Describe("Validate",
		Label(
			testlabels.Create,
			testlabels.Update,
			testlabels.Delete,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidate)
}

func unitTestsValidate() {
	// newContext returns the context of a request that changes an inventory with
	// mutate, or creates it when mutate is nil.
	newContext := func(
		privileged bool,
		mutate func(*vmopv1.VirtualMachineClassInventory)) *builder.UnitTestContextForValidatingWebhook {

		GinkgoHelper()
		inv := newInventory("dummy-ns")
		oldObj, err := builder.ToUnstructured(inv)
		Expect(err).ToNot(HaveOccurred())
		if mutate == nil {
			oldObj = nil
		} else {
			mutate(inv)
		}
		obj, err := builder.ToUnstructured(inv)
		Expect(err).ToNot(HaveOccurred())

		ctx := suite.NewUnitTestContextForValidatingWebhook(obj, oldObj)
		ctx.IsPrivilegedAccount = privileged
		return ctx
	}

	DescribeTable("create", func(privileged bool, reason string) {
		ctx := newContext(privileged, nil)
		response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(Equal(reason == ""))
		Expect(string(response.Result.Reason)).To(Equal(reason))
	},
		Entry("is allowed for a privileged account", true, ""),
		Entry("is denied for a user", false, specNotAllowed),
	)

	DescribeTable("update",
		func(privileged bool, mutate func(*vmopv1.VirtualMachineClassInventory), reason string) {
			ctx := newContext(privileged, mutate)
			response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(Equal(reason == ""))
			Expect(string(response.Result.Reason)).To(Equal(reason))
		},
		Entry("of the spec is allowed for a privileged account", true,
			func(inv *vmopv1.VirtualMachineClassInventory) { inv.Spec.Zone = "zone-b" }, ""),
		Entry("of the source is denied for a user", false,
			func(inv *vmopv1.VirtualMachineClassInventory) {
				inv.Spec.Source = vmopv1.VirtualMachineClassInventorySourceHardware
			}, specNotAllowed),
		Entry("of the zone is denied for a user", false,
			func(inv *vmopv1.VirtualMachineClassInventory) { inv.Spec.Zone = "zone-b" }, specNotAllowed),
		Entry("of the class names is denied for a user", false,
			func(inv *vmopv1.VirtualMachineClassInventory) { inv.Spec.ClassNames = []string{"small"} }, specNotAllowed),
		Entry("of the labels is allowed for a user", false,
			func(inv *vmopv1.VirtualMachineClassInventory) { inv.Labels = map[string]string{"a": "b"} }, ""),
		// The garbage collector does this, and it is not a privileged account.
		Entry("of the owners and finalizers is allowed for a user", false,
			func(inv *vmopv1.VirtualMachineClassInventory) {
				inv.OwnerReferences = []metav1.OwnerReference{{Name: "zone-a", UID: "1"}}
				inv.Finalizers = []string{"example.com/test"}
			}, ""),
	)

	It("allows a user to delete an inventory", func() {
		ctx := newContext(false, nil)
		Expect(ctx.ValidateDelete(&ctx.WebhookRequestContext).Allowed).To(BeTrue())
	})
}

func intgTestsValidate() {
	var (
		ctx  *builder.IntegrationTestContext
		user client.Client
		inv  *vmopv1.VirtualMachineClassInventory
	)

	BeforeEach(func() {
		ctx = suite.NewIntegrationTestContext()
		DeferCleanup(ctx.AfterEach)

		// The user has every permission in the namespace, but is not a
		// privileged account.
		const name = "inventory-user"
		Expect(ctx.Client.Create(ctx, &rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Namespace: ctx.Namespace, Name: name},
			RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: name},
			Subjects:   []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: name}},
		})).To(Succeed())
		role := &rbacv1.ClusterRole{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Rules: []rbacv1.PolicyRule{{
				APIGroups: []string{vmopv1.GroupName},
				Resources: []string{"virtualmachineclassinventories"},
				Verbs:     []string{rbacv1.VerbAll},
			}},
		}
		Expect(ctx.Client.Create(ctx, role)).To(Succeed())
		DeferCleanup(func() {
			Expect(ctx.Client.Delete(ctx, role)).To(Succeed())
		})

		config := rest.CopyConfig(suite.GetEnvTestConfig())
		config.Impersonate = rest.ImpersonationConfig{UserName: name}
		var err error
		user, err = client.New(config, client.Options{Scheme: ctx.Client.Scheme()})
		Expect(err).ToNot(HaveOccurred())

		inv = newInventory(ctx.Namespace)
	})

	It("lets a user delete an inventory, but not create it or change its spec", func() {
		// The API server can need some time to see the role.
		Eventually(func() error {
			return user.Create(ctx, inv.DeepCopy())
		}).Should(MatchError(ContainSubstring(specNotAllowed)))
		Expect(ctx.Client.Create(ctx, inv)).To(Succeed())

		changed := inv.DeepCopy()
		changed.Spec.ClassNames = []string{"small"}
		Expect(user.Update(ctx, changed)).To(MatchError(ContainSubstring(specNotAllowed)))

		changed = inv.DeepCopy()
		changed.Labels = map[string]string{"a": "b"}
		Expect(user.Update(ctx, changed)).To(Succeed())

		changed.Spec.ClassNames = []string{"small"}
		Expect(ctx.Client.Update(ctx, changed)).To(Succeed())
		Expect(user.Delete(ctx, changed)).To(Succeed())
	})
}
