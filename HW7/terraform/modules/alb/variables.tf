variable "service_name" {
  type        = string
  description = "Base name for ALB resources"
}

variable "vpc_id" {
  type        = string
  description = "VPC ID for ALB and target group"
}

variable "subnet_ids" {
  type        = list(string)
  description = "Subnet IDs for ALB (typically public)"
}

variable "target_port" {
  type        = number
  default     = 8080
  description = "Port on targets (container port)"
}

variable "health_check_path" {
  type        = string
  default     = "/health"
  description = "Health check path"
}

variable "health_check_interval" {
  type        = number
  default     = 30
  description = "Health check interval in seconds"
}

variable "healthy_threshold" {
  type        = number
  default     = 2
  description = "Consecutive successes to mark healthy"
}

variable "internal" {
  type        = bool
  default     = false
  description = "Whether the ALB is internal (true) or internet-facing (false)"
}
