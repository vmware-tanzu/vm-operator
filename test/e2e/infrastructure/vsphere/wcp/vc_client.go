// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package wcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vmware/govmomi/vapi/library"
	nsapi "github.com/vmware/govmomi/vapi/namespace"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vapi/tags"
	zonesapi "github.com/vmware/govmomi/vapi/vcenter/consumptiondomains/zones"
	"github.com/vmware/govmomi/vim25/types"

	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
)

const (
	vapiRetryInterval = 2 * time.Second
	vapiRetryTimeout  = 30 * time.Second
	vapiCallTimeout   = 5 * time.Minute

	vapiSessionHeader = "Vmware-Api-Session-Id"

	pathNamespaceClusters = "/api/vcenter/namespace-management/clusters"
	pathSupervisors       = "/api/vcenter/namespace-management/supervisors"
	pathNamespaces        = "/api/vcenter/namespaces/instances"
	pathNamespacesV2      = pathNamespaces + "/v2"
	pathVMClasses         = "/api/vcenter/namespace-management/virtual-machine-classes"
	pathDatastores        = "/api/vcenter/datastore"
	pathHosts             = "/api/vcenter/host"
	pathVMs               = "/api/vcenter/vm"
	pathZones             = "/api/vcenter/consumption-domains/zones"
)

// wcpVCClient implements WorkloadManagementAPI using VAPI over HTTPS.
//
// The wrapped wcpDcliClient provides every method not overridden here, so
// operations without a VAPI implementation keep working through DCLI. Methods
// defined on wcpVCClient always take precedence.
type wcpVCClient struct {
	*wcpDcliClient

	rc       *rest.Client
	library  *library.Manager
	tags     *tags.Manager
	ns       *nsapi.Manager
	zones    *zonesapi.Manager
	username string
	password string

	loginMu sync.Mutex
}

var _ WorkloadManagementAPI = (*wcpVCClient)(nil)

// newWcpVCClient returns a client for the vCenter REST API that falls back to the given DCLI client for operations without a VAPI
// implementation.
func newWcpVCClient(vCenterHostname, username, password string, fallback *wcpDcliClient) (*wcpVCClient, error) {
	// The vim client retries transient network errors, see vcenter.NewUnauthenticatedVimClient.
	vc, err := vcenter.NewUnauthenticatedVimClient(vCenterHostname)
	if err != nil {
		return nil, fmt.Errorf("failed to create vim client for %s: %w", vCenterHostname, err)
	}

	// Logging in is deferred to the first call: DCLI only authenticated when it
	// ran a command, and a user created just before its client may not be
	// ready, or may need group membership first.
	return newWcpVCClientFromREST(rest.NewClient(vc), username, password, fallback), nil
}

func newWcpVCClientFromREST(rc *rest.Client, username, password string, fallback *wcpDcliClient) *wcpVCClient {
	if fallback == nil {
		fallback = &wcpDcliClient{}
	}

	return &wcpVCClient{
		wcpDcliClient: fallback,
		rc:            rc,
		library:       library.NewManager(rc),
		tags:          tags.NewManager(rc),
		ns:            nsapi.NewManager(rc),
		zones:         zonesapi.NewManager(rc),
		username:      username,
		password:      password,
	}
}

// login creates a new REST session unless another caller already replaced the
// one identified by stale (empty if there was none), so concurrent callers
// that hit the same expired session share one login instead of invalidating
// each other's.
func (c *wcpVCClient) login(ctx context.Context, stale string) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	if cur := c.rc.SessionID(); cur != "" && cur != stale {
		return nil
	}

	return c.rc.Login(ctx, url.UserPassword(c.username, c.password))
}

// Close logs out of the REST session, if it is still valid, and closes the
// DCLI fallback if it was ever used.
func (c *wcpVCClient) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// A session that already expired is as good as logged out.
	_ = c.rc.Logout(ctx)

	return c.wcpDcliClient.Close()
}

