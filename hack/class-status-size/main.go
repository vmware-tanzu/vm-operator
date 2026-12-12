// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Command class-status-size measures how large the per-zone resolved limits
// in VirtualMachineClass status would be (spec 015, T029).
//
// Subcommands:
//
//	dump   read the vSphere EnvironmentBrowser ConfigTarget of every cluster
//	       from a live vCenter and write it as JSON (real device counts).
//	       Pass -testbed <descriptor.json> (a Nimbus testbed file) or set
//	       GOVC_URL, GOVC_USERNAME and GOVC_PASSWORD.
//	report write report.md: sizes of v1alpha5 and v1alpha6 VMs and classes at
//	       the low, typical, high and x-high tiers (see report.go).
//	model  build a draft per-zone status, marshal it and compare its size with
//	       the etcd and budget limits (see model.go).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "model" {
		runModel(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "report" {
		runReport(os.Args[2:])
		return
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "dump" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("dump", flag.ExitOnError)
	vcURL := fs.String("url", os.Getenv("GOVC_URL"), "vCenter SDK URL")
	testbed := fs.String("testbed", "", "Nimbus testbed descriptor JSON; overrides -url and the GOVC_* variables")
	out := fs.String("out", ".", "output directory")
	_ = fs.Parse(args)

	u, err := vcenterURL(*vcURL, *testbed)
	if err == nil {
		err = run(context.Background(), u, *out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// vcenterURL returns the vCenter SDK URL, including credentials, from either
// a Nimbus testbed descriptor or the GOVC_* environment variables.
func vcenterURL(rawURL, testbed string) (*url.URL, error) {
	if testbed == "" {
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, err
		}
		u.User = url.UserPassword(os.Getenv("GOVC_USERNAME"), os.Getenv("GOVC_PASSWORD"))
		return u, nil
	}
	b, err := os.ReadFile(filepath.Clean(testbed))
	if err != nil {
		return nil, err
	}
	var tb struct {
		VC []struct {
			IP          string `json:"ip"`
			VimUsername string `json:"vimUsername"`
			VimPassword string `json:"vimPassword"`
			VimPort     int    `json:"vimPort"`
		} `json:"vc"`
	}
	if err := json.Unmarshal(b, &tb); err != nil {
		return nil, fmt.Errorf("parse %s: %w", testbed, err)
	}
	if len(tb.VC) == 0 || tb.VC[0].IP == "" {
		return nil, fmt.Errorf("%s has no vc entry", testbed)
	}
	vc := tb.VC[0]
	host := vc.IP
	if vc.VimPort != 0 && vc.VimPort != 443 {
		host = fmt.Sprintf("%s:%d", vc.IP, vc.VimPort)
	}
	return &url.URL{
		Scheme: "https",
		Host:   host,
		Path:   "/sdk",
		User:   url.UserPassword(vc.VimUsername, vc.VimPassword),
	}, nil
}

func run(ctx context.Context, u *url.URL, outDir string) error {
	c, err := govmomi.NewClient(ctx, u, true)
	if err != nil {
		return err
	}
	finder := find.NewFinder(c.Client, true)
	dc, err := finder.DefaultDatacenter(ctx)
	if err != nil {
		return err
	}
	finder.SetDatacenter(dc)
	clusters, err := finder.ClusterComputeResourceList(ctx, "*")
	if err != nil {
		return err
	}
	for _, cl := range clusters {
		var mcr mo.ComputeResource
		if err := cl.Properties(ctx, cl.Reference(), []string{"environmentBrowser"}, &mcr); err != nil {
			return err
		}
		if mcr.EnvironmentBrowser == nil {
			continue
		}
		res, err := methods.QueryConfigTarget(ctx, c.Client, &types.QueryConfigTarget{This: *mcr.EnvironmentBrowser})
		if err != nil {
			return err
		}
		b, err := json.MarshalIndent(res.Returnval, "", " ")
		if err != nil {
			return err
		}
		p := filepath.Join(outDir, "configtarget-"+cl.Name()+".json")
		//nolint:gosec // G703: the output directory is a developer-supplied flag.
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return err
		}
		fmt.Printf("%s: %d bytes\n", p, len(b))
	}
	return nil
}
