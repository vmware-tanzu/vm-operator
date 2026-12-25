// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	v1 "k8s.io/api/admission/v1"
	"k8s.io/api/admission/v1beta1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/go-logr/logr"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	webhookName            = "vmservice.cns.vsphere.vmware.com"
	vmWebhookPath          = "/getrequestedcapacityforvirtualmachine"
	vmVACChangeWebhookPath = "/getrequestedcapacityforvirtualmachinevacchange"

	vmSnapshotWebhookPath  = "/getrequestedcapacityforvirtualmachinesnapshot"
	scParamStoragePolicyID = "storagePolicyID"
)

// RequestedCapacity represents response body returned by this webhook to the SPQ webhook.
type RequestedCapacity struct {
	// Capacity represents the size to be reserved for the given resource
	Capacity resource.Quantity `json:"capacity"`

	// StorageClassName represents the StorageClass associated with the given resource
	StorageClassName string `json:"storageClassName"`

	// VolumeAttributesClassName represents the VolumeAttributesClass associated with the
	// given resource. When set, quota validation uses the VAC's storage policy directly
	// instead of resolving it from the StorageClass.
	VolumeAttributesClassName string `json:"volumeAttributesClassName,omitempty"`

	// StoragePolicyID represents the StoragePolicyId associated with the given resource
	StoragePolicyID string `json:"storagePolicyId"`

	// Reason indicates the cause for returning capacity as 0
	Reason string `json:"reason,omitempty"`
}

// CapacityResponse is the response body returned by the webhook to the SPQ webhook.
// It has a list of RequestedCapacity for each storage class.
type CapacityResponse struct {
	RequestedCapacities []*RequestedCapacity
	admission.Response
}

// LegacyCapacityResponse is the response body returned by the webhook to the SPQ webhook.
// It has a single RequestedCapacity for the storage class.
// This is to be backward compatible with the previous behavior.
type LegacyCapacityResponse struct {
	RequestedCapacity
	admission.Response
}

type WebhookHandler interface {
	Handle(req admission.Request) CapacityResponse
	ServeHTTP(w http.ResponseWriter, r *http.Request)
	WriteResponse(w http.ResponseWriter, response CapacityResponse)
}

type VMRequestedCapacityHandler struct {
	*pkgctx.WebhookContext
	admission.Decoder

	Client    client.Client
	Converter runtime.UnstructuredConverter
	Path      string
}

type VMSnapshotRequestedCapacityHandler struct {
	*pkgctx.WebhookContext
	admission.Decoder

	Client    client.Client
	Converter runtime.UnstructuredConverter
}

// AddToManager adds the webhook to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {

	logger := ctx.Logger.WithName(webhookName)

	// Build the webhookContext.
	webhookContext := &pkgctx.WebhookContext{
		Context:            ctx,
		Name:               webhookName,
		Namespace:          ctx.Namespace,
		ServiceAccountName: ctx.ServiceAccountName,
		Recorder:           record.New(mgr.GetEventRecorder(webhookName)),
		Logger:             logger,
	}
	// Initialize the webhook's decoder.
	decoder := admission.NewDecoder(mgr.GetScheme())

	vmHandler := &VMRequestedCapacityHandler{
		Client:         mgr.GetClient(),
		Converter:      runtime.DefaultUnstructuredConverter,
		Decoder:        decoder,
		WebhookContext: webhookContext,
	}

	mgr.GetWebhookServer().Register(vmWebhookPath, vmHandler)

	// Register the route SPQ calls for an update that changes the VM's
	// VolumeAttributesClass if the StoragePolicyMutability feature is enabled.
	if pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
		logger.V(4).Info("StoragePolicyMutability feature is enabled, registering VM VAC change storage quota webhook")
		vmVACChangeHandler := &VMRequestedCapacityHandler{
			Client:         mgr.GetClient(),
			Converter:      runtime.DefaultUnstructuredConverter,
			Decoder:        decoder,
			WebhookContext: webhookContext,
			Path:           vmVACChangeWebhookPath,
		}

		mgr.GetWebhookServer().Register(vmVACChangeWebhookPath, vmVACChangeHandler)
	}

	// Register the VMSnapshot webhook if VMSnapshots feature is enabled.
	if pkgcfg.FromContext(ctx).Features.VMSnapshots {
		logger.V(4).Info("VMSnapshots feature is enabled, registering VMSnapshot storage quota webhook")
		vmSnapshotHandler := &VMSnapshotRequestedCapacityHandler{
			Client:         mgr.GetClient(),
			Converter:      runtime.DefaultUnstructuredConverter,
			Decoder:        decoder,
			WebhookContext: webhookContext,
		}

		mgr.GetWebhookServer().Register(vmSnapshotWebhookPath, vmSnapshotHandler)
	}

	return nil
}

