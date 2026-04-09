output "base_url" {
  description = "Base URL to submit to ChaosArena after deployment."
  value       = "http://${aws_lb.api.dns_name}"
}

output "alb_dns_name" {
  description = "Public ALB DNS name."
  value       = aws_lb.api.dns_name
}

output "ecr_repository_url" {
  description = "ECR repository URL for the album-store image."
  value       = aws_ecr_repository.app.repository_url
}

output "ecs_cluster_name" {
  value = aws_ecs_cluster.this.name
}

output "api_service_name" {
  value = aws_ecs_service.api.name
}

output "worker_service_name" {
  value = aws_ecs_service.worker.name
}

output "database_endpoint" {
  value = aws_db_instance.postgres.endpoint
}

output "database_name" {
  value = aws_db_instance.postgres.db_name
}

output "photo_bucket_name" {
  value = aws_s3_bucket.photos.bucket
}

output "photo_queue_url" {
  value = aws_sqs_queue.photo_processing.url
}
