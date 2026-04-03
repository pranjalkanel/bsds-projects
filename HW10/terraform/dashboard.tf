resource "aws_cloudwatch_dashboard" "main" {
  dashboard_name = "${var.service_name}-dashboard"

  dashboard_body = jsonencode({
    widgets = [
      {
        type   = "text"
        x      = 0
        y      = 0
        width  = 24
        height = 1
        properties = {
          markdown = "# HW9 KV Service – ${var.deployment_mode} (W=${var.w}, R=${var.r})"
        }
      },

      # ALB Request Count
      {
        type   = "metric"
        x      = 0
        y      = 1
        width  = 12
        height = 6
        properties = {
          title  = "ALB Request Count"
          region = var.aws_region
          stat   = "Sum"
          period = 60
          metrics = [
            ["AWS/ApplicationELB", "RequestCount",
              "LoadBalancer", aws_lb.this.arn_suffix],
          ]
        }
      },

      # ALB Target Response Time
      {
        type   = "metric"
        x      = 12
        y      = 1
        width  = 12
        height = 6
        properties = {
          title  = "ALB Target Response Time (seconds)"
          region = var.aws_region
          stat   = "Average"
          period = 60
          metrics = [
            ["AWS/ApplicationELB", "TargetResponseTime",
              "LoadBalancer", aws_lb.this.arn_suffix],
          ]
        }
      },

      # ALB HTTP 2xx / 4xx / 5xx
      {
        type   = "metric"
        x      = 0
        y      = 7
        width  = 12
        height = 6
        properties = {
          title  = "ALB HTTP Status Codes"
          region = var.aws_region
          stat   = "Sum"
          period = 60
          metrics = [
            ["AWS/ApplicationELB", "HTTPCode_Target_2XX_Count",
              "LoadBalancer", aws_lb.this.arn_suffix],
            ["AWS/ApplicationELB", "HTTPCode_Target_4XX_Count",
              "LoadBalancer", aws_lb.this.arn_suffix],
            ["AWS/ApplicationELB", "HTTPCode_Target_5XX_Count",
              "LoadBalancer", aws_lb.this.arn_suffix],
          ]
        }
      },

      # ALB p50 / p95 / p99 Latency
      {
        type   = "metric"
        x      = 12
        y      = 7
        width  = 12
        height = 6
        properties = {
          title  = "ALB Latency Percentiles (seconds)"
          region = var.aws_region
          period = 60
          metrics = [
            [{ expression = "METRICS('m1')", label = "p50", id = "e1", stat = "p50" }],
            [{ expression = "METRICS('m1')", label = "p95", id = "e2", stat = "p95" }],
            [{ expression = "METRICS('m1')", label = "p99", id = "e3", stat = "p99" }],
            ["AWS/ApplicationELB", "TargetResponseTime",
              "LoadBalancer", aws_lb.this.arn_suffix,
              { id = "m1", visible = false }],
          ]
        }
      },

      # ECS CPU Utilization
      {
        type   = "metric"
        x      = 0
        y      = 13
        width  = 12
        height = 6
        properties = {
          title  = "ECS CPU Utilization (%)"
          region = var.aws_region
          stat   = "Average"
          period = 60
          metrics = [
            for name, _ in local.nodes : [
              "AWS/ECS", "CPUUtilization",
              "ClusterName", aws_ecs_cluster.this.name,
              "ServiceName", "${var.service_name}-${name}",
            ]
          ]
        }
      },

      # ECS Memory Utilization
      {
        type   = "metric"
        x      = 12
        y      = 13
        width  = 12
        height = 6
        properties = {
          title  = "ECS Memory Utilization (%)"
          region = var.aws_region
          stat   = "Average"
          period = 60
          metrics = [
            for name, _ in local.nodes : [
              "AWS/ECS", "MemoryUtilization",
              "ClusterName", aws_ecs_cluster.this.name,
              "ServiceName", "${var.service_name}-${name}",
            ]
          ]
        }
      },

      # Read Target Group Response Time
      {
        type   = "metric"
        x      = 0
        y      = 19
        width  = 12
        height = 6
        properties = {
          title  = "Read Endpoint Response Time"
          region = var.aws_region
          stat   = "Average"
          period = 60
          metrics = [
            ["AWS/ApplicationELB", "TargetResponseTime",
              "TargetGroup", aws_lb_target_group.all_nodes.arn_suffix,
              "LoadBalancer", aws_lb.this.arn_suffix],
          ]
        }
      },

      # Read Target Group Request Count
      {
        type   = "metric"
        x      = 12
        y      = 19
        width  = 12
        height = 6
        properties = {
          title  = "Read Endpoint Request Volume"
          region = var.aws_region
          stat   = "Sum"
          period = 60
          metrics = [
            ["AWS/ApplicationELB", "RequestCount",
              "TargetGroup", aws_lb_target_group.all_nodes.arn_suffix,
              "LoadBalancer", aws_lb.this.arn_suffix],
          ]
        }
      },
    ]
  })
}