func (h *VMRequestedCapacityHandler) Handle(req admission.Request) CapacityResponse {
	var (
		obj, oldObj   *unstructured.Unstructured
		handleRequest func(ctx *pkgctx.WebhookRequestContext) CapacityResponse
	)

	if req.Operation == v1.Create || req.Operation == v1.Update {
		obj = &unstructured.Unstructured{}
		if err := h.DecodeRaw(req.Object, obj); err != nil {
			return CapacityResponse{
				Response: webhook.Errored(http.StatusBadRequest,
					fmt.Errorf("failed to decode raw Request.Object: %w", err),
				)}
		}
	}

	if _, ok := obj.GetAnnotations()[pkgconst.SkipValidationAnnotationKey]; ok {
		// The VM has the skip validation annotation, so just allow this VM to
		// effectively bypass quota validation by returning 0 to the quota
		// framework.
		return CapacityResponse{Response: webhook.Allowed(builder.SkipValidationAllowed)}
	}

	if req.Operation == v1.Create {
		handleRequest = h.HandleCreate
	}
	if req.Operation == v1.Update {
		oldObj = &unstructured.Unstructured{}
		if err := h.DecodeRaw(req.OldObject, oldObj); err != nil {
			return CapacityResponse{
				Response: webhook.Errored(http.StatusBadRequest,
					fmt.Errorf("failed to decode raw Request.OldObject: %w", err),
				)}
		}
		handleRequest = h.HandleUpdate
	}

	if obj == nil {
		return CapacityResponse{Response: webhook.Allowed(string(req.Operation))}
	}

	webhookRequestContext := &pkgctx.WebhookRequestContext{
		WebhookContext: h.WebhookContext,
		Op:             req.Operation,
		Obj:            obj,
		OldObj:         oldObj,
		UserInfo:       req.UserInfo,
		Logger:         h.WebhookContext.Logger.WithName(obj.GetNamespace()).WithName(obj.GetName()),
	}

	return handleRequest(webhookRequestContext)
}

