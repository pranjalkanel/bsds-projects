# ---------------------------------------------------------------------------
# Locals: define node topology based on deployment mode
# ---------------------------------------------------------------------------
locals {
  leader_follower_nodes = {
    "leader"    = { mode = "leader" }
    "follower1" = { mode = "follower" }
    "follower2" = { mode = "follower" }
    "follower3" = { mode = "follower" }
    "follower4" = { mode = "follower" }
  }

  leaderless_nodes = {
    "node1" = { mode = "leaderless" }
    "node2" = { mode = "leaderless" }
    "node3" = { mode = "leaderless" }
    "node4" = { mode = "leaderless" }
    "node5" = { mode = "leaderless" }
  }

  nodes = var.deployment_mode == "leader-follower" ? local.leader_follower_nodes : local.leaderless_nodes

  # Stable port per node on the internal peer NLB (9001, 9002, …).
  sorted_node_names   = sort(keys(local.nodes))
  peer_listener_ports = { for idx, name in local.sorted_node_names : name => 9001 + idx }

  # PEERS = other nodes via internal NLB DNS (Learner Lab blocks Cloud Map private DNS).
  peer_urls = {
    for name, _ in local.nodes : name => join(",", [
      for peer, _ in local.nodes : "http://${aws_lb.peer.dns_name}:${local.peer_listener_ports[peer]}"
      if peer != name
    ])
  }
}

# ---------------------------------------------------------------------------
# Shared modules
# ---------------------------------------------------------------------------
module "network" {
  source         = "./modules/network"
  service_name   = var.service_name
  container_port = var.container_port
}

module "ecr" {
  source          = "./modules/ecr"
  repository_name = var.ecr_repository_name
}

module "logging" {
  source            = "./modules/logging"
  service_name      = var.service_name
  retention_in_days = var.log_retention_days
}

# ---------------------------------------------------------------------------
# IAM – AWS Learner Lab: reuse the pre-existing LabRole for both execution
# and task roles. No IAM resources are created (Learner Lab forbids it).
# ---------------------------------------------------------------------------
data "aws_iam_role" "lab_role" {
  name = var.lab_role_name
}

# ---------------------------------------------------------------------------
# Docker build + push
# ---------------------------------------------------------------------------
resource "docker_image" "app" {
  name = "${module.ecr.repository_url}:latest"
  build { context = "../src" }
}

resource "docker_registry_image" "app" {
  name = docker_image.app.name
}

# ---------------------------------------------------------------------------
# Internal NLB – stable host:port per node for PEERS (replaces Cloud Map)
# ---------------------------------------------------------------------------
resource "aws_lb" "peer" {
  name               = substr(replace("${var.service_name}-peer", "_", "-"), 0, 32)
  internal           = true
  load_balancer_type = "network"
  subnets            = module.network.subnet_ids
}

resource "aws_lb_target_group" "peer" {
  for_each = local.nodes

  name        = substr(replace("${var.service_name}-ptg-${each.key}", "_", "-"), 0, 32)
  port        = var.container_port
  protocol    = "TCP"
  vpc_id      = module.network.vpc_id
  target_type = "ip"

  health_check {
    enabled             = true
    protocol            = "HTTP"
    path                = var.alb_health_check_path
    port                = "traffic-port"
    matcher             = "200"
    interval            = 30
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}

resource "aws_lb_listener" "peer" {
  for_each = local.nodes

  load_balancer_arn = aws_lb.peer.arn
  port              = local.peer_listener_ports[each.key]
  protocol          = "TCP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.peer[each.key].arn
  }
}