// do runs fn, retrying transient failures until vapiRetryTimeout and renewing
// an expired session once. fn must return errors from VAPI as a VAPIError (see
// vapiErr) for them to be recognized, and must be safe to run more than once.
// Use doOnce for operations that are not.
func (c *wcpVCClient) do(fn func(ctx context.Context) error) error {
	return c.run(fn, true)
}

// doOnce is do for operations that are not safe to repeat, such as creates:
// if the server applied the request but the response was lost, a retry would
// fail with AlreadyExists or leave a duplicate behind. Only the session is
// renewed, since a request rejected as unauthenticated was never executed.
func (c *wcpVCClient) doOnce(fn func(ctx context.Context) error) error {
	return c.run(fn, false)
}

func (c *wcpVCClient) run(fn func(ctx context.Context) error, retryTransient bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), vapiCallTimeout)
	defer cancel()

	var (
		relogged bool
		lastErr  error
		result   error
	)

	// retryable records err as the reason for another attempt if it is
	// transient, and otherwise ends the polling with it.
	retryable := func(err error, ok bool) (bool, error) {
		if ok {
			lastErr = err
			return false, nil
		}

		result = err

		return true, nil
	}

	pollErr := wait.PollUntilContextTimeout(
		ctx, vapiRetryInterval, vapiRetryTimeout, true,
		func(context.Context) (bool, error) {
			// The REST login is lazy. A user created just before its client may
			// not be known to vCenter yet, so a failed login is retried too.
			if c.rc.SessionID() == "" {
				if err := c.login(ctx, ""); err != nil {
					err = fmt.Errorf("failed to log in to the vCenter REST API as %s: %w", c.username, vapiErr(err))
					return retryable(err, isUnauthenticated(err) || isTransientVAPIError(err))
				}
			}

			sessionID := c.rc.SessionID()

			err := fn(ctx)
			if err == nil {
				return true, nil
			}

			if isUnauthenticated(err) && !relogged {
				relogged = true

				if lerr := c.login(ctx, sessionID); lerr != nil {
					result = fmt.Errorf("failed to renew expired session: %w", lerr)
					return true, nil
				}

				if err = fn(ctx); err == nil {
					return true, nil
				}
			}

			return retryable(err, retryTransient && isTransientVAPIError(err))
		})

	switch {
	case result != nil:
		return result
	case pollErr == nil:
		return nil
	case lastErr != nil:
		return lastErr
	default:
		return pollErr
	}
}

// call sends a request and decodes the JSON response into out, if non-nil. It
// is used for the operations govmomi has no typed method for, or whose types
// lack fields the tests need.
func (c *wcpVCClient) call(method, path string, query url.Values, in, out any) error {
	var body []byte

	// A POST is assumed to create something and is not retried on a transient
	// failure, see doOnce.
	run := c.do
	if method == http.MethodPost {
		run = c.doOnce
	}

	err := run(func(ctx context.Context) error {
		var err error

		body, err = c.roundTrip(ctx, method, path, query, in)

		return err
	})
	if err != nil {
		return err
	}

	if out == nil || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}

	if err := types.NewJSONDecoder(bytes.NewReader(body)).Decode(out); err != nil {
		return fmt.Errorf("failed to decode %s %s response: %w", method, path, err)
	}

	return nil
}

func (c *wcpVCClient) roundTrip(ctx context.Context, method, path string, query url.Values, in any) ([]byte, error) {
	res := c.rc.Resource(path)

	for k, vs := range query {
		for _, v := range vs {
			res.WithParam(k, v)
		}
	}

	var req *http.Request
	if in != nil {
		req = res.Request(method, in)
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = res.Request(method)
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set(vapiSessionHeader, c.rc.SessionID())

	var out []byte

	err := c.rc.Client.Do(ctx, req, func(r *http.Response) error {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return err
		}

		if r.StatusCode < 200 || r.StatusCode > 299 {
			return newVAPIError(method, req.URL.Redacted(), r.StatusCode, b)
		}

		out = b

		return nil
	})

	return out, err
}

