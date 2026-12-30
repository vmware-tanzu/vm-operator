// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package task_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/task"
)

func TestTask(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Task Util Suite")
}

var _ = Describe("ErrorMessageFromTaskInfo", func() {
	Context("when taskInfo is nil", func() {
		It("should return empty string", func() {
			result := task.ErrorMessageFromTaskInfo(nil)
			Expect(result).To(BeEmpty())
		})
	})

	Context("when taskInfo.Error is nil", func() {
		It("should return empty string", func() {
			taskInfo := &vimtypes.TaskInfo{}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(BeEmpty())
		})
	})

	Context("when taskInfo has no fault messages", func() {
		It("should return the localized message", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					LocalizedMessage: "Operation failed",
					Fault: &vimtypes.CustomizationFault{
						VimFault: vimtypes.VimFault{
							MethodFault: vimtypes.MethodFault{},
						},
					},
				},
			}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(Equal("Operation failed"))
		})
	})

	Context("when taskInfo has fault messages with trailing colon in localized message", func() {
		It("should combine localized message with fault messages and trim trailing colon", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					LocalizedMessage: "Customization of the guest operating system is not supported due to the given reason: ",
					Fault: &vimtypes.CustomizationFault{
						VimFault: vimtypes.VimFault{
							MethodFault: vimtypes.MethodFault{
								FaultMessage: []vimtypes.LocalizableMessage{
									{
										Key:     "com.vmware.vim.vm.error.UnsupportedToolsVersion",
										Message: "Tools version 7.4.3 installed in the GuestOS is not supported for guest customization. Please upgrade to the latest version.",
									},
								},
							},
						},
					},
				},
			}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(Equal("Customization of the guest operating system is not supported due to the given reason: Tools version 7.4.3 installed in the GuestOS is not supported for guest customization. Please upgrade to the latest version."))
		})
	})

	Context("when taskInfo has multiple fault messages", func() {
		It("should join all fault messages with semicolons", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					LocalizedMessage: "Multiple errors occurred:",
					Fault: &vimtypes.CustomizationFault{
						VimFault: vimtypes.VimFault{
							MethodFault: vimtypes.MethodFault{
								FaultMessage: []vimtypes.LocalizableMessage{
									{
										Key:     "error1",
										Message: "First error message",
									},
									{
										Key:     "error2",
										Message: "Second error message",
									},
									{
										Key:     "error3",
										Message: "Third error message",
									},
								},
							},
						},
					},
				},
			}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(Equal("Multiple errors occurred: First error message; Second error message; Third error message"))
		})
	})

	Context("when taskInfo has fault messages with empty messages", func() {
		It("should skip empty messages", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					LocalizedMessage: "Error occurred:",
					Fault: &vimtypes.CustomizationFault{
						VimFault: vimtypes.VimFault{
							MethodFault: vimtypes.MethodFault{
								FaultMessage: []vimtypes.LocalizableMessage{
									{
										Key:     "error1",
										Message: "",
									},
									{
										Key:     "error2",
										Message: "Valid error message",
									},
									{
										Key:     "error3",
										Message: "",
									},
								},
							},
						},
					},
				},
			}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(Equal("Error occurred: Valid error message"))
		})
	})

	Context("when taskInfo has fault messages but no localized message", func() {
		It("should return only the fault messages", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					LocalizedMessage: "",
					Fault: &vimtypes.CustomizationFault{
						VimFault: vimtypes.VimFault{
							MethodFault: vimtypes.MethodFault{
								FaultMessage: []vimtypes.LocalizableMessage{
									{
										Key:     "error1",
										Message: "First error",
									},
									{
										Key:     "error2",
										Message: "Second error",
									},
								},
							},
						},
					},
				},
			}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(Equal("First error; Second error"))
		})
	})

	Context("when taskInfo has localized message with various trailing characters", func() {
		It("should trim colons, spaces, newlines, and tabs", func() {
			testCases := []struct {
				localizedMsg string
				expected     string
			}{
				{
					localizedMsg: "Error: ",
					expected:     "Error: Fault message",
				},
				{
					localizedMsg: "Error:\n",
					expected:     "Error: Fault message",
				},
				{
					localizedMsg: "Error:\t",
					expected:     "Error: Fault message",
				},
				{
					localizedMsg: "Error: \n\r\t",
					expected:     "Error: Fault message",
				},
			}

			for _, tc := range testCases {
				taskInfo := &vimtypes.TaskInfo{
					Error: &vimtypes.LocalizedMethodFault{
						LocalizedMessage: tc.localizedMsg,
						Fault: &vimtypes.CustomizationFault{
							VimFault: vimtypes.VimFault{
								MethodFault: vimtypes.MethodFault{
									FaultMessage: []vimtypes.LocalizableMessage{
										{
											Key:     "error1",
											Message: "Fault message",
										},
									},
								},
							},
						},
					},
				}
				result := task.ErrorMessageFromTaskInfo(taskInfo)
				Expect(result).To(Equal(tc.expected))
			}
		})
	})

	Context("when taskInfo has only empty fault messages", func() {
		It("should return the localized message", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					LocalizedMessage: "Operation failed",
					Fault: &vimtypes.CustomizationFault{
						VimFault: vimtypes.VimFault{
							MethodFault: vimtypes.MethodFault{
								FaultMessage: []vimtypes.LocalizableMessage{
									{
										Key:     "error1",
										Message: "",
									},
									{
										Key:     "error2",
										Message: "",
									},
								},
							},
						},
					},
				},
			}
			result := task.ErrorMessageFromTaskInfo(taskInfo)
			Expect(result).To(Equal("Operation failed"))
		})
	})
})

