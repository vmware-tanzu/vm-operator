// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package veeam_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/ssh"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/veeam"
)

// fakeVBR is a minimal in-memory VBR REST server.
type fakeVBR struct {
	t *testing.T

	mu           sync.Mutex
	versions     map[string]bool
	password     string
	logins       int
	expireTokens bool
	requests     []string
	bodies       map[string]map[string]any

	// sessionStates is the sequence of states GET /sessions/{id} returns;
	// the last entry repeats.
	sessionStates []veeam.Session
	sessionPolls  int

	// managedServers is what GET /backupInfrastructure/managedServers lists.
	managedServers []map[string]any
	// failAddServer makes POST /backupInfrastructure/managedServers fail.
	failAddServer bool

	// jobDeleted is set by DELETE /jobs/job-1. GET /jobs/job-1 still returns
	// the job jobGetsAfterDelete times after that, as VBR removes it lazily.
	jobDeleted         bool
	jobGetsAfterDelete int

	// backupGetsAfterDelete is how many times GET /backups/b1 still returns
	// the backup after DELETE /backups/b1, as VBR removes it lazily.
	backupDeleted         bool
	backupGetsAfterDelete int
}

func newFakeVBR(t *testing.T, versions ...string) (*fakeVBR, *httptest.Server) {
	t.Helper()

	f := &fakeVBR{
		t:        t,
		versions: map[string]bool{},
		password: "pw",
		bodies:   map[string]map[string]any{},
		sessionStates: []veeam.Session{
			{ID: "s1", State: veeam.SessionStateStopped, Result: veeam.SessionResult{Result: veeam.SessionResultSuccess}},
		},
		managedServers: []map[string]any{
			{"id": "srv-existing", "name": "existing.example.com", "type": "ViHost", "credentialsId": "cred-existing"},
			{"id": "srv-win", "name": "vc.example.com", "type": "WindowsHost"},
		},
	}
	for _, v := range versions {
		f.versions[v] = true
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)

	return f, srv
}