func isUnauthenticated(err error) bool {
	vErr, ok := errors.AsType[*VAPIError](err)

	return ok && vErr.StatusCode == http.StatusUnauthorized
}

// isTransientVAPIError returns true for failures worth retrying: the 5xx
// responses DCLI retries and the connection errors the vim client retries.
func isTransientVAPIError(err error) bool {
	if vErr, ok := errors.AsType[*VAPIError](err); ok {
		return vcenter.IsTransientHTTPStatus(vErr.StatusCode)
	}

	// Connection level failures, shared with the vim client's retries.
	return !errors.Is(err, context.DeadlineExceeded) && vcenter.IsTransientNetworkError(err)
}

// vapiErr converts an error returned by a govmomi manager, which drops the
// response body for most failures, into a VAPIError so callers can match on
// the error type like they do with DCLI.
func vapiErr(err error) error {
	if err == nil {
		return nil
	}

	if _, ok := errors.AsType[*VAPIError](err); ok {
		return err
	}

	for _, code := range []int{
		http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusConflict, http.StatusServiceUnavailable, http.StatusInternalServerError,
	} {
		if rest.IsStatusError(err, code) {
			return fmt.Errorf("%w", &VAPIError{
				Method: "REST", URL: err.Error(), StatusCode: code,
				Type: errorTypeFromStatus(code), Body: err.Error(),
			})
		}
	}

	// A 400 is returned as "400 Bad Request: <json body>".
	if _, body, ok := strings.Cut(err.Error(), "400 Bad Request: "); ok {
		return fmt.Errorf("%w", newVAPIError("REST", err.Error(), http.StatusBadRequest, []byte(body)))
	}

	return err
}

// doValue is do for a function that returns a value.
func doValue[T any](c *wcpVCClient, fn func(ctx context.Context) (T, error)) (T, error) {
	return doValueWith(c.do, fn)
}

// doValueOnce is doOnce for a function that returns a value.
func doValueOnce[T any](c *wcpVCClient, fn func(ctx context.Context) (T, error)) (T, error) {
	return doValueWith(c.doOnce, fn)
}

func doValueWith[T any](
	run func(func(context.Context) error) error,
	fn func(ctx context.Context) (T, error)) (T, error) {

	var out T

	err := run(func(ctx context.Context) error {
		var err error

		out, err = fn(ctx)

		return vapiErr(err)
	})

	return out, err
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}

func get[T any](c *wcpVCClient, path string, query url.Values) (T, error) {
	var out T

	err := c.call(http.MethodGet, path, query, nil, &out)

	return out, err
}

// ---- Supervisors and clusters ----

func (c *wcpVCClient) ListSupervisorSummary() (SupervisorSummaryList, error) {
	return get[SupervisorSummaryList](c, pathSupervisors+"/summaries", nil)
}

func (c *wcpVCClient) ListClusters() ([]WCPClusterDetails, error) {
	return get[[]WCPClusterDetails](c, pathNamespaceClusters, nil)
}

func (c *wcpVCClient) GetCluster(moID string) (WCPClusterDetails, error) {
	return get[WCPClusterDetails](c, pathNamespaceClusters+"/"+moID, nil)
}

// ---- Namespaces ----

func (c *wcpVCClient) GetNamespace(name string) (NamespaceDetails, error) {
	info, err := doValue(c, func(ctx context.Context) (nsapi.NamespacesInstanceInfo, error) {
		return c.ns.GetNamespace(ctx, name)
	})
	if err != nil {
		return NamespaceDetails{}, err
	}

	return NamespaceDetails{
		ClusterMoID:   info.ClusterId,
		Name:          name,
		ConfigStatus:  info.ConfigStatus,
		VMServiceSpec: VMServiceSpecDetails{VMClasses: info.VmServiceSpec.VmClasses, ContentLibraries: info.VmServiceSpec.ContentLibraries},
		VMStorageSpec: storageSpecsFromVAPI(info.StorageSpecs),
	}, nil
}