// HandleCreate returns the Boot Disk capacity from the corresponding VMI/CVMI for the VM object in the AdmissionRequest.
// The capacity is requested against the storage policy of the VM's VolumeAttributesClass if it has one, otherwise
// the storage policy of its StorageClass.
func (h *VMRequestedCapacityHandler) HandleCreate(ctx *pkgctx.WebhookRequestContext) CapacityResponse {
	vm := &vmopv1.VirtualMachine{}
	if err := h.Converter.FromUnstructured(ctx.Obj.UnstructuredContent(), vm); err != nil {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusBadRequest,
				fmt.Errorf("failed to convert unstructured Object to VirtualMachine: %w", err),
			)}
	}

	policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, h.Client, *vm)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return CapacityResponse{Response: webhook.Errored(http.StatusNotFound, err)}
		}

		// Do not return any other error if the storage policy ID could not be
		// resolved, ex. the object does not specify one. Log the error and
		// request the capacity with an empty policy ID, and let the quota
		// webhook decide what to do.
		ctx.Logger.Error(err, "failed to get storage policy ID",
			"sourceKind", srcPolicyObj.Kind,
			"sourceName", srcPolicyObj.Name)
	}

	// This webhook will not be called if vm.Spec.Image is not set. This is done in order to ensure that imageless VMs
	// do not participate in quota validation. The VirtualMachine ValidatingWebhook still performs image validation.
	//
	// Please see https://github.com/vmware-tanzu/vm-operator/pull/822 and
	// https://github.com/vmware-tanzu/vm-operator/blob/main/config/webhook/storage_quota_webhook_configuration.yaml#L30-L31
	vmiName := vm.Spec.Image.Name
	var imageStatus vmopv1.VirtualMachineImageStatus

	switch vm.Spec.Image.Kind {
	case "VirtualMachineImage":
		vmi := &vmopv1.VirtualMachineImage{}
		if err := h.Client.Get(ctx, client.ObjectKey{Namespace: vm.Namespace, Name: vmiName}, vmi); err != nil {
			if apierrors.IsNotFound(err) {
				return CapacityResponse{Response: webhook.Errored(http.StatusNotFound, err)}
			}
			return CapacityResponse{
				Response: webhook.Errored(http.StatusInternalServerError,
					fmt.Errorf("failed to get VirtualMachineImage %q: %w", vmiName, err),
				)}
		}
		imageStatus = vmi.Status
	case "ClusterVirtualMachineImage":
		cvmi := &vmopv1.ClusterVirtualMachineImage{}
		if err := h.Client.Get(ctx, client.ObjectKey{Name: vmiName}, cvmi); err != nil {
			if apierrors.IsNotFound(err) {
				return CapacityResponse{Response: webhook.Errored(http.StatusNotFound, err)}
			}
			return CapacityResponse{
				Response: webhook.Errored(http.StatusInternalServerError,
					fmt.Errorf("failed to get ClusterVirtualMachineImage %q: %w", vmiName, err),
				)}
		}
		imageStatus = cvmi.Status
	default:
		return CapacityResponse{
			Response: webhook.Errored(http.StatusBadRequest,
				fmt.Errorf("unsupported image kind %s", vm.Spec.Image.Kind),
			)}
	}

	// Skip ISO images as they don't have boot disks.
	if imageStatus.Type == "ISO" {
		return CapacityResponse{Response: webhook.Allowed("")}
	}

	// Allow images through if they are marked ready and have no associated
	// disks.
	if pkgcond.IsTrue(imageStatus, vmopv1.ReadyConditionType) {
		if len(imageStatus.Disks) < 1 {
			return CapacityResponse{Response: webhook.Allowed("")}
		}
	} else if len(imageStatus.Disks) < 1 {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusNotFound,
				fmt.Errorf("no disks found in image %q status.disks",
					vm.Spec.Image.Name),
			)}
	}

	capacity := resource.NewQuantity(0, resource.BinarySI)
	// This is used to add zero to the total capacity for any disks in the image status that have nil capacity.
	emptyCapacity := resource.NewQuantity(0, resource.BinarySI)

	for _, disk := range imageStatus.Disks {
		if disk.Limit == nil {
			capacity.Add(*emptyCapacity)
		} else {
			capacity.Add(*disk.Limit)
		}
	}

	// Account for potential swap space, which is the difference in total memory and reserved memory.
	// This is *only* done on create.
	swapCapacity, err := getSwapCapacity(ctx, h.Client, vm)
	if err != nil {
		// Don't block validation and creation of VM if there was an error getting VM class or its
		// ConfigSpec
		h.Logger.Error(err, "failed to check for swap file size")
	}

	if swapCapacity != nil {
		capacity.Add(*swapCapacity)
	}

	return CapacityResponse{
		RequestedCapacities: []*RequestedCapacity{
			newRequestedCapacity(vm, srcPolicyObj, policyID, *capacity),
		},
		Response: webhook.Allowed(""),
	}
}

