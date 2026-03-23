variable "service_name" {
  description = "Base name for security group"
  type        = string
}

variable "container_port" {
  description = "Container port exposed by ECS tasks"
  type        = number
}
