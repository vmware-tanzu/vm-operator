// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

type fakeHomeStoragePolicyQuerier struct {
	calls     int
	moIDs     []string
	policyIDs []string
	err       error
}

func (f *fakeHomeStoragePolicyQuerier) Query(
	_ context.Context,
	_ *vmopv1.VirtualMachine,
	moID string) ([]string, error) {

	f.calls++
	f.moIDs = append(f.moIDs, moID)
	return f.policyIDs, f.err
}

var _ = Describe("reconcileStatusVolumeAttributesClass",
	Label(testlabels.Controller),
	func() {
		const (
			policyA = "policy-a"
			policyB = "policy-b"
		)

		var (
			vmCtx     pkgctx.VirtualMachineContext
			vm        *vmopv1.VirtualMachine
			vacs      []ctrlclient.Object
			querier   *fakeHomeStoragePolicyQuerier
			nilQuery  bool
			enabled   bool
			errs      []error
			newVAC    func(name, policyID string) ctrlclient.Object
			reconcile func()
		)

		BeforeEach(func() {
			vm = builder.DummyBasicVirtualMachine("vm-1", "ns-1")
			vm.Status.UniqueID = "vm-42"
			vm.Spec.VolumeAttributesClassName = "vac-a"
			vm.Status.VolumeAttributesClassName = ""

			vacs = nil
			querier = &fakeHomeStoragePolicyQuerier{
				policyIDs: []string{policyA},
			}
			nilQuery = false
			enabled = true
			errs = nil

			newVAC = func(name, policyID string) ctrlclient.Object {
				return &storagev1.VolumeAttributesClass{
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Parameters: map[string]string{"storagePolicyID": policyID},
				}
			}

			reconcile = func() {
				cfg := pkgcfg.Default()
				cfg.Features.StoragePolicyMutability = enabled
				ctx := pkgcfg.WithConfig(cfg)

				vmCtx = pkgctx.VirtualMachineContext{
					Context: ctx,
					Logger:  suite.GetLogger(),
					VM:      vm,
				}

				data := vmlifecycle.ReconcileStatusData{}
				if !nilQuery {
					data.HomeStoragePolicyQuerier = querier
				}

				errs = vmlifecycle.ReconcileStatusVolumeAttributesClass(
					vmCtx, builder.NewFakeClient(vacs...), data)
			}
		})

		When("the spec's VAC refers to the VM's home storage policy", func() {
			BeforeEach(func() {
				vacs = append(vacs,
					newVAC("vac-a", policyA), newVAC("vac-b", policyB))
			})

			It("should record the VAC in the status", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.moIDs).To(ConsistOf("vm-42"))
				Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-a"))
			})
		})

		When("several VACs refer to the policy and the spec names one", func() {
			BeforeEach(func() {
				vm.Spec.VolumeAttributesClassName = "vac-b"
				vacs = append(vacs,
					newVAC("vac-a", policyA), newVAC("vac-b", policyA))
			})

			It("should record the one in the spec", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-b"))
			})
		})

		When("the VM is still on the previous policy", func() {
			BeforeEach(func() {
				vm.Spec.VolumeAttributesClassName = "vac-b"
				vacs = append(vacs,
					newVAC("vac-a", policyA), newVAC("vac-b", policyB))
			})

			When("the status holds a VAC for that policy", func() {
				BeforeEach(func() {
					vm.Status.VolumeAttributesClassName = "vac-a"
					conditions.MarkTrue(
						vm,
						vmopv1.VirtualMachineConditionInfraMigrationReady)
				})
				It("should keep the status", func() {
					reconcile()
					Expect(errs).To(BeEmpty())
					Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-a"))
				})
			})

			When("the status is empty and one VAC refers to the policy", func() {
				It("should record that VAC", func() {
					reconcile()
					Expect(errs).To(BeEmpty())
					Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-a"))
				})
			})

			When("the status is empty and several VACs refer to the policy", func() {
				BeforeEach(func() {
					vacs = append(vacs, newVAC("vac-c", policyA))
				})
				It("should not record anything", func() {
					reconcile()
					Expect(errs).To(BeEmpty())
					Expect(vm.Status.VolumeAttributesClassName).To(BeEmpty())
				})
			})
		})

		When("no VAC refers to the policy", func() {
			BeforeEach(func() {
				vm.Status.VolumeAttributesClassName = "vac-old"
				conditions.MarkTrue(
					vm,
					vmopv1.VirtualMachineConditionInfraMigrationReady)
			})
			It("should leave the status as it was", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(Equal(1))
				Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-old"))
			})
		})

		When("the status already matches the spec", func() {
			BeforeEach(func() {
				vm.Status.VolumeAttributesClassName = "vac-a"
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should not query vCenter", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(BeZero())
			})
		})

		When("the spec has no VAC", func() {
			BeforeEach(func() {
				vm.Spec.VolumeAttributesClassName = ""
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should not query vCenter or set the status", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(BeZero())
				Expect(vm.Status.VolumeAttributesClassName).To(BeEmpty())
			})
		})

		When("the VM has not been created", func() {
			BeforeEach(func() {
				vm.Status.UniqueID = ""
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should not query vCenter", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(BeZero())
			})
		})

		When("the capability is disabled", func() {
			BeforeEach(func() {
				enabled = false
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should not query vCenter or set the status", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(BeZero())
				Expect(vm.Status.VolumeAttributesClassName).To(BeEmpty())
			})
		})

		When("there is no querier", func() {
			BeforeEach(func() {
				nilQuery = true
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should not set the status", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(vm.Status.VolumeAttributesClassName).To(BeEmpty())
			})
		})

		When("an infra migration is not ready", func() {
			BeforeEach(func() {
				vacs = append(vacs, newVAC("vac-a", policyA))
				conditions.MarkFalse(
					vm,
					vmopv1.VirtualMachineConditionInfraMigrationReady,
					"InProgress",
					"migrating")
			})
			It("should not query vCenter or set the status", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(BeZero())
				Expect(vm.Status.VolumeAttributesClassName).To(BeEmpty())
			})
		})

		When("the status holds another VAC and there is no migration condition", func() {
			BeforeEach(func() {
				vm.Status.VolumeAttributesClassName = "vac-old"
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should not query vCenter or change the status", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(BeZero())
				Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-old"))
			})
		})

		When("the status is empty and there is no migration condition", func() {
			BeforeEach(func() {
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should record the VAC", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(querier.calls).To(Equal(1))
				Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-a"))
			})
		})

		When("an infra migration is ready", func() {
			BeforeEach(func() {
				vm.Status.VolumeAttributesClassName = "vac-old"
				vacs = append(vacs, newVAC("vac-a", policyA))
				conditions.MarkTrue(
					vm,
					vmopv1.VirtualMachineConditionInfraMigrationReady)
			})
			It("should record the VAC that vCenter reports", func() {
				reconcile()
				Expect(errs).To(BeEmpty())
				Expect(vm.Status.VolumeAttributesClassName).To(Equal("vac-a"))
			})
		})

		When("querying vCenter fails", func() {
			BeforeEach(func() {
				querier.err = errors.New("pbm fault")
				vacs = append(vacs, newVAC("vac-a", policyA))
			})
			It("should return the error and not set the status", func() {
				reconcile()
				Expect(errs).To(HaveLen(1))
				Expect(errs[0]).To(MatchError(ContainSubstring("pbm fault")))
				Expect(vm.Status.VolumeAttributesClassName).To(BeEmpty())
			})
		})
	})
