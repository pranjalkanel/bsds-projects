output "ecr_repository_url" {
  description = "ECR repository URL for pushing the orders API image"
  value       = module.ecr.repository_url
}

output "ecs_cluster_name" {
  description = "Name of the created ECS cluster"
  value       = module.ecs.cluster_name
}

output "ecs_service_name" {
  description = "Name of the running ECS service"
  value       = module.ecs.service_name
}

# Part 3: use this as Locust host (e.g. http://<dns_name>)
output "alb_dns_name" {
  description = "ALB DNS name — use as host for load testing (e.g. http://<this>:80)"
  value       = module.alb.alb_dns_name
}

output "sns_topic_arn" {
  description = "SNS topic ARN for order-processing-events (e.g. for SNS_TOPIC_ARN env)"
  value       = aws_sns_topic.order_events.arn
}

output "sqs_queue_url" {
  description = "SQS queue URL for order-processing-queue (used by the ECS polling worker)"
  value       = aws_sqs_queue.order_queue.url
}

output "ecs_processor_service_name" {
  description = "Name of the ECS service running the SQS polling order processor"
  value       = aws_ecs_service.order_processor.name
}
