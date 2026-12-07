// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package lifecycle holds the E2E helpers for blocking lifecycle hooks.
//
// The Lifecycle Operator owns LifecycleSubscribedStages, the LifecycleState
// spec entries, and HooksReady. These helpers only play the end user's hook:
// they register a LifecycleHook and report its result in the VM's
// LifecycleState status, as a dedicated, temporary identity.
package lifecycle

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"

	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
)

// APIGroup is the API group of the Lifecycle Operator's CRDs.
const APIGroup = lifecyclev1.GroupName

// executorTokenSeconds is the lifetime requested for the executor's token.
const executorTokenSeconds = 3600

// Executor is the temporary identity that registers hooks and reports their
// results. Admin is the Supervisor admin client, used only for read-only
// observation of objects the Lifecycle Operator owns; Client authenticates as
// the temporary ServiceAccount.
type Executor struct {
	// Name is the ServiceAccount, Role and RoleBinding name, and the executor
	// name set on each LifecycleHook.
	Name      string
	Namespace string

	Admin ctrlclient.Client
	// ClusterAdmin authenticates as kubernetes-admin (system:masters). Use it
	// only for writes supervisor-admin is not allowed, such as deleting the
	// cluster-scoped LifecycleStages. It is disposed with the spec.
	ClusterAdmin ctrlclient.Client
	Client       ctrlclient.Client
}

// NewExecutor creates a ServiceAccount, Role and RoleBinding in ns, and a
// client that authenticates as the ServiceAccount. Everything is removed with
// DeferCleanup. The Role grants only:
//
//   - get, list, watch on lifecyclestates, to find the hook entry to update;
//   - get, patch, update on lifecyclestates/status, to report the result;
//   - create, get, list, delete on lifecyclehooks, so the hook's created-by
//     identity (copied to the status entry's ownedBy) is the same identity that
//     reports its result.
//
// The supervisor-admin user does not hold these verbs, so RBAC escalation
// prevention rejects it creating the Role. The RBAC objects and the token are
// created with the API server admin client instead, as other specs do for
// resources supervisor-admin cannot write.
func NewExecutor(
	ctx context.Context,
	clusterProxy *common.VMServiceClusterProxy,
	ns string,
	skipCleanup bool) *Executor {

	GinkgoHelper()

	adminProxy, err := clusterProxy.NewAdminClusterProxy(ctx)
	Expect(err).ToNot(HaveOccurred(), "get admin cluster proxy for hook executor RBAC")
	DeferCleanup(adminProxy.Dispose)

	rbacClient, err := adminProxy.GetAdminClient()
	Expect(err).ToNot(HaveOccurred(), "get admin client for hook executor RBAC")

	name := "e2e-hook-executor-" + capiutil.RandomString(5)

	sa := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
	role := &rbacv1.Role{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups: []string{APIGroup},
				Resources: []string{"lifecyclestates"},
				Verbs:     []string{"get", "list", "watch"},
			},
			{
				APIGroups: []string{APIGroup},
				Resources: []string{"lifecyclestates/status"},
				Verbs:     []string{"get", "patch", "update"},
			},
			{
				APIGroups: []string{APIGroup},
				Resources: []string{"lifecyclehooks"},
				Verbs:     []string{"create", "get", "list", "delete"},
			},
		},
	}
	binding := &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Subjects: []rbacv1.Subject{{
			Kind:      rbacv1.ServiceAccountKind,
			Name:      name,
			Namespace: ns,
		}},
		RoleRef: rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     "Role",
			Name:     name,
		},
	}

	for _, obj := range []ctrlclient.Object{sa, role, binding} {
		Expect(rbacClient.Create(ctx, obj)).To(Succeed(),
			"create %T %s/%s", obj, ns, name)
		if !skipCleanup {
			DeferCleanup(func(ctx context.Context) {
				Expect(ctrlclient.IgnoreNotFound(rbacClient.Delete(ctx, obj))).To(Succeed(),
					"delete %T %s/%s", obj, ns, name)
			})
		}
	}

	// Same TLS handling as GetAdminClient: the admin.conf server address may
	// not be in the certificate's SANs.
	adminCfg := adminProxy.GetRESTConfig()
	adminCfg.Insecure = true
	adminCfg.CAData = nil

	clientset, err := kubernetes.NewForConfig(adminCfg)
	Expect(err).ToNot(HaveOccurred(), "create admin clientset")

	token, err := clientset.CoreV1().ServiceAccounts(ns).CreateToken(
		ctx, name,
		&authenticationv1.TokenRequest{
			Spec: authenticationv1.TokenRequestSpec{
				ExpirationSeconds: ptr.To[int64](executorTokenSeconds),
			},
		},
		metav1.CreateOptions{})
	Expect(err).ToNot(HaveOccurred(), "create token for ServiceAccount %s/%s", ns, name)

	// Keep the server and CA, drop the admin credentials.
	cfg := rest.AnonymousClientConfig(clusterProxy.GetRESTConfig())
	cfg.BearerToken = token.Status.Token

	execClient, err := ctrlclient.New(cfg, ctrlclient.Options{Scheme: clusterProxy.GetScheme()})
	Expect(err).ToNot(HaveOccurred(), "create client for ServiceAccount %s/%s", ns, name)

	e := &Executor{
		Name:         name,
		Namespace:    ns,
		Admin:        clusterProxy.GetClient(),
		ClusterAdmin: rbacClient,
		Client:       execClient,
	}

	// RBAC can take a moment to propagate; fail here, not in the first spec.
	Eventually(func(g Gomega) {
		list := &lifecyclev1.LifecycleStateList{}
		g.Expect(execClient.List(ctx, list, ctrlclient.InNamespace(ns))).To(Succeed(),
			"executor %s cannot list LifecycleStates", name)
	}, "1m", "2s").WithContext(ctx).Should(Succeed(),
		"timed out waiting for executor RBAC to take effect")

	return e
}
