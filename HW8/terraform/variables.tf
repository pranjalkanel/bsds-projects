variable "aws_region" {
  type    = string
  default = "us-east-1"
}

variable "ecr_repository_name" {
  type    = string
  default = "hw8-shopping-cart-service"
}

variable "service_name" {
  type    = string
  default = "CS6650L2-hw8-cart-service"
}

variable "container_port" {
  type    = number
  default = 8080
}

variable "ecs_count" {
  type        = number
  default     = 1
  description = "Desired ECS task count"
}

variable "ecs_cpu" {
  type        = string
  default     = "256"
  description = "Fargate CPU units (256 = 0.25 vCPU)"
}

variable "ecs_memory" {
  type        = string
  default     = "512"
  description = "Fargate memory in MiB"
}

variable "create_least_privilege_task_role" {
  type        = bool
  default     = false
  description = "Set true only in accounts that allow IAM role creation for ECS task least-privilege access"
}

variable "existing_task_role_name" {
  type        = string
  default     = "LabRole"
  description = "Existing ECS task role name used when create_least_privilege_task_role is false"
}

variable "dynamodb_table_name" {
  type        = string
  default     = "hw8-shopping-carts"
  description = "DynamoDB table name for shopping carts"
}

variable "alb_health_check_path" {
  type        = string
  default     = "/health"
  description = "ALB target group health check path"
}

variable "alb_health_check_interval" {
  type        = number
  default     = 30
  description = "ALB target group health check interval in seconds"
}

variable "alb_healthy_threshold" {
  type        = number
  default     = 2
  description = "Consecutive successful checks required for healthy target"
}

variable "log_retention_days" {
  type    = number
  default = 7
}
