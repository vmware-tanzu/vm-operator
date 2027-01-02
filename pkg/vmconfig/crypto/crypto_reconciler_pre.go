// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crypto

import (
	"context"
	"errors"
	"fmt"

	"github.com/vmware/govmomi/crypto"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	byokv1 "github.com/vmware-tanzu/vm-operator/external/byok/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/paused"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/crypto/internal"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

type ptrCfgSpec = *vimtypes.VirtualMachineConfigSpec
type ptrDevCfgSpec = *vimtypes.VirtualDeviceConfigSpec

type cryptoKey struct {
	id                string
	provider          string
	isDefaultProvider bool
}

// cryptoKeys remembers the keys resolved during one call to Reconcile, so that
// the VM and its disks validate a key with vCenter only once. Nothing is kept
// across calls, since a provider or key can change in vCenter at any time.
type cryptoKeys struct {
	// byEncryptionClass is keyed by the name of an EncryptionClass in the VM's
	// namespace.
	byEncryptionClass map[string]cryptoKey

	// defaultProvider is the key of the default key provider. Its provider is
	// empty until one is found.
	defaultProvider cryptoKey
}

type reconcileArgs struct {
	k8sClient             ctrlclient.Client
	vimClient             *vim25.Client
	vm                    *vmopv1.VirtualMachine
	moVM                  mo.VirtualMachine
	configSpec            ptrCfgSpec
	curKey                cryptoKey
	newKey                cryptoKey
	isEncStorPolicy       bool
	profileID             string
	hasVTPM               bool
	addVTPM               bool
	remVTPM               bool
	encryptionClassName   string
	useDefaultKeyProvider bool

	// keys is a pointer because reconcileArgs is passed by value.
	keys *cryptoKeys

	// underVAC is true when the VM already exists and specifies a
	// VolumeAttributesClass while the StoragePolicyMutability capability is
	// enabled, see kubeutil.IsVMUnderVAC.
	//
	// The storage policy of such a VM, and the encryption that policy
	// requires, is applied by the VirtualMachineInfraMigration (VMIM) that
	// moves the VM to the VolumeAttributesClass's storage policy. It is not
	// applied by this reconciler. So, for a VM that is under a
	// VolumeAttributesClass, this reconciler:
	//
	//   - Does not encrypt the VM because the VolumeAttributesClass's storage
	//     policy is encrypted, since the VMIM encrypts it with the resolved
	//     key, see encryptForStorage.
	//   - Writes no storage profile on the VM's disks. The VMIM applies the
	//     storage policy to the VM home and to PVC-backed disks, but it does not
	//     cover a disk with no PVC, such as a fast-deploy disk, which is left as
	//     it is.
	//
	// Whether the VM's storage policy is encrypted is still taken from the
	// VolumeAttributesClass, which lets a VM that the VMIM encrypted pass
	// validation without a vTPM or an encrypted StorageClass.
	//
	// A VM that is being created is never under a VolumeAttributesClass. No
	// VMIM exists for it yet, so this reconciler encrypts it, as it does for
	// a VM that is not under a VolumeAttributesClass.
	//
	// Re-keying an encrypted VM is not skipped for a VM that is under a
	// VolumeAttributesClass. A VMIM that moves the VM to another datastore keeps
	// the VM's current key, and so can leave the VM with a key other than the
	// one this reconciler resolves. This reconciler re-keys the VM to the
	// resolved key, as it does for a VM that is not under a
	// VolumeAttributesClass, and writes no storage profile with it. It does so
	// only once the change to the VolumeAttributesClass is complete, see
	// vacChangeInProgress.
	underVAC bool
}

// encryptForStorage returns true if this reconciler should encrypt the VM
// because the VM's storage policy requires encryption. It never does for a VM
// that is under a VolumeAttributesClass, since the VMIM encrypts that VM, see
// underVAC.
func (a reconcileArgs) encryptForStorage() bool {
	return a.isEncStorPolicy && !a.underVAC
}

// vacChangeInProgress returns true if the VM is under a VolumeAttributesClass,
// see underVAC, and the VMIM has not yet finished moving the VM to it. This
// reconciler does not re-key the VM until then, or else the re-key could race
// with the VMIM. It also reports VirtualMachineEncryptionSynced from the VMIM
// until then, see reportInfraMigration, since the VM's crypto state does not
// yet describe the result of the move.
//
// Unlike for a PVC, an empty status.volumeAttributesClassName counts as a
// change in progress, since only a completed migration records it. So a VM
// that was created with a VolumeAttributesClass, and never migrated, is not
// re-keyed until its class is recorded. VM Operator recording the class when
// it creates the VM is tracked by vmop-4540 and is not done here.
func (a reconcileArgs) vacChangeInProgress() bool {
	return a.underVAC &&
		(a.vm.Status.VolumeAttributesClassName == "" ||
			isVACChangeInProgress(
				a.vm.Spec.VolumeAttributesClassName,
				a.vm.Status.VolumeAttributesClassName))
}

// isVACChangeInProgress returns true if an object is being moved to the
// VolumeAttributesClass it specifies, i.e. the VolumeAttributesClass that the
// object is observed to have is not the one it specifies. It is used for a PVC,
// whose observed VolumeAttributesClass is status.currentVolumeAttributesClassName.
//
// An empty observed VolumeAttributesClass counts as in sync. Nothing records
// one for a PVC that has never been moved, and treating that as a change in
// progress would mean the PVC is never re-keyed. The consequence is that the
// first move of a PVC to a VolumeAttributesClass is not seen as in progress,
// since nothing is recorded until that move completes.
func isVACChangeInProgress(specName, observedName string) bool {
	return observedName != "" && observedName != specName
}

// logSkipEncryptVM logs that this reconciler does not encrypt the VM, since it
// is under a VolumeAttributesClass and the VMIM encrypts it, see
// reconcileArgs.underVAC.
func logSkipEncryptVM(ctx context.Context, args reconcileArgs) {
	pkglog.FromContextOrDefault(ctx).V(4).Info(
		"Skipping encryption of VM under a VolumeAttributesClass",
		"volumeAttributesClassName", args.vm.Spec.VolumeAttributesClassName,
		"profileID", args.profileID,
		"isEncryptedStoragePolicy", args.isEncStorPolicy)
}

var (
	// ErrMustUseVTPMOrEncryptedStorageClass is returned by the Reconcile
	// function if an EncryptionClass is specified without using an encrypted
	// StorageClass or vTPM.
	ErrMustUseVTPMOrEncryptedStorageClass = errors.New(
		"must use encrypted StorageClass or have vTPM")

	// ErrMustNotUseVTPMOrEncryptedStorageClass is returned by the Reconcile
	// function is an encrypted StorageClass or vTPM are used without specifying
	// an EncryptionClass or if there is no default key provider.
	ErrMustNotUseVTPMOrEncryptedStorageClass = errors.New(
		"vTPM and/or encrypted StorageClass require encryption")

	// ErrNoDefaultKeyProvider is returned by the Reconcile function if an
	// existing VM is encrypted, no EncryptionClass is specified, and there is
	// no default key provider.
	ErrNoDefaultKeyProvider = errors.New("no default key provider")

	// ErrInvalidKeyProvider is returned if the key provider specified by an
	// EncryptionClass is invalid.
	ErrInvalidKeyProvider = errors.New("invalid key provider")

	// ErrInvalidKeyID is returned if the key id specified by an
	// EncryptionClass is invalid.
	ErrInvalidKeyID = errors.New("invalid key id")

	// ErrPVCNotFound is returned if the PVC is not found.
	ErrPVCNotFound = errors.New("PVC not found")
)

func (r reconciler) Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec ptrCfgSpec) error {

	if ctx == nil {
		panic("context is nil")
	}
	if k8sClient == nil {
		panic("k8sClient is nil")
	}
	if vimClient == nil {
		panic("vimClient is nil")
	}
	if vm == nil {
		panic("vm is nil")
	}
	if configSpec == nil {
		panic("configSpec is nil")
	}

	var (
		err  error
		args = reconcileArgs{
			k8sClient:  k8sClient,
			vimClient:  vimClient,
			vm:         vm,
			moVM:       moVM,
			configSpec: configSpec,
			keys: &cryptoKeys{
				byEncryptionClass: map[string]cryptoKey{},
			},
		}
	)

	// Record the VM's desired EncryptionClassName and whether or not to use
	// the default provider for rekeying existing VMs.
	if c := vm.Spec.Crypto; c == nil {
		args.useDefaultKeyProvider = true
	} else {
		args.encryptionClassName = c.EncryptionClassName
		args.useDefaultKeyProvider = ptr.DerefWithDefault(c.UseDefaultKeyProvider, true)
	}

	// Check to if the VM is currently encrypted and record the current provider
	// ID and key ID.
	args.curKey = getCurCryptoKey(moVM)

	// Check whether or not the VM's storage policy supports encryption. The
	// policy comes from spec.volumeAttributesClassName when the VM is under a
	// VolumeAttributesClass, since it takes precedence over spec.storageClass.
	args.isEncStorPolicy, args.profileID, err = kubeutil.IsEncryptedStoragePolicyForVM(
		ctx,
		k8sClient,
		vm)
	if err != nil {
		return err
	}

	// Record whether the existing VM is under a VolumeAttributesClass, in which
	// case the VMIM, not this reconciler, applies its storage policy and
	// encryption, see reconcileArgs.underVAC. A new VM is never under one.
	//
	// This precedes the check for a task below, since the VMIM moves the VM with
	// a task that runs on it. That is when the status has to be reported from the
	// VMIM, see reportInfraMigration.
	if args.moVM.Config != nil {
		args.underVAC = kubeutil.IsVMUnderVAC(ctx, vm)
	}

	if paused.ByAdmin(moVM) ||
		paused.ByDevOps(vm) ||
		pkgctx.HasVMRunningTask(ctx, false) {

		// If the VM is paused or has a task, just update the status.
		return updateStatus(ctx, args, false)
	}

	// Record whether the VM has, is adding, or is removing a vTPM.
	args.hasVTPM, args.addVTPM, args.remVTPM = hasVTPM(moVM, configSpec)

	if args.moVM.Config == nil {
		// A new VM is being created.
		return r.reconcileCreate(ctx, args)
	}

	// An existing VM is being updated.
	return r.reconcileUpdate(ctx, args)
}