// HandleUpdate returns the capacity that an update to the VM needs to reserve.
//   - If the VM's VolumeAttributesClass changed, then return the VM's whole storage footprint,
//     oldVM.Status.Storage.Total, because all of it moves to the storage policy of the new VolumeAttributesClass,
//     or of the StorageClass if the VolumeAttributesClass was removed.
//   - Also return any positive difference in boot disk size, see bootDiskGrowth.
//   - If neither applies, then return an empty response.
//
// The capacity is requested against the storage policy of the VM's VolumeAttributesClass if it has one, otherwise
// the storage policy of its StorageClass.
func (h *VMRequestedCapacityHandler) HandleUpdate(ctx *pkgctx.WebhookRequestContext) CapacityResponse {
	if !ctx.Obj.GetDeletionTimestamp().IsZero() {
		return CapacityResponse{Response: admission.Allowed(builder.AdmitMesgUpdateOnDeleting)}
	}
	vm := &vmopv1.VirtualMachine{}
	if err := h.Converter.FromUnstructured(ctx.Obj.UnstructuredContent(), vm); err != nil {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusBadRequest,
				fmt.Errorf("failed to convert unstructured Object to VirtualMachine: %w", err),
			)}
	}

	oldVM := &vmopv1.VirtualMachine{}
	if err := h.Converter.FromUnstructured(ctx.OldObj.UnstructuredContent(), oldVM); err != nil {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusBadRequest,
				fmt.Errorf("failed to convert unstructured OldObject to VirtualMachine: %w", err),
			)}
	}

	deltaCapacity := bootDiskGrowth(vm, oldVM)

	// If the VolumeAttributesClass changed, then the VM's whole storage
	// footprint moves to the storage policy of the new object, so request all
	// of it instead of only the boot disk growth. The growth is on top of the
	// footprint because the footprint is the VM's size before this update.
	if vm.Spec.VolumeAttributesClassName != oldVM.Spec.VolumeAttributesClassName {
		if storage := oldVM.Status.Storage; storage != nil && storage.Total != nil {
			deltaCapacity.Add(*storage.Total)
		}
	}

	if deltaCapacity.IsZero() {
		return CapacityResponse{Response: webhook.Allowed("")}
	}

	policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, h.Client, *vm)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return CapacityResponse{Response: webhook.Errored(http.StatusNotFound, err)}
		}
		// Do not return an error if the storage policy ID could not be
		// resolved, ex. the object does not specify one. Log the error and
		// request the capacity with an empty policy ID, and let the quota
		// webhook decide what to do.
		ctx.Logger.Error(err, "failed to get storage policy ID",
			"sourceKind", srcPolicyObj.Kind,
			"sourceName", srcPolicyObj.Name)
	}

	return CapacityResponse{
		RequestedCapacities: []*RequestedCapacity{
			newRequestedCapacity(vm, srcPolicyObj, policyID, deltaCapacity),
		},
		Response: webhook.Allowed(""),
	}
}

// bootDiskGrowth returns how much larger the boot disk requested by vm is than
// the boot disk of oldVM. It returns zero if vm does not request a boot disk
// size or if the requested size did not grow.
//   - If both vm and oldVM have Spec.Advanced.BootDiskCapacity set, then compare them.
//   - If vm has Spec.Advanced.BootDiskCapacity set, while it is not set for oldVM, then use the first classic disk in
//     oldVM.Status.Volumes as the basis for comparison.
func bootDiskGrowth(vm, oldVM *vmopv1.VirtualMachine) resource.Quantity {
	zero := *resource.NewQuantity(0, resource.BinarySI)

	if vm.Spec.Advanced == nil || vm.Spec.Advanced.BootDiskCapacity == nil {
		return zero
	}

	capacity := vm.Spec.Advanced.BootDiskCapacity.DeepCopy()

	var oldCapacity *resource.Quantity
	if oldVM.Spec.Advanced == nil || oldVM.Spec.Advanced.BootDiskCapacity == nil {
		oldCapacity = resource.NewQuantity(0, resource.BinarySI)
		for _, volume := range oldVM.Status.Volumes {
			if volume.Type == vmopv1.VolumeTypeClassic {
				if volume.Limit != nil {
					oldCapacity = volume.Limit
					break
				}
			}
		}
	} else {
		oldCapacity = oldVM.Spec.Advanced.BootDiskCapacity
	}

	if capacity.Cmp(*oldCapacity) != 1 {
		return zero
	}

	capacity.Sub(*oldCapacity)
	return capacity
}

