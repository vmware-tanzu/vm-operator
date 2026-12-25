// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package fault_test

import (
	"errors"
	"fmt"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/task"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/fault"
)

func TestFault(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Fault Util Suite")
}

var _ = Describe("LocalizedMessagesFromFault", func() {

	It("deduplicates normalized details across top-level and nested faults in first-seen order", func() {
		result := fault.LocalizedMessagesFromFault(vimtypes.LocalizedMethodFault{
			LocalizedMessage: "No compatible host: ",
			Fault: &vimtypes.NoCompatibleHost{
				VimFault: vimtypes.VimFault{MethodFault: vimtypes.MethodFault{FaultMessage: []vimtypes.LocalizableMessage{
					{Message: "No compatible host"},
					{Message: "Cannot use zone A: \n"},
					{Message: ": \n\t"},
				}}},
				Error: []vimtypes.LocalizedMethodFault{{
					LocalizedMessage: "Cannot use zone A",
					Fault: &vimtypes.NoCompatibleHost{
						VimFault: vimtypes.VimFault{MethodFault: vimtypes.MethodFault{FaultMessage: []vimtypes.LocalizableMessage{
							{Message: "No compatible host"},
							{Message: "Distinct nested detail"},
						}}},
						Error: []vimtypes.LocalizedMethodFault{{LocalizedMessage: "Distinct nested detail: "}},
					},
				}},
			},
		})
		Expect(result).To(Equal([]string{"No compatible host", "Cannot use zone A", "Distinct nested detail"}))
	})

	It("includes FaultMessage details without a localized message", func() {
		result := fault.LocalizedMessagesFromFault(vimtypes.LocalizedMethodFault{
			Fault: &vimtypes.GenericDrsFault{VimFault: vimtypes.VimFault{MethodFault: vimtypes.MethodFault{
				FaultMessage: []vimtypes.LocalizableMessage{{Message: "Cannot use zone A"}}},
			}},
		})
		Expect(result).To(Equal([]string{"Cannot use zone A"}))
	})

	Context("when LocalizedMethodFault has no localized message and fault is nil", func() {
		It("should return empty slice", func() {
			result := fault.LocalizedMessagesFromFault(vimtypes.LocalizedMethodFault{
				LocalizedMessage: "",
				Fault:            nil,
			})
			Expect(result).To(BeEmpty())
		})
	})

	Context("when LocalizedMethodFault has only localized message", func() {
		It("should return the localized message", func() {
			result := fault.LocalizedMessagesFromFault(vimtypes.LocalizedMethodFault{
				LocalizedMessage: "Operation failed",
				Fault:            nil,
			})
			Expect(result).To(Equal([]string{"Operation failed"}))
		})
	})

	Context("when LocalizedMessage has trailing whitespaces and colons", func() {
		It("should trim them from the extracted message", func() {
			result := fault.LocalizedMessagesFromFault(vimtypes.LocalizedMethodFault{
				LocalizedMessage: "Operation failed due to: \n\t",
				Fault:            nil,
			})
			Expect(result).To(Equal([]string{"Operation failed due to"}))
		})
	})

	Describe("when LocalizedMethodFault is NoCompatibleHost", func() {
		var (
			baseFault *vimtypes.NoCompatibleHost
			lmf       vimtypes.LocalizedMethodFault
		)

		BeforeEach(func() {
			baseFault = &vimtypes.NoCompatibleHost{
				Error: []vimtypes.LocalizedMethodFault{
					{
						LocalizedMessage: "First error",
						Fault:            nil,
					},
					{
						LocalizedMessage: "Second error",
						Fault:            nil,
					},
				},
			}
			lmf = vimtypes.LocalizedMethodFault{
				LocalizedMessage: "Top level",
				Fault:            baseFault,
			}
		})

		Context("when error slice is empty", func() {
			It("should only return top level message", func() {
				baseFault.Error = []vimtypes.LocalizedMethodFault{}
				result := fault.LocalizedMessagesFromFault(lmf)
				Expect(result).To(Equal([]string{"Top level"}))
			})
		})

		Context("when fault has NoCompatibleHost with nested errors", func() {
			It("should recursively collect all localized messages", func() {
				lmf.LocalizedMessage = "No compatible host"
				result := fault.LocalizedMessagesFromFault(lmf)
				Expect(result).To(Equal([]string{
					"No compatible host",
					"First error",
					"Second error",
				}))
			})
		})

		Context("when nested fault has empty localized message", func() {
			It("should skip the empty message", func() {
				baseFault.Error[0].LocalizedMessage = ""
				baseFault.Error[1].LocalizedMessage = "Valid message"
				result := fault.LocalizedMessagesFromFault(lmf)
				Expect(result).To(Equal([]string{
					"Top level",
					"Valid message",
				}))
			})
		})

		Context("when deeply nested with mixed nil and non-nil faults", func() {
			It("should handle gracefully", func() {
				lmf.LocalizedMessage = "Level 0"
				baseFault.Error = []vimtypes.LocalizedMethodFault{
					{
						LocalizedMessage: "Level 1a",
						Fault:            nil,
					},
					{
						LocalizedMessage: "Level 1b",
						Fault: &vimtypes.NoCompatibleHost{
							Error: []vimtypes.LocalizedMethodFault{
								{
									LocalizedMessage: "Level 2a",
									Fault:            nil,
								},
								{
									LocalizedMessage: "",
									Fault:            nil,
								},
								{
									LocalizedMessage: "Level 2b",
									Fault:            nil,
								},
							},
						},
					},
				}
				result := fault.LocalizedMessagesFromFault(lmf)
				Expect(result).To(Equal([]string{
					"Level 0",
					"Level 1a",
					"Level 1b",
					"Level 2a",
					"Level 2b",
				}))
			})
		})
	})
})

