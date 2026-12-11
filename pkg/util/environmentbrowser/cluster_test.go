// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package environmentbrowser_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/util/environmentbrowser"
)

var _ = Describe("SelectCluster", Label(testlabels.API), func() {
	cluster := func(id, version string, build uint64, revision string) environmentbrowser.Cluster {
		return environmentbrowser.Cluster{
			ID:  id,
			UID: "uid-" + id,
			Inventory: providers.EnvironmentBrowserInventory{
				MinHostVersion: version,
				MinHostBuild:   build,
				Revision:       revision,
			},
		}
	}

	It("returns nothing when there are no clusters", func() {
		id, revision, err := environmentbrowser.SelectCluster(nil)
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(BeEmpty())
		Expect(revision).To(BeEmpty())
	})

	It("selects the only cluster", func() {
		id, revision, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 10, "r1"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(Equal("domain-c1"))
		Expect(revision).To(Equal("domain-c1:uid-domain-c1:r1"))
	})

	It("selects the cluster with the oldest host version", func() {
		id, _, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.1.0", 5, "r1"),
			cluster("domain-c2", "9.0.0", 99, "r2"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(Equal("domain-c2"))
	})

	It("compares versions numerically, not lexically", func() {
		id, _, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.10.0", 1, "r1"),
			cluster("domain-c2", "9.2.0", 1, "r2"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(Equal("domain-c2"))
	})

	It("breaks a version tie with the lowest build", func() {
		id, _, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 200, "r1"),
			cluster("domain-c2", "9.0.0", 100, "r2"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(Equal("domain-c2"))
	})

	It("breaks a full tie with the lowest cluster ID regardless of input order", func() {
		for _, in := range [][]environmentbrowser.Cluster{
			{cluster("domain-c2", "9.0.0", 1, "r2"), cluster("domain-c1", "9.0.0", 1, "r1")},
			{cluster("domain-c1", "9.0.0", 1, "r1"), cluster("domain-c2", "9.0.0", 1, "r2")},
		} {
			id, _, err := environmentbrowser.SelectCluster(in)
			Expect(err).ToNot(HaveOccurred())
			Expect(id).To(Equal("domain-c1"))
		}
	})

	It("ranks a cluster with an unknown version below known ones", func() {
		id, _, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 1, "r1"),
			cluster("domain-c2", "", 0, "r2"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(Equal("domain-c2"))
	})

	It("rejects a malformed host version", func() {
		_, _, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "not-a-version", 1, "r1"),
		})
		Expect(err).To(MatchError(ContainSubstring("domain-c1")))
	})

	It("builds an order-independent revision over all owners", func() {
		_, a, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 1, "r1"),
			cluster("domain-c2", "9.0.0", 1, "r2"),
		})
		Expect(err).ToNot(HaveOccurred())
		_, b, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c2", "9.0.0", 1, "r2"),
			cluster("domain-c1", "9.0.0", 1, "r1"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(a).To(Equal(b))
	})

	It("changes the revision when a non-selected owner's inventory changes", func() {
		_, before, _ := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 1, "r1"),
			cluster("domain-c2", "9.1.0", 1, "r2"),
		})
		_, after, _ := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 1, "r1"),
			cluster("domain-c2", "9.1.0", 1, "r2-changed"),
		})
		Expect(after).ToNot(Equal(before))
	})

	It("changes the revision when an owner is replaced under the same name", func() {
		a := cluster("domain-c1", "9.0.0", 1, "r1")
		b := a
		b.UID = "other-uid"
		_, ra, _ := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{a})
		_, rb, _ := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{b})
		Expect(ra).ToNot(Equal(rb))
	})

	It("disables caching when any owner has an unknown revision", func() {
		id, revision, err := environmentbrowser.SelectCluster([]environmentbrowser.Cluster{
			cluster("domain-c1", "9.0.0", 1, "r1"),
			cluster("domain-c2", "9.1.0", 1, ""),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(id).To(Equal("domain-c1"))
		Expect(revision).To(BeEmpty())
	})
})