// newRequestedCapacity returns the capacity requested for the VM against the
// storage policy identified by policyID. The VolumeAttributesClass is only
// set if it is the source of the storage policy.
func newRequestedCapacity(
	vm *vmopv1.VirtualMachine,
	srcPolicyObj kubeutil.StoragePolicySource,
	policyID string,
	capacity resource.Quantity) *RequestedCapacity {

	requested := &RequestedCapacity{
		Capacity:         capacity,
		StorageClassName: vm.Spec.StorageClass,
		StoragePolicyID:  policyID,
	}

	if srcPolicyObj.IsVolumeAttributesClass() {
		requested.VolumeAttributesClassName = srcPolicyObj.Name
	}

	return requested
}

func (h *VMRequestedCapacityHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil || r.Body == http.NoBody {
		err := errors.New("request body is empty")
		h.WebhookContext.Logger.Error(err, "bad request")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}

	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(r.Body)

	limitedReader := &io.LimitedReader{R: r.Body, N: maxRequestSize}
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		h.WebhookContext.Logger.Error(err, "unable to read the body from the incoming request")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}
	if limitedReader.N <= 0 {
		err := fmt.Errorf("request entity is too large; limit is %d bytes", maxRequestSize)
		h.WebhookContext.Logger.Error(err, "unable to read the body from the incoming request; limit reached")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusRequestEntityTooLarge, err)})
		return
	}

	// verify the content type is accurate
	if contentType := r.Header.Get("Content-Type"); contentType != "application/json" {
		err = fmt.Errorf("contentType=%s, expected application/json", contentType)
		h.WebhookContext.Logger.Error(err, "unable to process a request with unknown content type")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}

	req := admission.Request{}
	ar := unversionedAdmissionReview{}
	// avoid an extra copy
	ar.Request = &req.AdmissionRequest
	ar.SetGroupVersionKind(v1.SchemeGroupVersion.WithKind("AdmissionReview"))
	_, _, err = admissionCodecs.UniversalDeserializer().Decode(body, nil, &ar)
	if err != nil {
		h.WebhookContext.Logger.Error(err, "unable to decode the request")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}
	h.WebhookContext.Logger.V(4).Info("received request")

	h.WriteResponse(w, h.Handle(req))
}

var admissionScheme = runtime.NewScheme()
var admissionCodecs = serializer.NewCodecFactory(admissionScheme)

const maxRequestSize = int64(7 * 1024 * 1024)

func init() {
	utilruntime.Must(v1.AddToScheme(admissionScheme))
	utilruntime.Must(v1beta1.AddToScheme(admissionScheme))
}

// route returns the route the handler is registered on.
func (h *VMRequestedCapacityHandler) route() string {
	if h.Path != "" {
		return h.Path
	}
	return vmWebhookPath
}

func (h *VMRequestedCapacityHandler) WriteResponse(w http.ResponseWriter, response CapacityResponse) {
	if !response.Response.Allowed {
		h.WebhookContext.Logger.Error(errors.New(response.Response.Result.Message), "admission denied")
		// Prepend the webhook path to facilitate identifying the source of the failure.
		message := fmt.Sprintf("%s: %s", h.route(), response.Response.Result.Message)
		// Write error and return early.
		http.Error(w, message, int(response.Response.Result.Code))

		return
	}

	var res any
	// If VMSnapshots feature is enabled, then return []*RequestedCapacity.
	// Since that's what quota webhook expects when VMSnapshots feature is enabled.
	if pkgcfg.FromContext(h.WebhookContext.Context).Features.VMSnapshots {
		res = response.RequestedCapacities
	} else {
		switch len(response.RequestedCapacities) {
		case 1:
			// This is to be backward compatible with the previous behavior
			// when the VMsnapshot feature is disabled.
			res = LegacyCapacityResponse{
				RequestedCapacity: *response.RequestedCapacities[0],
				Response:          response.Response,
			}
		case 0:
			// This is to be backward compatible with the previous behavior.
			// This case should only happen when the VM Update doesn't change
			// the requested capacity.
			res = LegacyCapacityResponse{
				RequestedCapacity: RequestedCapacity{},
				Response:          response.Response,
			}
		default:
			// impossible case
		}
	}

	if err := json.NewEncoder(w).Encode(res); err != nil {
		h.WebhookContext.Logger.Error(err, "unable to encode and write the response")

		serverError := webhook.Errored(http.StatusInternalServerError, err)
		if err = json.NewEncoder(w).Encode(v1.AdmissionReview{Response: &serverError.AdmissionResponse}); err != nil {
			h.WebhookContext.Logger.Error(err, "still unable to encode and write the InternalServerError response")
		}
	}
}