func (c *wcpVCClient) GetNamespaceV2(name string) (NamespaceDetails, error) {
	info, err := doValue(c, func(ctx context.Context) (nsapi.NamespaceInstanceInfoV2, error) {
		return c.ns.GetNamespaceV2(ctx, name)
	})
	if err != nil {
		return NamespaceDetails{}, err
	}

	details := NamespaceDetails{
		Name:          name,
		ConfigStatus:  string(info.ConfigStatus),
		VMServiceSpec: VMServiceSpecDetails{VMClasses: info.VmServiceSpec.VmClasses, ContentLibraries: info.VmServiceSpec.ContentLibraries},
		VMStorageSpec: storageSpecsFromVAPI(info.StorageSpecs),
	}

	for _, cl := range info.ContentLibraries {
		details.ContentLibraries = append(details.ContentLibraries, ContentLibrarySpec{
			ContentLibrary:         cl.ContentLibrary,
			Writable:               cl.Writable,
			AllowImport:            cl.AllowImport,
			ResourceNamingStrategy: cl.ResourceNamingStrategy,
		})
	}

	return details, nil
}

func storageSpecsFromVAPI(specs []nsapi.StorageSpec) []StorageSpec {
	out := make([]StorageSpec, 0, len(specs))

	for _, s := range specs {
		spec := StorageSpec{Policy: s.Policy}
		if s.Limit != nil {
			spec.Limit = *s.Limit
		}

		out = append(out, spec)
	}

	return out
}

func storageSpecsToVAPI(specs []StorageSpec) []nsapi.StorageSpec {
	out := make([]nsapi.StorageSpec, 0, len(specs))

	for _, s := range specs {
		spec := nsapi.StorageSpec{Policy: s.Policy}
		if s.Limit != 0 {
			spec.Limit = &s.Limit
		}

		out = append(out, spec)
	}

	return out
}

func vmServiceSpecToVAPI(spec VMServiceSpecDetails) *nsapi.VmServiceSpec {
	if len(spec.VMClasses) == 0 && len(spec.ContentLibraries) == 0 {
		return nil
	}

	return &nsapi.VmServiceSpec{
		VmClasses:        orEmpty(spec.VMClasses),
		ContentLibraries: orEmpty(spec.ContentLibraries),
	}
}

func (c *wcpVCClient) DeleteNamespace(namespace string) error {
	return c.do(func(ctx context.Context) error {
		return vapiErr(c.ns.DeleteNamespace(ctx, namespace))
	})
}

func (c *wcpVCClient) SetNamespaceStorageSpecs(namespace string, specs []StorageSpec) error {
	return c.patchNamespace(namespace, map[string]any{"storage_specs": orEmpty(specs)})
}

func (c *wcpVCClient) patchNamespace(namespace string, spec map[string]any) error {
	return c.call(http.MethodPatch, pathNamespaces+"/"+namespace, nil, spec, nil)
}

func vmServiceSpecBody(spec VMServiceSpecDetails) map[string]any {
	return map[string]any{
		"vm_classes":        orEmpty(spec.VMClasses),
		"content_libraries": orEmpty(spec.ContentLibraries),
	}
}

func (c *wcpVCClient) UpdateNamespaceVMServiceSpec(namespaceName string, updateSpec NamespaceUpdateVMserviceSpec) error {
	// The API replaces the whole VM service spec, so start from the current one
	// to leave the fields that are not being updated alone.
	current, err := c.GetNamespace(namespaceName)
	if err != nil {
		return err
	}

	spec := current.VMServiceSpec
	if updateSpec.VMClasses != nil {
		spec.VMClasses = *updateSpec.VMClasses
	}

	if updateSpec.ContentLibraries != nil {
		spec.ContentLibraries = *updateSpec.ContentLibraries
	}

	return c.patchNamespace(namespaceName, map[string]any{"vm_service_spec": vmServiceSpecBody(spec)})
}