func (r reconciler) reconcileCreate(
	ctx context.Context,
	args reconcileArgs) error {

	var err error

	if args.encryptionClassName != "" {

		//
		// The new VM specifies an EncryptionClass.
		//

		// Get the provider and key from the EncryptionClass.
		args.newKey, err = getCryptoKeyFromEncryptionClass(ctx, args, args.encryptionClassName)
		if err != nil {
			return setConditionAndReturnErr(args, err, ReasonInternalError)
		}

		if !args.hasVTPM && !args.addVTPM && !args.isEncStorPolicy {
			// The VM does not meet the requirements for encryption.
			return setConditionAndReturnErr(
				args,
				ErrMustUseVTPMOrEncryptedStorageClass,
				ReasonInvalidState)
		}

		// Encrypt the VM with the provider & key from the EncryptionClass.
		return doOp(ctx, args, doEncrypt)
	}

	// Attempt to get the default key provider.
	args.newKey = getCryptoKeyFromDefaultProvider(ctx, args)

	if args.newKey.provider == "" {

		//
		// There is no default key provider.
		//

		if args.hasVTPM || args.addVTPM || args.isEncStorPolicy {

			// The VM has a configuration that requires encryption.
			return setConditionAndReturnErr(
				args,
				ErrMustNotUseVTPMOrEncryptedStorageClass,
				ReasonNoDefaultKeyProvider)
		}

	} else {

		//
		// There is a default key provider.
		//

		if args.hasVTPM || args.addVTPM || args.isEncStorPolicy {

			//
			// The new VM meets the requirements to be encrypted.
			//

			// Encrypt the VM with the default key provider.
			return doOp(ctx, args, doEncrypt)
		}
	}

	// The new VM does not use encryption.
	return nil
}

func (r reconciler) reconcileUpdate(
	ctx context.Context,
	args reconcileArgs) error {

	var (
		err       error
		vmChanged bool
	)

	if args.encryptionClassName != "" {
		// The existing VM specifies an EncryptionClass.
		vmChanged, err = r.reconcileUpdateEncryptionClass(ctx, args)

	} else if args.useDefaultKeyProvider {
		// The existing VM indicates the default key provider should be used in
		// absence of the EncryptionClass.
		vmChanged, err = r.reconcileUpdateDefaultKeyProvider(ctx, args)
	}

	if err != nil {
		return err
	}

	fcdChanged, err := r.reconcileUpdateFCDs(ctx, args)
	if err != nil {
		return err
	}

	if vmChanged || fcdChanged {
		// A change was made to the existing VM to update its encryption state.
		return nil
	}

	//
	// The existing VM is not subject to any changes, i.e. its observed
	// encryption state is synchronized with its desired encryption state.
	//

	// Update the VM's status.
	return updateStatus(ctx, args, true)
}

