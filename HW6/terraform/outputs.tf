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