func (c *wcpVCClient) CreateNamespaceWithSpecs(
	clusterMoid, namespace string,
	storageSpecs []StorageSpec,
	vmsvcSpec VMServiceSpecDetails) error {
	err := c.createNamespace(clusterMoid, namespace, storageSpecs, vmsvcSpec, nil)
	if IsAlreadyExists(err) {
		// This can happen on FlakeAttempts retries when a previous attempt got
		// as far as creating the namespace.
		return nil
	}

	return err
}

func (c *wcpVCClient) CreateNamespaceWithNetwork(
	clusterMoid, namespace string,
	storageSpecs []StorageSpec,
	vmsvcSpec VMServiceSpecDetails,
	network *NameSpaceNetworkInfo) error {
	return c.createNamespace(clusterMoid, namespace, storageSpecs, vmsvcSpec, network)
}

func (c *wcpVCClient) createNamespace(
	clusterMoid, namespace string,
	storageSpecs []StorageSpec,
	vmsvcSpec VMServiceSpecDetails,
	network *NameSpaceNetworkInfo) error {
	if network != nil && network.VDSNetwork == "" && network.VPCNetwork != nil {
		return c.createVPCNamespace(namespace, storageSpecs, vmsvcSpec, network.VPCNetwork)
	}

	// The typed v1 create spec of govmomi has no networks field.
	body := map[string]any{"namespace": namespace, "cluster": clusterMoid}

	if network != nil && network.VDSNetwork != "" {
		body["networks"] = []string{network.VDSNetwork}
	}

	if len(storageSpecs) > 0 {
		body["storage_specs"] = storageSpecs
	}

	if len(vmsvcSpec.VMClasses) > 0 || len(vmsvcSpec.ContentLibraries) > 0 {
		body["vm_service_spec"] = vmServiceSpecBody(vmsvcSpec)
	}

	return c.call(http.MethodPost, pathNamespaces, nil, body, nil)
}

func (c *wcpVCClient) createVPCNamespace(
	namespace string,
	storageSpecs []StorageSpec,
	vmsvcSpec VMServiceSpecDetails,
	vpc *VPCNetworkInfo) error {
	if vpc.VPCPath == "" || vpc.SupervisorID == "" || vpc.DefaultSubnetSize == 0 {
		return errors.New("failed to build network-specific request: VPC network requires VPCPath, SupervisorID, and DefaultSubnetSize to be defined")
	}

	vpcNetwork := &nsapi.VpcNetworkCreateSpec{
		Vpc:               &vpc.VPCPath,
		DefaultSubnetSize: &vpc.DefaultSubnetSize,
	}
	if vpc.VPCSharedSubnetPath != "" {
		vpcNetwork.SharedSubnets = &[]nsapi.SharedSubnet{{Path: vpc.VPCSharedSubnetPath}}
	}

	spec := nsapi.NamespaceInstanceCreateSpecV2{
		Namespace:     namespace,
		Supervisor:    vpc.SupervisorID,
		VmServiceSpec: vmServiceSpecToVAPI(vmsvcSpec),
		NetworkSpec: &nsapi.NetworkConfigCreateSpec{
			NetworkProvider: "NSX_VPC",
			VpcNetwork:      vpcNetwork,
		},
	}

	if len(storageSpecs) > 0 {
		spec.StorageSpecs = new(storageSpecsToVAPI(storageSpecs))
	}

	return c.createNamespaceV2(spec)
}

