# Region to deploy into
variable "aws_region" {
  type    = string
  default = "us-east-1"
}

# ECR & ECS settings
variable "ecr_repository_name" {
  type    = string
  default = "orders-service"
}

variable "service_name" {
  type    = string
  default = "CS6650L2-orders-service"
}

variable "container_port" {
  type    = number
  default = 8080
}

# Part 3: horizontal scaling (ALB + Auto Scaling)
variable "ecs_min_instances" {
  type        = number
  default     = 1
  description = "Minimum ECS tasks for the API service"
}

variable "ecs_max_instances" {
  type        = number
  default     = 4
  description = "Maximum ECS tasks for Auto Scaling"
}

variable "ecs_autoscale_target_cpu" {
  type        = number
  default     = 50
  description = "Target average CPU % for scaling"
}

variable "ecs_scale_out_cooldown" {
  type        = number
  default     = 100
  description = "Scale-out cooldown (seconds)"
}

variable "ecs_scale_in_cooldown" {
  type        = number
  default     = 100
  description = "Scale-in cooldown (seconds)"
}

# ALB target group health check (Part 3 specs)
variable "alb_health_check_path" {
  type        = string
  default     = "/health"
  description = "Health check path for target group"
}

variable "alb_health_check_interval" {
  type        = number
  default     = 30
  description = "Health check interval (seconds)"
}

variable "alb_healthy_threshold" {
  type        = number
  default     = 2
  description = "Consecutive successes to mark healthy"
}

variable "ecs_cpu" {
  type        = string
  default     = "256"
  description = "Fargate CPU units (256 = 0.25 vCPU)"
}

variable "ecs_memory" {
  type        = string
  default     = "512"
  description = "Fargate memory (MiB)"
}

variable "worker_desired_count" {
  type        = number
  default     = 1
  description = "Desired number of ECS tasks for the SQS polling processor"
}

variable "worker_payment_workers" {
  type        = number
  default     = 1
  description = "PAYMENT_WORKERS for the SQS polling processor"
}

variable "enable_lambda_processor" {
  type        = bool
  default     = false
  description = "Enable Part III Lambda processor resources"
}

# How long to keep logs
variable "log_retention_days" {
  type    = number
  default = 7
}
