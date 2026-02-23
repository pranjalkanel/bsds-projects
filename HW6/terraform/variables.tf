# Region to deploy into
variable "aws_region" {
  type    = string
  default = "us-east-1"
}

# ECR & ECS settings
variable "ecr_repository_name" {
  type    = string
  default = "products-service"
}

variable "service_name" {
  type    = string
  default = "CS6650L2-products-service"
}

variable "container_port" {
  type    = number
  default = 8080
}

# Part 3: horizontal scaling (ALB + Auto Scaling)
variable "ecs_min_instances" {
  type        = number
  default     = 2
  description = "Minimum ECS tasks (Part 3: start with capacity for baseline test)"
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
  type    = string
  default = "256"
  description = "Fargate CPU units (256 = 0.25 vCPU)"
}

variable "ecs_memory" {
  type    = string
  default = "512"
  description = "Fargate memory (MiB)"
}

# How long to keep logs
variable "log_retention_days" {
  type    = number
  default = 7
}
