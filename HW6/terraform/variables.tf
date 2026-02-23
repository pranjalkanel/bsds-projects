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

variable "ecs_count" {
  type    = number
  default = 1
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
