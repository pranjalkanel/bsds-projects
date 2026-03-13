# Region to deploy into
variable "aws_region" {
  type    = string
  default = "us-east-1"
}

# Base service name prefix
variable "service_name" {
  type    = string
  default = "hw7-resilience"
}

# --- ECR repository names ---

variable "search_ecr_repository_name" {
  type    = string
  default = "hw7-search-service"
}

variable "pricing_ecr_repository_name" {
  type    = string
  default = "hw7-pricing-service"
}

# --- Ports ---

variable "search_port" {
  type    = number
  default = 8080
}

variable "pricing_port" {
  type    = number
  default = 8081
}

# --- ECS sizing ---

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

# --- Auto Scaling (search service) ---

variable "ecs_min_instances" {
  type        = number
  default     = 1
  description = "Minimum search ECS tasks"
}

variable "ecs_max_instances" {
  type        = number
  default     = 4
  description = "Maximum search ECS tasks for Auto Scaling"
}

variable "ecs_autoscale_target_cpu" {
  type        = number
  default     = 70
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

# --- ALB health check ---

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

# --- Logging ---

variable "log_retention_days" {
  type    = number
  default = 7
}

# --- A/B toggle env vars (passed to ECS task definitions) ---

variable "use_circuit_breaker" {
  type        = string
  default     = "true"
  description = "Set to 'true' to enable circuit breaker on the search service"
}

variable "pricing_mode" {
  type        = string
  default     = "slow"
  description = "Pricing service simulation mode: normal, slow, or error"
}
