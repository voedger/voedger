variable "ssh_private_key" {
  sensitive = true
}
variable "ssh_public_key" {}
variable "ssh_host_private_key" {
  sensitive = true
}
variable "ssh_host_public_key" {}
variable "git_commit_id" {}
variable "git_repo_url" {}
variable "ssh_port" {}
variable "run_id" {}
variable "included_nodes" {
  type = list(string)
}