var _ = Describe("IsInfraMaintenanceFault", func() {

	noCompatibleHostWithKeys := func(keys ...string) *vimtypes.LocalizedMethodFault {
		msgs := make([]vimtypes.LocalizableMessage, 0, len(keys))
		for _, k := range keys {
			msgs = append(msgs, vimtypes.LocalizableMessage{Key: k})
		}
		return &vimtypes.LocalizedMethodFault{
			Fault: &vimtypes.NoCompatibleHost{
				Error: []vimtypes.LocalizedMethodFault{
					{
						Fault: &vimtypes.CustomizationFault{
							VimFault: vimtypes.VimFault{
								MethodFault: vimtypes.MethodFault{
									FaultMessage: msgs,
								},
							},
						},
					},
				},
			},
		}
	}

	When("taskInfo is nil", func() {
		It("returns false", func() {
			Expect(task.IsInfraMaintenanceFault(nil)).To(BeFalse())
		})
	})

	When("taskInfo.Error is nil", func() {
		It("returns false", func() {
			Expect(task.IsInfraMaintenanceFault(&vimtypes.TaskInfo{})).To(BeFalse())
		})
	})

	When("the fault is not a NoCompatibleHost", func() {
		It("returns false", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.CustomizationFault{},
				},
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeFalse())
		})
	})

	When("the NoCompatibleHost fault carries no matching fault-message key", func() {
		It("returns false", func() {
			taskInfo := &vimtypes.TaskInfo{Error: noCompatibleHostWithKeys("some.other.key")}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeFalse())
		})
	})

	When("the NoCompatibleHost fault has an empty nested error list", func() {
		It("returns false", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.NoCompatibleHost{},
				},
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeFalse())
		})
	})

	When("a nested fault is nil", func() {
		It("skips it and returns false", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.NoCompatibleHost{
						Error: []vimtypes.LocalizedMethodFault{{Fault: nil}},
					},
				},
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeFalse())
		})
	})

	When("a nested fault returns a nil MethodFault", func() {
		It("skips it and still finds the key in a later nested fault", func() {
			withKey := noCompatibleHostWithKeys(
				task.FaultMessageKeyAutoevacHostInMaintenanceMode)
			nch := withKey.Fault.(*vimtypes.NoCompatibleHost)
			nch.Error = append(
				[]vimtypes.LocalizedMethodFault{{Fault: nilMethodFault{}}},
				nch.Error...)

			Expect(task.IsInfraMaintenanceFault(
				&vimtypes.TaskInfo{Error: withKey})).To(BeTrue())
		})

		It("returns false when no other nested fault matches", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.NoCompatibleHost{
						Error: []vimtypes.LocalizedMethodFault{
							{Fault: nilMethodFault{}},
						},
					},
				},
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeFalse())
		})
	})

	When("the NoCompatibleHost fault carries the HostInMaintenanceMode key", func() {
		It("returns true", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: noCompatibleHostWithKeys(task.FaultMessageKeyAutoevacHostInMaintenanceMode),
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeTrue())
		})
	})

	When("the NoCompatibleHost fault carries the RestartOnCurrentHostRequired key", func() {
		It("returns true", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: noCompatibleHostWithKeys(task.FaultMessageKeyAutoevacRestartOnCurrentHostRequired),
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeTrue())
		})
	})

	When("the NoCompatibleHost fault carries the key alongside unrelated keys", func() {
		It("returns true", func() {
			taskInfo := &vimtypes.TaskInfo{
				Error: noCompatibleHostWithKeys(
					"some.other.key",
					task.FaultMessageKeyAutoevacHostInMaintenanceMode),
			}
			Expect(task.IsInfraMaintenanceFault(taskInfo)).To(BeTrue())
		})
	})
})

// nilMethodFault is a BaseMethodFault whose GetMethodFault returns nil.
type nilMethodFault struct{}

func (nilMethodFault) GetMethodFault() *vimtypes.MethodFault { return nil }

var _ = Describe("SafeTaskInfoString", func() {
	It("should handle a nil TaskInfo", func() {
		Expect(task.SafeTaskInfoString(nil)).To(Equal("<nil>"))
	})

	It("should include the key, state, and error message", func() {
		taskInfo := &vimtypes.TaskInfo{
			Key:   "task-1",
			State: vimtypes.TaskInfoStateError,
			Error: &vimtypes.LocalizedMethodFault{
				LocalizedMessage: "reconfigure failed",
			},
		}
		Expect(task.SafeTaskInfoString(taskInfo)).To(
			Equal(`key=task-1 state=error error="reconfigure failed"`))
	})

	It("should not include the task arguments or result", func() {
		taskInfo := &vimtypes.TaskInfo{
			Key:    "task-2",
			State:  vimtypes.TaskInfoStateSuccess,
			Result: "s3cr3t-result",
			Reason: &vimtypes.TaskReasonUser{UserName: "s3cr3t-user"},
		}
		out := task.SafeTaskInfoString(taskInfo)
		Expect(out).To(Equal("key=task-2 state=success"))
		Expect(out).ToNot(ContainSubstring("s3cr3t"))
	})
})