func (f *fakeVBR) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	path := r.URL.Path
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())

	if strings.HasPrefix(path, "/swagger/v") {
		v := strings.TrimSuffix(strings.TrimPrefix(path, "/swagger/v"), "/swagger.json")
		if f.versions[v] {
			_, _ = io.WriteString(w, "{}")
			return
		}

		w.WriteHeader(http.StatusNotFound)

		return
	}

	if path == "/api/oauth2/token" {
		_ = r.ParseForm()
		if r.PostForm.Get("password") != f.password {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"errorCode":"AccessDenied"}`)

			return
		}

		f.logins++
		writeJSON(w, http.StatusOK, map[string]any{"access_token": "tok" + string(rune('0'+f.logins)), "expires_in": 900})

		return
	}

	if r.Header.Get("X-Api-Version") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	if f.expireTokens {
		// Reject the first token once to exercise the re-login path.
		f.expireTokens = false

		w.WriteHeader(http.StatusUnauthorized)

		return
	}

	if r.Body != nil {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			f.bodies[r.Method+" "+path] = body
		}
	}

	switch {
	case path == "/api/v1/inventory/vmware/hosts/vc.example.com":
		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
			{"type": "VirtualMachine", "name": "vm1", "objectId": "vm-1", "hostName": "vc.example.com"},
			{"type": "VirtualMachine", "name": "vm1", "objectId": "vm-2", "hostName": "vc.example.com", "platform": "VSphere"},
		}})
	case path == "/api/v1/backupInfrastructure/repositories":
		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
			{"id": "repo-1", "name": "Default Backup Repository"},
			{"id": "repo-2", "name": "Other"},
		}})
	case path == "/api/v1/jobs" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
			// Wrapped with its size, as newer API versions list VMs.
			{"id": "job-stale", "name": "vmop-e2e-old-vm1", "virtualMachines": map[string]any{"includes": []map[string]any{
				{"inventoryObject": map[string]any{"type": "VirtualMachine", "name": "vm1", "hostName": "VC.example.com"}, "size": "1 GB"},
			}}},
			// A plain inventory object, as older API versions list VMs.
			{"id": "job-stale-2", "name": "vmop-e2e-old-vm2", "virtualMachines": map[string]any{"includes": []map[string]any{
				{"type": "VirtualMachine", "name": "vm2", "hostName": "vc.example.com"},
			}}},
			{"id": "job-other-vc", "name": "vmop-e2e-old-vm3", "virtualMachines": map[string]any{"includes": []map[string]any{
				{"type": "VirtualMachine", "name": "vm3", "hostName": "other.example.com"},
			}}},
			// The name filter is a pattern match; only the prefix counts.
			{"id": "job-not-suite", "name": "nightly-vmop-e2e-vm4", "virtualMachines": map[string]any{"includes": []map[string]any{
				{"type": "VirtualMachine", "name": "vm4", "hostName": "vc.example.com"},
			}}},
		}})
	case path == "/api/v1/jobs" && r.Method == http.MethodPost:
		writeJSON(w, http.StatusCreated, map[string]any{"id": "job-1", "name": "n"})
	case path == "/api/v1/jobs/job-1/start":
		writeJSON(w, http.StatusCreated, map[string]any{"id": "s1", "state": "Starting"})
	case strings.HasPrefix(path, "/api/v1/sessions/") && strings.HasSuffix(path, "/logs"):
		writeJSON(w, http.StatusOK, map[string]any{"records": []map[string]any{
			{"status": "Failed", "title": "Processing vm1 Error: boom"},
		}})
	case strings.HasPrefix(path, "/api/v1/sessions/"):
		i := min(f.sessionPolls, len(f.sessionStates)-1)
		f.sessionPolls++
		writeJSON(w, http.StatusOK, f.sessionStates[i])
	case path == "/api/v1/backups" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
			{"id": "b1", "jobId": r.URL.Query().Get("jobIdFilter")},
			{"id": "b-other", "jobId": "someone-elses-job"},
			{"id": "b-orphan"},
		}})
	case path == "/api/v1/restorePoints":
		if r.URL.Query().Get("backupIdFilter") != "b1" {
			writeJSON(w, http.StatusOK, map[string]any{"data": []any{}})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
			{"id": "rp-old", "creationTime": "2026-09-25T10:00:00Z"},
			{"id": "rp-new", "creationTime": "2026-09-25T11:00:00Z"},
		}})
	case path == "/api/v1/restore/vmRestore/vSphere" || path == "/api/v1/restore/vmRestore/vmware/":
		writeJSON(w, http.StatusCreated, map[string]any{"id": "s1", "state": "Starting"})
	case path == "/api/v1/backups/b1" && r.Method == http.MethodDelete:
		f.backupDeleted = true
		writeJSON(w, http.StatusCreated, map[string]any{"id": "s1", "state": "Starting"})
	case path == "/api/v1/backups/b1" && r.Method == http.MethodGet:
		if f.backupDeleted && f.backupGetsAfterDelete == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		if f.backupDeleted {
			f.backupGetsAfterDelete--
		}

		writeJSON(w, http.StatusOK, map[string]any{"id": "b1", "jobId": "job-1"})
	case path == "/api/v1/jobs/job-1" && r.Method == http.MethodDelete:
		f.jobDeleted = true
		w.WriteHeader(http.StatusNoContent)
	case path == "/api/v1/jobs/job-1" && r.Method == http.MethodGet:
		if f.jobDeleted && f.jobGetsAfterDelete == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		if f.jobDeleted {
			f.jobGetsAfterDelete--
		}

		writeJSON(w, http.StatusOK, map[string]any{"id": "job-1", "name": "n"})
	case path == "/api/v1/backupInfrastructure/managedServers" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"data": f.managedServers})
	case path == "/api/v1/backupInfrastructure/managedServers" && r.Method == http.MethodPost:
		if f.failAddServer {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Remote certificate name mismatch"})
			return
		}

		body := f.bodies[r.Method+" "+path]
		f.managedServers = append(f.managedServers, map[string]any{
			"id": "srv-1", "name": body["name"], "type": body["type"], "credentialsId": body["credentialsId"],
		})
		writeJSON(w, http.StatusCreated, map[string]any{"id": "s1", "state": "Starting"})
	case path == "/api/v1/backupInfrastructure/managedServers/srv-1" && r.Method == http.MethodDelete:
		writeJSON(w, http.StatusCreated, map[string]any{"id": "s1", "state": "Starting"})
	case path == "/api/v1/credentials" && r.Method == http.MethodPost:
		writeJSON(w, http.StatusCreated, map[string]any{"id": "cred-1"})
	case path == "/api/v1/credentials/cred-1" && r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case path == "/api/v1/connectionCertificate":
		writeJSON(w, http.StatusCreated, map[string]any{"certificate": map[string]any{"thumbprint": "1FFB549DC6C6CFF4DA8923F3E640F88925D11704"}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeVBR) saw(req string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, r := range f.requests {
		if r == req {
			return true
		}
	}

	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson // Test fake; encode errors surface as client decode failures.
}

func connect(t *testing.T, srv *httptest.Server, password string) (*veeam.Client, error) {
	t.Helper()

	return veeam.New(t.Context(), veeam.Config{Server: srv.URL, Username: "u", Password: password})
}

func mustConnect(t *testing.T, srv *httptest.Server) *veeam.Client {
	t.Helper()

	c, err := connect(t, srv, "pw")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	return c
}

func connectErrorKind(t *testing.T, err error) veeam.ErrorKind {
	t.Helper()

	var ce *veeam.ConnectError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *ConnectError, got %T: %v", err, err)
	}

	return ce.Kind
}

var fastWait = veeam.WaitOptions{Timeout: 2 * time.Second, StartTimeout: time.Second, Interval: time.Millisecond}

func TestNewPicksNewestSupportedVersion(t *testing.T) {
	_, srv := newFakeVBR(t, "1.1-rev0", "1.3-rev1")

	if v := mustConnect(t, srv).APIVersion(); v != "1.3-rev1" {
		t.Errorf("expected 1.3-rev1, got %s", v)
	}
}

func TestNewErrors(t *testing.T) {
	if _, err := veeam.New(t.Context(), veeam.Config{}); connectErrorKind(t, err) != veeam.ErrorKindNotConfigured {
		t.Errorf("expected NotConfigured, got %v", err)
	}

	_, srv := newFakeVBR(t, "9.9-rev0")
	if _, err := connect(t, srv, "pw"); connectErrorKind(t, err) != veeam.ErrorKindUnsupportedVersion {
		t.Errorf("expected UnsupportedVersion, got %v", err)
	}

	_, srv = newFakeVBR(t, "1.3-rev2")
	if _, err := connect(t, srv, "wrong"); connectErrorKind(t, err) != veeam.ErrorKindAuth {
		t.Errorf("expected AuthFailure, got %v", err)
	}

	srv.Close()

	if _, err := connect(t, srv, "pw"); connectErrorKind(t, err) != veeam.ErrorKindUnreachable {
		t.Errorf("expected Unreachable, got %v", err)
	}
}

func TestReloginOn401(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	f.expireTokens = true

	if _, err := c.RepositoryID(t.Context(), ""); err != nil {
		t.Fatalf("RepositoryID: %v", err)
	}

	if f.logins != 2 {
		t.Errorf("expected 2 logins, got %d", f.logins)
	}
}

func TestFindVMMatchesMoref(t *testing.T) {
	_, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	vm, err := c.FindVM(t.Context(), "vc.example.com", "vm1", "vm-2")
	if err != nil {
		t.Fatalf("FindVM: %v", err)
	}

	if vm.ObjectID != "vm-2" {
		t.Errorf("expected vm-2, got %s", vm.ObjectID)
	}

	if _, err := c.FindVM(t.Context(), "vc.example.com", "vm1", "vm-3"); err == nil {
		t.Error("expected an error for an unknown moref")
	}
}

func TestRepositoryID(t *testing.T) {
	_, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	for name, want := range map[string]string{"": "repo-1", "Other": "repo-2"} {
		got, err := c.RepositoryID(t.Context(), name)
		if err != nil || got != want {
			t.Errorf("RepositoryID(%q) = %q, %v; want %q", name, got, err, want)
		}
	}

	if _, err := c.RepositoryID(t.Context(), "missing"); err == nil {
		t.Error("expected an error for a missing repository")
	}
}

func TestCreateJobUsesVersionSpecificType(t *testing.T) {
	for version, wantType := range map[string]string{"1.3-rev2": "VSphereBackup", "1.1-rev0": "Backup"} {
		f, srv := newFakeVBR(t, version)
		c := mustConnect(t, srv)

		job, err := c.CreateJob(t.Context(), "job", "repo-1", veeam.InventoryObject{Type: "VirtualMachine", Name: "vm1", ObjectID: "vm-1"})
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}

		if job.ID != "job-1" {
			t.Errorf("expected job-1, got %s", job.ID)
		}

		body := f.bodies["POST /api/v1/jobs"]
		if body["type"] != wantType {
			t.Errorf("%s: expected job type %s, got %v", version, wantType, body["type"])
		}

		if sched, _ := body["schedule"].(map[string]any); sched["runAutomatically"] != false {
			t.Errorf("job must not run automatically: %v", body["schedule"])
		}
	}
}

func TestBackupAndRestore(t *testing.T) {
	for version, restorePath := range map[string]string{
		"1.3-rev2": "/api/v1/restore/vmRestore/vSphere",
		"1.1-rev0": "/api/v1/restore/vmRestore/vmware/",
	} {
		f, srv := newFakeVBR(t, version)
		c := mustConnect(t, srv)
		ctx := t.Context()

		if _, err := c.Backup(ctx, "job-1", fastWait); err != nil {
			t.Fatalf("Backup: %v", err)
		}

		rp, err := c.LatestRestorePoint(ctx, "job-1")
		if err != nil {
			t.Fatalf("LatestRestorePoint: %v", err)
		}

		if rp.ID != "rp-new" {
			t.Errorf("expected rp-new, got %s", rp.ID)
		}

		if _, err := c.RestoreVM(ctx, rp.ID, true, "test", fastWait); err != nil {
			t.Fatalf("RestoreVM: %v", err)
		}

		body := f.bodies["POST "+restorePath]
		if body["overwrite"] != true || body["powerUp"] != false || body["restorePointId"] != "rp-new" {
			t.Errorf("%s: unexpected restore body %v", version, body)
		}
	}
}

func TestWaitForSession(t *testing.T) {
	stopped := func(result string) veeam.Session {
		return veeam.Session{ID: "s1", State: veeam.SessionStateStopped, Result: veeam.SessionResult{Result: result}}
	}

	testCases := []struct {
		name       string
		states     []veeam.Session
		wantErr    string
		wantResult string
	}{
		{
			name:       "success after working",
			states:     []veeam.Session{{ID: "s1", State: "Working"}, stopped(veeam.SessionResultSuccess)},
			wantResult: veeam.SessionResultSuccess,
		},
		{
			name:       "warning is success",
			states:     []veeam.Session{stopped(veeam.SessionResultWarning)},
			wantResult: veeam.SessionResultWarning,
		},
		{
			name:    "failed includes log",
			states:  []veeam.Session{stopped(veeam.SessionResultFailed)},
			wantErr: "Processing vm1 Error: boom",
		},
		{
			name:    "never starts",
			states:  []veeam.Session{{ID: "s1", State: veeam.SessionStateStarting}},
			wantErr: "did not start",
		},
		{
			name:    "never finishes",
			states:  []veeam.Session{{ID: "s1", State: "Working"}},
			wantErr: "did not finish",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFakeVBR(t, "1.3-rev2")
			f.sessionStates = tc.states
			c := mustConnect(t, srv)

			opts := veeam.WaitOptions{Timeout: 50 * time.Millisecond, StartTimeout: 20 * time.Millisecond, Interval: time.Millisecond}
			if tc.name == "never finishes" {
				opts.StartTimeout = 0
			}

			s, err := c.WaitForSession(t.Context(), "s1", opts)

			if tc.wantErr != "" {
				var se *veeam.SessionError
				if !errors.As(err, &se) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected SessionError containing %q, got %v", tc.wantErr, err)
				}

				return
			}

			if err != nil || s.Result.Result != tc.wantResult {
				t.Fatalf("got %v, %v; want result %s", s.Result, err, tc.wantResult)
			}
		})
	}
}

func TestDeleteJob(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	f.jobGetsAfterDelete = 2
	f.backupGetsAfterDelete = 2
	c := mustConnect(t, srv)

	if err := c.DeleteJob(t.Context(), "job-1", fastWait); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}

	for _, req := range []string{
		"DELETE /api/v1/backups/b1?fromDB=false&includeGFS=true",
		"DELETE /api/v1/jobs/job-1",
	} {
		if !f.saw(req) {
			t.Errorf("expected request %q", req)
		}
	}

	// DeleteJob returns only once VBR no longer lists the job.
	if f.jobGetsAfterDelete != 0 {
		t.Errorf("DeleteJob returned while VBR still listed the job")
	}

	// The job is deleted only once VBR no longer lists its backup.
	if f.backupGetsAfterDelete != 0 {
		t.Errorf("DeleteJob deleted the job while VBR still listed its backup")
	}

	if f.saw("DELETE /api/v1/backups/b-other?fromDB=false&includeGFS=true") {
		t.Error("deleted a backup that belongs to another job")
	}

	// A backup without a job may belong to any run.
	if f.saw("DELETE /api/v1/backups/b-orphan?fromDB=false&includeGFS=true") {
		t.Error("deleted a backup that belongs to no job")
	}

	// A job that is already gone is not an error.
	if err := c.DeleteJob(t.Context(), "gone", fastWait); err != nil {
		t.Errorf("DeleteJob of a missing job: %v", err)
	}
}

func TestDeleteJobTimesOutWhileJobRemains(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	f.jobGetsAfterDelete = 1 << 30
	c := mustConnect(t, srv)

	opts := veeam.WaitOptions{Timeout: 20 * time.Millisecond, Interval: time.Millisecond}

	err := c.DeleteJob(t.Context(), "job-1", opts)
	if err == nil || !strings.Contains(err.Error(), "still exists") {
		t.Fatalf("expected a timeout error, got %v", err)
	}
}

func TestDeleteJobKeepsJobWhileBackupRemains(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	f.backupGetsAfterDelete = 1 << 30
	c := mustConnect(t, srv)

	opts := veeam.WaitOptions{Timeout: 20 * time.Millisecond, Interval: time.Millisecond}

	err := c.DeleteJob(t.Context(), "job-1", opts)
	if err == nil || !strings.Contains(err.Error(), "backup b1 still exists") {
		t.Fatalf("expected a timeout error for the backup, got %v", err)
	}

	// Deleting the job would orphan the backup, which then could not be
	// traced back to the run.
	if f.saw("DELETE /api/v1/jobs/job-1") {
		t.Error("deleted the job while its backup remained")
	}
}

func TestJobName(t *testing.T) {
	name := veeam.JobName("abc123", "my-vm")
	if name != "vmop-e2e-abc123-my-vm" {
		t.Errorf("unexpected job name %q", name)
	}
}

func TestFindManagedServer(t *testing.T) {
	_, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	s, err := c.FindManagedServer(t.Context(), "EXISTING.example.com")
	if err != nil || s == nil || s.ID != "srv-existing" {
		t.Fatalf("FindManagedServer = %v, %v; want srv-existing", s, err)
	}

	// Only vSphere servers count: vc.example.com is listed as a Windows host.
	for _, name := range []string{"vc.example.com", "existing"} {
		if s, err := c.FindManagedServer(t.Context(), name); err != nil || s != nil {
			t.Errorf("FindManagedServer(%q) = %v, %v; want nil", name, s, err)
		}
	}
}

func TestRegisterAndUnregisterVCenter(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)
	ctx := t.Context()

	server, err := c.RegisterVCenter(ctx, veeam.VCenterSpec{
		Name: "vc.example.com", Username: "admin", Password: "secret", Description: "e2e",
	}, fastWait)
	if err != nil {
		t.Fatalf("RegisterVCenter: %v", err)
	}

	if server.ID != "srv-1" || server.CredentialsID != "cred-1" {
		t.Errorf("unexpected managed server %+v", server)
	}

	if body := f.bodies["POST /api/v1/credentials"]; body["username"] != "admin" || body["password"] != "secret" {
		t.Errorf("unexpected credentials body %v", body)
	}

	body := f.bodies["POST /api/v1/backupInfrastructure/managedServers"]
	if body["type"] != "ViHost" || body["name"] != "vc.example.com" || body["credentialsId"] != "cred-1" ||
		body["certificateThumbprint"] != "1FFB549DC6C6CFF4DA8923F3E640F88925D11704" || body["port"] != float64(veeam.DefaultVCenterPort) {
		t.Errorf("unexpected managed server body %v", body)
	}

	if body := f.bodies["POST /api/v1/connectionCertificate"]; body["port"] != float64(veeam.DefaultVCenterPort) {
		t.Errorf("unexpected connection certificate body %v", body)
	}

	if err := c.UnregisterVCenter(ctx, server, fastWait); err != nil {
		t.Fatalf("UnregisterVCenter: %v", err)
	}

	for _, req := range []string{
		"DELETE /api/v1/backupInfrastructure/managedServers/srv-1",
		"DELETE /api/v1/credentials/cred-1",
	} {
		if !f.saw(req) {
			t.Errorf("expected request %q", req)
		}
	}

	// A managed server that is already gone is not an error.
	if err := c.UnregisterVCenter(ctx, veeam.ManagedServer{ID: "gone", CredentialsID: "gone"}, fastWait); err != nil {
		t.Errorf("UnregisterVCenter of a missing server: %v", err)
	}
}

func TestRegisterVCenterCustomPort(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	if _, err := c.RegisterVCenter(t.Context(), veeam.VCenterSpec{
		Name: "vc.nimbus.internal", Username: "admin", Password: "secret", Port: 10443,
	}, fastWait); err != nil {
		t.Fatalf("RegisterVCenter: %v", err)
	}

	// Both the certificate probe and the registration use the port.
	for _, req := range []string{"POST /api/v1/connectionCertificate", "POST /api/v1/backupInfrastructure/managedServers"} {
		if body := f.bodies[req]; body["port"] != float64(10443) {
			t.Errorf("%s body = %v, want port 10443", req, body)
		}
	}
}

func TestRegisterVCenterFailureRemovesCredentials(t *testing.T) {
	f, srv := newFakeVBR(t, "1.3-rev2")
	f.failAddServer = true
	c := mustConnect(t, srv)

	_, err := c.RegisterVCenter(t.Context(), veeam.VCenterSpec{Name: "10.0.0.1", Username: "admin", Password: "secret"}, fastWait)
	if err == nil || !strings.Contains(err.Error(), "certificate name mismatch") {
		t.Fatalf("expected the add error, got %v", err)
	}

	if !f.saw("DELETE /api/v1/credentials/cred-1") {
		t.Error("the credentials created for a failed registration were not removed")
	}
}

func TestSuiteJobsForVCenter(t *testing.T) {
	_, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	jobs, err := c.SuiteJobsForVCenter(t.Context(), "vc.example.com")
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, j := range jobs {
		ids = append(ids, j.ID)
	}

	if got, want := strings.Join(ids, ","), "job-stale,job-stale-2"; got != want {
		t.Errorf("SuiteJobsForVCenter = %s, want %s", got, want)
	}
}

func TestServerHost(t *testing.T) {
	for in, want := range map[string]string{
		"vbr.example.com":               "vbr.example.com",
		"vbr.example.com:9419":          "vbr.example.com",
		"https://10.0.0.5:9419":         "10.0.0.5",
		"https://vbr.example.com:9419/": "vbr.example.com",
	} {
		if got := veeam.ServerHost(in); got != want {
			t.Errorf("ServerHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeSSHHost is a minimal SSH server standing in for the Windows VBR host.
// It serves remote forwards on real loopback listeners, so an occupied port
// is refused as sshd refuses it, and records the relay scripts it is asked to
// run. Connections to a remote forward's port stand in for Windows port
// proxy.
type fakeSSHHost struct {
	t    *testing.T
	addr string

	mu       sync.Mutex
	commands []string
	modes    []string
	params   []map[string]any
	// failMode makes the relay script fail in that mode.
	failMode string
	// lease models the lock file on the VBR host. The relay's PowerShell
	// keeps the real one; the fake runs no PowerShell, so it models the same
	// acquire, refresh, apply, and cleanup lease semantics here.
	lease *fakeLease
	// now overrides the clock the lease reads, for staleness tests.
	now func() time.Time
	// busy makes acquire report the lock file busy, as while another run
	// sets up or removes its relay.
	busy bool
	// refused, once armed, receives each time acquire refuses a run.
	refused chan struct{}
	// stallMode names a mode whose reply the host holds, after the script
	// ran, until resume closes; stalled receives once such a script ran.
	stallMode string
	stalled   chan struct{}
	resume    chan struct{}
}

// fakeLease is the fake host's in-memory stand-in for the relay lock file.
type fakeLease struct {
	runID     string
	owner     string
	heartbeat time.Time
}

var relayParamsPattern = regexp.MustCompile(`FromBase64String\('([^']*)'\)`)