# ---------------------------------------------------------------------------
# ALB – external access
# ---------------------------------------------------------------------------
resource "aws_security_group" "alb" {
  name        = "${var.service_name}-alb-sg"
  description = "Allow HTTP to ALB"
  vpc_id      = module.network.vpc_id

  ingress {
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_lb" "this" {
  name               = "${var.service_name}-alb"
  internal           = false
  load_balancer_type = "application"
  security_groups    = [aws_security_group.alb.id]
  subnets            = module.network.subnet_ids
}

# Target group for all nodes (reads, leaderless traffic).
resource "aws_lb_target_group" "all_nodes" {
  name        = "${var.service_name}-all-tg"
  port        = var.container_port
  protocol    = "HTTP"
  vpc_id      = module.network.vpc_id
  target_type = "ip"

  health_check {
    path                = var.alb_health_check_path
    interval            = var.alb_health_check_interval
    healthy_threshold   = var.alb_healthy_threshold
    unhealthy_threshold = 3
    timeout             = 5
    matcher             = "200"
  }
}

# Target group for leader only (writes in leader-follower mode).
resource "aws_lb_target_group" "leader" {
  count       = var.deployment_mode == "leader-follower" ? 1 : 0
  name        = "${var.service_name}-leader-tg"
  port        = var.container_port
  protocol    = "HTTP"
  vpc_id      = module.network.vpc_id
  target_type = "ip"

  health_check {
    path                = var.alb_health_check_path
    interval            = var.alb_health_check_interval
    healthy_threshold   = var.alb_healthy_threshold
    unhealthy_threshold = 3
    timeout             = 5
    matcher             = "200"
  }
}

resource "aws_lb_listener" "http" {
  load_balancer_arn = aws_lb.this.arn
  port              = 80
  protocol          = "HTTP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.all_nodes.arn
  }
}

# In leader-follower mode, route /set to the leader target group.
resource "aws_lb_listener_rule" "writes_to_leader" {
  count        = var.deployment_mode == "leader-follower" ? 1 : 0
  listener_arn = aws_lb_listener.http.arn
  priority     = 10

  condition {
    path_pattern { values = ["/set"] }
  }

  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.leader[0].arn
  }
}

# ---------------------------------------------------------------------------
# ECS cluster + per-node services
# ---------------------------------------------------------------------------
resource "aws_ecs_cluster" "this" {
  name = "${var.service_name}-cluster"
}

resource "aws_ecs_task_definition" "nodes" {
  for_each = local.nodes

  family                   = "${var.service_name}-${each.key}"
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  cpu                      = var.ecs_cpu
  memory                   = var.ecs_memory
  execution_role_arn       = data.aws_iam_role.lab_role.arn
  task_role_arn            = data.aws_iam_role.lab_role.arn

  container_definitions = jsonencode([{
    name      = "${var.service_name}-container"
    image     = "${module.ecr.repository_url}:latest"
    essential = true

    portMappings = [{ containerPort = var.container_port }]

    environment = [
      { name = "MODE", value = each.value.mode },
      { name = "NODE_ID", value = each.key },
      { name = "PEERS", value = local.peer_urls[each.key] },
      { name = "W", value = tostring(var.w) },
      { name = "R", value = tostring(var.r) },
      { name = "PORT", value = tostring(var.container_port) },
    ]

    logConfiguration = {
      logDriver = "awslogs"
      options = {
        "awslogs-group"         = module.logging.log_group_name
        "awslogs-region"        = var.aws_region
        "awslogs-stream-prefix" = each.key
      }
    }
  }])
}

resource "aws_ecs_service" "nodes" {
  for_each = local.nodes

  name            = "${var.service_name}-${each.key}"
  cluster         = aws_ecs_cluster.this.id
  task_definition = aws_ecs_task_definition.nodes[each.key].arn
  desired_count   = 1
  launch_type     = "FARGATE"
  force_delete    = true

  network_configuration {
    subnets          = module.network.subnet_ids
    security_groups  = [module.network.security_group_id]
    assign_public_ip = true
  }

  # Internal NLB: one listener port per node for peer replication HTTP.
  load_balancer {
    target_group_arn = aws_lb_target_group.peer[each.key].arn
    container_name   = "${var.service_name}-container"
    container_port   = var.container_port
  }

  # All nodes register with the all-nodes target group (reads / leaderless).
  load_balancer {
    target_group_arn = aws_lb_target_group.all_nodes.arn
    container_name   = "${var.service_name}-container"
    container_port   = var.container_port
  }

  # In leader-follower mode the leader also registers with the write TG.
  dynamic "load_balancer" {
    for_each = (each.value.mode == "leader" && var.deployment_mode == "leader-follower") ? [1] : []
    content {
      target_group_arn = aws_lb_target_group.leader[0].arn
      container_name   = "${var.service_name}-container"
      container_port   = var.container_port
    }
  }

  depends_on = [
    docker_registry_image.app,
    aws_lb_listener.peer,
  ]
}
