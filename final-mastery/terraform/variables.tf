variable "aws_region" {
  type        = string
  default     = "us-west-2"
  description = "AWS region for this assignment."
}

variable "service_name" {
  type        = string
  default     = "final-mastery-album-store"
  description = "Base name for AWS resources."
}

variable "ecr_repository_name" {
  type        = string
  default     = "final-mastery-album-store"
  description = "ECR repository name for the Go service image."
}

variable "container_port" {
  type    = number
  default = 8080
}

variable "ecs_cpu" {
  type        = string
  default     = "1024"
  description = "Fargate CPU units for each ECS task."
}

variable "ecs_memory" {
  type        = string
  default     = "2048"
  description = "Fargate memory in MiB for each ECS task."
}

variable "api_min_tasks" {
  type        = number
  default     = 3
  description = "Minimum and initial API ECS task count."
}

variable "api_max_tasks" {
  type        = number
  default     = 5
  description = "Maximum API ECS task count."
}

variable "api_target_cpu_percent" {
  type        = number
  default     = 50
  description = "Target average CPU utilization for API autoscaling."
}

variable "worker_min_tasks" {
  type        = number
  default     = 0
  description = "Minimum and initial worker ECS task count."
}

variable "scale_out_cooldown" {
  type        = number
  default     = 15
  description = "Scale-out cooldown in seconds."
}

variable "scale_in_cooldown" {
  type        = number
  default     = 60
  description = "Scale-in cooldown in seconds."
}

variable "alb_health_check_path" {
  type    = string
  default = "/health"
}

variable "alb_health_check_interval" {
  type    = number
  default = 15
}

variable "alb_healthy_threshold" {
  type    = number
  default = 2
}

variable "log_retention_days" {
  type    = number
  default = 7
}

variable "lab_role_name" {
  type        = string
  default     = "LabRole"
  description = "Pre-existing Learner Lab IAM role used for ECS execution and task permissions."
}

variable "db_instance_class" {
  type        = string
  default     = "db.t3.micro"
  description = "RDS instance class for PostgreSQL."
}

variable "db_allocated_storage" {
  type        = number
  default     = 20
  description = "Allocated storage in GB for the RDS instance."
}

variable "db_name" {
  type        = string
  default     = "albumstore"
  description = "PostgreSQL database name."
}

variable "db_username" {
  type        = string
  default     = "albumstore"
  description = "Master username for the RDS instance."
}


variable "photo_bucket_name" {
  type        = string
  default     = ""
  description = "Optional globally unique S3 bucket name. Leave empty to derive one from service name, account, and region."
}

variable "photo_queue_name" {
  type        = string
  default     = "final-mastery-photo-processing"
  description = "SQS queue name for async photo processing jobs."
}

variable "presign_ttl_seconds" {
  type        = number
  default     = 86400
  description = "S3 GET presigned URL TTL returned for completed photos."
}

variable "worker_batch_size" {
  type        = number
  default     = 10
  description = "SQS ReceiveMessage max batch size for worker tasks."
}

variable "worker_wait_seconds" {
  type        = number
  default     = 5
  description = "SQS long-poll wait time for worker tasks."
}