func (r reconciler) reconcileUpdateEncryptionClass(
	ctx context.Context,
	args reconcileArgs) (bool, error) {

	var err error

	// Get the provider and key from the EncryptionClass.
	args.newKey, err = getCryptoKeyFromEncryptionClass(ctx, args, args.encryptionClassName)
	if err != nil {
		return false, setConditionAndReturnErr(args, err, ReasonInternalError)
	}

	if args.curKey.provider == "" {

		//
		// The existing VM is not encrypted.
		//

		if args.underVAC && args.isEncStorPolicy &&
			!args.hasVTPM && !args.addVTPM {

			//
			// The VM is under a VolumeAttributesClass whose storage policy is
			// encrypted and does not have a vTPM, so the VMIM, not this
			// reconciler, encrypts it. See reconcileArgs.underVAC.
			//
			// When the storage policy is not encrypted, the VMIM does not
			// encrypt the VM, so there is nothing to wait for. The VM is not
			// skipped, and the encryption below reports that the VM's
			// EncryptionClass requires an encrypted storage policy or a vTPM.
			//

			logSkipEncryptVM(ctx, args)
			return false, nil
		}

		// Encrypt the existing VM.
		return true, doOp(ctx, args, doEncrypt)
	}

	//
	// The existing VM is encrypted.
	//

	if args.curKey.provider != args.newKey.provider {

		//
		// The existing VM's key provider is different than the
		// specified key provider.
		//

		// Recrypt the existing VM.
		return recryptVM(ctx, args)

	}

	//
	// The existing VM's key provider is the same as the specified provider.
	//

	if args.newKey.id != "" {

		//
		// The specified key is non-empty. Please note, empty keys are ignored
		// as the keys *will* be empty when the default provider is used since
		// keys are generated on-demand by vSphere when a default provider is
		// used.
		//

		if args.newKey.id != args.curKey.id {

			//
			// The specified key is different than the existing key, which
			// means the existing VM should be recrypted.
			//

			// Recrypt the existing VM.
			return recryptVM(ctx, args)
		}
	}

	return false, nil
}

func (r reconciler) reconcileUpdateDefaultKeyProvider(
	ctx context.Context,
	args reconcileArgs) (bool, error) {

	// Attempt to get the default key provider.
	args.newKey = getCryptoKeyFromDefaultProvider(ctx, args)

	if args.curKey.provider == "" {

		//
		// The existing VM is not encrypted.
		//

		if args.newKey.provider != "" {

			//
			// There is a default key provider.
			//

			if args.hasVTPM || args.addVTPM || args.encryptForStorage() {

				//
				// The existing VM meets the requirements to be encrypted. Please
				// note, a VM that is under a VolumeAttributesClass does not meet
				// them because of its storage policy, only because of a vTPM.
				//

				// Encrypt the existing VM.
				return true, doOp(ctx, args, doEncrypt)
			}

			if args.underVAC && args.isEncStorPolicy {
				// The VM's storage policy is encrypted, but the VMIM, not this
				// reconciler, encrypts a VM that is under a VolumeAttributesClass.
				logSkipEncryptVM(ctx, args)
			}
		}

	} else {

		//
		// The existing VM is encrypted.
		//

		if args.newKey.provider == "" {

			//
			// There is no default key provider.
			//

			return false, setConditionAndReturnErr(
				args,
				ErrNoDefaultKeyProvider,
				ReasonNoDefaultKeyProvider)
		}

		if args.curKey.provider != args.newKey.provider {

			//
			// The existing VM's key provider is different than the
			// specified key provider.
			//

			// Recrypt the existing VM.
			return recryptVM(ctx, args)
		}
	}

	return false, nil
}

// recryptVM recrypts the existing VM with the key in args.newKey and returns
// true, unless the change to the VM's VolumeAttributesClass is in progress.
func recryptVM(ctx context.Context, args reconcileArgs) (bool, error) {
	if args.vacChangeInProgress() {
		// VirtualMachineEncryptionSynced is not touched here. Since nothing was
		// changed, the caller goes on to updateStatus, which reports it from the
		// VMIM while the change is in progress, see reportInfraMigration.
		pkglog.FromContextOrDefault(ctx).V(4).Info(
			"Skipping VM recrypt while the VolumeAttributesClass change is in progress",
			"volumeAttributesClassName", args.vm.Spec.VolumeAttributesClassName,
			"observedVolumeAttributesClassName", args.vm.Status.VolumeAttributesClassName,
			"currentProviderID", args.curKey.provider,
			"currentKeyID", args.curKey.id,
			"newProviderID", args.newKey.provider,
			"newKeyID", args.newKey.id)
		return false, nil
	}
	return true, doOp(ctx, args, doRecrypt)
}

