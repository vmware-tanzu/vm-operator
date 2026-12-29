// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package wcp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vapi/namespace"
	_ "github.com/vmware/govmomi/vapi/namespace/simulator"
	"github.com/vmware/govmomi/vapi/rest"
	_ "github.com/vmware/govmomi/vapi/simulator"
	"github.com/vmware/govmomi/vim25"
)

type vapiEnv struct {
	datastoreID string
	clusterID   string
}

func withVCClient(t *testing.T, f func(c *wcpVCClient, env vapiEnv)) {
	t.Helper()

	simulator.Test(func(ctx context.Context, vc *vim25.Client) {
		rc := rest.NewClient(vc)
		if err := rc.Login(ctx, simulator.DefaultLogin); err != nil {
			t.Fatal(err)
		}

		ds, err := find.NewFinder(vc).DefaultDatastore(ctx)
		if err != nil {
			t.Fatal(err)
		}

		cluster, err := find.NewFinder(vc).DefaultClusterComputeResource(ctx)
		if err != nil {
			t.Fatal(err)
		}

		clusterID := cluster.Reference().Value
		if err := namespace.NewManager(rc).EnableCluster(ctx, clusterID, &namespace.EnableClusterSpec{}); err != nil {
			t.Fatal(err)
		}

		pass, _ := simulator.DefaultLogin.Password()
		f(newWcpVCClientFromREST(rc, simulator.DefaultLogin.Username(), pass, nil),
			vapiEnv{datastoreID: ds.Reference().Value, clusterID: clusterID})
	})
}

func TestVAPINamespaceLifecycle(t *testing.T) {
	withVCClient(t, func(c *wcpVCClient, env vapiEnv) {
		const ns = "test-ns"

		cpu, mem := 1, 512
		for _, class := range []string{"class-a", "class-b"} {
			if err := c.CreateVMClass(VMClassSpec{ID: class, CPUCount: &cpu, MemoryMB: &mem}); err != nil {
				t.Fatal(err)
			}
		}

		storage := []StorageSpec{{Policy: "policy-1", Limit: 1024}}
		vmsvc := VMServiceSpecDetails{VMClasses: []string{"class-a"}, ContentLibraries: []string{"cl-1"}}

		if err := c.CreateNamespaceWithSpecs(env.clusterID, ns, storage, vmsvc); err != nil {
			t.Fatalf("create: %v", err)
		}

		// Creating it again is tolerated by CreateNamespaceWithSpecs but not by
		// CreateNamespaceWithNetwork, and is reported as AlreadyExists.
		if err := c.CreateNamespaceWithSpecs(env.clusterID, ns, storage, vmsvc); err != nil {
			t.Fatalf("repeat create should be a no-op: %v", err)
		}

		if err := c.CreateNamespaceWithNetwork(env.clusterID, ns, storage, vmsvc, nil); !IsAlreadyExists(err) {
			t.Fatalf("expected AlreadyExists, got: %v", err)
		}

		got, err := c.GetNamespace(ns)
		if err != nil {
			t.Fatalf("get: %v", err)
		}

		if !slices.Equal(got.VMServiceSpec.VMClasses, vmsvc.VMClasses) {
			t.Errorf("vm classes: %v", got.VMServiceSpec.VMClasses)
		}

		// Only the classes are updated; the content libraries are left alone.
		if err := c.UpdateNamespaceVMServiceSpec(ns, NamespaceUpdateVMserviceSpec{VMClasses: &[]string{"class-b"}}); err != nil {
			t.Fatalf("update vm service spec: %v", err)
		}

		if got, err = c.GetNamespace(ns); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(got.VMServiceSpec.VMClasses, []string{"class-b"}) ||
			!slices.Equal(got.VMServiceSpec.ContentLibraries, []string{"cl-1"}) {
			t.Errorf("unexpected vm service spec: %+v", got.VMServiceSpec)
		}

		if err := c.SetNamespaceStorageSpecs(ns, []StorageSpec{{Policy: "policy-2"}}); err != nil {
			t.Fatalf("set storage: %v", err)
		}

		if got, err = c.GetNamespace(ns); err != nil {
			t.Fatal(err)
		}

		if len(got.VMStorageSpec) != 1 || got.VMStorageSpec[0].Policy != "policy-2" {
			t.Errorf("unexpected storage specs: %+v", got.VMStorageSpec)
		}

		if err := c.DeleteNamespace(ns); err != nil {
			t.Fatalf("delete: %v", err)
		}

		_, err = c.GetNamespace(ns)
		if !IsNotFound(err) {
			t.Fatalf("expected NotFound, got: %v", err)
		}

		var respErr ResponseError
		if !errors.As(err, &respErr) {
			t.Fatalf("error is not a ResponseError: %v", err)
		}

		const want = "Server error: com.vmware.vapi.std.errors.NotFound"
		if got := respErr.Response(); len(got) < len(want) || got[:len(want)] != want {
			t.Errorf("response %q does not start with %q", got, want)
		}
	})
}

func TestVAPIVMClassLifecycle(t *testing.T) {
	withVCClient(t, func(c *wcpVCClient, env vapiEnv) {
		cpu, mem := 2, 1024

		if err := c.CreateVMClass(VMClassSpec{ID: "class-x"}); err == nil {
			t.Fatal("expected an error creating a class without CPU or memory")
		}

		if err := c.CreateVMClass(VMClassSpec{ID: "class-x", CPUCount: &cpu, MemoryMB: &mem}); err != nil {
			t.Fatalf("create: %v", err)
		}

		info, err := c.GetVMClassInfo("class-x")
		if err != nil {
			t.Fatalf("get: %v", err)
		}

		if info.ID != "class-x" || info.CPUCount == nil || *info.CPUCount != cpu {
			t.Errorf("unexpected class: %+v", info)
		}

		classes, err := c.ListVMClasses()
		if err != nil || len(classes) != 1 {
			t.Fatalf("list: %v, %d", err, len(classes))
		}

		if err := c.DeleteVMClass("class-x"); err != nil {
			t.Fatalf("delete: %v", err)
		}

		if _, err := c.GetVMClassInfo("class-x"); !IsNotFound(err) {
			t.Fatalf("expected NotFound, got: %v", err)
		}
	})
}

