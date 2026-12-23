// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/context/fake"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	"github.com/vmware-tanzu/vm-operator/webhooks/unifiedstoragequota/validation"
)

const (
	dummyVMName         = "dummy-vm"
	dummyVMSnapshotName = "dummy-vm-snapshot"
	dummyNamespaceName  = "dummy-vm-namespace-for-webhook-validation"
	badRequestMsg       = "bad request"
	disk0               = "disk0"
	disk1               = "disk1"
	disk2               = "disk2"
	disk3               = "disk3"
)

func unitTests() {
	Describe("AddToManager", testAddToManager)

	Describe("VMWriteResponse", testVMRequestedCapacityHandlerWriteResponse)
	Describe("VMServeHTTP", testVMRequestedCapacityHandlerServeHTTP)
	Describe("VMVACChangeServeHTTP", testVMRequestedCapacityHandlerVACChangeServeHTTP)
	Describe("VMHandle", testVMRequestedCapacityHandlerHandle)
	Describe("VMHandleCreate", testVMRequestedCapacityHandlerHandleCreate)
	Describe("VMHandleUpdate", testVMRequestedCapacityHandlerHandleUpdate)

	Describe("VMSnapshotWriteResponse", testVMSnapshotRequestedCapacityHandlerWriteResponse)
	Describe("VMSnapshotRequestedCapacityHandler ServeHTTP", testVMSnapshotRequestedCapacityHandlerServeHTTP)
	Describe("VMSnapshotHandle", testVMSnapshotRequestedCapacityHandlerHandle)
	Describe("VMSnapshotHandleCreate", testVMSnapshotRequestedCapacityHandlerHandleCreate)
}

// testAddToManager covers which routes AddToManager registers. The manager is
// built but never started, so no API server is needed. The routes are written
// out on purpose: SPQ builds them, so they are part of the contract with it.
func testAddToManager() {
	const (
		vmPath        = "/getrequestedcapacityforvirtualmachine"
		vacChangePath = "/getrequestedcapacityforvirtualmachinevacchange"
	)

	var (
		storagePolicyMutability bool

		mux http.Handler
	)

	// post sends a request without a body to path. A registered route answers
	// with an error that starts with the route, which shows what served it. A
	// route that is not registered answers with HTTP 404 and no route.
	post := func(path string) *httptest.ResponseRecorder {
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, nil))
		return resp
	}

	BeforeEach(func() {
		storagePolicyMutability = false
	})

	JustBeforeEach(func() {
		ctx := fake.NewControllerManagerContext()
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.StoragePolicyMutability = storagePolicyMutability
		})

		mgr, err := ctrlmgr.New(&rest.Config{Host: "https://127.0.0.1:1"}, ctrlmgr.Options{
			Scheme:        builder.NewScheme(),
			Metrics:       metricsserver.Options{BindAddress: "0"},
			WebhookServer: webhook.NewServer(webhook.Options{}),
		})
		Expect(err).ToNot(HaveOccurred())

		Expect(validation.AddToManager(ctx, mgr)).To(Succeed())

		mux = mgr.GetWebhookServer().WebhookMux()
	})

	When("the StoragePolicyMutability feature is disabled", func() {
		It("should register the route for VMs", func() {
			resp := post(vmPath)
			Expect(resp.Code).To(Equal(http.StatusBadRequest))
			Expect(resp.Body.String()).To(HavePrefix(vmPath + ": "))
		})

		It("should not register the route for VAC changes", func() {
			Expect(post(vacChangePath).Code).To(Equal(http.StatusNotFound))
		})
	})

	When("the StoragePolicyMutability feature is enabled", func() {
		BeforeEach(func() {
			storagePolicyMutability = true
		})

		It("should register the route for VMs", func() {
			resp := post(vmPath)
			Expect(resp.Code).To(Equal(http.StatusBadRequest))
			Expect(resp.Body.String()).To(HavePrefix(vmPath + ": "))
		})

		It("should register the route for VAC changes, and name it in its errors", func() {
			resp := post(vacChangePath)
			Expect(resp.Code).To(Equal(http.StatusBadRequest))
			Expect(resp.Body.String()).To(HavePrefix(vacChangePath + ": "))
		})
	})
}

func testVMRequestedCapacityHandlerWriteResponse() {
	Context("VMSnapshot feature gate disabled", func() {
		var (
			capacityResponse  *validation.CapacityResponse
			requestedCapacity *validation.RequestedCapacity

			w       *httptest.ResponseRecorder
			handler *validation.VMRequestedCapacityHandler
			errMsg  string
		)

		BeforeEach(func() {
			capacityResponse = &validation.CapacityResponse{}

			fakeClient := builder.NewFakeClient()
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
					shouldErr: false,
				},
				Decoder: DummyDecoder{
					decoder:   admission.NewDecoder(builder.NewScheme()),
					shouldErr: false,
				},
			}
		})

		JustBeforeEach(func() {
			w = httptest.NewRecorder()

			handler.WriteResponse(w, *capacityResponse)

			respBody := w.Body.String()

			if len(errMsg) > 0 {
				Expect(w.Body.String()).To(ContainSubstring(errMsg))
			} else {
				err := json.Unmarshal([]byte(respBody), &requestedCapacity)

				Expect(err).NotTo(HaveOccurred())
				Expect(requestedCapacity.Capacity.String()).To(Equal(capacityResponse.RequestedCapacities[0].Capacity.String()))
				Expect(requestedCapacity.StorageClassName).To(Equal(capacityResponse.RequestedCapacities[0].StorageClassName))
				Expect(requestedCapacity.StoragePolicyID).To(Equal(capacityResponse.RequestedCapacities[0].StoragePolicyID))
			}
		})

		AfterEach(func() {
			w = nil
			capacityResponse = nil
			requestedCapacity = nil
			errMsg = ""
		})

		When("request is not allowed", func() {
			BeforeEach(func() {
				errMsg = badRequestMsg
				capacityResponse.Response = webhook.Errored(http.StatusBadRequest, errors.New(errMsg))
			})

			It("should write the correct http response code and reason in response body", func() {
				Expect(w.Code).To(Equal(http.StatusBadRequest))
			})

			It("should prefix the reason with the route for VM requests", func() {
				Expect(w.Body.String()).To(HavePrefix("/getrequestedcapacityforvirtualmachine: " + errMsg))
			})

			When("the handler is registered on the route for VAC changes", func() {
				BeforeEach(func() {
					handler.Path = "/getrequestedcapacityforvirtualmachinevacchange"
				})

				It("should prefix the reason with the route for VAC changes", func() {
					Expect(w.Code).To(Equal(http.StatusBadRequest))
					Expect(w.Body.String()).To(HavePrefix("/getrequestedcapacityforvirtualmachinevacchange: " + errMsg))
				})
			})
		})

		When("request is allowed", func() {
			BeforeEach(func() {
				capacityResponse.RequestedCapacities = []*validation.RequestedCapacity{
					{
						Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
						StoragePolicyID:  "id42",
						StorageClassName: "dummy-storage-class",
					},
				}
				capacityResponse.Response = webhook.Allowed("")
			})

			It("should write http status ok response code and empty reason in response body", func() {
				Expect(w.Code).To(Equal(http.StatusOK))
				Expect(requestedCapacity).To(Equal(&validation.RequestedCapacity{
					Capacity:         resource.MustParse("10Gi"),
					StoragePolicyID:  "id42",
					StorageClassName: "dummy-storage-class",
				}))
			})
		})
	})

	Context("VMSnapshot feature gate enabled", func() {
		var (
			capacityResponse *validation.CapacityResponse
			// The response should be a An array of RequestedCapacity type
			response []*validation.RequestedCapacity

			w       *httptest.ResponseRecorder
			handler *validation.VMRequestedCapacityHandler
			errMsg  string
		)

		BeforeEach(func() {

			capacityResponse = &validation.CapacityResponse{}

			fakeClient := builder.NewFakeClient()
			fakeManagerContext := fake.NewControllerManagerContext()

			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)
			pkgcfg.UpdateContext(fakeWebhookContext.Context, func(config *pkgcfg.Config) {
				config.Features.VMSnapshots = true
			})

			handler = &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
					shouldErr: false,
				},
				Decoder: DummyDecoder{
					decoder:   admission.NewDecoder(builder.NewScheme()),
					shouldErr: false,
				},
			}
		})

		JustBeforeEach(func() {
			w = httptest.NewRecorder()

			handler.WriteResponse(w, *capacityResponse)

			respBody := w.Body.String()

			if len(errMsg) > 0 {
				Expect(w.Body.String()).To(ContainSubstring(errMsg))
			} else {
				err := json.Unmarshal([]byte(respBody), &response)

				Expect(err).NotTo(HaveOccurred())

				Expect(response).To(HaveLen(1))
				Expect(response[0].Capacity.String()).To(Equal(capacityResponse.RequestedCapacities[0].Capacity.String()))
				Expect(response[0].StorageClassName).To(Equal(capacityResponse.RequestedCapacities[0].StorageClassName))
				Expect(response[0].StoragePolicyID).To(Equal(capacityResponse.RequestedCapacities[0].StoragePolicyID))
			}
		})

		AfterEach(func() {
			w = nil
			capacityResponse = nil
			response = nil
			errMsg = ""
		})

		When("request is not allowed", func() {
			BeforeEach(func() {
				errMsg = badRequestMsg
				capacityResponse.Response = webhook.Errored(http.StatusBadRequest, errors.New(errMsg))
			})

			It("should write the correct http response code and reason in response body", func() {
				Expect(w.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request is allowed", func() {
			BeforeEach(func() {
				capacityResponse.RequestedCapacities = []*validation.RequestedCapacity{
					{
						Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
						StoragePolicyID:  "id42",
						StorageClassName: "dummy-storage-class",
					},
				}
				capacityResponse.Response = webhook.Allowed("")
			})

			It("should write http status ok response code and empty reason in response body", func() {
				Expect(w.Code).To(Equal(http.StatusOK))
			})
		})
	})
}