func (r reconciler) reconcileUpdateFCDs(
	ctx context.Context,
	args reconcileArgs) (bool, error) {

	// TODO: This isn't necessarily wrong - no disks so nothing to do - but it really
	// here to limit having to update all the existing tests, so GetVolumeInfoFromVM()
	// won't panic. In real situations, this won't hardly be empty.
	if len(args.vm.Spec.Volumes) == 0 {
		return false, nil
	}

	info, ok := pkgvol.FromContext(ctx)
	if !ok {
		info = pkgvol.GetVolumeInfoFromVM(args.vm, args.moVM)
	}

	// This is very much a bolted on change but it is mostly self-contained
	// so it is easier to crossport and less likely to cause any other issues
	// elsewhere. There are many improvements possible, both in this code and
	// within the larger reconcile like not repeatability looking up the same
	// storage class and key provider, and not fetching the PVCs multiple times.
	// We should also better report errors here on the individual volumes via
	// its conditions.

	logger := pkglog.FromContextOrDefault(ctx)
	var changed bool

	for _, diskInfo := range info.Disks {
		if !diskInfo.FCD {
			// Any non-FCDs are handled earlier in onRecryptDisks().
			continue
		}

		volume := info.Volumes[diskInfo.Target.String()]
		if volume == nil || volume.PersistentVolumeClaim == nil {
			continue
		}

		logger := logger.WithValues("volName", volume.Name,
			"pvcName", volume.PersistentVolumeClaim.ClaimName,
			"diskUUID", diskInfo.UUID)

		pvc := &corev1.PersistentVolumeClaim{}
		pvcKey := ctrlclient.ObjectKey{
			Namespace: args.vm.Namespace,
			Name:      volume.PersistentVolumeClaim.ClaimName,
		}
		if err := args.k8sClient.Get(ctx, pvcKey, pvc); err != nil {
			// NOTE: I don't think we'll even get here if PVC is missing.
			return false, setConditionAndReturnErr(
				args,
				ErrPVCNotFound,
				ReasonInternalError) // TODO: better reason if reachable.
		}

		// TODO: We're using the target ID to match disks/volumes between the VM Spec and
		// the VM's current HW config. I think this gives us a possible race: if the PVC
		// at a target ID is changed, the detach of old, attach of new happens async from
		// us via CNS. I think this may just be a general issue of how we're using this
		// even elsewhere, but the effects may be limited because we're generally read-only
		// only so things will clear up on a later reconcile. Here that is different because
		// we're doing a reconfigure.
		// This might not be a huge issue in practice, because once the old PVC stops being
		// referenced in a VM Spec, CSI will take over the encryption of the PVC.
		// If we need to handle that here, I think what we'll have to do is to check the VM
		// status and match the disk UUID and target ID here with the diskInfo.UUID.

		var (
			storageClassName = ptr.Deref(pvc.Spec.StorageClassName)
			pvcUnderVAC      = kubeutil.IsPVCUnderVAC(ctx, pvc)
		)

		// Carry the PVC's StorageClass and VolumeAttributesClass in every log
		// below, since either one decides its storage policy.
		logger = logger.WithValues(
			"storageClassName", storageClassName,
			"volumeAttributesClassName",
			ptr.Deref(pvc.Spec.VolumeAttributesClassName))

		if storageClassName == "" && !pvcUnderVAC {
			// NB: A PVC does not need a StorageClass when it is under a
			// VolumeAttributesClass, since the VolumeAttributesClass's storage
			// policy applies. Elsewhere we don't support the k8s default
			// StorageClass label.
			logger.V(4).Info("Skipping PVC with no storage class name")
			continue
		}

		// NB: The VM's storage policy does not apply to a PVC, so check the
		// PVC's own storage policy. It comes from the PVC's
		// VolumeAttributesClass when it specifies one and the
		// StoragePolicyMutability capability is enabled, otherwise from the
		// PVC's StorageClass.
		isEncStorPolicy, profileID, err := kubeutil.IsEncryptedStoragePolicyForPVC(
			ctx,
			args.k8sClient,
			pvc)
		if err != nil {
			logger.Error(err, "Failed to get encrypted storage policy",
				"profileID", profileID)
			return false, err
		}
		if !isEncStorPolicy {
			logger.V(4).Info("Skipping volume with non-encrypted storage policy",
				"profileID", profileID)
			continue
		}

		// An FCD that is not encrypted, and whose PVC is under a
		// VolumeAttributesClass, is encrypted by the VMIM, not by this
		// reconciler, just as for a VM, see reconcileArgs.underVAC. So there is
		// nothing to encrypt, and no storage profile to write. This precedes
		// resolving the key since there is no key to apply.
		currentKey := diskInfo.CryptoKey
		disk := diskInfo.Device

		if currentKey == nil && pvcUnderVAC {
			logger.V(4).Info("Skipping unencrypted FCD of PVC under a VAC",
				"disk", diskInfo.FileName)
			continue
		}

		// If PVC has encryption class annotation, use it; otherwise use default provider.
		var desiredKey cryptoKey
		desiredEncClassName := pvc.Annotations[pkgconst.PVCEncryptionClassNameAnnotation]
		if desiredEncClassName != "" {
			// Use the specified encryption class.
			desiredKey, err = getCryptoKeyFromEncryptionClass(ctx, args, desiredEncClassName)
			if err != nil {
				logger.Error(err, "Failed to get crypto key from encryption class",
					"encryptionClassName", desiredEncClassName)
				return false, setConditionAndReturnErr(args, err, ReasonInternalError)
			}
		} else {
			desiredKey = getCryptoKeyFromDefaultProvider(ctx, args)
			if desiredKey.provider == "" {
				// There is no default key provider.
				return false, setConditionAndReturnErr(
					args,
					ErrNoDefaultKeyProvider,
					ReasonNoDefaultKeyProvider)
			}
		}

		logger.Info("PVC encrypted",
			"pvcName", pvc.Name, "currentKey", currentKey,
			"desiredKey", fmt.Sprintf("%+v", desiredKey)) // NB: Keep diff small - fields aren't public.

		if currentKey == nil {
			// BMV: PVC StorageClass is immutable so I don't think this should happen.
			// Note though there is similar code for encrypting an existing VM.

			// FCD is not encrypted but should be -> encrypt.
			if updateFCDBackingForEncrypt(args, disk, desiredKey, profileID) {
				logger.Info(
					"Encrypt FCD",
					"disk", diskInfo.FileName,
					"providerID", desiredKey.provider,
					"keyID", desiredKey.id,
					"isDefaultProvider", desiredKey.isDefaultProvider)
				changed = true
			}
		} else {
			// FCD is encrypted -> check if recrypt needed
			needsRecrypt := false

			// Provider comparison
			if currentKey.ProviderId != nil && currentKey.ProviderId.Id != desiredKey.provider {
				needsRecrypt = true
			}

			// For default provider, key ID comparison is skipped (keys are generated on-demand)
			if !desiredKey.isDefaultProvider && desiredKey.id != "" {
				if currentKey.KeyId != desiredKey.id {
					needsRecrypt = true
				}
			}

			if needsRecrypt {
				// The FCD of a PVC that is under a VolumeAttributesClass is not
				// recrypted until the change to it is complete, just as for the VM,
				// see reconcileArgs.vacChangeInProgress. The recrypt writes no
				// storage profile.
				if pvcUnderVAC && isVACChangeInProgress(
					ptr.Deref(pvc.Spec.VolumeAttributesClassName),
					ptr.Deref(pvc.Status.CurrentVolumeAttributesClassName)) {

					logger.V(4).Info(
						"Skipping FCD recrypt while the VolumeAttributesClass change is in progress",
						"disk", diskInfo.FileName,
						"observedVolumeAttributesClassName",
						ptr.Deref(pvc.Status.CurrentVolumeAttributesClassName))
					continue
				}

				if updateFCDBackingForRecrypt(args, disk, desiredKey) {
					logger.Info(
						"Recrypt FCD",
						"disk", diskInfo.FileName,
						"currentProviderID", currentKey.ProviderId.Id,
						"currentKeyID", currentKey.KeyId,
						"newProviderID", desiredKey.provider,
						"newKeyID", desiredKey.id,
						"isDefaultProvider", desiredKey.isDefaultProvider)
					changed = true
				}
			}
		}
	}

	return changed, nil
}