func (h *VMSnapshotRequestedCapacityHandler) Handle(req admission.Request) CapacityResponse {
	if req.Operation != v1.Create {
		return CapacityResponse{Response: webhook.Allowed(string(req.Operation))}
	}

	obj := &unstructured.Unstructured{}
	if err := h.DecodeRaw(req.Object, obj); err != nil {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusBadRequest,
				fmt.Errorf("unable to decode object: %w", err),
			)}
	}

	if _, ok := obj.GetAnnotations()[pkgconst.SkipValidationAnnotationKey]; ok {
		// The VM Snapshot has the skip validation annotation, so just allow this VM Snapshot to
		// effectively bypass quota validation by returning 0 to the quota
		// framework.
		return CapacityResponse{Response: webhook.Allowed(builder.SkipValidationAllowed)}
	}

	webhookRequestContext := &pkgctx.WebhookRequestContext{
		WebhookContext: h.WebhookContext,
		Op:             req.Operation,
		Obj:            obj,
		UserInfo:       req.UserInfo,
		Logger:         h.WebhookContext.Logger.WithName(obj.GetNamespace()).WithName(obj.GetName()),
	}

	return h.HandleCreate(webhookRequestContext)

}

// HandleCreate returns the Boot Disk capacity from the corresponding VMI/CVMI for the VM object in the AdmissionRequest.
func (h *VMSnapshotRequestedCapacityHandler) HandleCreate(ctx *pkgctx.WebhookRequestContext) CapacityResponse {
	h.WebhookContext.Logger.V(4).Info("HandleCreate for VMSnapshot")

	vmSnapshot := &vmopv1.VirtualMachineSnapshot{}
	if err := h.Converter.FromUnstructured(ctx.Obj.UnstructuredContent(), vmSnapshot); err != nil {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusBadRequest,
				fmt.Errorf("unable to convert unstructured to VirtualMachineSnapshot: %w", err),
			)}
	}

	requestedPerStorageClass, err := kubeutil.CalculateReservedForSnapshotPerStorageClass(ctx, h.Client, h.WebhookContext.Logger, *vmSnapshot)
	if err != nil {
		return CapacityResponse{
			Response: webhook.Errored(http.StatusInternalServerError,
				fmt.Errorf("unable to calculate reserved capacity for snapshot %q: %w", vmSnapshot.Name, err),
			)}
	}

	requestedCapacities := make([]*RequestedCapacity, len(requestedPerStorageClass))
	for i, requested := range requestedPerStorageClass {
		scName := requested.StorageClass
		cur := RequestedCapacity{
			Capacity:         *requested.Total,
			StorageClassName: scName,
		}
		// Fetch the storage class to get the storage policy ID.
		sc := &storagev1.StorageClass{}
		if err := h.Client.Get(ctx, client.ObjectKey{Name: scName}, sc); err != nil {
			if apierrors.IsNotFound(err) {
				h.WebhookContext.Logger.Error(err, "storage class not found", "storageClass", scName)
				return CapacityResponse{Response: webhook.Errored(http.StatusNotFound, err)}
			}

			return CapacityResponse{
				Response: webhook.Errored(http.StatusInternalServerError,
					fmt.Errorf("failed to get storage class %q: %w", scName, err),
				)}
		}
		cur.StoragePolicyID = sc.Parameters[scParamStoragePolicyID]
		requestedCapacities[i] = &cur
	}

	return CapacityResponse{
		RequestedCapacities: requestedCapacities,
		Response:            webhook.Allowed(""),
	}
}

func (h *VMSnapshotRequestedCapacityHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveHTTP(w, r, h, h.WebhookContext.Logger)
}