func testVMRequestedCapacityHandlerServeHTTP() {
	Context("With an invalid request", func() {
		var (
			req  *http.Request
			resp *httptest.ResponseRecorder

			handler *validation.VMRequestedCapacityHandler
		)

		BeforeEach(func() {
			resp = httptest.NewRecorder()

			fakeClient := builder.NewFakeClient()
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
					shouldErr: false,
				},
				Decoder: DummyDecoder{
					decoder:   admission.NewDecoder(builder.NewScheme()),
					shouldErr: false,
				},
			}
		})

		JustBeforeEach(func() {
			handler.ServeHTTP(resp, req)
		})

		AfterEach(func() {
			req = nil
			resp = nil
		})

		When("request has an empty body", func() {
			BeforeEach(func() {
				req = &http.Request{Body: nil}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request has a NoBody body", func() {
			BeforeEach(func() {
				req = &http.Request{Body: http.NoBody}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request body cannot be decoded", func() {
			BeforeEach(func() {
				req = &http.Request{
					Header: http.Header{"Content-Type": []string{"application/json"}},
					Body:   nopCloser{Reader: bytes.NewBufferString("{")},
				}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request body is infinite", func() {
			BeforeEach(func() {
				req = &http.Request{
					Header: http.Header{"Content-Type": []string{"application/json"}},
					Method: http.MethodPost,
					Body:   nopCloser{Reader: rand.Reader},
				}
			})

			It("should write StatusRequestEntityTooLarge code", func() {
				Expect(resp.Code).To(Equal(http.StatusRequestEntityTooLarge))
			})
		})

		When("request body has wrong content-type", func() {
			BeforeEach(func() {
				req = &http.Request{
					Header: http.Header{"Content-Type": []string{"application/foo"}},
					Body:   nopCloser{Reader: bytes.NewBuffer(nil)},
				}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})
	})

	Context("With a valid request", func() {
		var (
			actual, expected *validation.RequestedCapacity

			handler *validation.VMRequestedCapacityHandler

			withObjects []ctrlclient.Object
			sc          *v1.StorageClass
			vmi         *vmopv1.VirtualMachineImage

			operation admissionv1.Operation
			ar        *admissionv1.AdmissionReview
		)

		BeforeEach(func() {
			sc = builder.DummyStorageClass()

			vm := builder.DummyVirtualMachine()
			vm.Name = dummyVMName
			vm.Namespace = dummyNamespaceName
			vm.Spec.StorageClass = sc.Name

			oldVM := vm.DeepCopy()

			obj, err := json.Marshal(vm)
			Expect(err).ToNot(HaveOccurred())
			oldObj, err := json.Marshal(oldVM)
			Expect(err).ToNot(HaveOccurred())

			ar = &admissionv1.AdmissionReview{
				TypeMeta: metav1.TypeMeta{
					Kind:       "AdmissionReview",
					APIVersion: "admission.k8s.io/v1",
				},
				Request: &admissionv1.AdmissionRequest{
					Object: runtime.RawExtension{
						Raw: obj,
					},
					OldObject: runtime.RawExtension{
						Raw: oldObj,
					},
				},
			}

			vmi = builder.DummyVirtualMachineImage(builder.DummyVMIName)
			vmi.Namespace = dummyNamespaceName
			vmi.Status = vmopv1.VirtualMachineImageStatus{
				Disks: []vmopv1.VirtualMachineImageDiskInfo{
					{
						Name:  disk0,
						Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					},
				},
			}
			withObjects = []ctrlclient.Object{sc, vmi}

			fakeClient := builder.NewFakeClient(withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
				},
				Decoder: DummyDecoder{
					decoder: admission.NewDecoder(builder.NewScheme()),
				},
			}
		})

		JustBeforeEach(func() {
			ar.Request.Operation = operation

			body, err := json.Marshal(ar)
			Expect(err).ToNot(HaveOccurred())

			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/getrequestedcapacityforvirtualmachine", bytes.NewReader(body))
			req.Header.Add("Content-Type", "application/json")

			resp := httptest.NewRecorder()

			handler.ServeHTTP(resp, req)

			respBody := resp.Body.String()
			err = json.Unmarshal([]byte(respBody), &actual)

			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Code).To(Equal(http.StatusOK))
		})

		When("admission request operation is create", func() {
			BeforeEach(func() {
				operation = admissionv1.Create
			})

			JustBeforeEach(func() {
				expected = &validation.RequestedCapacity{
					Capacity:         *vmi.Status.Disks[0].Limit,
					StorageClassName: sc.Name,
					StoragePolicyID:  sc.Parameters["storagePolicyID"],
				}
			})

			It("should write StatusOK response code and correct response body", func() {
				Expect(actual.Capacity.String()).To(Equal(expected.Capacity.String()))
				Expect(actual.StoragePolicyID).To(Equal(expected.StoragePolicyID))
				Expect(actual.StorageClassName).To(Equal(expected.StorageClassName))
			})
		})

		When("admission request operation is update", func() {
			BeforeEach(func() {
				operation = admissionv1.Update
			})

			JustBeforeEach(func() {
				expected = &validation.RequestedCapacity{}
			})

			It("should write StatusOK response code and correct response body", func() {
				Expect(actual.Capacity.String()).To(Equal(expected.Capacity.String()))
				Expect(actual.StoragePolicyID).To(Equal(expected.StoragePolicyID))
				Expect(actual.StorageClassName).To(Equal(expected.StorageClassName))
			})
		})
	})
}

// testVMRequestedCapacityHandlerVACChangeServeHTTP covers the handler as it is
// registered on the route that SPQ calls for an update that changes the VM's
// VolumeAttributesClass. The route is written out on purpose: SPQ builds it, so
// the string is part of the contract with it and must not change by accident.
func testVMRequestedCapacityHandlerVACChangeServeHTTP() {
	const vacChangePath = "/getrequestedcapacityforvirtualmachinevacchange"

	var (
		vm, oldVM   *vmopv1.VirtualMachine
		withObjects []ctrlclient.Object

		resp *httptest.ResponseRecorder
	)

	BeforeEach(func() {
		vm = builder.DummyVirtualMachine()
		vm.Name = dummyVMName
		vm.Namespace = dummyNamespaceName
		vm.Spec.StorageClass = builder.DummyStorageClassName

		oldVM = vm.DeepCopy()
		oldVM.Status.Storage = &vmopv1.VirtualMachineStorageStatus{
			Total: resource.NewQuantity(20*1024*1024*1024, resource.BinarySI),
		}

		vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName

		withObjects = []ctrlclient.Object{
			builder.DummyStorageClass(),
			builder.DummyVolumeAttributesClassWithID("id-from-vac"),
		}
	})

	JustBeforeEach(func() {
		fakeManagerContext := fake.NewControllerManagerContext()
		fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)
		pkgcfg.UpdateContext(fakeWebhookContext.Context, func(config *pkgcfg.Config) {
			config.Features.StoragePolicyMutability = true
		})

		handler := &validation.VMRequestedCapacityHandler{
			Client:         builder.NewFakeClient(withObjects...),
			WebhookContext: fakeWebhookContext,
			Converter:      runtime.DefaultUnstructuredConverter,
			Decoder:        admission.NewDecoder(builder.NewScheme()),
			Path:           vacChangePath,
		}

		obj, err := json.Marshal(vm)
		Expect(err).ToNot(HaveOccurred())
		oldObj, err := json.Marshal(oldVM)
		Expect(err).ToNot(HaveOccurred())

		body, err := json.Marshal(&admissionv1.AdmissionReview{
			TypeMeta: metav1.TypeMeta{
				Kind:       "AdmissionReview",
				APIVersion: "admission.k8s.io/v1",
			},
			Request: &admissionv1.AdmissionRequest{
				Operation: admissionv1.Update,
				Object:    runtime.RawExtension{Raw: obj},
				OldObject: runtime.RawExtension{Raw: oldObj},
			},
		})
		Expect(err).ToNot(HaveOccurred())

		req := httptest.NewRequestWithContext(
			context.Background(), http.MethodPost, vacChangePath, bytes.NewReader(body))
		req.Header.Add("Content-Type", "application/json")

		resp = httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
	})

	When("the volume attributes class changes", func() {
		It("should write StatusOK and the whole storage footprint for the new volume attributes class", func() {
			Expect(resp.Code).To(Equal(http.StatusOK))

			var actual validation.RequestedCapacity
			Expect(json.Unmarshal(resp.Body.Bytes(), &actual)).To(Succeed())
			Expect(actual.Capacity.String()).To(Equal(resource.NewQuantity(20*1024*1024*1024, resource.BinarySI).String()))
			Expect(actual.StorageClassName).To(Equal(builder.DummyStorageClassName))
			Expect(actual.VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
			Expect(actual.StoragePolicyID).To(Equal("id-from-vac"))
		})

		When("the boot disk also grows", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
			})

			It("should write the footprint plus the growth as one capacity that names the volume attributes class", func() {
				Expect(resp.Code).To(Equal(http.StatusOK))

				var actual validation.RequestedCapacity
				Expect(json.Unmarshal(resp.Body.Bytes(), &actual)).To(Succeed())
				Expect(actual.Capacity.String()).To(Equal(resource.NewQuantity(25*1024*1024*1024, resource.BinarySI).String()))
				Expect(actual.VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
			})
		})

		When("the new volume attributes class does not exist", func() {
			BeforeEach(func() {
				withObjects = []ctrlclient.Object{builder.DummyStorageClass()}
			})

			It("should write StatusNotFound with a reason that names the route for VAC changes", func() {
				Expect(resp.Code).To(Equal(http.StatusNotFound))
				Expect(resp.Body.String()).To(HavePrefix(vacChangePath + ": "))
				Expect(resp.Body.String()).To(ContainSubstring(builder.DummyVolumeAttributesClassName))
			})
		})
	})
}

func testVMRequestedCapacityHandlerHandle() {
	var (
		vm, oldVM   *vmopv1.VirtualMachine
		obj, oldObj []byte

		handler *validation.VMRequestedCapacityHandler
		req     admission.Request
		resp    validation.CapacityResponse

		operation admissionv1.Operation
	)

	Context("Handle", func() {
		BeforeEach(func() {
			sc := builder.DummyStorageClass()
			vmi := builder.DummyVirtualMachineImage(builder.DummyVMIName)
			vmi.Namespace = dummyNamespaceName
			vmi.Status = vmopv1.VirtualMachineImageStatus{
				Disks: []vmopv1.VirtualMachineImageDiskInfo{
					{
						Name:  disk0,
						Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					},
				},
			}

			withObjects := []ctrlclient.Object{sc, vmi}

			fakeClient := builder.NewFakeClient(withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
					shouldErr: false,
				},
				Decoder: DummyDecoder{
					decoder:   admission.NewDecoder(builder.NewScheme()),
					shouldErr: false,
				},
			}
		})

		JustBeforeEach(func() {
			req = admission.Request{
				AdmissionRequest: admissionv1.AdmissionRequest{
					Operation: operation,
					Object: runtime.RawExtension{
						Raw: obj,
					},
					OldObject: runtime.RawExtension{
						Raw: oldObj,
					},
				},
			}

			resp = handler.Handle(req)
		})

		AfterEach(func() {
			vm = nil
			oldVM = nil
		})

		When("there is an admission request with a create operation", func() {
			BeforeEach(func() {
				operation = admissionv1.Create
			})

			When("there is an error decoding the raw object", func() {

				It("should write StatusBadRequest code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))
				})
			})

			When("a valid request object is passed in", func() {
				BeforeEach(func() {
					vm = builder.DummyVirtualMachine()
					vm.Name = dummyVMName
					vm.Namespace = dummyNamespaceName
					vm.Spec.StorageClass = builder.DummyStorageClassName
					var err error
					obj, err = json.Marshal(vm)
					Expect(err).ToNot(HaveOccurred())
				})

				It("should write StatusOK code to the response object", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
				})
			})
		})

		When("there is an admission request with an update operation", func() {
			BeforeEach(func() {
				operation = admissionv1.Update
			})

			When("there is an error decoding the raw object", func() {

				It("should write StatusBadRequest code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))
				})
			})

			When("there is an error decoding the raw old object", func() {
				BeforeEach(func() {
					vm = builder.DummyVirtualMachine()
					vm.Name = dummyVMName
					vm.Namespace = dummyNamespaceName
					vm.Spec.StorageClass = builder.DummyStorageClassName

					var err error
					obj, err = json.Marshal(vm)
					Expect(err).ToNot(HaveOccurred())
				})

				It("should write StatusBadRequest code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))
				})
			})

			When("a valid request object is passed in", func() {
				BeforeEach(func() {
					vm = builder.DummyVirtualMachine()
					vm.Name = dummyVMName
					vm.Namespace = dummyNamespaceName
					vm.Spec.StorageClass = builder.DummyStorageClassName
					var err error
					obj, err = json.Marshal(vm)
					Expect(err).ToNot(HaveOccurred())

					oldVM = vm.DeepCopy()
					oldObj, err = json.Marshal(oldVM)
					Expect(err).ToNot(HaveOccurred())
				})

				It("should write StatusOK code to the response object", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
				})
			})
		})
	})
}