func setConditionAndReturnErr(args reconcileArgs, err error, r Reason) error {
	if errors.Is(err, ErrInvalidKeyProvider) || errors.Is(err, ErrInvalidKeyID) {
		r = ReasonEncryptionClassInvalid
	} else if apierrors.IsNotFound(err) {
		r = ReasonEncryptionClassNotFound
	}
	conditions.MarkError(
		args.vm,
		vmopv1.VirtualMachineEncryptionSynced,
		r.String(),
		err)
	return err
}

func updateStatus(
	ctx context.Context,
	args reconcileArgs,
	doValidation bool) error {

	// While the VMIM is moving the VM to the VolumeAttributesClass in its spec,
	// the condition reports the VMIM, not the crypto state, which is still
	// recorded below.
	fromVMIM, err := reportInfraMigration(ctx, args)
	if err != nil {
		return err
	}

	if args.curKey.provider == "" {

		//
		// The existing VM is not encrypted.
		//

		args.vm.Status.Crypto = nil
		if !fromVMIM {
			conditions.Delete(args.vm, vmopv1.VirtualMachineEncryptionSynced)
		}
		return nil
	}

	//
	// The existing VM is encrypted.
	//

	if !fromVMIM {
		conditions.MarkTrue(args.vm, vmopv1.VirtualMachineEncryptionSynced)
	}

	if args.vm.Status.Crypto == nil {
		args.vm.Status.Crypto = &vmopv1.VirtualMachineCryptoStatus{}
	}
	args.vm.Status.Crypto.ProviderID = args.curKey.provider
	args.vm.Status.Crypto.KeyID = args.curKey.id

	// Because the VM has an encryption key, we know the VM's config files /
	// home dir are/is encrypted.
	args.vm.Status.Crypto.Encrypted = []vmopv1.VirtualMachineEncryptionType{
		vmopv1.VirtualMachineEncryptionTypeConfig,
	}

	// Check to see if the any of the VM's disks are encrypted.
	if args.moVM.Config != nil && areAnyDisksEncrypted(args) {
		args.vm.Status.Crypto.Encrypted = append(
			args.vm.Status.Crypto.Encrypted,
			vmopv1.VirtualMachineEncryptionTypeDisks,
		)
	}

	if !doValidation || fromVMIM {
		// The validation only matters once the VM has the storage policy it is
		// validated against, which is when the VMIM is done.
		return nil
	}

	return doOp(ctx, args, doUpdateEncrypted)
}

func areAnyDisksEncrypted(args reconcileArgs) bool {
	for _, baseDev := range args.moVM.Config.Hardware.Device {
		if disk, ok := baseDev.(*vimtypes.VirtualDisk); ok {
			switch tBack := disk.Backing.(type) {
			case *vimtypes.VirtualDiskFlatVer2BackingInfo:
				if tBack.KeyId != nil {
					return true
				}
			case *vimtypes.VirtualDiskSeSparseBackingInfo:
				if tBack.KeyId != nil {
					return true
				}
			case *vimtypes.VirtualDiskSparseVer2BackingInfo:
				if tBack.KeyId != nil {
					return true
				}
			}
		}
	}
	return false
}

func doOp(
	ctx context.Context,
	args reconcileArgs,
	fn func(context.Context, reconcileArgs) (string, Reason, []string, error)) error {

	op, reason, msgs, err := fn(ctx, args)
	if err != nil {
		return err
	}

	if reason == 0 && len(msgs) == 0 {
		internal.SetOperation(ctx, op)
	} else {
		markEncryptionStateNotSynced(args.vm, op, reason, msgs...)
	}

	return nil
}

func doEncrypt(
	ctx context.Context,
	args reconcileArgs) (string, Reason, []string, error) {

	op := "encrypting"
	r, m, err := onEncrypt(ctx, args)
	return op, r, m, err
}

func doRecrypt(
	ctx context.Context,
	args reconcileArgs) (string, Reason, []string, error) {

	op := "recrypting"
	r, m, err := onRecrypt(ctx, args)
	return op, r, m, err
}

func doUpdateEncrypted(
	ctx context.Context,
	args reconcileArgs) (string, Reason, []string, error) {

	op := "updating encrypted"
	r, m, err := onUpdateEncrypted(ctx, args)
	return op, r, m, err
}

func getCurCryptoKey(moVM mo.VirtualMachine) cryptoKey {
	var curKey cryptoKey
	if moVM.Config == nil {
		return curKey
	}
	if kid := moVM.Config.KeyId; kid != nil {
		curKey.id = kid.KeyId
		if pid := kid.ProviderId; pid != nil {
			curKey.provider = pid.Id
		}
	}
	return curKey
}

func getCryptoKeyFromEncryptionClass(
	ctx context.Context,
	args reconcileArgs,
	encryptionClassName string) (cryptoKey, error) {

	if key, ok := args.keys.byEncryptionClass[encryptionClassName]; ok {
		return key, nil
	}

	var (
		obj    byokv1.EncryptionClass
		objKey = ctrlclient.ObjectKey{
			Namespace: args.vm.Namespace,
			Name:      encryptionClassName,
		}
	)

	if err := args.k8sClient.Get(ctx, objKey, &obj); err != nil {
		return cryptoKey{}, err
	}

	m := crypto.NewManagerKmip(args.vimClient)
	if ok, _ := m.IsValidProvider(ctx, obj.Spec.KeyProvider); !ok {
		return cryptoKey{}, ErrInvalidKeyProvider
	}

	isNative, _ := m.IsNativeProvider(ctx, obj.Spec.KeyProvider)
	if !isNative && obj.Spec.KeyID != "" {
		if ok, _ := m.IsValidKey(ctx, obj.Spec.KeyProvider, obj.Spec.KeyID); !ok {
			return cryptoKey{}, ErrInvalidKeyID
		}
	}

	key := cryptoKey{
		id:       obj.Spec.KeyID,
		provider: obj.Spec.KeyProvider,
	}
	args.keys.byEncryptionClass[encryptionClassName] = key

	return key, nil
}

func getCryptoKeyFromDefaultProvider(
	ctx context.Context,
	args reconcileArgs) cryptoKey {

	if key := args.keys.defaultProvider; key.provider != "" {
		return key
	}

	m := crypto.NewManagerKmip(args.vimClient)
	providerID, _ := m.GetDefaultKmsClusterID(ctx, nil, true)
	key := cryptoKey{
		id:                "",
		provider:          providerID,
		isDefaultProvider: true,
	}

	// The error is discarded, so an empty provider may mean the call failed.
	// Storing it is harmless, since only a key with a provider is reused.
	args.keys.defaultProvider = key

	return key
}