func (c *wcpVCClient) CreateNamespaceWithVMReservation(
	namespace, zone, supervisorID string,
	storageSpecs []StorageSpec,
	vmsvcSpec VMServiceSpecDetails,
	vmClassNameToReservedCount map[string]int) error {
	reservations := make([]nsapi.VirtualMachineClassAllocationSpec, 0, len(vmClassNameToReservedCount))
	for class, count := range vmClassNameToReservedCount {
		reservations = append(reservations, nsapi.VirtualMachineClassAllocationSpec{ReservedVmClass: class, Count: int64(count)})
	}

	spec := nsapi.NamespaceInstanceCreateSpecV2{
		Namespace:     namespace,
		Supervisor:    supervisorID,
		VmServiceSpec: vmServiceSpecToVAPI(vmsvcSpec),
		Zones:         &[]nsapi.ZoneSpec{{Name: zone, VmReservations: &reservations}},
	}

	if len(storageSpecs) > 0 {
		spec.StorageSpecs = new(storageSpecsToVAPI(storageSpecs))
	}

	return c.createNamespaceV2(spec)
}

func (c *wcpVCClient) createNamespaceV2(spec nsapi.NamespaceInstanceCreateSpecV2) error {
	return c.doOnce(func(ctx context.Context) error {
		return vapiErr(c.ns.CreateNamespaceV2(ctx, spec))
	})
}

func (c *wcpVCClient) RegisterVM(namespace, vmMoID string) (string, error) {
	task, err := doValueOnce(c, func(ctx context.Context) (string, error) {
		return c.ns.RegisterVM(ctx, namespace, nsapi.RegisterVMSpec{VM: vmMoID})
	})

	return strings.TrimSpace(task), err
}

func (c *wcpVCClient) GetVirtualMachine(vmMoid string) (VirtualMachineDetails, error) {
	return get[VirtualMachineDetails](c, pathVMs+"/"+vmMoid, nil)
}

// ---- VM classes ----

func vmClassBody(spec VMClassSpec, includeID bool) (map[string]any, error) {
	body := map[string]any{}

	if includeID {
		body["id"] = spec.ID
	}

	if spec.CPUCount != nil {
		body["cpu_count"] = *spec.CPUCount
	}

	if spec.MemoryMB != nil {
		body["memory_MB"] = *spec.MemoryMB
	}

	if spec.CPUReservation != nil {
		body["cpu_reservation"] = *spec.CPUReservation
	}

	if spec.MemoryReservation != nil {
		body["memory_reservation"] = *spec.MemoryReservation
	}

	if spec.Description != nil {
		body["description"] = *spec.Description
	}

	if spec.ConfigSpec != nil {
		var w bytes.Buffer
		if err := types.NewJSONEncoder(&w).Encode(spec.ConfigSpec); err != nil {
			return nil, fmt.Errorf("failed to encode config spec: %w", err)
		}

		body["config_spec"] = json.RawMessage(bytes.TrimSpace(w.Bytes()))
	}

	if devices := spec.Devices; devices.VGPUDevices != nil || devices.DynamicDirectPathIODevices != nil {
		body["devices"] = devices
	}

	if is := spec.InstanceStorage; len(is.Volumes) > 0 && is.StoragePolicy != "" {
		body["instance_storage"] = is
	}

	return body, nil
}

func (c *wcpVCClient) GetVMClassInfo(vmClass string) (VMClassInfo, error) {
	return get[VMClassInfo](c, pathVMClasses+"/"+vmClass, nil)
}

func (c *wcpVCClient) ListVMClasses() ([]VMClassInfo, error) {
	return get[[]VMClassInfo](c, pathVMClasses, nil)
}

func (c *wcpVCClient) CreateVMClass(createSpec VMClassSpec) error {
	// CPUCount and MemoryMB are compulsory fields for VMClass creation.
	if createSpec.CPUCount == nil || createSpec.MemoryMB == nil {
		return errors.New("CPUCount and MemoryMB are required to create a VM class")
	}

	body, err := vmClassBody(createSpec, true)
	if err != nil {
		return err
	}

	return c.call(http.MethodPost, pathVMClasses, nil, body, nil)
}

func (c *wcpVCClient) UpdateVMClass(updateSpec VMClassSpec) error {
	body, err := vmClassBody(updateSpec, false)
	if err != nil {
		return err
	}

	return c.call(http.MethodPatch, pathVMClasses+"/"+updateSpec.ID, nil, body, nil)
}

