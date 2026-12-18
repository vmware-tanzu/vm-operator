// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crd_test

import (
	"regexp"
	"sort"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"

	"github.com/vmware-tanzu/vm-operator/config/crd"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
)

// ifUnsetRE matches a sentence that starts with "If unset, ". A sentence
// starts at the beginning of a line or after sentence-ending punctuation.
var ifUnsetRE = regexp.MustCompile(`(?m)(^|[.!?]\s+)If unset, `)

// excludedFromVAPI lists the VirtualMachineClass spec properties, by JSON
// path, that do not need an "If unset, " sentence. They are excluded from the
// vAPI, so their descriptions are not published there.
var excludedFromVAPI = map[string]struct{}{
	"spec.controllerName": {},
	"spec.reservedSlots":  {},
}

var _ = Describe("VirtualMachineClass v1alpha6 CRD schema",
	Label(testlabels.API),
	func() {
		// Every optional property of the class spec is documented in the vAPI,
		// where the sentence beginning "If unset, " describes what happens when
		// the field is omitted. This test enforces that convention for the
		// Go comments on the v1alpha6 class types.
		It("describes every optional spec property with an \"If unset, \" sentence", func() {
			data, err := crd.Bases.ReadFile("bases/vmoperator.vmware.com_virtualmachineclasses.yaml")
			Expect(err).ToNot(HaveOccurred())

			var def apiextensionsv1.CustomResourceDefinition
			Expect(yaml.Unmarshal(data, &def)).To(Succeed())

			var spec *apiextensionsv1.JSONSchemaProps
			for _, v := range def.Spec.Versions {
				if v.Name != "v1alpha6" {
					continue
				}
				Expect(v.Schema).ToNot(BeNil())
				if p, ok := v.Schema.OpenAPIV3Schema.Properties["spec"]; ok {
					spec = &p
				}
			}
			Expect(spec).ToNot(BeNil(), "v1alpha6 spec schema not found")

			var missing []string
			walkOptional("spec", spec, &missing)
			sort.Strings(missing)
			Expect(missing).To(BeEmpty(),
				"optional properties without an \"If unset, \" sentence in their description")
		})
	})

// walkOptional appends the JSON path of every optional property under schema
// whose description lacks an "If unset, " sentence.
func walkOptional(path string, schema *apiextensionsv1.JSONSchemaProps, missing *[]string) {
	required := map[string]struct{}{}
	for _, r := range schema.Required {
		required[r] = struct{}{}
	}

	for name, prop := range schema.Properties {
		p := path + "." + name
		if _, isRequired := required[name]; !isRequired {
			if _, excluded := excludedFromVAPI[p]; !excluded &&
				!ifUnsetRE.MatchString(prop.Description) {

				*missing = append(*missing, p)
			}
		}
		if _, excluded := excludedFromVAPI[p]; excluded {
			continue
		}
		walkOptional(p, &prop, missing)
	}

	if schema.Items != nil && schema.Items.Schema != nil {
		walkOptional(path+"[]", schema.Items.Schema, missing)
	}
	if schema.AdditionalProperties != nil && schema.AdditionalProperties.Schema != nil {
		walkOptional(path+"{}", schema.AdditionalProperties.Schema, missing)
	}
}