func testVMRequestedCapacityHandlerHandleCreate() {
	var (
		interceptors interceptor.Funcs
		withObjects  []ctrlclient.Object

		dummyConverter *DummyConverter
		dummyDecoder   *DummyDecoder

		obj, oldObj *unstructured.Unstructured
		vm          *vmopv1.VirtualMachine

		resp, expected validation.CapacityResponse

		configFn func(*pkgcfg.Config)
	)

	When("HandleCreate is called", func() {
		BeforeEach(func() {
			expected = validation.CapacityResponse{}

			interceptors = interceptor.Funcs{}
			withObjects = []ctrlclient.Object{}
			configFn = nil

			dummyConverter = &DummyConverter{
				converter: runtime.DefaultUnstructuredConverter,
			}
			dummyDecoder = &DummyDecoder{
				decoder: admission.NewDecoder(builder.NewScheme()),
			}

			vm = builder.DummyVirtualMachine()
		})

		JustBeforeEach(func() {
			fakeClient := builder.NewFakeClientWithInterceptors(interceptors, withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)
			if configFn != nil {
				pkgcfg.UpdateContext(fakeWebhookContext.Context, configFn)
			}

			vm.Name = dummyVMName
			vm.Namespace = dummyNamespaceName
			vm.Spec.StorageClass = builder.DummyStorageClassName

			obj, _ = builder.ToUnstructured(vm)
			fakeWebhookRequestContext := fake.NewWebhookRequestContext(fakeWebhookContext, obj, oldObj)

			fakeHandler := &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter:      dummyConverter,
				Decoder:        *dummyDecoder,
			}
			resp = fakeHandler.HandleCreate(fakeWebhookRequestContext)
		})

		When("there is an error converting from unstructured", func() {
			BeforeEach(func() {
				dummyConverter.shouldErr = true
			})

			It("should write StatusBadRequest code to the response object", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))

				Expect(resp.RequestedCapacities).To(BeNil())
			})
		})

		When("storage class is not found", func() {
			It("should write StatusNotFound code to the response object", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

				Expect(resp.RequestedCapacities).To(BeNil())
			})
		})

		When("storage class has no storage policy ID", func() {
			BeforeEach(func() {
				vmi := builder.DummyVirtualMachineImage(builder.DummyVMIName)
				vmi.Namespace = dummyNamespaceName
				vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
					{
						Name:  disk0,
						Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					},
				}
				withObjects = append(withObjects, builder.DummyStorageClassWithoutPolicyID(), vmi)
			})

			It("should write StatusOK and a RequestedCapacity with an empty StoragePolicyID to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(HaveLen(1))
				Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(10*1024*1024*1024, resource.BinarySI).String()))
				Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
				Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(BeEmpty())
				Expect(resp.RequestedCapacities[0].StoragePolicyID).To(BeEmpty())
			})
		})

		Context("vm has a volume attributes class", func() {
			BeforeEach(func() {
				vmi := builder.DummyVirtualMachineImage(builder.DummyVMIName)
				vmi.Namespace = dummyNamespaceName
				vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
					{
						Name:  disk0,
						Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					},
				}
				withObjects = append(withObjects, builder.DummyStorageClass(), vmi)

				vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				configFn = func(config *pkgcfg.Config) {
					config.Features.StoragePolicyMutability = true
				}
			})

			When("the volume attributes class exists", func() {
				BeforeEach(func() {
					withObjects = append(withObjects, builder.DummyVolumeAttributesClassWithID("id-from-vac"))
				})

				It("should write StatusOK and a RequestedCapacity for the volume attributes class to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(10*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal("id-from-vac"))
				})
			})

			When("the volume attributes class does not exist", func() {
				It("should write StatusNotFound code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

					Expect(resp.RequestedCapacities).To(BeNil())
				})
			})

			When("the StoragePolicyMutability feature is disabled", func() {
				BeforeEach(func() {
					configFn = nil
					withObjects = append(withObjects, builder.DummyVolumeAttributesClassWithID("id-from-vac"))
				})

				It("should write StatusOK and a RequestedCapacity for the volume attributes class with an empty StoragePolicyID to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(10*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(BeEmpty())
				})
			})
		})

		Context("storage class is present", func() {
			var (
				vmClass         *vmopv1.VirtualMachineClass
				classConfigSpec vimtypes.VirtualMachineConfigSpec
				rawConfigSpec   json.RawMessage
				err             error
			)
			BeforeEach(func() {
				vmClass = &vmopv1.VirtualMachineClass{
					ObjectMeta: metav1.ObjectMeta{
						Name:      builder.DummyClassName,
						Namespace: dummyNamespaceName,
					},
					Spec: vmopv1.VirtualMachineClassSpec{
						CPU:    &vmopv1.ResourceQuantityRange{Default: resource.NewQuantity(2, resource.DecimalSI)},
						Memory: &vmopv1.ResourceQuantityRange{Default: resource.NewQuantity(4*1024*1024*1024, resource.BinarySI)},
					},
				}
				classConfigSpec = vimtypes.VirtualMachineConfigSpec{
					Name:     builder.DummyClassName,
					NumCPUs:  int32(vmClass.Spec.CPU.Default.Value()),
					MemoryMB: virtualmachine.MemoryQuantityToMb(*vmClass.Spec.Memory.Default),
				}
				rawConfigSpec, err = json.Marshal(classConfigSpec)
				Expect(err).NotTo(HaveOccurred())

				vmClass.Spec.ConfigSpec = rawConfigSpec
				withObjects = append(withObjects, builder.DummyStorageClass(), vmClass)
			})

			When("there is an error getting storage class", func() {
				BeforeEach(func() {
					vmi := builder.DummyVirtualMachineImage(builder.DummyVMIName)
					vmi.Namespace = dummyNamespaceName
					vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
						{
							Name:  disk0,
							Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
						},
					}
					withObjects = append(withObjects, vmi)

					interceptors = interceptor.Funcs{
						Get: func(
							ctx context.Context,
							client ctrlclient.WithWatch,
							key ctrlclient.ObjectKey,
							obj ctrlclient.Object,
							opts ...ctrlclient.GetOption) error {

							if _, ok := obj.(*v1.StorageClass); ok {
								return errors.New("fake error")
							}

							return client.Get(ctx, key, obj, opts...)
						},
					}
				})

				It("should write StatusOK and a RequestedCapacity with an empty StoragePolicyID to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(10*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(BeEmpty())
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(BeEmpty())
				})
			})

			Context("vmi is specified as vm image kind", func() {
				var vmi *vmopv1.VirtualMachineImage

				BeforeEach(func() {
					vmi = builder.DummyVirtualMachineImage(builder.DummyVMIName)
					vmi.Namespace = dummyNamespaceName
					withObjects = append(withObjects, vmi)
				})

				AfterEach(func() {
					vmi = nil
				})

				When("VMI is not found", func() {
					BeforeEach(func() {
						vm.Spec.Image.Name = builder.DummyCVMIName
					})

					It("should write StatusNotFound code and an empty RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeFalse())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

						Expect(resp.RequestedCapacities).To(BeNil())
					})
				})

				When("there is an error getting VMI for vm", func() {
					BeforeEach(func() {
						interceptors = interceptor.Funcs{
							Get: func(
								ctx context.Context,
								client ctrlclient.WithWatch,
								key ctrlclient.ObjectKey,
								obj ctrlclient.Object,
								opts ...ctrlclient.GetOption) error {

								if _, ok := obj.(*vmopv1.VirtualMachineImage); ok {
									return errors.New("fake error")
								}

								return client.Get(ctx, key, obj, opts...)
							},
						}
					})

					It("should write StatusInternalServerError and an empty RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeFalse())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))

						Expect(resp.RequestedCapacities).To(BeNil())
					})
				})

				When("image type is ISO", func() {
					BeforeEach(func() {
						vmi.Status.Type = "ISO"
					})

					It("should write StatusOK code and an empty RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
					})
				})

				When("disks section is empty in image status", func() {
					BeforeEach(func() {
						vmi.Status.Type = "OVF"
					})
					When("vmi is ready", func() {
						BeforeEach(func() {
							pkgcond.MarkTrue(vmi, vmopv1.ReadyConditionType)
						})
						It("should write StatusOK code and an empty RequestedCapacity to the response", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
						})
					})
					When("vmi is not ready", func() {
						When("condition is missing", func() {
							BeforeEach(func() {
								pkgcond.Delete(vmi, vmopv1.ReadyConditionType)
							})
							It("should write StatusNotFound code and an empty RequestedCapacity to the response", func() {
								Expect(resp.Allowed).To(BeFalse())
								Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))
								Expect(resp.RequestedCapacities).To(BeNil())
							})
						})
						When("condition is not true", func() {
							BeforeEach(func() {
								pkgcond.MarkFalse(vmi, vmopv1.ReadyConditionType, "hello", "world")
							})
							It("should write StatusNotFound code and an empty RequestedCapacity to the response", func() {
								Expect(resp.Allowed).To(BeFalse())
								Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))
								Expect(resp.RequestedCapacities).To(BeNil())
							})
						})
					})
				})

				When("boot disk has an empty capacity", func() {
					BeforeEach(func() {
						vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
							{
								Name:  disk0,
								Limit: nil,
							},
						}

						expected = validation.CapacityResponse{
							RequestedCapacities: []*validation.RequestedCapacity{
								{
									Capacity:         *resource.NewQuantity(0, resource.BinarySI),
									StoragePolicyID:  "id42",
									StorageClassName: "dummy-storage-class",
								},
							},
						}
					})

					It("should write StatusOK code and the correct RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

						Expect(resp.RequestedCapacities).To(HaveLen(1))
						Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
						Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
					})
				})

				When("boot disk capacity is non-empty", func() {
					BeforeEach(func() {
						vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
							{
								Name:  disk0,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
						}

						expected = validation.CapacityResponse{
							RequestedCapacities: []*validation.RequestedCapacity{
								{
									Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
									StoragePolicyID:  "id42",
									StorageClassName: "dummy-storage-class",
								},
							},
						}
					})

					It("should write StatusOK code and the correct RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

						Expect(resp.RequestedCapacities).To(HaveLen(1))
						Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
						Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
					})
				})

				When("there are multiple disks listed", func() {
					BeforeEach(func() {
						vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
							{
								Name:  disk0,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
							{
								Name:  disk1,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
							{
								Name:  disk2,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
							{
								Name:  disk3,
								Limit: nil,
							},
						}

						expected = validation.CapacityResponse{
							RequestedCapacities: []*validation.RequestedCapacity{
								{
									Capacity:         *resource.NewQuantity(3*10*1024*1024*1024, resource.BinarySI),
									StoragePolicyID:  "id42",
									StorageClassName: "dummy-storage-class",
								},
							},
						}
					})

					It("should return the sum of all disks in the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

						Expect(resp.RequestedCapacities).To(HaveLen(1))
						Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
						Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
					})
				})

				Context("Swap file", func() {
					When("memory reservation is present and less than total memory", func() {
						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								},
							}

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}

							reservedMemory := virtualmachine.MemoryQuantityToMb(resource.MustParse("2Gi"))
							classConfigSpec.MemoryAllocation = &vimtypes.ResourceAllocationInfo{
								Reservation: &reservedMemory,
							}
							rawConfigSpec, err = json.Marshal(classConfigSpec)
							Expect(err).NotTo(HaveOccurred())

							vmClass.Spec.ConfigSpec = rawConfigSpec

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(12*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}
						})

						It("should add swap space to RequestedCapacity", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
							Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
							Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
						})
					})

					When("memory reservation is present and equal to reserved memory", func() {
						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								},
							}

							reservedMemory := virtualmachine.MemoryQuantityToMb(resource.MustParse("4Gi"))
							classConfigSpec.MemoryAllocation = &vimtypes.ResourceAllocationInfo{
								Reservation: &reservedMemory,
							}
							rawConfigSpec, err = json.Marshal(classConfigSpec)
							Expect(err).NotTo(HaveOccurred())

							vmClass.Spec.ConfigSpec = rawConfigSpec

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}
						})

						It("should not add swap space to RequestedCapacity", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
							Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
							Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
						})
					})

					When("there is an error unmarshalling config spec from VM class", func() {
						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								},
							}

							reservedMemory := virtualmachine.MemoryQuantityToMb(resource.MustParse("4Gi"))
							classConfigSpec.MemoryAllocation = &vimtypes.ResourceAllocationInfo{
								Reservation: &reservedMemory,
							}
							rawConfigSpec, err = json.Marshal([]vimtypes.VirtualMachineConfigSpec{classConfigSpec})
							Expect(err).NotTo(HaveOccurred())

							vmClass.Spec.ConfigSpec = rawConfigSpec

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}
						})

						It("should allow the request and not add swap space to RequestedCapacity", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
							Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
							Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
						})
					})

					Context("swap size comes from the VM, then the class", func() {
						const gi = int64(1024 * 1024 * 1024)

						// expectCapacity asserts the 10Gi image disk plus the given
						// number of Gi of swap.
						expectCapacity := func(swapGi int64) {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(
								Equal(resource.NewQuantity((10+swapGi)*gi, resource.BinarySI).String()))
						}

						setClassAllocation := func(reservation string) {
							reservedMemory := virtualmachine.MemoryQuantityToMb(resource.MustParse(reservation))
							classConfigSpec.MemoryAllocation = &vimtypes.ResourceAllocationInfo{
								Reservation: &reservedMemory,
							}
							rawConfigSpec, err = json.Marshal(classConfigSpec)
							Expect(err).NotTo(HaveOccurred())
							vmClass.Spec.ConfigSpec = rawConfigSpec
						}

						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*gi, resource.BinarySI),
								},
							}
						})

						// swapGi is what a VM of a 4Gi class is charged. It is
						// what was charged before conversion moved the class's
						// ConfigSpec allocation to the typed resources, except
						// where the entry says otherwise.
						DescribeTableSubtree("the class was converted from v1alpha5",
							func(allocation, request, limit string, swapGi int64) {
								BeforeEach(func() {
									old := &vmopv1a5.VirtualMachineClass{}
									old.Spec.Hardware.Memory = *resource.NewQuantity(4*gi, resource.BinarySI)
									configSpec := `{"_typeName":"VirtualMachineConfigSpec"}`
									if allocation != "" {
										configSpec = `{"_typeName":"VirtualMachineConfigSpec","memoryAllocation":` + allocation + `}`
									}
									old.Spec.ConfigSpec = []byte(configSpec)
									if request != "" {
										old.Spec.Policies.Resources.Requests.Memory = resource.MustParse(request)
									}
									if limit != "" {
										old.Spec.Policies.Resources.Limits.Memory = resource.MustParse(limit)
									}
									hub := &vmopv1.VirtualMachineClass{}
									Expect(old.ConvertTo(hub)).To(Succeed())
									vmClass.Spec = hub.Spec
								})

								It("should charge swap", func() {
									expectCapacity(swapGi)
								})
							},
							Entry("ConfigSpec reservation", `{"reservation":1024}`, "", "", int64(3)),
							Entry("ConfigSpec reservation of 0", `{"reservation":0}`, "", "", int64(4)),
							Entry("ConfigSpec limit only", `{"limit":2048}`, "", "", int64(0)),
							Entry("ConfigSpec reservation and limit of 0", `{"reservation":1024,"limit":0}`, "", "", int64(3)),
							Entry("ConfigSpec reservation above its limit", `{"reservation":2048,"limit":1024}`, "", "", int64(2)),
							Entry("no allocation", "", "", "", int64(0)),
							Entry("policies limit of -1 and a ConfigSpec reservation", `{"reservation":1024}`, "", "-1", int64(3)),
							// The rest follow policies.resources, as the
							// provider does, where the ConfigSpec alone was
							// read before: 0, 2, 3 and 0. A limit with no
							// request reserves nothing.
							Entry("policies request", "", "1Gi", "", int64(3)),
							Entry("policies request and a ConfigSpec reservation", `{"reservation":2048}`, "1Gi", "", int64(3)),
							Entry("policies limit and a ConfigSpec reservation", `{"reservation":1024}`, "", "2Gi", int64(4)),
							Entry("policies limit only", "", "", "2Gi", int64(4)),
						)

						When("the class locks the reservation to the memory size", func() {
							BeforeEach(func() {
								setClassAllocation("1Gi")
								vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
									ReservationLockedToMax: vmopv1.FixedClassBool(true),
								}
								vm.Spec.Memory = resource.NewQuantity(8*gi, resource.BinarySI)
							})

							It("should not charge swap", func() {
								expectCapacity(0)
							})

							When("the VM unlocks it", func() {
								BeforeEach(func() {
									vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
										ReservationLockedToMax: ptr.To(false),
									}
								})

								It("should charge swap", func() {
									expectCapacity(7)
								})
							})
						})

						When("the class has a typed limit and no allocation in its ConfigSpec", func() {
							BeforeEach(func() {
								vmClass.Spec.ConfigSpec = nil
								vmClass.Spec.Resources.Requests.Memory = nil
								vmClass.Spec.Resources.Limits.Memory = vmopv1.FixedClassResource(
									resource.MustParse("2Gi"))
							})

							It("should charge swap for the full size", func() {
								expectCapacity(4)
							})

							When("the VM sets only a limit", func() {
								BeforeEach(func() {
									vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
										Limits: &vmopv1.VirtualMachineResourceQuantity{
											Memory: resource.NewQuantity(3*gi, resource.BinarySI),
										},
									}
								})

								It("should charge swap for the full size", func() {
									expectCapacity(4)
								})
							})
						})

						When("the class has a typed request of 0 and a raw reservation", func() {
							BeforeEach(func() {
								setClassAllocation("1Gi")
								vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{
									Default: resource.NewQuantity(0, resource.BinarySI),
								}
							})

							It("should charge swap for the raw reservation", func() {
								expectCapacity(3)
							})
						})

						When("the typed class request is not a whole number of MiB", func() {
							BeforeEach(func() {
								vmClass.Spec.ConfigSpec = nil
								vmClass.Spec.Resources.Requests.Memory = vmopv1.FixedClassResource(
									resource.MustParse("1500000000"))
							})

							It("should round it up, as the provider does", func() {
								Expect(resp.RequestedCapacities).To(HaveLen(1))
								// 4096 MiB less 1431 MiB.
								Expect(resp.RequestedCapacities[0].Capacity.Value()).To(
									Equal(10*gi + (4096-1431)*1024*1024))
							})
						})

						When("the VM overrides the memory size", func() {
							BeforeEach(func() {
								// The class is 4Gi with a 2Gi reservation.
								setClassAllocation("2Gi")
								vm.Spec.Memory = resource.NewQuantity(8*gi, resource.BinarySI)
							})

							It("should charge swap for the VM's size, not the class's", func() {
								expectCapacity(6)
							})
						})

						When("the VM overrides the memory reservation", func() {
							BeforeEach(func() {
								setClassAllocation("2Gi")
								vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
									Requests: &vmopv1.VirtualMachineResourceQuantity{
										Memory: resource.NewQuantity(3*gi, resource.BinarySI),
									},
								}
							})

							It("should charge swap for the VM's reservation, not the class's", func() {
								expectCapacity(1)
							})
						})

						When("the VM sets a reservation and the class has none", func() {
							BeforeEach(func() {
								vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
									Requests: &vmopv1.VirtualMachineResourceQuantity{
										Memory: resource.NewQuantity(1*gi, resource.BinarySI),
									},
								}
							})

							It("should charge swap for the VM's reservation", func() {
								expectCapacity(3)
							})
						})

						When("the VM reserves all of its memory", func() {
							BeforeEach(func() {
								setClassAllocation("1Gi")
								vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
									ReservationLockedToMax: ptr.To(true),
								}
							})

							It("should not charge swap", func() {
								expectCapacity(0)
							})
						})

						When("the reservation is larger than the memory size", func() {
							BeforeEach(func() {
								setClassAllocation("8Gi")
							})

							It("should not charge negative swap", func() {
								expectCapacity(0)
							})
						})

						When("the class supplies the size and reservation only as typed fields", func() {
							BeforeEach(func() {
								vmClass.Spec.ConfigSpec = nil
								vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{
									Default: resource.NewQuantity(1*gi, resource.BinarySI),
								}
							})

							It("should charge swap for the typed values", func() {
								expectCapacity(3)
							})
						})

						When("the class supplies the size and reservation only in the raw ConfigSpec", func() {
							BeforeEach(func() {
								vmClass.Spec.Memory = nil
								setClassAllocation("1Gi")
							})

							It("should charge swap for the raw values", func() {
								expectCapacity(3)
							})
						})

						When("the class was promoted and its raw ConfigSpec no longer has the allocation", func() {
							BeforeEach(func() {
								// The raw ConfigSpec still exists but holds no memory
								// allocation; the reservation is only in resources.
								classConfigSpec.MemoryAllocation = nil
								rawConfigSpec, err = json.Marshal(classConfigSpec)
								Expect(err).NotTo(HaveOccurred())
								vmClass.Spec.ConfigSpec = rawConfigSpec
								vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{
									Default: resource.NewQuantity(1*gi, resource.BinarySI),
								}
							})

							It("should still charge swap", func() {
								expectCapacity(3)
							})
						})

						When("a typed class request and a raw reservation disagree", func() {
							BeforeEach(func() {
								setClassAllocation("2Gi")
								vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{
									Default: resource.NewQuantity(1*gi, resource.BinarySI),
								}
							})

							It("should use the typed request, as the provider does", func() {
								expectCapacity(3)
							})
						})

						When("the class has a typed limit but no request", func() {
							BeforeEach(func() {
								// The provider lays the typed limit over the raw
								// allocation, so the raw reservation applies.
								setClassAllocation("2Gi")
								vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{
									Default: resource.NewQuantity(6*gi, resource.BinarySI),
								}
							})

							It("should charge swap for the raw reservation", func() {
								expectCapacity(2)
							})
						})
					})

					When("config spec is empty in VM class", func() {
						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								},
							}

							rawConfigSpec = []byte{}
							vmClass.Spec.ConfigSpec = rawConfigSpec

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}
						})

						It("should allow the request and not add swap space to RequestedCapacity", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
							Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
							Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
						})
					})

					When("config spec is nil and the class has typed presets", func() {
						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								},
							}

							// Conversion left no raw ConfigSpec because it promoted every key.
							vmClass.Spec.ConfigSpec = nil
							vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
								HotAddEnabled: vmopv1.FixedClassBool(true),
							}

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}
						})

						It("should allow the request and not add swap space to RequestedCapacity", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						})
					})

					When("VM class does not exist", func() {
						BeforeEach(func() {
							vmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
								{
									Name:  disk0,
									Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								},
							}

							reservedMemory := virtualmachine.MemoryQuantityToMb(resource.MustParse("4Gi"))
							classConfigSpec.MemoryAllocation = &vimtypes.ResourceAllocationInfo{
								Reservation: &reservedMemory,
							}
							rawConfigSpec, err = json.Marshal(classConfigSpec)
							Expect(err).NotTo(HaveOccurred())

							vm.Spec.ClassName = "does-not-exist"

							expected = validation.CapacityResponse{
								RequestedCapacities: []*validation.RequestedCapacity{
									{
										Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
										StoragePolicyID:  "id42",
										StorageClassName: "dummy-storage-class",
									},
								},
							}
						})

						It("should allow the request and not add swap space to RequestedCapacity", func() {
							Expect(resp.Allowed).To(BeTrue())
							Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

							Expect(resp.RequestedCapacities).To(HaveLen(1))
							Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
							Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
							Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
						})
					})
				})
			})

			Context("cvmi is specified as vm image kind", func() {
				var cvmi *vmopv1.ClusterVirtualMachineImage

				BeforeEach(func() {
					cvmi = builder.DummyClusterVirtualMachineImage(builder.DummyCVMIName)
					withObjects = append(withObjects, cvmi)

					vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "ClusterVirtualMachineImage",
						Name: builder.DummyCVMIName,
					}
				})

				AfterEach(func() {
					cvmi = nil
				})

				When("CVMI is not found", func() {
					BeforeEach(func() {
						vm.Spec.Image.Name = builder.DummyVMIName
					})

					It("should write StatusNotFound and an empty RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeFalse())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

						Expect(resp.RequestedCapacities).To(BeNil())
					})
				})

				When("there is an error getting CVMI for vm", func() {
					BeforeEach(func() {
						interceptors = interceptor.Funcs{
							Get: func(
								ctx context.Context,
								client ctrlclient.WithWatch,
								key ctrlclient.ObjectKey,
								obj ctrlclient.Object,
								opts ...ctrlclient.GetOption) error {

								if _, ok := obj.(*vmopv1.ClusterVirtualMachineImage); ok {
									return errors.New("fake error")
								}

								return client.Get(ctx, key, obj, opts...)
							},
						}
					})

					It("should write StatusInternalServerError and an empty RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeFalse())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))

						Expect(resp.RequestedCapacities).To(BeNil())
					})
				})

				When("disks section is empty in image status", func() {
					It("should write StatusNotFound code and an empty RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeFalse())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

						Expect(resp.RequestedCapacities).To(BeNil())
					})
				})

				When("boot disk has an empty capacity", func() {
					BeforeEach(func() {
						cvmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
							{
								Name:  disk0,
								Limit: nil,
							},
						}

						expected = validation.CapacityResponse{
							RequestedCapacities: []*validation.RequestedCapacity{
								{
									Capacity:         *resource.NewQuantity(0, resource.BinarySI),
									StoragePolicyID:  "id42",
									StorageClassName: "dummy-storage-class",
								},
							},
						}
					})

					It("should write StatusOK code and the correct RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

						Expect(resp.RequestedCapacities).To(HaveLen(1))
						Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
						Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
					})
				})

				When("boot disk capacity is non-empty", func() {
					BeforeEach(func() {
						cvmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
							{
								Name:  disk0,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
						}

						expected = validation.CapacityResponse{
							RequestedCapacities: []*validation.RequestedCapacity{
								{
									Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
									StoragePolicyID:  "id42",
									StorageClassName: "dummy-storage-class",
								},
							},
						}
					})

					It("should write StatusOK code and the correct RequestedCapacity to the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

						Expect(resp.RequestedCapacities).To(HaveLen(1))
						Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
						Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
					})
				})

				When("there are multiple disks listed", func() {
					BeforeEach(func() {
						cvmi.Status.Disks = []vmopv1.VirtualMachineImageDiskInfo{
							{
								Name:  disk0,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
							{
								Name:  disk1,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
							{
								Name:  disk2,
								Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
							},
						}

						expected = validation.CapacityResponse{
							RequestedCapacities: []*validation.RequestedCapacity{
								{
									Capacity:         *resource.NewQuantity(3*10*1024*1024*1024, resource.BinarySI),
									StoragePolicyID:  "id42",
									StorageClassName: "dummy-storage-class",
								},
							},
						}
					})

					It("should return the sum of all disks in the response", func() {
						Expect(resp.Allowed).To(BeTrue())
						Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

						Expect(resp.RequestedCapacities).To(HaveLen(1))
						Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
						Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
						Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
					})
				})
			})

			When("vm uses invalid image kind", func() {
				BeforeEach(func() {
					vm = &vmopv1.VirtualMachine{
						Spec: vmopv1.VirtualMachineSpec{
							Image: &vmopv1.VirtualMachineImageRef{
								Name: builder.DummyVMIName,
								Kind: "INVALID",
							},
						},
					}
				})

				It("should write StatusBadRequest and an empty RequestedCapacity to the response", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))

					Expect(resp.RequestedCapacities).To(BeNil())
				})
			})
		})
	})
}