func serveHTTP(w http.ResponseWriter, r *http.Request, h WebhookHandler, logger logr.Logger) {
	if r.Body == nil || r.Body == http.NoBody {
		err := errors.New("request body is empty")
		logger.Error(err, "bad request")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}

	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(r.Body)

	limitedReader := &io.LimitedReader{R: r.Body, N: maxRequestSize}
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		logger.Error(err, "unable to read the body from the incoming request")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}
	if limitedReader.N <= 0 {
		err := fmt.Errorf("request entity is too large; limit is %d bytes", maxRequestSize)
		logger.Error(err, "unable to read the body from the incoming request; limit reached")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusRequestEntityTooLarge, err)})
		return
	}

	// verify the content type is accurate
	if contentType := r.Header.Get("Content-Type"); contentType != "application/json" {
		err = fmt.Errorf("contentType=%s, expected application/json", contentType)
		logger.Error(err, "unable to process a request with unknown content type")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}

	req := admission.Request{}
	ar := unversionedAdmissionReview{}
	// avoid an extra copy
	ar.Request = &req.AdmissionRequest
	ar.SetGroupVersionKind(v1.SchemeGroupVersion.WithKind("AdmissionReview"))
	_, _, err = admissionCodecs.UniversalDeserializer().Decode(body, nil, &ar)
	if err != nil {
		logger.Error(err, "unable to decode the request")
		h.WriteResponse(w, CapacityResponse{Response: webhook.Errored(http.StatusBadRequest, err)})
		return
	}

	logger.V(4).Info("received request")

	h.WriteResponse(w, h.Handle(req))
}

func (h *VMSnapshotRequestedCapacityHandler) WriteResponse(w http.ResponseWriter, response CapacityResponse) {
	if !response.Response.Allowed {
		h.WebhookContext.Logger.Error(errors.New(response.Response.Result.Message), "admission denied")
		// Prepend the webhook path to facilitate identifying the source of the failure.
		message := fmt.Sprintf("%s: %s", vmSnapshotWebhookPath, response.Response.Result.Message)
		// Write error and return early.
		http.Error(w, message, int(response.Response.Result.Code))
	}

	// Only encode the RequestedCapacities since SPQ webhook only expects []*RequestedCapacity.
	if err := json.NewEncoder(w).Encode(response.RequestedCapacities); err != nil {
		h.WebhookContext.Logger.Error(err, "unable to encode and write the response")

		serverError := webhook.Errored(http.StatusInternalServerError, err)
		if err = json.NewEncoder(w).Encode(v1.AdmissionReview{Response: &serverError.AdmissionResponse}); err != nil {
			h.WebhookContext.Logger.Error(err, "still unable to encode and write the InternalServerError response")
		}
	}
}

// unversionedAdmissionReview is used to decode both v1 and v1beta1 AdmissionReview types.
type unversionedAdmissionReview struct {
	v1.AdmissionReview
}

var _ runtime.Object = &unversionedAdmissionReview{}

// getSwapCapacity returns the size of the swap file a new VM needs, which is
// its memory size minus its memory reservation. It returns nil when there is
// no swap file to account for.
//
// The VM's own spec.memory and spec.resources.requests.memory take
// precedence. Only a value the VM does not set falls back to the class, where
// the typed fields win over the raw spec.configSpec, as they do when the
// provider builds the ConfigSpec for the new VM.
func getSwapCapacity(ctx *pkgctx.WebhookRequestContext, k8sClient client.Client, vm *vmopv1.VirtualMachine) (*resource.Quantity, error) {
	vmClass := &vmopv1.VirtualMachineClass{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: vm.Spec.ClassName, Namespace: vm.Namespace}, vmClass); err != nil {
		return nil, fmt.Errorf("failed to get VM class: %w", err)
	}

	// A VM that pins its memory reservation to its size never needs a swap
	// file.
	if memoryReservationLocked(vm, vmClass) {
		return nil, nil
	}

	// Conversion can leave a class without a raw ConfigSpec when it promoted
	// every key, in which case only the typed class fields apply.
	var configSpec vimtypes.VirtualMachineConfigSpec
	if len(vmClass.Spec.ConfigSpec) > 0 {
		var err error
		configSpec, err = util.UnmarshalConfigSpecFromJSON(vmClass.Spec.ConfigSpec)
		if err != nil {
			if pkgcfg.FromContext(ctx).LogSensitiveData {
				// The raw ConfigSpec may contain sensitive data, so include
				// it only when sensitive data logging is enabled.
				return nil, fmt.Errorf("failed to unmarshal ConfigSpec for VM class %s with error: %w; raw spec.configSpec: %s", vm.Spec.ClassName, err, vmClass.Spec.ConfigSpec)
			}
			return nil, fmt.Errorf("failed to unmarshal ConfigSpec for VM class %s with error: %w", vm.Spec.ClassName, err)
		}
		util.SanitizeVMClassConfigSpec(ctx, &configSpec)
	}

	memoryMB := effectiveMemoryMB(vm, vmClass, configSpec)
	reservationMB := effectiveMemoryReservationMB(vm, vmClass, configSpec)

	// Known undercharge (vmop-4561): a VM with no memory reservation at all
	// has a swap file of its full size, but is not charged for one yet.
	if reservationMB == nil {
		return nil, nil
	}

	swap := max(memoryMB-*reservationMB, 0) * int64(1024*1024)

	return resource.NewQuantity(swap, resource.BinarySI), nil
}

