# A Packer template to deploy a VM-Service VM, and optionally publish it, using the vsphere-supervisor builder.
# It uploads a file and runs a shell command to verify the provisioners work in the deployed VM.

# VM-Service source VM configs.
variable "image_name" {
  type = string
}
variable "class_name" {
  type = string
}
variable "storage_class" {
  type = string
}
variable "source_name" {
  type = string
  default = null
}
variable "bootstrap_provider" {
  type = string
  default = "CloudInit"
}
variable "bootstrap_data_file" {
  type = string
  default = null
}

# Supervisor cluster configs.
variable "kubeconfig_path" {
  type = string
  default = null
}
variable "supervisor_namespace" {
  type = string
  default = null
}

# SSH connection configs.
variable "communicator" {
  type = string
  default = "ssh"
}
variable "ssh_username" {
  type = string
  default = "packer"
}
variable "ssh_password" {
  type = string
  default = "packer"
  sensitive = true
}
variable "ssh_bastion_host" {
  type = string
  default = null
}
variable "ssh_bastion_port" {
  type = number
  default = 22
}
variable "ssh_bastion_username" {
  type = string
  default = null
}
variable "ssh_bastion_password" {
  type = string
  default = null
  sensitive = true
}

# How long Packer waits for SSH to become available on the source VM.
# Packer's default is 5m, which is too short on slower testbeds.
variable "ssh_timeout" {
  type = string
  default = "10m"
}

# Whether to keep the created source VM after the build.
variable "keep_input_artifact" {
  type = bool
  default = false
}

# VM publishing configs.
variable "publish_location_name" {
  type = string
  default = null
}
variable "publish_image_name" {
  type = string
  default = null
}

# Watch timeout related configs.
variable "watch_source_timeout_sec" {
  type = number
  default = 600
}
variable "watch_publish_timeout_sec" {
  type = number
  default = 600
}

source "vsphere-supervisor" "vm" {
  kubeconfig_path = "${var.kubeconfig_path}"
  supervisor_namespace = "${var.supervisor_namespace}"
  class_name = "${var.class_name}"
  image_name = "${var.image_name}"
  source_name = "${var.source_name}"
  storage_class = "${var.storage_class}"
  bootstrap_provider = "${var.bootstrap_provider}"
  bootstrap_data_file = "${var.bootstrap_data_file}"
  communicator = "${var.communicator}"
  ssh_username = "${var.ssh_username}"
  ssh_password = "${var.ssh_password}"
  ssh_bastion_host = "${var.ssh_bastion_host}"
  ssh_bastion_port = "${var.ssh_bastion_port}"
  ssh_bastion_username = "${var.ssh_bastion_username}"
  ssh_bastion_password = "${var.ssh_bastion_password}"
  ssh_timeout = "${var.ssh_timeout}"
  keep_input_artifact = "${var.keep_input_artifact}"
  publish_location_name = "${var.publish_location_name}"
  publish_image_name = "${var.publish_image_name}"
  watch_source_timeout_sec = "${var.watch_source_timeout_sec}"
  watch_publish_timeout_sec = "${var.watch_publish_timeout_sec}"
}

build {
  sources = ["source.vsphere-supervisor.vm"]

  # Upload a file to verify the file provisioner works.
  provisioner "file" {
    destination = "/tmp/e2e-upload.txt"
    content     = "Hello from the Packer file provisioner!"
  }

  provisioner "shell" {
    inline = [
      "echo 'Hello from Packer!' > ./hello-packer.txt",
      # Fail the build unless the uploaded file arrived intact.
      "[ \"$(cat /tmp/e2e-upload.txt)\" = 'Hello from the Packer file provisioner!' ]",
      "echo 'e2e-provisioners-ok'",
    ]
  }
}