var _ = Describe("LocalizedMessagesFromFaults", func() {

	It("deduplicates messages across separate faults while preserving distinct details", func() {
		result := fault.LocalizedMessagesFromFaults([]vimtypes.LocalizedMethodFault{
			{LocalizedMessage: "Repeated detail: "},
			{LocalizedMessage: "Second detail"},
			{Fault: &vimtypes.GenericDrsFault{VimFault: vimtypes.VimFault{MethodFault: vimtypes.MethodFault{
				FaultMessage: []vimtypes.LocalizableMessage{
					{Message: "Repeated detail"},
					{Message: "Third detail"},
				}},
			}}},
		})
		Expect(result).To(Equal([]string{"Repeated detail", "Second detail", "Third detail"}))
	})

	It("returns nil when all messages are empty after trimming", func() {
		result := fault.LocalizedMessagesFromFaults([]vimtypes.LocalizedMethodFault{{
			LocalizedMessage: ": \n",
			Fault: &vimtypes.GenericDrsFault{VimFault: vimtypes.VimFault{MethodFault: vimtypes.MethodFault{
				FaultMessage: []vimtypes.LocalizableMessage{{Message: "\t: "}}},
			}},
		}})
		Expect(result).To(BeNil())
	})
	Describe("Basic batch processing", func() {
		Context("when faults is empty or nil", func() {
			It("should return empty slice for empty slice", func() {
				result := fault.LocalizedMessagesFromFaults([]vimtypes.LocalizedMethodFault{})
				Expect(result).To(BeEmpty())
			})

			It("should return empty slice for nil slice", func() {
				var faults []vimtypes.LocalizedMethodFault
				result := fault.LocalizedMessagesFromFaults(faults)
				Expect(result).To(BeEmpty())
			})
		})

		Context("when faults contains multiple entries", func() {
			It("should collect messages from all faults", func() {
				result := fault.LocalizedMessagesFromFaults([]vimtypes.LocalizedMethodFault{
					{
						LocalizedMessage: "Fault 1 message",
						Fault:            nil,
					},
					{
						LocalizedMessage: "Fault 2 message",
						Fault:            nil,
					},
				})
				Expect(result).To(Equal([]string{
					"Fault 1 message",
					"Fault 2 message",
				}))
			})
		})

		Context("when some faults have nil messages", func() {
			It("should skip empty messages", func() {
				result := fault.LocalizedMessagesFromFaults([]vimtypes.LocalizedMethodFault{
					{
						LocalizedMessage: "First",
						Fault:            nil,
					},
					{
						LocalizedMessage: "",
						Fault:            nil,
					},
					{
						LocalizedMessage: "Third",
						Fault:            nil,
					},
				})
				Expect(result).To(Equal([]string{
					"First",
					"Third",
				}))
			})
		})
	})
})

var _ = Describe("IsFileNotFound", func() {

	const (
		enoent    = "No such file or directory"
		enoentMsg = "A general system error occurred: " + enoent
		ebusy     = "Device or resource busy"
		ebusyMsg  = "A general system error occurred: " + ebusy
	)

	// taskErr returns the error from waiting on a task that failed with the
	// given fault and localized message.
	taskErr := func(f vimtypes.BaseMethodFault, msg string) error {
		return task.Error{
			LocalizedMethodFault: &vimtypes.LocalizedMethodFault{
				Fault:            f,
				LocalizedMessage: msg,
			},
		}
	}

	DescribeTable("should return whether the error is a missing path",
		func(err error, expected bool) {
			Expect(fault.IsFileNotFound(err)).To(Equal(expected))
		},
		Entry("nil error", nil, false),
		Entry("non-fault error", errors.New("failed"), false),
		Entry("FileNotFound",
			taskErr(&vimtypes.FileNotFound{}, "File was not found"),
			true),
		Entry("ENOENT SystemError",
			taskErr(&vimtypes.SystemError{Reason: enoent}, enoentMsg),
			true),
		Entry("ENOENT SystemError wrapped after a failed collector destroy",
			fmt.Errorf("destroy property collector failed with x after failing to wait for updates: %w",
				taskErr(&vimtypes.SystemError{Reason: enoent}, enoentMsg)),
			true),
		Entry("ENOENT SystemError with only a reason",
			taskErr(&vimtypes.SystemError{Reason: enoent}, ""),
			true),
		Entry("SystemError with ENOENT in a longer reason",
			taskErr(&vimtypes.SystemError{Reason: "open /vmfs/x: " + enoent}, enoentMsg),
			false),
		Entry("SystemError whose reason starts with ENOENT",
			taskErr(&vimtypes.SystemError{Reason: enoent + ": /vmfs/volumes/x"}, enoentMsg),
			false),
		Entry("SystemError with ENOENT only in its message",
			taskErr(&vimtypes.SystemError{}, enoentMsg),
			false),
		Entry("non-fault error with ENOENT in its message",
			errors.New(enoentMsg),
			false),
		Entry("non-ENOENT SystemError",
			taskErr(&vimtypes.SystemError{Reason: ebusy}, ebusyMsg),
			false),
		Entry("other file fault",
			taskErr(&vimtypes.CannotDeleteFile{}, "Cannot delete file"),
			false),
	)
})
