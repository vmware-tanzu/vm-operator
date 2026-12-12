// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package rbac_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"

	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
)

const (
	discoveryGroup  = "vim.vmware.com"
	operatorRole    = "manager-role"
	aggregatePrefix = "rbac.authorization.k8s.io/aggregate-to-"
)

var discoveryResources = []string{
	"configtargets",
	"virtualmachineconfigoptions",
	"virtualmachineguestoptions",
}

// manifestObject is one decoded YAML document from a file in this directory.
type manifestObject struct {
	file    string
	kind    string
	role    *rbacv1.Role
	binding *rbacv1.RoleBinding
}

// readManifests decodes every document of every manifest in this directory,
// because a file may hold several separated by "---" and a plain unmarshal
// would silently read only the first.
func readManifests() []manifestObject {
	files, err := filepath.Glob("*.yaml")
	Expect(err).NotTo(HaveOccurred())
	Expect(files).NotTo(BeEmpty())

	var objects []manifestObject
	for _, file := range files {
		data, err := os.ReadFile(file)
		Expect(err).NotTo(HaveOccurred())

		reader := utilyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(data)))
		for {
			doc, err := reader.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			Expect(err).NotTo(HaveOccurred(), file)
			if len(bytes.TrimSpace(doc)) == 0 {
				continue
			}

			var meta metav1.TypeMeta
			Expect(yaml.Unmarshal(doc, &meta)).To(Succeed(), file)

			obj := manifestObject{file: file, kind: meta.Kind}
			switch meta.Kind {
			case "Role", "ClusterRole":
				// Role and ClusterRole share the rules and metadata shape.
				var role rbacv1.Role
				Expect(yaml.Unmarshal(doc, &role)).To(Succeed(), file)
				obj.role = &role
			case "RoleBinding", "ClusterRoleBinding":
				var binding rbacv1.RoleBinding
				Expect(yaml.Unmarshal(doc, &binding)).To(Succeed(), file)
				obj.binding = &binding
			default:
				continue
			}
			objects = append(objects, obj)
		}
	}
	return objects
}

// matchesDiscovery reports which discovery resources a rule entry refers to,
// and whether the entry is a subresource (status or wildcard) grant.
func matchesDiscovery(entry string) (resources []string, subresource bool) {
	if entry == "*" {
		return discoveryResources, false
	}
	base, sub, hasSub := strings.Cut(entry, "/")
	if !slices.Contains(discoveryResources, base) {
		return nil, false
	}
	return []string{base}, hasSub && sub != ""
}

var _ = Describe("Environment browser access", Label(testlabels.API), func() {
	It("grants discovery only to the operator role, without tenant-role aggregation", func() {
		granted := map[string]bool{}

		for _, obj := range readManifests() {
			if obj.role == nil {
				continue
			}
			for _, rule := range obj.role.Rules {
				if !slices.Contains(rule.APIGroups, discoveryGroup) && !slices.Contains(rule.APIGroups, "*") {
					continue
				}
				for _, entry := range rule.Resources {
					resources, subresource := matchesDiscovery(entry)
					for _, resource := range resources {
						Expect(obj.role.Name).To(Equal(operatorRole),
							"unexpected discovery grant on %s via %q in %s", resource, entry, obj.file)
						for key := range obj.role.Labels {
							Expect(strings.HasPrefix(key, aggregatePrefix)).To(BeFalse(),
								"%s aggregates discovery access into tenant roles via %s", obj.file, key)
						}

						// Only the base resource carries the full verb set;
						// status and other subresources are narrower.
						if !subresource {
							Expect(rule.Verbs).To(ContainElements("get", "list", "watch", "create", "update", "patch", "delete"),
								"%s grants %s without the verbs the controllers need", obj.file, resource)
							granted[resource] = true
						}
					}
				}
			}
		}

		for _, resource := range discoveryResources {
			Expect(granted).To(HaveKey(resource), "no role grants the operator access to %s", resource)
		}
	})

	It("binds the operator role only to the operator service account", func() {
		var bindings int
		for _, obj := range readManifests() {
			if obj.binding == nil || obj.binding.RoleRef.Name != operatorRole {
				continue
			}
			bindings++
			Expect(obj.binding.Subjects).To(Equal([]rbacv1.Subject{{
				Kind:      "ServiceAccount",
				Name:      "vmoperator-service-account",
				Namespace: "system",
			}}), "%s (%s) grants %s to an unexpected subject", obj.file, obj.kind, operatorRole)
		}
		Expect(bindings).To(BeNumerically(">=", 1), "no binding grants %s to the operator", operatorRole)
	})
})