func testVMRequestedCapacityHandlerHandleUpdate() {
	var (
		interceptors interceptor.Funcs
		withObjects  []ctrlclient.Object

		dummyConverter *DummyConverter
		dummyDecoder   *DummyDecoder

		obj, oldObj *unstructured.Unstructured
		vm, oldVM   *vmopv1.VirtualMachine

		resp, expected validation.CapacityResponse

		configFn func(*pkgcfg.Config)
	)

	When("HandleUpdate is called", func() {

		BeforeEach(func() {
			expected = validation.CapacityResponse{}

			interceptors = interceptor.Funcs{}
			withObjects = []ctrlclient.Object{builder.DummyStorageClass()}
			configFn = nil

			dummyConverter = &DummyConverter{
				converter: runtime.DefaultUnstructuredConverter,
			}
			dummyDecoder = &DummyDecoder{
				decoder: admission.NewDecoder(builder.NewScheme()),
			}

			vm = builder.DummyVirtualMachine()
			vm.Name = dummyVMName
			vm.Namespace = dummyNamespaceName
			vm.Spec.StorageClass = builder.DummyStorageClassName
			oldVM = vm.DeepCopy()
		})

		JustBeforeEach(func() {
			fakeClient := builder.NewFakeClientWithInterceptors(interceptors, withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)
			if configFn != nil {
				pkgcfg.UpdateContext(fakeWebhookContext.Context, configFn)
			}

			obj, _ = builder.ToUnstructured(vm)
			oldObj, _ = builder.ToUnstructured(oldVM)
			fakeWebhookRequestContext := fake.NewWebhookRequestContext(fakeWebhookContext, obj, oldObj)

			fakeHandler := &validation.VMRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter:      dummyConverter,
				Decoder:        *dummyDecoder,
			}
			resp = fakeHandler.HandleUpdate(fakeWebhookRequestContext)
		})

		When("there is an error converting obj from unstructured", func() {
			BeforeEach(func() {
				dummyConverter.shouldErr = true
				dummyConverter.invocations = 0
				dummyConverter.errThreshold = 0
			})

			It("should write StatusBadRequest and an empty RequestedCapacity to the response", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))

				Expect(resp.RequestedCapacities).To(BeNil())
			})
		})

		When("there is an error converting old obj from unstructured", func() {
			BeforeEach(func() {
				dummyConverter.shouldErr = true
				dummyConverter.invocations = 0
				dummyConverter.errThreshold = 1
			})

			It("should write StatusBadRequest and an empty RequestedCapacity to the response", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))

				Expect(resp.RequestedCapacities).To(BeNil())
			})
		})

		When("updated boot disk size is nil", func() {
			BeforeEach(func() {
				vm.Spec.Advanced = nil
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
			})

			It("should write StatusOK and an empty RequestedCapacity to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(BeNil())
			})
		})

		When("old VM boot disk size is nil", func() {

			When("VM has no volumes", func() {
				BeforeEach(func() {
					vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					}

					expected = validation.CapacityResponse{
						RequestedCapacities: []*validation.RequestedCapacity{
							{
								Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
								StoragePolicyID:  "id42",
								StorageClassName: "dummy-storage-class",
							},
						},
					}
				})

				It("should write StatusOK and the correct RequestedCapacity to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
				})
			})

			When("VM has volumes", func() {
				BeforeEach(func() {
					vm = dummyVMWithStatusVolumes()
					vm.Name = dummyVMName
					vm.Namespace = dummyNamespaceName
					vm.Spec.StorageClass = builder.DummyStorageClassName
					vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					}
					oldVM = vm.DeepCopy()
				})

				It("should write correct RequestedCapacity to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(BeEmpty())
				})
			})
		})

		When("there is an increase in boot disk size", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}

				expected = validation.CapacityResponse{
					RequestedCapacities: []*validation.RequestedCapacity{
						{
							Capacity:         *resource.NewQuantity(5*1024*1024*1024, resource.BinarySI),
							StoragePolicyID:  "id42",
							StorageClassName: "dummy-storage-class",
						},
					},
				}
			})

			It("should write the difference to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(HaveLen(1))
				Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
				Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
				Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
			})
		})

		When("there is a decrease in boot disk size", func() {

			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
			})

			It("should set an empty RequestedCapacity to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(BeEmpty())
			})
		})

		When("there is no change in boot disk size", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
			})

			It("should set an empty RequestedCapacity to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(BeEmpty())
			})
		})

		When("storage class has no storage policy ID", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
				withObjects = []ctrlclient.Object{builder.DummyStorageClassWithoutPolicyID()}
			})

			It("should write StatusOK and the increase as a RequestedCapacity with an empty StoragePolicyID to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(HaveLen(1))
				Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(5*1024*1024*1024, resource.BinarySI).String()))
				Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
				Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(BeEmpty())
				Expect(resp.RequestedCapacities[0].StoragePolicyID).To(BeEmpty())
			})
		})

		Context("vm has an unchanged volume attributes class", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
				oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				configFn = func(config *pkgcfg.Config) {
					config.Features.StoragePolicyMutability = true
				}
			})

			When("the volume attributes class exists", func() {
				BeforeEach(func() {
					withObjects = append(withObjects, builder.DummyVolumeAttributesClassWithID("id-from-vac"))
				})

				It("should write StatusOK and the increase as a RequestedCapacity for the volume attributes class to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(5*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal("id-from-vac"))
				})
			})

			When("the volume attributes class does not exist", func() {
				It("should write StatusNotFound to the response", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

					Expect(resp.RequestedCapacities).To(BeEmpty())
				})
			})
		})

		Context("vm volume attributes class changes", func() {
			BeforeEach(func() {
				oldVM.Status.Storage = &vmopv1.VirtualMachineStorageStatus{
					Total: resource.NewQuantity(20*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				configFn = func(config *pkgcfg.Config) {
					config.Features.StoragePolicyMutability = true
				}
				withObjects = append(withObjects, builder.DummyVolumeAttributesClassWithID("id-from-vac"))
			})

			It("should write StatusOK and the whole storage footprint as a RequestedCapacity for the new volume attributes class to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(HaveLen(1))
				Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(20*1024*1024*1024, resource.BinarySI).String()))
				Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
				Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
				Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal("id-from-vac"))
			})

			When("the boot disk also grows", func() {
				BeforeEach(func() {
					oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					}
					vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
					}
				})

				It("should write the storage footprint plus the growth as a single RequestedCapacity to the response", func() {
					Expect(resp.Allowed).To(BeTrue())

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(25*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
				})
			})

			When("the vm has no storage footprint yet", func() {
				BeforeEach(func() {
					oldVM.Status.Storage = nil
				})

				It("should write StatusOK and an empty RequestedCapacity to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(BeNil())
				})
			})

			When("the new volume attributes class does not exist", func() {
				BeforeEach(func() {
					vm.Spec.VolumeAttributesClassName = "does-not-exist"
				})

				It("should write StatusNotFound to the response", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

					Expect(resp.RequestedCapacities).To(BeEmpty())
				})
			})

			When("the volume attributes class is removed", func() {
				BeforeEach(func() {
					oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					vm.Spec.VolumeAttributesClassName = ""
				})

				It("should write the whole storage footprint as a RequestedCapacity for the storage class to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(20*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(BeEmpty())
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal("id42"))
				})
			})

			When("the volume attributes class changes to another one", func() {
				BeforeEach(func() {
					oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					vm.Spec.VolumeAttributesClassName = "other-vac"

					withObjects = append(withObjects, &v1.VolumeAttributesClass{
						ObjectMeta: metav1.ObjectMeta{Name: "other-vac"},
						Parameters: map[string]string{"storagePolicyID": "id-from-other-vac"},
					})
				})

				It("should write the whole storage footprint as a RequestedCapacity for the new volume attributes class to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(20*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal("other-vac"))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal("id-from-other-vac"))
				})
			})

			When("the StoragePolicyMutability feature is disabled", func() {
				BeforeEach(func() {
					configFn = nil
				})

				It("should write StatusOK and the whole storage footprint as a RequestedCapacity with an empty StoragePolicyID to the response", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(20*1024*1024*1024, resource.BinarySI).String()))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
					Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(Equal(builder.DummyVolumeAttributesClassName))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(BeEmpty())
				})
			})
		})

		When("storage class is not found", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.StorageClass = "NOTFOUND"
			})

			It("should write StatusNotFound to the response", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

				Expect(resp.RequestedCapacities).To(BeEmpty())
			})
		})

		When("there is an error getting storage class", func() {
			BeforeEach(func() {
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
				}
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: resource.NewQuantity(15*1024*1024*1024, resource.BinarySI),
				}
				interceptors = interceptor.Funcs{
					Get: func(
						ctx context.Context,
						client ctrlclient.WithWatch,
						key ctrlclient.ObjectKey,
						obj ctrlclient.Object,
						opts ...ctrlclient.GetOption) error {
						if _, ok := obj.(*v1.StorageClass); ok {
							return errors.New("fake error")
						}

						return client.Get(ctx, key, obj, opts...)
					},
				}
			})

			It("should write StatusOK and the increase as a RequestedCapacity with an empty StoragePolicyID to the response", func() {
				Expect(resp.Allowed).To(BeTrue())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))

				Expect(resp.RequestedCapacities).To(HaveLen(1))
				Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(resource.NewQuantity(5*1024*1024*1024, resource.BinarySI).String()))
				Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(builder.DummyStorageClassName))
				Expect(resp.RequestedCapacities[0].VolumeAttributesClassName).To(BeEmpty())
				Expect(resp.RequestedCapacities[0].StoragePolicyID).To(BeEmpty())
			})
		})
	})
}

