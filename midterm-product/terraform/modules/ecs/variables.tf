variable "service_name" {
  type        = string
  description = "Base name for ECS resources"
}

variable "image" {
  type        = string
  description = "ECR image URI (with tag)"
}

variable "container_port" {
  type        = number
  description = "Port your app listens on"
}

variable "subnet_ids" {
  type        = list(string)
  description = "Subnets for FARGATE tasks"
}

variable "security_group_ids" {
  type        = list(string)
  description = "SGs for FARGATE tasks"
}

variable "execution_role_arn" {
  type        = string
  description = "ECS Task Execution Role ARN"
}

variable "task_role_arn" {
  type        = string
  description = "IAM Role ARN for app permissions"
}

variable "log_group_name" {
  type        = string
  description = "CloudWatch log group name"
}

variable "ecs_count" {
  type        = number
  default     = 1
  description = "Desired Fargate task count (used as initial/min when autoscaling)"
}

variable "target_group_arn" {
  type        = string
  default     = null
  description = "ALB target group ARN; if set, service is attached to the load balancer"
}

variable "container_name" {
  type        = string
  default     = null
  description = "Container name for load balancer target (required if target_group_arn is set)"
}

# Auto Scaling (Part 3)
variable "enable_autoscaling" {
  type        = bool
  default     = false
  description = "Enable Application Auto Scaling on the ECS service"
}

variable "min_capacity" {
  type        = number
  default     = 2
  description = "Minimum number of tasks"
}

variable "max_capacity" {
  type        = number
  default     = 4
  description = "Maximum number of tasks"
}

variable "target_cpu_percent" {
  type        = number
  default     = 70
  description = "Target average CPU utilization for scaling"
}

variable "scale_out_cooldown" {
  type        = number
  default     = 300
  description = "Scale-out cooldown in seconds"
}

variable "scale_in_cooldown" {
  type        = number
  default     = 300
  description = "Scale-in cooldown in seconds"
}

variable "region" {
  type        = string
  description = "AWS region (for awslogs driver)"
}

variable "cpu" {
  type        = string
  default     = "256"
  description = "vCPU units"
}

variable "memory" {
  type        = string
  default     = "512"
  description = "Memory (MiB)"
}

variable "container_environment" {
  type = list(object({
    name  = string
    value = string
  }))
  default     = []
  description = "Environment variables passed to the container"
}

variable "service_registry_arn" {
  type        = string
  default     = null
  description = "Cloud Map service registry ARN for service discovery"
}
