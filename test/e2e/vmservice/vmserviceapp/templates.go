// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmserviceapp

import "embed"

// templatesFS embeds the Packer HCL templates for the vsphere-supervisor
// builder, so the test binary does not depend on the source tree or the
// working directory at run time.
//
//go:embed templates/*.pkr.hcl
var templatesFS embed.FS