func (c *wcpVCClient) DeleteVMClass(vmClass string) error {
	return c.do(func(ctx context.Context) error {
		return vapiErr(c.ns.DeleteVmClass(ctx, vmClass))
	})
}

// ---- Content libraries ----

func (c *wcpVCClient) ListContentLibraries() ([]string, error) {
	return doValue(c, c.library.ListLibraries)
}

func (c *wcpVCClient) GetContentLibrary(id string) (ContentLibraryInfo, error) {
	lib, err := doValue(c, func(ctx context.Context) (*library.Library, error) {
		return c.library.GetLibraryByID(ctx, id)
	})
	if err != nil {
		return ContentLibraryInfo{}, err
	}

	info := ContentLibraryInfo{
		ServerGUID: lib.ServerGUID,
		Type:       lib.Type,
		Version:    lib.Version,
		Name:       lib.Name,
		ID:         lib.ID,
	}

	if lib.Description != nil {
		info.Description = *lib.Description
	}

	for _, sb := range lib.Storage {
		info.StorageBackings = append(info.StorageBackings, BackingInfo{DatastoreID: sb.DatastoreID, Type: sb.Type})
	}

	return info, nil
}

func (c *wcpVCClient) FetchContentLibraryIDByName(name string, libraries []string) (string, error) {
	ids, err := doValue(c, func(ctx context.Context) ([]string, error) {
		return c.library.FindLibrary(ctx, library.Find{Name: name})
	})
	if err != nil {
		return "", err
	}

	for _, id := range ids {
		if !slices.Contains(libraries, id) {
			continue
		}

		// Find is case-insensitive; keep the exact match semantics.
		lib, err := doValue(c, func(ctx context.Context) (*library.Library, error) {
			return c.library.GetLibraryByID(ctx, id)
		})
		if err != nil {
			return "", err
		}

		if lib.Name == name {
			return id, nil
		}
	}

	return "", nil
}

func (c *wcpVCClient) createLibrary(lib library.Library, backings StorageBackingInfo) (string, error) {
	for _, b := range backings.StorageBackings {
		lib.Storage = append(lib.Storage, library.StorageBacking{DatastoreID: b.DatastoreID, Type: b.Type})
	}

	id, err := doValueOnce(c, func(ctx context.Context) (string, error) {
		return c.library.CreateLibrary(ctx, lib)
	})

	return strings.TrimSpace(id), err
}

func (c *wcpVCClient) CreateLocalContentLibrary(name string, storageBackings StorageBackingInfo) (string, error) {
	return c.createLibrary(library.Library{Name: name, Type: "LOCAL"}, storageBackings)
}

func (c *wcpVCClient) DeleteLocalContentLibrary(id string) error {
	return c.deleteLibrary(id, "LOCAL")
}

func (c *wcpVCClient) deleteLibrary(id, libType string) error {
	return c.do(func(ctx context.Context) error {
		return vapiErr(c.library.DeleteLibrary(ctx, &library.Library{ID: id, Type: libType}))
	})
}

func (c *wcpVCClient) CreateSubscribedContentLibrary(name, subscriptionURL, thumbprint string, onDemand bool, storageBackings StorageBackingInfo) (string, error) {
	automaticSync := false

	return c.createLibrary(library.Library{
		Name: name,
		Type: "SUBSCRIBED",
		Subscription: &library.Subscription{
			AuthenticationMethod: "NONE",
			AutomaticSyncEnabled: &automaticSync,
			OnDemand:             &onDemand,
			SubscriptionURL:      subscriptionURL,
			SslThumbprint:        thumbprint,
		},
	}, storageBackings)
}

func (c *wcpVCClient) SyncSubscribedContentLibrary(id string) error {
	return c.do(func(ctx context.Context) error {
		return vapiErr(c.library.SyncLibrary(ctx, &library.Library{ID: id, Type: "SUBSCRIBED"}))
	})
}