func newFakeSSHHost(t *testing.T) *fakeSSHHost {
	t.Helper()

	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}

	config := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == "admin" && string(pw) == "pw" {
				return nil, nil
			}

			return nil, errors.New("denied")
		},
	}
	config.AddHostKey(signer)

	l, err := listen(t, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	h := &fakeSSHHost{t: t, addr: l.Addr().String()}

	t.Cleanup(func() { _ = l.Close() })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}

			go h.serveConn(conn, config)
		}
	}()

	return h
}

func (h *fakeSSHHost) serveConn(conn net.Conn, config *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer func() { _ = sc.Close() }()

	var (
		mu        sync.Mutex
		listeners = map[string]net.Listener{}
	)

	// Like sshd, drop a connection's remote forwards when it goes away.
	defer func() {
		mu.Lock()
		defer mu.Unlock()

		for _, l := range listeners {
			_ = l.Close()
		}
	}()

	go func() {
		for req := range reqs {
			switch req.Type {
			case "tcpip-forward":
				var p struct {
					Addr string
					Port uint32
				}
				if ssh.Unmarshal(req.Payload, &p) != nil {
					_ = req.Reply(false, nil)
					continue
				}

				l, err := listen(h.t, net.JoinHostPort(p.Addr, strconv.Itoa(int(p.Port))))
				if err != nil {
					_ = req.Reply(false, nil)
					continue
				}

				port := uint32(l.Addr().(*net.TCPAddr).Port)

				mu.Lock()
				listeners[fmt.Sprintf("%s:%d", p.Addr, port)] = l
				mu.Unlock()

				_ = req.Reply(true, ssh.Marshal(struct{ Port uint32 }{port}))

				go h.forward(sc, l, p.Addr, port)
			case "cancel-tcpip-forward":
				_ = req.Reply(true, nil)
			default:
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
			}
		}
	}()

	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}

		ch, chReqs, err := nc.Accept()
		if err != nil {
			continue
		}

		go h.serveSession(ch, chReqs)
	}
}