func onEncrypt(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	logger := pkglog.FromContextOrDefault(ctx)

	reason, msgs, err := validateEncrypt(ctx, args)
	if reason > 0 || len(msgs) > 0 || err != nil {
		return reason, msgs, err
	}

	args.configSpec.Crypto = &vimtypes.CryptoSpecEncrypt{
		CryptoKeyId: vimtypes.CryptoKeyId{
			ProviderId: &vimtypes.KeyProviderId{
				Id: args.newKey.provider,
			},
			KeyId: args.newKey.id,
		},
	}

	logger.Info(
		"Encrypt VM",
		"newKeyID", args.newKey.id,
		"newProviderID", args.newKey.provider,
		"newProviderIsDefault", args.newKey.isDefaultProvider)

	return 0, nil, nil
}

func onRecrypt(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	logger := pkglog.FromContextOrDefault(ctx)

	reason, msgs, err := validateRecrypt(ctx, args)
	if reason > 0 || len(msgs) > 0 || err != nil {
		return reason, msgs, err
	}

	args.configSpec.Crypto = &vimtypes.CryptoSpecShallowRecrypt{
		NewKeyId: vimtypes.CryptoKeyId{
			ProviderId: &vimtypes.KeyProviderId{
				Id: args.newKey.provider,
			},
			KeyId: args.newKey.id,
		},
	}

	recryptedDisks := onRecryptDisks(args)

	logger.Info(
		"Recrypt VM",
		"currentKeyID", args.curKey.id,
		"currentProviderID", args.curKey.provider,
		"newKeyID", args.newKey.id,
		"newProviderID", args.newKey.provider,
		"newProviderIsDefault", args.newKey.isDefaultProvider,
		"recryptedDisks", recryptedDisks)

	return 0, nil, nil
}

func onRecryptDisks(args reconcileArgs) []string {
	var fileNames []string
	for _, baseDev := range args.moVM.Config.Hardware.Device {
		if disk, ok := baseDev.(*vimtypes.VirtualDisk); ok {
			if disk.VDiskId == nil { // Skip FCDs

				switch tBack := disk.Backing.(type) {
				case *vimtypes.VirtualDiskFlatVer2BackingInfo:
					if tBack.KeyId != nil {
						if updateDiskBackingForRecrypt(args, disk) {
							fileNames = append(fileNames, tBack.FileName)
						}
					}
				case *vimtypes.VirtualDiskSeSparseBackingInfo:
					if tBack.KeyId != nil {
						if updateDiskBackingForRecrypt(args, disk) {
							fileNames = append(fileNames, tBack.FileName)
						}
					}
				case *vimtypes.VirtualDiskSparseVer2BackingInfo:
					if tBack.KeyId != nil {
						if updateDiskBackingForRecrypt(args, disk) {
							fileNames = append(fileNames, tBack.FileName)
						}
					}
				}
			}
		}
	}
	return fileNames
}

func updateDiskBackingForRecrypt(
	args reconcileArgs,
	disk *vimtypes.VirtualDisk) bool {

	devSpec := getOrCreateDeviceChangeForDisk(args, disk)
	if devSpec == nil {
		return false
	}

	if devSpec.Backing == nil {
		devSpec.Backing = &vimtypes.VirtualDeviceConfigSpecBackingSpec{}
	}

	// Set the device change's crypto spec to be the same as the VM's.
	devSpec.Backing.Crypto = args.configSpec.Crypto

	return true
}

func onUpdateEncrypted(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	logger := pkglog.FromContextOrDefault(ctx)

	reason, msgs, err := validateUpdateEncrypted(ctx, args)
	if reason > 0 || len(msgs) > 0 || err != nil {
		return reason, msgs, err
	}

	if pkgcfg.FromContext(ctx).Features.FastDeploy {
		var encryptedDisks []string

		// Encrypting the disks writes the storage profile of the VM's storage
		// policy on them. These are disks with no PVC, which the VMIM does not
		// cover. A VM under a VolumeAttributesClass gets no storage profile
		// from this reconciler, so they are left as they are, see
		// reconcileArgs.underVAC.
		if args.encryptForStorage() {
			encryptedDisks = onEncryptDisks(args)
		} else if args.underVAC && args.isEncStorPolicy {
			logger.V(4).Info(
				"Skipping encryption of disks with no PVC of VM under a VolumeAttributesClass",
				"volumeAttributesClassName", args.vm.Spec.VolumeAttributesClassName,
				"profileID", args.profileID)
		}
		if len(encryptedDisks) > 0 {
			logger.Info(
				"Update encrypted VM",
				"currentKeyID", args.curKey.id,
				"currentProviderID", args.curKey.provider,
				"encryptedDisks", encryptedDisks)
		}
	}

	return 0, nil, nil
}

func onEncryptDisks(args reconcileArgs) []string {
	var fileNames []string
	for _, baseDev := range args.moVM.Config.Hardware.Device {
		if disk, ok := baseDev.(*vimtypes.VirtualDisk); ok {
			if disk.VDiskId == nil { // Skip FCDs

				switch tBack := disk.Backing.(type) {
				case *vimtypes.VirtualDiskFlatVer2BackingInfo:
					if tBack.Parent == nil && tBack.KeyId == nil {
						if updateDiskBackingForEncrypt(args, disk) {
							fileNames = append(fileNames, tBack.FileName)
						}
					}
				case *vimtypes.VirtualDiskSeSparseBackingInfo:
					if tBack.Parent == nil && tBack.KeyId == nil {
						if updateDiskBackingForEncrypt(args, disk) {
							fileNames = append(fileNames, tBack.FileName)
						}
					}
				case *vimtypes.VirtualDiskSparseVer2BackingInfo:
					if tBack.Parent == nil && tBack.KeyId == nil {
						if updateDiskBackingForEncrypt(args, disk) {
							fileNames = append(fileNames, tBack.FileName)
						}
					}
				}
			}
		}
	}
	return fileNames
}

func updateDiskBackingForEncrypt(
	args reconcileArgs,
	disk *vimtypes.VirtualDisk) bool {

	devSpec := getOrCreateDeviceChangeForDisk(args, disk)
	if devSpec == nil {
		return false
	}

	if devSpec.Backing == nil {
		devSpec.Backing = &vimtypes.VirtualDeviceConfigSpecBackingSpec{}
	}

	// Update the device change's profile to use the encryption storage profile.
	devSpec.Profile = []vimtypes.BaseVirtualMachineProfileSpec{
		&vimtypes.VirtualMachineDefinedProfileSpec{
			ProfileId: args.profileID,
		},
	}

	// Set the device change's crypto spec to be the same as the one the VM is
	// currently using.
	devSpec.Backing.Crypto = &vimtypes.CryptoSpecEncrypt{
		CryptoKeyId: vimtypes.CryptoKeyId{
			KeyId: args.curKey.id,
			ProviderId: &vimtypes.KeyProviderId{
				Id: args.curKey.provider,
			},
		},
	}

	return true
}

