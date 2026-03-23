output "ecs_cluster_name" {
  description = "Name of the ECS cluster"
  value       = module.ecs.cluster_name
}

output "ecs_service_name" {
  description = "Name of the ECS service"
  value       = module.ecs.service_name
}

output "alb_dns_name" {
  description = "ALB DNS name for API testing"
  value       = module.alb.alb_dns_name
}

output "dynamodb_table_name" {
  description = "DynamoDB shopping carts table name"
  value       = aws_dynamodb_table.shopping_carts.name
}