func (h *fakeSSHHost) forward(sc *ssh.ServerConn, l net.Listener, addr string, port uint32) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}

		origin := c.RemoteAddr().(*net.TCPAddr)
		payload := ssh.Marshal(struct {
			Addr       string
			Port       uint32
			OriginAddr string
			OriginPort uint32
		}{addr, port, origin.IP.String(), uint32(origin.Port)})

		ch, reqs, err := sc.OpenChannel("forwarded-tcpip", payload)
		if err != nil {
			_ = c.Close()
			continue
		}

		go ssh.DiscardRequests(reqs)

		go func() {
			defer func() { _ = c.Close() }()
			defer func() { _ = ch.Close() }()

			done := make(chan struct{}, 2)

			go func() { _, _ = io.Copy(ch, c); _ = ch.CloseWrite(); done <- struct{}{} }()
			go func() { _, _ = io.Copy(c, ch); done <- struct{}{} }()

			<-done
			<-done
		}()
	}
}

func (h *fakeSSHHost) serveSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()

	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}

		var p struct{ Command string }
		_ = ssh.Unmarshal(req.Payload, &p)
		_ = req.Reply(true, nil)

		script, _ := io.ReadAll(ch)

		status, mode := h.run(ch, p.Command, string(script))

		h.stallIfAsked(mode)

		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))

		return
	}
}