func (c *wcpVCClient) DeleteSubscribedContentLibrary(id string) error {
	return c.deleteLibrary(id, "SUBSCRIBED")
}

func (c *wcpVCClient) ListContentLibraryItems(contentLibraryID string) ([]string, error) {
	return doValue(c, func(ctx context.Context) ([]string, error) {
		return c.library.ListLibraryItems(ctx, contentLibraryID)
	})
}

func (c *wcpVCClient) AssociateImageRegistryContentLibrariesToNamespace(namespace string, contentLibraries ...ContentLibrarySpec) error {
	if len(contentLibraries) == 0 {
		return errors.New("expected at least one content library")
	}

	details, err := c.GetNamespaceV2(namespace)
	if err != nil {
		return fmt.Errorf("error getting namespace %s: %w", namespace, err)
	}

	return c.updateNamespaceContentLibraries(namespace, mergeContentLibrarySpecs(contentLibraries, details.ContentLibraries))
}

func (c *wcpVCClient) DisassociateImageRegistryContentLibrariesFromNamespace(namespace string, contentLibraryIDs ...string) error {
	if len(contentLibraryIDs) == 0 {
		return errors.New("expected at least one content library ID")
	}

	details, err := c.GetNamespaceV2(namespace)
	if err != nil {
		return fmt.Errorf("error getting namespace %s: %w", namespace, err)
	}

	return c.updateNamespaceContentLibraries(namespace, removeContentLibrarySpecs(details.ContentLibraries, contentLibraryIDs))
}

func (c *wcpVCClient) updateNamespaceContentLibraries(namespace string, specs []ContentLibrarySpec) error {
	return c.patchNamespace(namespace, map[string]any{"content_libraries": orEmpty(specs)})
}

// ---- vCenter inventory ----

func (c *wcpVCClient) ListDatastores() ([]Datastore, error) {
	return get[[]Datastore](c, pathDatastores, nil)
}

func (c *wcpVCClient) ListHostIDs() ([]string, error) {
	hosts, err := get[[]struct {
		Host string `json:"host"`
	}](c, pathHosts, nil)
	if err != nil {
		return nil, err
	}

	ids := make([]string, len(hosts))
	for i, h := range hosts {
		ids[i] = h.Host
	}

	return ids, nil
}

func (c *wcpVCClient) ListVSphereZones() (VSphereZoneList, error) {
	items, err := doValue(c, func(context.Context) ([]zonesapi.ListItem, error) {
		return c.zones.ListZones()
	})
	if err != nil {
		return VSphereZoneList{}, err
	}

	list := VSphereZoneList{}
	for _, item := range items {
		list.VSphereZones = append(list.VSphereZones, VSphereZoneItem{
			Zone: item.Zone,
			Info: VSphereZoneInfo{Description: item.Info.Description},
		})
	}

	return list, nil
}

// ---- Tagging ----

func (c *wcpVCClient) CreateTagCategory(name, description string) (string, error) {
	return doValueOnce(c, func(ctx context.Context) (string, error) {
		return c.tags.CreateCategory(ctx, &tags.Category{
			Name:        name,
			Description: description,
			Cardinality: "MULTIPLE",
		})
	})
}

func (c *wcpVCClient) CreateTag(name, description, categoryID string) (string, error) {
	return doValueOnce(c, func(ctx context.Context) (string, error) {
		return c.tags.CreateTag(ctx, &tags.Tag{
			Name:        name,
			Description: description,
			CategoryID:  categoryID,
		})
	})
}

func (c *wcpVCClient) AssignTagsToHost(tagIDs []string, hostID string) error {
	if len(tagIDs) == 0 {
		return nil
	}

	ref := types.ManagedObjectReference{Type: "HostSystem", Value: hostID}

	return c.do(func(ctx context.Context) error {
		return vapiErr(c.tags.AttachMultipleTagsToObject(ctx, tagIDs, ref))
	})
}