// updateFCDBackingForEncrypt encrypts an unencrypted FCD with the given key
// and profile. This is used for FCD encryption which is independent of VM
// encryption.
func updateFCDBackingForEncrypt(
	args reconcileArgs,
	disk *vimtypes.VirtualDisk,
	key cryptoKey,
	profileID string) bool {

	devSpec := getOrCreateDeviceChangeForDisk(args, disk)
	if devSpec == nil {
		return false
	}

	if devSpec.Backing == nil {
		devSpec.Backing = &vimtypes.VirtualDeviceConfigSpecBackingSpec{}
	}

	// Update the device change's profile to use the encryption storage profile.
	devSpec.Profile = []vimtypes.BaseVirtualMachineProfileSpec{
		&vimtypes.VirtualMachineDefinedProfileSpec{
			ProfileId: profileID,
		},
	}

	// Set the device change's crypto spec to encrypt with the specified key.
	devSpec.Backing.Crypto = &vimtypes.CryptoSpecEncrypt{
		CryptoKeyId: vimtypes.CryptoKeyId{
			KeyId: key.id,
			ProviderId: &vimtypes.KeyProviderId{
				Id: key.provider,
			},
		},
	}

	return true
}

// updateFCDBackingForRecrypt recrypts an encrypted FCD with a new key.
// This is used for FCD recryption which is independent of VM recryption.
func updateFCDBackingForRecrypt(
	args reconcileArgs,
	disk *vimtypes.VirtualDisk,
	newKey cryptoKey) bool {

	devSpec := getOrCreateDeviceChangeForDisk(args, disk)
	if devSpec == nil {
		return false
	}

	if devSpec.Backing == nil {
		devSpec.Backing = &vimtypes.VirtualDeviceConfigSpecBackingSpec{}
	}

	// Set the device change's crypto spec to recrypt with the new key.
	devSpec.Backing.Crypto = &vimtypes.CryptoSpecShallowRecrypt{
		NewKeyId: vimtypes.CryptoKeyId{
			KeyId: newKey.id,
			ProviderId: &vimtypes.KeyProviderId{
				Id: newKey.provider,
			},
		},
	}

	return true
}

// getOrCreateDeviceChangeForDisk returns the device change for the specified
// disk. If there is an existing Edit change, that is returned. If there is an
// existing Add/Remove change, nil is returned. Otherwise a new Edit change is
// returned.
func getOrCreateDeviceChangeForDisk(
	args reconcileArgs,
	disk *vimtypes.VirtualDisk) *vimtypes.VirtualDeviceConfigSpec {

	for i := range args.configSpec.DeviceChange {
		if dc := args.configSpec.DeviceChange[i]; dc != nil {
			if ds := dc.GetVirtualDeviceConfigSpec(); ds != nil {
				if bd := ds.Device; bd != nil {
					if vd := bd.GetVirtualDevice(); vd != nil {
						if vd.Key == disk.Key {
							if ds.Operation == vimtypes.VirtualDeviceConfigSpecOperationEdit {
								return ds
							}
							return nil
						}
					}
				}
			}
		}
	}

	ds := &vimtypes.VirtualDeviceConfigSpec{
		Device:    disk,
		Operation: vimtypes.VirtualDeviceConfigSpecOperationEdit,
		Backing:   &vimtypes.VirtualDeviceConfigSpecBackingSpec{},
	}

	args.configSpec.DeviceChange = append(args.configSpec.DeviceChange, ds)

	return ds
}

func validateEncrypt(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	var (
		msgs   []string
		reason Reason
	)
	if r, m := validateStorageClassAndVTPM(ctx, args); r != 0 || len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	if r, m := validatePoweredOffNoSnapshots(args.moVM); len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	if r, m, err := validateDeviceChanges(ctx, args); err != nil {
		return 0, nil, err
	} else if len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	return reason, msgs, nil
}

func validateRecrypt(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	var (
		msgs   []string
		reason Reason
	)
	if r, m := validateStorageClassAndVTPM(ctx, args); r != 0 || len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	if hasSnapshotTree(args.moVM) {
		msgs = append(msgs, "not have snapshot tree")
		reason |= ReasonInvalidState
	}
	if r, m, err := validateDeviceChanges(ctx, args); err != nil {
		return 0, nil, err
	} else if len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	return reason, msgs, nil
}

func validateUpdateEncrypted(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	var (
		msgs   []string
		reason Reason
	)
	if r, m := validateStorageClassAndVTPM(ctx, args); r != 0 || len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	if isChangingSecretKey(args.configSpec) {
		msgs = append(msgs, "not add/remove/modify secret key")
		reason |= ReasonInvalidChanges
	}
	if r, m, err := validateDeviceChanges(ctx, args); err != nil {
		return 0, nil, err
	} else if len(m) > 0 {
		reason |= r
		msgs = append(msgs, m...)
	}
	return reason, msgs, nil
}

func validateStorageClassAndVTPM(
	ctx context.Context,
	args reconcileArgs) (Reason, []string) {
	var (
		msgs   []string
		reason Reason
	)
	if args.remVTPM {
		reason |= ReasonInvalidChanges
		msgs = append(msgs, "not remove vTPM")
	}
	if !args.hasVTPM && !args.addVTPM && !args.isEncStorPolicy {
		reason |= ReasonInvalidState
		msg := "use encryption storage class or have vTPM"
		if kubeutil.IsVMUnderVAC(ctx, args.vm) {
			// The VolumeAttributesClass's storage policy is the one that is
			// not encrypted, so that is what to change, not the StorageClass.
			msg = "use encryption storage policy in spec.volumeAttributesClassName or have vTPM"
		}
		msgs = append(msgs, msg)
	}
	return reason, msgs
}

func hasVTPM(moVM mo.VirtualMachine, configSpec ptrCfgSpec) (bool, bool, bool) {
	var (
		has bool
		add bool
		rem bool
	)
	if c := moVM.Config; c != nil {
		for i := range c.Hardware.Device {
			if _, ok := c.Hardware.Device[i].(*vimtypes.VirtualTPM); ok {
				has = true
				break
			}
		}
	}
	for i := range configSpec.DeviceChange {
		if devChange := configSpec.DeviceChange[i]; devChange != nil {
			if devSpec := devChange.GetVirtualDeviceConfigSpec(); devSpec != nil {
				if _, ok := devSpec.Device.(*vimtypes.VirtualTPM); ok {
					if devSpec.Operation == vimtypes.VirtualDeviceConfigSpecOperationAdd {
						add = true
					} else if devSpec.Operation == vimtypes.VirtualDeviceConfigSpecOperationRemove {
						rem = true
					}
					break
				}
			}
		}
	}
	return has, add, rem
}