func (h *fakeSSHHost) run(out io.Writer, command, script string) (uint32, string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.commands = append(h.commands, command)

	m := relayParamsPattern.FindStringSubmatch(script)
	if m == nil {
		h.t.Errorf("relay script has no parameters: %q", script)
		return 1, ""
	}

	raw, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		h.t.Errorf("relay parameters are not base64: %v", err)
		return 1, ""
	}

	var params map[string]any
	if err := json.Unmarshal(raw, &params); err != nil {
		h.t.Errorf("relay parameters are not JSON: %v", err)
		return 1, ""
	}

	mode, _ := params["mode"].(string)
	h.modes = append(h.modes, mode)
	h.params = append(h.params, params)

	runID, _ := params["runID"].(string)
	owner, _ := params["owner"].(string)

	now := time.Now()
	if h.now != nil {
		now = h.now()
	}

	mine := h.lease != nil && h.lease.runID == runID

	switch mode {
	case "acquire":
		var ttl time.Duration
		if s, ok := params["leaseTTLSeconds"].(float64); ok {
			ttl = time.Duration(s) * time.Second
		}

		free := h.lease == nil || h.lease.runID == "" || now.Sub(h.lease.heartbeat) >= ttl

		switch {
		case h.busy:
			_, _ = io.WriteString(out, "busy\r\n")
			h.signalRefused()
		case free || mine:
			h.lease = &fakeLease{runID: runID, owner: owner, heartbeat: now}
			_, _ = io.WriteString(out, "acquired\r\n")
		default:
			_, _ = io.WriteString(out, "held\t"+h.lease.owner+"\r\n")
			h.signalRefused()
		}

		return 0, mode
	case "refresh":
		if mode == h.failMode {
			_, _ = io.WriteString(out, "boom")
			return 1, mode
		}

		if mine {
			h.lease.heartbeat = now
			_, _ = io.WriteString(out, "owned\r\n")
		} else {
			_, _ = io.WriteString(out, "lost\r\n")
		}

		return 0, mode
	case "release":
		if mine {
			h.lease = nil
		}

		return 0, mode
	}

	// apply and cleanup act only while the lease still names this run.
	if !mine {
		if mode == "cleanup" {
			return 0, mode
		}

		_, _ = io.WriteString(out, "the relay lease is no longer held by this run")

		return 1, mode
	}

	if mode == h.failMode {
		_, _ = io.WriteString(out, "boom")
		return 1, mode
	}

	if mode == "cleanup" {
		h.lease = nil
	}

	return 0, mode
}

// signalRefused tells an armed test that acquire refused a run; the caller
// holds h.mu.
func (h *fakeSSHHost) signalRefused() {
	select {
	case h.refused <- struct{}{}:
	default:
	}
}

// armRefused returns a channel that receives once acquire next refuses a run.
func (h *fakeSSHHost) armRefused() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.refused = make(chan struct{}, 1)

	return h.refused
}

// stall makes the host hold its replies in mode until the returned function
// runs, and returns a channel that receives once a script in mode ran.
func (h *fakeSSHHost) stall(mode string) (<-chan struct{}, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.stallMode = mode
	h.stalled = make(chan struct{}, 1)
	h.resume = make(chan struct{})

	var once sync.Once

	resume := h.resume

	return h.stalled, func() { once.Do(func() { close(resume) }) }
}

// stallIfAsked holds the reply to a script in the stalled mode.
func (h *fakeSSHHost) stallIfAsked(mode string) {
	h.mu.Lock()
	stalled, resume := h.stalled, h.resume
	match := mode != "" && mode == h.stallMode
	h.mu.Unlock()

	if !match {
		return
	}

	select {
	case stalled <- struct{}{}:
	default:
	}

	<-resume
}

// setBusy makes acquire report the lock file busy, or free again.
func (h *fakeSSHHost) setBusy(busy bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.busy = busy
}

// setFailMode makes the relay script fail in mode, or in no mode for "".
func (h *fakeSSHHost) setFailMode(mode string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.failMode = mode
}

// leaseState returns a copy of the lease, or the zero lease when it is free.
func (h *fakeSSHHost) leaseState() fakeLease {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.lease == nil {
		return fakeLease{}
	}

	return *h.lease
}

func (h *fakeSSHHost) recorded() ([]string, []map[string]any, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]string(nil), h.modes...), append([]map[string]any(nil), h.params...), append([]string(nil), h.commands...)
}

// setLease seeds the lease, standing in for another run's lock file.
func (h *fakeSSHHost) setLease(runID, owner string, heartbeat time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.lease = &fakeLease{runID: runID, owner: owner, heartbeat: heartbeat}
}

// leaseOwner returns the owner named in the lease, or "" when it is free.
func (h *fakeSSHHost) leaseOwner() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.lease == nil {
		return ""
	}

	return h.lease.owner
}