func testVMSnapshotRequestedCapacityHandlerWriteResponse() {
	var (
		capacityResponse    *validation.CapacityResponse
		requestedCapacities []*validation.RequestedCapacity

		w       *httptest.ResponseRecorder
		handler *validation.VMSnapshotRequestedCapacityHandler
		errMsg  string
	)

	BeforeEach(func() {
		capacityResponse = &validation.CapacityResponse{}

		fakeClient := builder.NewFakeClient()
		fakeManagerContext := fake.NewControllerManagerContext()
		fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

		handler = &validation.VMSnapshotRequestedCapacityHandler{
			Client:         fakeClient,
			WebhookContext: fakeWebhookContext,
			Converter: &DummyConverter{
				converter: runtime.DefaultUnstructuredConverter,
				shouldErr: false,
			},
			Decoder: DummyDecoder{
				decoder:   admission.NewDecoder(builder.NewScheme()),
				shouldErr: false,
			},
		}
	})

	JustBeforeEach(func() {
		w = httptest.NewRecorder()

		handler.WriteResponse(w, *capacityResponse)

		respBody := w.Body.String()

		if len(errMsg) > 0 {
			Expect(w.Body.String()).To(ContainSubstring(errMsg))
		} else {
			Expect(json.Unmarshal([]byte(respBody), &requestedCapacities)).Should(Succeed())
		}
	})

	AfterEach(func() {
		w = nil
		capacityResponse = nil
		requestedCapacities = nil
		errMsg = ""
	})

	When("request is not allowed", func() {
		BeforeEach(func() {
			errMsg = badRequestMsg
			capacityResponse.Response = webhook.Errored(http.StatusBadRequest, errors.New(errMsg))
		})

		It("should write the correct http response code and reason in response body", func() {
			Expect(w.Code).To(Equal(http.StatusBadRequest))
		})
	})

	When("request is allowed", func() {
		BeforeEach(func() {
			capacityResponse.RequestedCapacities = []*validation.RequestedCapacity{
				{
					Capacity:         *resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
					StoragePolicyID:  "id42",
					StorageClassName: "dummy-storage-class",
				},
			}
			capacityResponse.Response = webhook.Allowed("")
		})

		It("should write http status ok response code and empty reason in response body", func() {
			Expect(w.Code).To(Equal(http.StatusOK))
			Expect(requestedCapacities).To(Not(BeNil()))
			Expect(requestedCapacities).To(HaveLen(1))
			Expect((requestedCapacities)[0].Reason).To(BeEmpty())
		})
	})
}