// memoryReservationLocked reports whether the VM pins its memory reservation
// to its size. The VM's own setting wins over the class default.
func memoryReservationLocked(
	vm *vmopv1.VirtualMachine,
	vmClass *vmopv1.VirtualMachineClass) bool {

	if m := vm.Spec.MemoryAdvanced; m != nil && m.ReservationLockedToMax != nil {
		return *m.ReservationLockedToMax
	}
	if m := vmClass.Spec.MemoryAdvanced; m != nil {
		return ptr.DerefWithDefault(vmopv1.ClassBoolDefault(m.ReservationLockedToMax), false)
	}
	return false
}

// effectiveMemoryMB returns the memory size of the VM in MiB, from the VM,
// then the typed class default, and finally the raw class ConfigSpec.
func effectiveMemoryMB(
	vm *vmopv1.VirtualMachine,
	vmClass *vmopv1.VirtualMachineClass,
	classConfigSpec vimtypes.VirtualMachineConfigSpec) int64 {

	if vm.Spec.Memory != nil {
		return quantityToMB(*vm.Spec.Memory)
	}
	if q := vmopv1.ClassResourceDefaultOrNil(vmClass.Spec.Memory); q != nil {
		return virtualmachine.MemoryQuantityToMb(*q)
	}
	return classConfigSpec.MemoryMB
}

// effectiveMemoryReservationMB returns the memory reservation of the VM in
// MiB, or nil if there is none. It comes from the VM, then the non-zero typed
// class request. A typed class limit with no request and no memory allocation
// in the ConfigSpec replaces the whole allocation, so the provider reserves 0.
// Otherwise it is the reservation in the ConfigSpec allocation, which holds a
// value the typed request cannot, such as 0.
func effectiveMemoryReservationMB(
	vm *vmopv1.VirtualMachine,
	vmClass *vmopv1.VirtualMachineClass,
	classConfigSpec vimtypes.VirtualMachineConfigSpec) *int64 {

	if r := vm.Spec.Resources; r != nil && r.Requests != nil && r.Requests.Memory != nil {
		return ptr.To(quantityToMB(*r.Requests.Memory))
	}

	if q := vmopv1.ClassResourceNonZeroDefault(vmClass.Spec.Resources.Requests.Memory); q != nil {
		return ptr.To(virtualmachine.MemoryQuantityToMb(*q))
	}

	if classConfigSpec.MemoryAllocation == nil &&
		vmopv1.ClassResourceNonZeroDefault(vmClass.Spec.Resources.Limits.Memory) != nil {

		return ptr.To(int64(0))
	}

	if a := classConfigSpec.MemoryAllocation; a != nil {
		return a.Reservation
	}
	return nil
}

// quantityToMB converts a quantity of bytes to MiB, rounding down as the
// provider does when it applies a VM's memory to its ConfigSpec.
func quantityToMB(q resource.Quantity) int64 {
	return q.Value() / (1024 * 1024)
}