// newEchoTarget is a testbed endpoint that echoes what it receives.
func newEchoTarget(t *testing.T) int {
	t.Helper()

	l, err := listen(t, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = l.Close() })

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}

			go func() {
				defer func() { _ = c.Close() }()
				_, _ = io.Copy(c, c)
			}()
		}
	}()

	return l.Addr().(*net.TCPAddr).Port
}

// listen listens on a loopback address.
func listen(t *testing.T, addr string) (net.Listener, error) {
	t.Helper()

	var lc net.ListenConfig

	return lc.Listen(t.Context(), "tcp", addr)
}

func freePort(t *testing.T) int {
	t.Helper()

	l, err := listen(t, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

func relayConfig(h *fakeSSHHost, targets ...veeam.RelayTarget) veeam.RelayConfig {
	var d net.Dialer

	return veeam.RelayConfig{
		Address:      h.addr,
		Username:     "admin",
		Password:     "pw",
		Targets:      targets,
		HostNames:    map[string]string{"vc.nimbus.internal": "127.0.0.1"},
		Owner:        "run test",
		LockTimeout:  time.Second,
		LockInterval: 50 * time.Millisecond,
		Dial:         d.DialContext,
	}
}

func TestRelayForwardsAndCleansUp(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}))
	if err != nil {
		t.Fatal(err)
	}

	modes, params, commands := h.recorded()
	if strings.Join(modes, ",") != "acquire,apply" {
		t.Fatalf("modes = %v, want [acquire apply]", modes)
	}

	// The command line is a short bootstrap that reads the script from
	// standard input, so it fits in cmd.exe and survives either shell.
	const prefix = "powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand "
	if !strings.HasPrefix(commands[0], prefix) {
		t.Fatalf("command = %q", commands[0])
	}

	if got := decodePowerShell(t, strings.TrimPrefix(commands[0], prefix)); !strings.Contains(got, "[Console]::In.ReadToEnd()") {
		t.Errorf("bootstrap = %q", got)
	}

	// params[0] is the acquire; params[1] is the apply that sets the host up.
	p := params[1]
	if p["adapter"] != veeam.DefaultLoopbackAdapter || p["owner"] != "run test" {
		t.Errorf("params = %v", p)
	}

	if hosts := fmt.Sprint(p["hosts"]); hosts != "[map[ip:127.0.0.1 name:vc.nimbus.internal]]" {
		t.Errorf("hosts = %s", hosts)
	}

	forwards, _ := p["forwards"].([]any)
	if len(forwards) != 1 {
		t.Fatalf("forwards = %v", p["forwards"])
	}

	f, _ := forwards[0].(map[string]any)
	if f["listenAddress"] != "127.0.0.1" || f["listenPort"] != float64(target) {
		t.Errorf("forward = %v", f)
	}

	connectPort, _ := f["connectPort"].(float64)

	// A connection to the remote forward, as port proxy makes for VBR,
	// reaches the testbed endpoint through the runner.
	var d net.Dialer

	c, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(connectPort))))
	if err != nil {
		t.Fatal(err)
	}

	_ = c.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := io.WriteString(c, "hello"); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("echo = %q, %v", buf, err)
	}

	_ = c.Close()

	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if modes, _, _ := h.recorded(); strings.Join(modes, ",") != "acquire,apply,cleanup" {
		t.Errorf("modes = %v, want [acquire apply cleanup]", modes)
	}

	if err := r.Close(t.Context()); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

func TestRelayListenPort(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	listen := freePort(t)

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{
		IP: "127.0.0.1", Ports: []int{target}, ListenPorts: map[int]int{target: listen},
	}))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = r.Close(t.Context()) }()

	// params[0] is the acquire; params[1] is the apply with the forwards.
	_, params, _ := h.recorded()
	forwards, _ := params[1]["forwards"].([]any)
	f, _ := forwards[0].(map[string]any)

	// VBR connects to the listen port; the runner dials the target port.
	if f["listenPort"] != float64(listen) {
		t.Fatalf("forward = %v, want listenPort %d", f, listen)
	}

	connectPort, _ := f["connectPort"].(float64)

	var d net.Dialer

	c, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(connectPort))))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = c.Close() }()

	_ = c.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
}

func TestRelayLockSerializesRuns(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	firstCfg := relayConfig(h, tgt)
	firstCfg.Owner = "run first"

	first, err := veeam.StartRelay(t.Context(), firstCfg)
	if err != nil {
		t.Fatal(err)
	}

	// A second run cannot take a lease the first still holds. It waits, then
	// times out naming the holder.
	cfg := relayConfig(h, tgt)
	cfg.LockTimeout = 200 * time.Millisecond

	var logs []string

	cfg.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }

	if _, err := veeam.StartRelay(t.Context(), cfg); err == nil ||
		!strings.Contains(err.Error(), "another run held the relay") ||
		!strings.Contains(err.Error(), "run first") {
		t.Fatalf("expected a lease timeout naming the holder, got %v", err)
	}

	if len(logs) == 0 || !strings.Contains(logs[0], "waiting") {
		t.Errorf("logs = %v", logs)
	}

	// The first run's acquire and apply are modes[0] and modes[1]. The run
	// that timed out only asked for the lease, and gave back any lease it
	// might hold, which leaves another run's lease alone.
	modes, _, _ := h.recorded()
	if len(modes) < 3 || modes[0] != "acquire" || modes[1] != "apply" {
		t.Fatalf("modes = %v", modes)
	}

	for _, m := range modes[2:] {
		if m != "acquire" && m != "release" {
			t.Errorf("modes = %v; the waiting run changed the host", modes)
		}
	}

	if owner := h.leaseOwner(); owner != "run first" {
		t.Fatalf("lease owner = %q, want %q", owner, "run first")
	}

	// It gets the lease once the holder releases it. The holder releases it
	// only after the host refused the waiting run, so the test covers the
	// handoff from waiting to holding the lease.
	refused := h.armRefused()

	cfg.LockTimeout = 10 * time.Second
	cfg.Logf = nil

	type result struct {
		relay *veeam.Relay
		err   error
	}

	results := make(chan result, 1)

	go func() {
		r, err := veeam.StartRelay(t.Context(), cfg)
		results <- result{r, err}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	select {
	case <-refused:
	case <-ctx.Done():
		t.Fatal("the waiting run never asked for the lease")
	}

	if err := first.Close(ctx); err != nil {
		t.Fatal(err)
	}

	select {
	case res := <-results:
		if res.err != nil {
			t.Fatalf("the waiting run did not take the released lease: %v", res.err)
		}

		_ = res.relay.Close(t.Context())
	case <-ctx.Done():
		t.Fatal("the waiting run did not take the released lease in time")
	}
}