func testVMSnapshotRequestedCapacityHandlerServeHTTP() {
	Context("With an invalid request", func() {
		var (
			req  *http.Request
			resp *httptest.ResponseRecorder

			handler *validation.VMSnapshotRequestedCapacityHandler
		)

		BeforeEach(func() {
			resp = httptest.NewRecorder()

			fakeClient := builder.NewFakeClient()
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMSnapshotRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
					shouldErr: false,
				},
				Decoder: DummyDecoder{
					decoder:   admission.NewDecoder(builder.NewScheme()),
					shouldErr: false,
				},
			}
		})

		JustBeforeEach(func() {
			handler.ServeHTTP(resp, req)
		})

		AfterEach(func() {
			req = nil
			resp = nil
		})

		When("request has an empty body", func() {
			BeforeEach(func() {
				req = &http.Request{Body: nil}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request has a NoBody body", func() {
			BeforeEach(func() {
				req = &http.Request{Body: http.NoBody}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request body cannot be decoded", func() {
			BeforeEach(func() {
				req = &http.Request{
					Header: http.Header{"Content-Type": []string{"application/json"}},
					Body:   nopCloser{Reader: bytes.NewBufferString("{")},
				}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})

		When("request body is infinite", func() {
			BeforeEach(func() {
				req = &http.Request{
					Header: http.Header{"Content-Type": []string{"application/json"}},
					Method: http.MethodPost,
					Body:   nopCloser{Reader: rand.Reader},
				}
			})

			It("should write StatusRequestEntityTooLarge code", func() {
				Expect(resp.Code).To(Equal(http.StatusRequestEntityTooLarge))
			})
		})

		When("request body has wrong content-type", func() {
			BeforeEach(func() {
				req = &http.Request{
					Header: http.Header{"Content-Type": []string{"application/foo"}},
					Body:   nopCloser{Reader: bytes.NewBuffer(nil)},
				}
			})

			It("should write StatusBadRequest code", func() {
				Expect(resp.Code).To(Equal(http.StatusBadRequest))
			})
		})
	})

	Context("With a valid request", func() {
		var (
			actual, expected []*validation.RequestedCapacity

			handler *validation.VMSnapshotRequestedCapacityHandler

			withObjects []ctrlclient.Object
			sc          *v1.StorageClass

			ar *admissionv1.AdmissionReview
		)

		BeforeEach(func() {
			sc = builder.DummyStorageClass()

			vm := builder.DummyVirtualMachine()
			vm.Name = dummyVMName
			vm.Namespace = dummyNamespaceName
			vm.Spec.StorageClass = sc.Name
			vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
				{
					Name:      "vm-1-classic-1",
					Requested: ptr.To(resource.MustParse("1Gi")),
					Type:      vmopv1.VolumeTypeClassic,
				},
			}

			vmSnapshot := builder.DummyVirtualMachineSnapshot(dummyNamespaceName, dummyVMName, dummyVMName)
			obj, err := json.Marshal(vmSnapshot)
			Expect(err).ToNot(HaveOccurred())

			ar = &admissionv1.AdmissionReview{
				TypeMeta: metav1.TypeMeta{
					Kind:       "AdmissionReview",
					APIVersion: "admission.k8s.io/v1",
				},
				Request: &admissionv1.AdmissionRequest{
					Object: runtime.RawExtension{
						Raw: obj,
					},
					Operation: admissionv1.Create,
				},
			}

			withObjects = []ctrlclient.Object{sc, vmSnapshot, vm}

			fakeClient := builder.NewFakeClient(withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMSnapshotRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
				},
				Decoder: DummyDecoder{
					decoder: admission.NewDecoder(builder.NewScheme()),
				},
			}
		})

		JustBeforeEach(func() {
			body, err := json.Marshal(ar)
			Expect(err).ToNot(HaveOccurred())

			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/getrequestedcapacityforvirtualmachinesnapshot", bytes.NewReader(body))
			req.Header.Add("Content-Type", "application/json")

			resp := httptest.NewRecorder()

			handler.ServeHTTP(resp, req)

			respBody := resp.Body.String()
			Expect(json.Unmarshal([]byte(respBody), &actual)).Should(Succeed())
			Expect(resp.Code).To(Equal(http.StatusOK), "respBody: %s", respBody)
		})

		When("admission request operation is create", func() {
			BeforeEach(func() {
				expected = []*validation.RequestedCapacity{
					{
						Capacity:         resource.MustParse("1Gi"),
						StorageClassName: sc.Name,
						StoragePolicyID:  sc.Parameters["storagePolicyID"],
					},
				}
			})

			It("should write StatusOK response code and correct response body", func() {
				Expect(actual[0].Capacity.String()).To(Equal(expected[0].Capacity.String()))
				Expect(actual[0].StoragePolicyID).To(Equal(expected[0].StoragePolicyID))
				Expect(actual[0].StorageClassName).To(Equal(expected[0].StorageClassName))
			})
		})
	})
}

func testVMSnapshotRequestedCapacityHandlerHandle() {
	var (
		vmSnapshot *vmopv1.VirtualMachineSnapshot
		obj        []byte

		handler *validation.VMSnapshotRequestedCapacityHandler
		req     admission.Request
		resp    validation.CapacityResponse
	)

	Context("Handle", func() {
		BeforeEach(func() {
			sc := builder.DummyStorageClass()
			vmSnapshot := builder.DummyVirtualMachineSnapshot(dummyNamespaceName, dummyVMSnapshotName, dummyVMName)
			vm := builder.DummyVirtualMachine()
			vm.Name = dummyVMName
			vm.Namespace = dummyNamespaceName
			vm.Spec.StorageClass = sc.Name
			vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
				{
					Name:      "vm-1-classic-1",
					Requested: ptr.To(resource.MustParse("1Gi")),
					Type:      vmopv1.VolumeTypeClassic,
				},
			}

			withObjects := []ctrlclient.Object{sc, vmSnapshot, vm}

			fakeClient := builder.NewFakeClient(withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			handler = &validation.VMSnapshotRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter: &DummyConverter{
					converter: runtime.DefaultUnstructuredConverter,
					shouldErr: false,
				},
				Decoder: DummyDecoder{
					decoder:   admission.NewDecoder(builder.NewScheme()),
					shouldErr: false,
				},
			}
		})

		JustBeforeEach(func() {
			req = admission.Request{
				AdmissionRequest: admissionv1.AdmissionRequest{
					Operation: admissionv1.Create,
					Object: runtime.RawExtension{
						Raw: obj,
					},
				},
			}

			resp = handler.Handle(req)
		})

		AfterEach(func() {
			vmSnapshot = nil
		})

		When("there is an admission request with a create operation", func() {
			When("there is an error decoding the raw object", func() {
				It("should write StatusBadRequest code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))
				})
			})

			When("a valid request object is passed in", func() {
				BeforeEach(func() {
					vmSnapshot = builder.DummyVirtualMachineSnapshot(dummyNamespaceName, dummyVMSnapshotName, dummyVMName)
					var err error
					obj, err = json.Marshal(vmSnapshot)
					Expect(err).ToNot(HaveOccurred())
				})
				It("should write StatusOK code to the response object", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
				})
			})
		})
	})
}