func validatePoweredOffNoSnapshots(moVM mo.VirtualMachine) (Reason, []string) {
	var (
		msgs   []string
		reason Reason
	)
	if moVM.Summary.Runtime.PowerState != "" &&
		moVM.Summary.Runtime.PowerState != vimtypes.VirtualMachinePowerStatePoweredOff {

		msgs = append(msgs, "be powered off")
		reason |= ReasonInvalidState
	}
	if moVM.Snapshot != nil && moVM.Snapshot.CurrentSnapshot != nil {
		msgs = append(msgs, "not have snapshots")
		reason |= ReasonInvalidState
	}
	return reason, msgs
}

func validateDeviceChanges(
	ctx context.Context,
	args reconcileArgs) (Reason, []string, error) {

	var (
		msgs   []string
		reason Reason
	)

	for i := range args.configSpec.DeviceChange {
		if devChange := args.configSpec.DeviceChange[i]; devChange != nil {
			devSpec := devChange.GetVirtualDeviceConfigSpec()
			if ok, err := isAddEditDeviceSpecEncryptedSansPolicy(
				ctx,
				args,
				devSpec); err != nil {

				return 0, nil, err

			} else if ok {
				msgs = append(msgs, "specify policy when encrypting devices")
				reason |= ReasonInvalidChanges
			}
			if isEncryptedRawDiskMapping(devSpec) {
				msgs = append(msgs, "not encrypt raw disks")
				reason |= ReasonInvalidChanges
			}
			if isEncryptedDeviceNonDisk(devSpec) {
				msgs = append(msgs, "not encrypt non-disk devices")
				reason |= ReasonInvalidChanges
			}
			if isEncryptedDeviceWithMultipleBackings(devSpec) {
				msgs = append(msgs, "not encrypt devices with multiple backings")
				reason |= ReasonInvalidChanges
			}
		}
	}

	return reason, msgs, nil
}

var secretKeys = map[string]struct{}{
	"ancestordatafilekeys":           {},
	"cryptostate":                    {},
	"datafilekey":                    {},
	"encryption.required":            {},
	"encryption.required.vtpm":       {},
	"encryption.unspecified.default": {},
}

func isChangingSecretKey(configSpec ptrCfgSpec) bool {
	for i := range configSpec.ExtraConfig {
		if bov := configSpec.ExtraConfig[i]; bov != nil {
			if ov := bov.GetOptionValue(); ov != nil {
				if _, ok := secretKeys[ov.Key]; ok {
					return true
				}
			}
		}
	}
	return false
}

func isAddEditDeviceSpecEncryptedSansPolicy(
	ctx context.Context,
	args reconcileArgs,
	spec ptrDevCfgSpec) (bool, error) {

	if spec != nil {
		switch spec.Operation {
		case vimtypes.VirtualDeviceConfigSpecOperationAdd,
			vimtypes.VirtualDeviceConfigSpecOperationEdit:

			if backing := spec.Backing; backing != nil {
				switch backing.Crypto.(type) {

				case *vimtypes.CryptoSpecShallowRecrypt:
					// shallowRecrypt sans policy is supported

				case *vimtypes.CryptoSpecEncrypt,
					*vimtypes.CryptoSpecDeepRecrypt:

					// encrypt/deepRecrypt require policy

					for i := range spec.Profile {
						if ok, err := isEncryptedProfile(
							ctx,
							args,
							spec.Profile[i]); err != nil {

							return false, err

						} else if ok {

							// encrypt/deepRecrypt with policy
							return false, nil
						}
					}

					// encrypt/deepRecrypt without policy
					return true, nil
				}
			}
		case vimtypes.VirtualDeviceConfigSpecOperationRemove:
			// Removed devices do not affect encryption.
		}
	}
	return false, nil
}

func isEncryptedProfile(ctx context.Context,
	args reconcileArgs,
	spec vimtypes.BaseVirtualMachineProfileSpec) (bool, error) {

	if profile, ok := spec.(*vimtypes.VirtualMachineDefinedProfileSpec); ok {
		return kubeutil.IsEncryptedStorageProfile(
			ctx,
			args.k8sClient,
			profile.ProfileId)
	}
	return false, nil
}

func isEncryptedDeviceNonDisk(spec ptrDevCfgSpec) bool {
	if spec != nil {
		if backing := spec.Backing; backing != nil {
			switch backing.Crypto.(type) {
			case *vimtypes.CryptoSpecEncrypt,
				*vimtypes.CryptoSpecDeepRecrypt,
				*vimtypes.CryptoSpecShallowRecrypt:

				_, isDisk := spec.Device.(*vimtypes.VirtualDisk)
				if !isDisk {
					return true
				}
			}
		}
	}
	return false
}

func isEncryptedDeviceWithMultipleBackings(spec ptrDevCfgSpec) bool {
	if spec != nil {
		if backing := spec.Backing; backing != nil {
			switch backing.Crypto.(type) {
			case *vimtypes.CryptoSpecEncrypt,
				*vimtypes.CryptoSpecDeepRecrypt,
				*vimtypes.CryptoSpecShallowRecrypt:

				return spec.Backing.Parent != nil
			}
		}
	}
	return false
}

func isEncryptedRawDiskMapping(spec ptrDevCfgSpec) bool {
	if spec != nil {
		if backing := spec.Backing; backing != nil {
			switch backing.Crypto.(type) {
			case *vimtypes.CryptoSpecEncrypt,
				*vimtypes.CryptoSpecDeepRecrypt,
				*vimtypes.CryptoSpecShallowRecrypt:

				if disk, ok := spec.Device.(*vimtypes.VirtualDisk); ok {
					//nolint:gocritic
					switch disk.Backing.(type) {
					case *vimtypes.VirtualDiskRawDiskVer2BackingInfo:
						return true
					}
				}
			}
		}
	}
	return false
}

func hasSnapshotTree(moVM mo.VirtualMachine) bool {
	var snapshotTree []vimtypes.VirtualMachineSnapshotTree
	if si := moVM.Snapshot; si != nil {
		snapshotTree = si.RootSnapshotList
	}
	return hasSnapshotTreeInner(snapshotTree)
}

func hasSnapshotTreeInner(nodes []vimtypes.VirtualMachineSnapshotTree) bool {
	switch len(nodes) {
	case 0:
		return false
	case 1:
		return hasSnapshotTreeInner(nodes[0].ChildSnapshotList)
	default:
		return true
	}
}
