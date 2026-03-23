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
  description = "Port the app listens on"
}

variable "subnet_ids" {
  type        = list(string)
  description = "Subnets for Fargate tasks"
}

variable "security_group_ids" {
  type        = list(string)
  description = "Security groups for Fargate tasks"
}

variable "execution_role_arn" {
  type        = string
  description = "ECS task execution role ARN"
}

variable "task_role_arn" {
  type        = string
  description = "IAM role ARN for runtime app permissions"
}

variable "log_group_name" {
  type        = string
  description = "CloudWatch log group name"
}

variable "ecs_count" {
  type        = number
  default     = 1
  description = "Desired Fargate task count"
}

variable "target_group_arn" {
  type        = string
  default     = null
  description = "ALB target group ARN"
}

variable "container_name" {
  type        = string
  default     = null
  description = "Container name for ALB target registration"
}

variable "environment" {
  type        = map(string)
  default     = {}
  description = "Environment variables passed to the container"
}

variable "region" {
  type        = string
  description = "AWS region for awslogs"
}

variable "cpu" {
  type        = string
  default     = "256"
  description = "Fargate CPU units"
}

variable "memory" {
  type        = string
  default     = "512"
  description = "Fargate memory in MiB"
}
