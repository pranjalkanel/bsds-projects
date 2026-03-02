output "search_cluster_name" {
  description = "Name of the search ECS cluster"
  value       = module.search_ecs.cluster_name
}

output "search_service_name" {
  description = "Name of the search ECS service"
  value       = module.search_ecs.service_name
}

output "pricing_cluster_name" {
  description = "Name of the pricing ECS cluster"
  value       = module.pricing_ecs.cluster_name
}

output "pricing_service_name" {
  description = "Name of the pricing ECS service"
  value       = module.pricing_ecs.service_name
}

output "alb_dns_name" {
  description = "ALB DNS name — use as host for load testing (e.g. http://<this>:80)"
  value       = module.alb.alb_dns_name
}

output "pricing_alb_dns_name" {
  description = "Internal ALB DNS name for pricing service"
  value       = module.pricing_alb.alb_dns_name
}
