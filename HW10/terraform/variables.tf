variable "aws_region" {
  type    = string
  default = "us-east-1"
}

variable "service_name" {
  type    = string
  default = "CS6650L2-hw10-kv"
}

variable "ecr_repository_name" {
  type    = string
  default = "hw10-kv-service"
}

variable "container_port" {
  type    = number
  default = 8080
}

variable "ecs_cpu" {
  type    = string
  default = "256"
}

variable "ecs_memory" {
  type    = string
  default = "512"
}

variable "lab_role_name" {
  type        = string
  default     = "LabRole"
  description = "Pre-existing IAM role in AWS Learner Lab used for ECS execution and task roles"
}

variable "log_retention_days" {
  type    = number
  default = 7
}

variable "deployment_mode" {
  type        = string
  default     = "leader-follower"
  description = "leader-follower or leaderless"
}

variable "w" {
  type        = number
  default     = 5
  description = "Write quorum"
}

variable "r" {
  type        = number
  default     = 1
  description = "Read quorum"
}

variable "alb_health_check_path" {
  type    = string
  default = "/health"
}

variable "alb_health_check_interval" {
  type    = number
  default = 30
}

variable "alb_healthy_threshold" {
  type    = number
  default = 2
}
