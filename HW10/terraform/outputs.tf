output "alb_dns_name" {
  description = "ALB DNS name for load testing"
  value       = aws_lb.this.dns_name
}

output "peer_nlb_dns_name" {
  description = "Internal NLB DNS used in PEERS for node-to-node replication (not for browser clients)"
  value       = aws_lb.peer.dns_name
}

output "ecs_cluster_name" {
  value = aws_ecs_cluster.this.name
}

output "deployment_mode" {
  value = var.deployment_mode
}

output "w" {
  value = var.w
}

output "r" {
  value = var.r
}

output "cloudwatch_dashboard_url" {
  description = "URL to the CloudWatch dashboard"
  value       = "https://${var.aws_region}.console.aws.amazon.com/cloudwatch/home?region=${var.aws_region}#dashboards:name=${var.service_name}-dashboard"
}