func testVMSnapshotRequestedCapacityHandlerHandleCreate() {
	var (
		interceptors interceptor.Funcs
		withObjects  []ctrlclient.Object

		dummyConverter *DummyConverter
		dummyDecoder   *DummyDecoder

		obj        *unstructured.Unstructured
		vmSnapshot *vmopv1.VirtualMachineSnapshot
		vm         *vmopv1.VirtualMachine
		sc         *v1.StorageClass

		resp, expected validation.CapacityResponse
	)

	When("HandleCreate is called", func() {
		BeforeEach(func() {
			expected = validation.CapacityResponse{}

			interceptors = interceptor.Funcs{}
			withObjects = []ctrlclient.Object{}

			dummyConverter = &DummyConverter{
				converter: runtime.DefaultUnstructuredConverter,
			}
			dummyDecoder = &DummyDecoder{
				decoder: admission.NewDecoder(builder.NewScheme()),
			}

			sc = builder.DummyStorageClass()
			vm = builder.DummyVirtualMachine()
			vm.Name = dummyVMName
			vm.Namespace = dummyNamespaceName
			vm.Spec.StorageClass = sc.Name
			vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
				{
					Name:      "vm-1-classic-1",
					Requested: ptr.To(resource.MustParse("5Gi")),
					Type:      vmopv1.VolumeTypeClassic,
				},
			}

			vmSnapshot = builder.DummyVirtualMachineSnapshot(dummyNamespaceName, dummyVMSnapshotName, dummyVMName)
		})

		JustBeforeEach(func() {
			fakeClient := builder.NewFakeClientWithInterceptors(interceptors, withObjects...)
			fakeManagerContext := fake.NewControllerManagerContext()
			fakeWebhookContext := fake.NewWebhookContext(fakeManagerContext)

			obj, _ = builder.ToUnstructured(vmSnapshot)
			fakeWebhookRequestContext := fake.NewWebhookRequestContext(fakeWebhookContext, obj, nil)

			fakeHandler := &validation.VMSnapshotRequestedCapacityHandler{
				Client:         fakeClient,
				WebhookContext: fakeWebhookContext,
				Converter:      dummyConverter,
				Decoder:        *dummyDecoder,
			}
			resp = fakeHandler.HandleCreate(fakeWebhookRequestContext)
		})

		When("there is an error converting from unstructured", func() {
			BeforeEach(func() {
				dummyConverter.shouldErr = true
			})

			It("should write StatusBadRequest code to the response object", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusBadRequest))

				Expect(resp.RequestedCapacities).To(BeEmpty())
				Expect(resp.Result.Message).To(ContainSubstring("fake error"))
			})
		})

		When("virtual machine snapshot's vm name is not set", func() {
			BeforeEach(func() {
				vmSnapshot.Spec.VMName = ""
				withObjects = []ctrlclient.Object{vmSnapshot}
			})

			It("should write StatusInternalServerError code to the response object", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))
				Expect(resp.RequestedCapacities).To(BeEmpty())
				Expect(resp.Result.Message).To(ContainSubstring("vmName is not set"))
			})
		})

		When("virtual machine is not found", func() {
			BeforeEach(func() {
				withObjects = []ctrlclient.Object{vmSnapshot}
			})

			It("should write StatusInternalServerError code to the response object", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))
				Expect(resp.RequestedCapacities).To(BeEmpty())
				Expect(resp.Result.Message).To(ContainSubstring("failed to get VM"))
			})
		})

		When("Memory is enabled", func() {
			BeforeEach(func() {
				vmSnapshot.Spec.Memory = true
			})

			When("VM does not have status.hardware set", func() {
				BeforeEach(func() {
					withObjects = []ctrlclient.Object{vm}
				})

				It("should write StatusInternalServerError code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))
					Expect(resp.RequestedCapacities).To(BeEmpty())
					Expect(resp.Result.Message).To(ContainSubstring("failed to calculate reserved storage capacity for snapshot since VM does not have memory usage set"))
				})
			})

			When("VM does not have status.hardware.memory set", func() {
				BeforeEach(func() {
					vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{}
					withObjects = []ctrlclient.Object{vmSnapshot, vm}
				})

				It("should write StatusInternalServerError code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))
					Expect(resp.RequestedCapacities).To(BeEmpty())
					Expect(resp.Result.Message).To(ContainSubstring("failed to calculate reserved storage capacity for snapshot since VM does not have memory usage set"))
				})
			})
		})

		When("storage class is not found", func() {
			BeforeEach(func() {
				withObjects = []ctrlclient.Object{vmSnapshot, vm}
			})

			It("should write StatusNotFound code to the response object", func() {
				Expect(resp.Allowed).To(BeFalse())
				Expect(int(resp.Result.Code)).To(Equal(http.StatusNotFound))

				Expect(resp.RequestedCapacities).To(BeEmpty())
				Expect(resp.Result.Message).To(ContainSubstring("storageclasses.storage.k8s.io \"dummy-storage-class\" not found"))
			})
		})

		When("VM has managed disk", func() {
			BeforeEach(func() {
				vm.Status.Volumes = append(vm.Status.Volumes, vmopv1.VirtualMachineVolumeStatus{
					Name:      "vm-1-managed-1",
					Requested: ptr.To(resource.MustParse("5Gi")),
					Type:      vmopv1.VolumeTypeManaged,
				},
				)
				vm.Spec.Volumes = append(vm.Spec.Volumes,
					vmopv1.VirtualMachineVolume{
						Name: "vm-1-managed-1",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "pvc-1",
								},
							},
						},
					})
				withObjects = []ctrlclient.Object{vmSnapshot, vm, sc}
			})

			When("pvc is not found", func() {
				It("should write StatusInternalServerError code to the response object", func() {
					Expect(resp.Allowed).To(BeFalse())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusInternalServerError))
					Expect(resp.RequestedCapacities).To(BeEmpty())
					Expect(resp.Result.Message).To(ContainSubstring("failed to get pvc"))
				})
			})

			When("pvc is found", func() {
				BeforeEach(func() {
					pvc := builder.DummyPersistentVolumeClaim()
					pvc.Name = "pvc-1"
					pvc.Namespace = dummyNamespaceName
					pvc.Spec.StorageClassName = &sc.Name
					withObjects = []ctrlclient.Object{vmSnapshot, vm, sc, pvc}

					expected = validation.CapacityResponse{
						RequestedCapacities: []*validation.RequestedCapacity{
							{
								Capacity:         resource.MustParse("10Gi"),
								StorageClassName: sc.Name,
								StoragePolicyID:  sc.Parameters["storagePolicyID"],
							},
						},
					}
				})

				It("should write StatusOK code to the response object", func() {
					Expect(resp.Allowed).To(BeTrue())
					Expect(int(resp.Result.Code)).To(Equal(http.StatusOK))
					Expect(resp.RequestedCapacities).To(HaveLen(1))
					Expect(resp.RequestedCapacities[0].Capacity.String()).To(Equal(expected.RequestedCapacities[0].Capacity.String()))
					Expect(resp.RequestedCapacities[0].StoragePolicyID).To(Equal(expected.RequestedCapacities[0].StoragePolicyID))
					Expect(resp.RequestedCapacities[0].StorageClassName).To(Equal(expected.RequestedCapacities[0].StorageClassName))
				})
			})
		})
	})
}