func TestRelayLockReclaimsStaleLease(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	// A run that died left a lease whose timestamp is far older than the TTL.
	h.setLease("dead-run", "run dead", time.Now().Add(-time.Hour))

	cfg := relayConfig(h, tgt)
	// Do not wait: a stale lease is reclaimed on the first try.
	cfg.LockTimeout = 0
	cfg.Owner = "run live"

	r, err := veeam.StartRelay(t.Context(), cfg)
	if err != nil {
		t.Fatalf("a stale lease should be reclaimed without waiting: %v", err)
	}

	defer func() { _ = r.Close(t.Context()) }()

	if modes, _, _ := h.recorded(); strings.Join(modes, ",") != "acquire,apply" {
		t.Errorf("modes = %v, want [acquire apply]", modes)
	}

	if owner := h.leaseOwner(); owner != "run live" {
		t.Errorf("lease owner = %q, want \"run live\"", owner)
	}
}

func TestRelayCleanupKeepsAnotherRunsLease(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, tgt))
	if err != nil {
		t.Fatal(err)
	}

	// Another run reclaimed the lease while this one was paused (its lease
	// went stale). Close must not tear down the other run's relay: cleanup
	// sees the lease no longer names this run and changes nothing.
	h.setLease("other-run", "run other", time.Now())

	if err := r.Close(t.Context()); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if owner := h.leaseOwner(); owner != "run other" {
		t.Errorf("lease owner = %q; cleanup released another run's lease", owner)
	}
}

func TestRelaySetupFailureCleansUpAndReleasesLock(t *testing.T) {
	h := newFakeSSHHost(t)
	h.failMode = "apply"
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	if _, err := veeam.StartRelay(t.Context(), relayConfig(h, tgt)); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected the setup error, got %v", err)
	}

	if modes, _, _ := h.recorded(); strings.Join(modes, ",") != "acquire,apply,cleanup" {
		t.Errorf("modes = %v, want [acquire apply cleanup]", modes)
	}

	// Setup failed while this run held the lease, so cleanup released it.
	if owner := h.leaseOwner(); owner != "" {
		t.Errorf("lease owner = %q; a failed setup did not release the lease", owner)
	}

	h.mu.Lock()
	h.failMode = ""
	h.mu.Unlock()

	cfg := relayConfig(h, tgt)
	cfg.LockTimeout = 0

	r, err := veeam.StartRelay(t.Context(), cfg)
	if err != nil {
		t.Fatalf("the lease was not released: %v", err)
	}

	_ = r.Close(t.Context())
}

func TestRelayUnreachableTarget(t *testing.T) {
	h := newFakeSSHHost(t)

	_, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{freePort(t)}}))
	if err == nil || !strings.Contains(err.Error(), "cannot reach") {
		t.Fatalf("expected an unreachable-target error, got %v", err)
	}

	// Nothing was set up, so there is nothing to clean up.
	if modes, _, _ := h.recorded(); len(modes) != 0 {
		t.Errorf("modes = %v, want none", modes)
	}
}

func TestRelayRejectsBadConfig(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)

	cfg := relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}})
	cfg.HostNames = map[string]string{"esx.nimbus.internal": "10.9.9.9"}

	if _, err := veeam.StartRelay(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "not relayed") {
		t.Errorf("expected an unrelayed host name error, got %v", err)
	}

	cfg = relayConfig(h, veeam.RelayTarget{IP: "::1", Ports: []int{target}})
	if _, err := veeam.StartRelay(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "not an IPv4 address") {
		t.Errorf("expected an IPv4 error, got %v", err)
	}

	cfg = relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}})
	cfg.Password = "wrong"

	if _, err := veeam.StartRelay(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "failed to log in") {
		t.Errorf("expected a login error, got %v", err)
	}
}

func TestRelayLockBusyHonorsTimeout(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	// Another run has the lock file open, as while it sets up its relay.
	h.setBusy(true)

	// With no time to wait, the run asks exactly once.
	cfg := relayConfig(h, tgt)
	cfg.LockTimeout = 0

	if _, err := veeam.StartRelay(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "another run held the relay") {
		t.Fatalf("expected a lease timeout, got %v", err)
	}

	if modes, _, _ := h.recorded(); strings.Join(modes, ",") != "acquire" {
		t.Errorf("modes = %v, want one acquire", modes)
	}

	// With time to wait, the run takes the lease once the file is free.
	refused := h.armRefused()
	cfg.LockTimeout = 10 * time.Second

	results := make(chan error, 1)

	go func() {
		r, err := veeam.StartRelay(t.Context(), cfg)
		if err == nil {
			err = r.Close(context.Background())
		}

		results <- err
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	select {
	case <-refused:
	case <-ctx.Done():
		t.Fatal("the run never asked for the lease")
	}

	h.setBusy(false)

	select {
	case err := <-results:
		if err != nil {
			t.Fatalf("the run did not take the lease once the file was free: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("the run did not take the lease in time")
	}
}

func TestRelayLockAttemptEndsAtDeadline(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	// Another run holds the lease, so the first attempt is refused.
	h.setLease("other-run", "run other", time.Now())
	refused := h.armRefused()

	cfg := relayConfig(h, tgt)
	cfg.LockTimeout = time.Second
	cfg.LockInterval = 100 * time.Millisecond

	results := make(chan error, 1)

	go func() {
		_, err := veeam.StartRelay(t.Context(), cfg)
		results <- err
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	select {
	case <-refused:
	case <-ctx.Done():
		t.Fatal("the run never asked for the lease")
	}

	// Later replies hang, so a later attempt is still running at the
	// deadline; it must end there, not at its own longer limit.
	_, resume := h.stall("acquire")
	t.Cleanup(resume)

	select {
	case err := <-results:
		if err == nil || !strings.Contains(err.Error(), "another run held the relay") {
			t.Fatalf("expected a lease timeout, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("the run did not give up at its deadline")
	}

	if owner := h.leaseOwner(); owner != "run other" {
		t.Errorf("lease owner = %q; the run changed another run's lease", owner)
	}
}

func TestRelayLockReleasesInterruptedAcquire(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)
	tgt := veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}

	// The VBR host takes the lease for the run, but its reply is late.
	stalled, resume := h.stall("acquire")
	t.Cleanup(resume)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	results := make(chan error, 1)

	go func() {
		_, err := veeam.StartRelay(ctx, relayConfig(h, tgt))
		results <- err
	}()

	wait, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()

	select {
	case <-stalled:
	case <-wait.Done():
		t.Fatal("the run never asked for the lease")
	}

	// The run gives up before the reply arrives.
	cancel()

	select {
	case err := <-results:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-wait.Done():
		t.Fatal("the run did not give up in time")
	}

	// It gave back the lease the host took for it, so no run waits on it.
	if owner := h.leaseOwner(); owner != "" {
		t.Errorf("lease owner = %q; the interrupted run left its lease behind", owner)
	}

	if modes, _, _ := h.recorded(); strings.Join(modes, ",") != "acquire,release" {
		t.Errorf("modes = %v, want [acquire release]", modes)
	}
}

func TestRelayCheckLeaseDetectsLoss(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = r.Close(t.Context()) }()

	if err := r.CheckLease(t.Context()); err != nil {
		t.Fatalf("CheckLease while holding the lease: %v", err)
	}

	// Another run reclaimed the lease while this one was paused.
	heartbeat := time.Now().Add(-time.Minute)
	h.setLease("other-run", "run other", heartbeat)

	if err := r.CheckLease(t.Context()); !errors.Is(err, veeam.ErrLeaseLost) {
		t.Fatalf("CheckLease = %v, want ErrLeaseLost", err)
	}

	if err := r.Err(); !errors.Is(err, veeam.ErrLeaseLost) {
		t.Errorf("Err = %v, want ErrLeaseLost", err)
	}

	// The other run's lease is untouched.
	if l := h.leaseState(); l.runID != "other-run" || !l.heartbeat.Equal(heartbeat) {
		t.Errorf("lease = %+v; the check changed the other run's lease", l)
	}
}

func TestRelayLeaseLossIsPermanent(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}))
	if err != nil {
		t.Fatal(err)
	}

	_, params, _ := h.recorded()
	runID, _ := params[0]["runID"].(string)

	h.setLease("other-run", "run other", time.Now())

	if err := r.CheckLease(t.Context()); !errors.Is(err, veeam.ErrLeaseLost) {
		t.Fatalf("CheckLease = %v, want ErrLeaseLost", err)
	}

	// A lock file that names this run again, as a late reply might leave
	// it, does not revive the relay, and concurrent checks agree without
	// asking the host.
	h.setLease(runID, "run test", time.Now())

	before, _, _ := h.recorded()

	var wg sync.WaitGroup

	errs := make(chan error, 5)

	for range 5 {
		wg.Go(func() { errs <- r.CheckLease(t.Context()) })
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if !errors.Is(err, veeam.ErrLeaseLost) {
			t.Errorf("CheckLease = %v, want ErrLeaseLost", err)
		}
	}

	if err := r.Guard(t.Context(), false); !errors.Is(err, veeam.ErrLeaseLost) {
		t.Errorf("Guard for a read = %v, want ErrLeaseLost", err)
	}

	// Close leaves the lock file alone: this run no longer holds the lease.
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if after, _, _ := h.recorded(); len(after) != len(before) {
		t.Errorf("modes = %v; a relay that lost its lease still changed the host", after[len(before):])
	}
}