func TestVAPIContentLibraryLifecycle(t *testing.T) {
	withVCClient(t, func(c *wcpVCClient, env vapiEnv) {
		id, err := c.CreateLocalContentLibrary("lib-1", StorageBackingInfo{
			StorageBackings: []BackingInfo{{DatastoreID: env.datastoreID, Type: "DATASTORE"}},
		})
		if err != nil || id == "" {
			t.Fatalf("create: %q, %v", id, err)
		}

		info, err := c.GetContentLibrary(id)
		if err != nil || info.Name != "lib-1" || len(info.StorageBackings) != 1 {
			t.Fatalf("get: %+v, %v", info, err)
		}

		found, err := c.FetchContentLibraryIDByName("lib-1", []string{id})
		if err != nil || found != id {
			t.Fatalf("fetch by name: %q, %v", found, err)
		}

		if found, err = c.FetchContentLibraryIDByName("LIB-1", []string{id}); err != nil || found != "" {
			t.Fatalf("name match must be exact: %q, %v", found, err)
		}

		if err := c.DeleteLocalContentLibrary(id); err != nil {
			t.Fatalf("delete: %v", err)
		}

		if _, err := c.GetContentLibrary(id); !IsNotFound(err) {
			t.Fatalf("expected NotFound, got: %v", err)
		}
	})
}

func TestVAPITagging(t *testing.T) {
	withVCClient(t, func(c *wcpVCClient, env vapiEnv) {
		cat, err := c.CreateTagCategory("cat-1", "a category")
		if err != nil || cat == "" {
			t.Fatalf("category: %q, %v", cat, err)
		}

		tag, err := c.CreateTag("tag-1", "a tag", cat)
		if err != nil || tag == "" {
			t.Fatalf("tag: %q, %v", tag, err)
		}
	})
}

func TestContentLibrarySpecHelpers(t *testing.T) {
	existing := []ContentLibrarySpec{{ContentLibrary: "a", Writable: true}, {ContentLibrary: "b"}}

	merged := mergeContentLibrarySpecs([]ContentLibrarySpec{{ContentLibrary: "b", Writable: true}, {ContentLibrary: "c"}}, existing)
	if len(merged) != 3 || merged[0].ContentLibrary != "b" || !merged[0].Writable || merged[1].ContentLibrary != "c" || merged[2].ContentLibrary != "a" {
		t.Errorf("unexpected merge result: %+v", merged)
	}

	kept := removeContentLibrarySpecs(existing, []string{"a"})
	if len(kept) != 1 || kept[0].ContentLibrary != "b" {
		t.Errorf("unexpected remove result: %+v", kept)
	}
}

func TestVAPIErrorResponse(t *testing.T) {
	err := newVAPIError("GET", "https://vc/api/x", 400, []byte(`{"error_type":"ALREADY_IN_DESIRED_STATE","messages":[]}`))
	if !hasVAPIErrorType(err, "AlreadyInDesiredState") {
		t.Errorf("unexpected response: %s", err.Response())
	}

	if hasVAPIErrorType(errors.New("boom"), "NotFound") {
		t.Error("plain errors must not match")
	}
}

func TestVAPIRetries(t *testing.T) {
	transient := func() error {
		return newVAPIError("GET", "https://vc/api", http.StatusServiceUnavailable, nil)
	}

	withVCClient(t, func(c *wcpVCClient, _ vapiEnv) {
		var attempts int

		// A transient failure is retried.
		err := c.do(func(context.Context) error {
			if attempts++; attempts == 1 {
				return transient()
			}

			return nil
		})
		if err != nil || attempts != 2 {
			t.Errorf("do: attempts=%d err=%v", attempts, err)
		}

		// An operation that is not safe to repeat is not.
		attempts = 0
		err = c.doOnce(func(context.Context) error {
			attempts++
			return transient()
		})
		if err == nil || attempts != 1 {
			t.Errorf("doOnce: attempts=%d err=%v", attempts, err)
		}

		// An expired session is renewed once, even for doOnce.
		attempts = 0
		stale := c.rc.SessionID()
		err = c.doOnce(func(context.Context) error {
			if attempts++; attempts == 1 {
				return newVAPIError("GET", "https://vc/api", http.StatusUnauthorized, nil)
			}

			return nil
		})
		if err != nil || attempts != 2 || c.rc.SessionID() == stale {
			t.Errorf("relogin: attempts=%d err=%v renewed=%v", attempts, err, c.rc.SessionID() != stale)
		}
	})
}

func TestVAPILoginIsLazyAndShared(t *testing.T) {
	withVCClient(t, func(c *wcpVCClient, _ vapiEnv) {
		// A caller holding a stale session ID does not replace a session
		// another caller already renewed.
		current := c.rc.SessionID()
		if err := c.login(context.Background(), "stale"); err != nil || c.rc.SessionID() != current {
			t.Errorf("login replaced a current session: err=%v", err)
		}

		// A client without a session logs in on its first call.
		c.rc.SessionID("")
		if _, err := c.ListClusters(); err != nil || c.rc.SessionID() == "" {
			t.Errorf("first call should log in: err=%v", err)
		}
	})
}