type DummyConverter struct {
	converter    runtime.UnstructuredConverter
	shouldErr    bool
	invocations  int
	errThreshold int
}

func (dc *DummyConverter) ToUnstructured(obj interface{}) (map[string]interface{}, error) {
	return nil, nil
}

func (dc *DummyConverter) FromUnstructured(u map[string]interface{}, obj interface{}) error {
	if dc.shouldErr {
		if dc.invocations == dc.errThreshold {
			return errors.New("fake error")
		}
		dc.invocations++
	}
	return dc.converter.FromUnstructured(u, obj)
}

type DummyDecoder struct {
	decoder   admission.Decoder
	shouldErr bool
}

func (dd DummyDecoder) Decode(req admission.Request, into runtime.Object) error {
	return nil
}

func (dd DummyDecoder) DecodeRaw(rawObj runtime.RawExtension, into runtime.Object) error {
	if dd.shouldErr {
		return fmt.Errorf("fake")
	}
	if rawObj.Raw == nil {
		return fmt.Errorf("fake")
	}
	err := dd.decoder.DecodeRaw(rawObj, into)

	return err
}

type nopCloser struct {
	io.Reader
}

func (nopCloser) Close() error { return nil }

func dummyVMWithStatusVolumes() *vmopv1.VirtualMachine {
	vm := builder.DummyVirtualMachine()
	vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
		{
			Type:  vmopv1.VolumeTypeClassic,
			Limit: resource.NewQuantity(10*1024*1024*1024, resource.BinarySI),
		},
	}

	return vm
}