func TestRelayCheckLeaseUnverifiable(t *testing.T) {
	h := newFakeSSHHost(t)
	target := newEchoTarget(t)

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{target}}))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = r.Close(t.Context()) }()

	h.setFailMode("refresh")

	if err := r.CheckLease(t.Context()); err == nil || errors.Is(err, veeam.ErrLeaseLost) {
		t.Fatalf("CheckLease = %v, want an error other than ErrLeaseLost", err)
	}

	// Ownership is unknown, not lost: the relay keeps working, and the next
	// check that succeeds confirms the lease again.
	if err := r.Err(); err != nil {
		t.Errorf("Err = %v, want nil", err)
	}

	h.setFailMode("")

	if err := r.CheckLease(t.Context()); err != nil {
		t.Errorf("CheckLease after the VBR host recovered: %v", err)
	}
}

// guardedClient returns a fake VBR server and a client whose requests go
// through the guard of a relay on h.
func guardedClient(t *testing.T, h *fakeSSHHost) (*fakeVBR, *veeam.Client) {
	t.Helper()

	f, srv := newFakeVBR(t, "1.3-rev2")
	c := mustConnect(t, srv)

	r, err := veeam.StartRelay(t.Context(), relayConfig(h, veeam.RelayTarget{IP: "127.0.0.1", Ports: []int{newEchoTarget(t)}}))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = r.Close(context.Background()) })

	c.SetRequestGuard(r.Guard)

	return f, c
}

func TestClientGuardAllowsChangesWhileLeaseHeld(t *testing.T) {
	h := newFakeSSHHost(t)
	f, c := guardedClient(t, h)

	if err := c.DeleteJob(t.Context(), "job-1", fastWait); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}

	if !f.saw("DELETE /api/v1/jobs/job-1") {
		t.Error("the job was not deleted")
	}

	// Each change was confirmed on the VBR host first.
	if modes, _, _ := h.recorded(); !strings.Contains(strings.Join(modes, ","), "refresh") {
		t.Errorf("modes = %v; no lease check before the change", modes)
	}
}

func TestClientGuardBlocksChangesAfterLeaseLoss(t *testing.T) {
	h := newFakeSSHHost(t)
	f, c := guardedClient(t, h)

	// Another run reclaimed the lease, and this run does not know it yet.
	h.setLease("other-run", "run other", time.Now())

	// A cleanup with a fresh context is blocked too.
	if err := c.DeleteJob(context.Background(), "job-1", fastWait); !errors.Is(err, veeam.ErrLeaseLost) {
		t.Fatalf("DeleteJob = %v, want ErrLeaseLost", err)
	}

	for _, req := range []string{
		"DELETE /api/v1/backups/b1?fromDB=false&includeGFS=true",
		"DELETE /api/v1/jobs/job-1",
	} {
		if f.saw(req) {
			t.Errorf("sent %q after another run took the lease", req)
		}
	}

	// Once the loss is known, reads stop too.
	if _, err := c.RepositoryID(t.Context(), ""); !errors.Is(err, veeam.ErrLeaseLost) {
		t.Errorf("RepositoryID = %v, want ErrLeaseLost", err)
	}
}

func TestClientGuardFailsClosed(t *testing.T) {
	h := newFakeSSHHost(t)
	f, c := guardedClient(t, h)

	// The VBR host cannot confirm the lease.
	h.setFailMode("refresh")

	if err := c.DeleteJob(t.Context(), "job-1", fastWait); err == nil || errors.Is(err, veeam.ErrLeaseLost) {
		t.Fatalf("DeleteJob = %v, want an error other than ErrLeaseLost", err)
	}

	if f.saw("DELETE /api/v1/jobs/job-1") {
		t.Error("deleted the job without a confirmed lease")
	}

	// Reads need no lease check, so they still work.
	if _, err := c.RepositoryID(t.Context(), ""); err != nil {
		t.Errorf("RepositoryID: %v", err)
	}
}

func decodePowerShell(t *testing.T, s string) string {
	t.Helper()

	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b)%2 != 0 {
		t.Fatalf("not an encoded command: %q", s)
	}

	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}

	return string(utf16.Decode(u))
}
