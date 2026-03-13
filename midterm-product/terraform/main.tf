# Wire together modules: network, ecr (x2), logging, alb, ecs (x2), service discovery.

module "network" {
  source         = "./modules/network"
  service_name   = var.service_name
  container_port = var.search_port
}

# --- ECR: one repo per service ---

module "search_ecr" {
  source          = "./modules/ecr"
  repository_name = var.search_ecr_repository_name
}

module "pricing_ecr" {
  source          = "./modules/ecr"
  repository_name = var.pricing_ecr_repository_name
}

# --- Logging ---

module "logging" {
  source            = "./modules/logging"
  service_name      = var.service_name
  retention_in_days = var.log_retention_days
}

# --- ALB (fronts the search service only) ---

module "alb" {
  source                = "./modules/alb"
  service_name          = var.service_name
  vpc_id                = module.network.vpc_id
  subnet_ids            = module.network.subnet_ids
  target_port           = var.search_port
  health_check_path     = var.alb_health_check_path
  health_check_interval = var.alb_health_check_interval
  healthy_threshold     = var.alb_healthy_threshold
  internal              = false
}

# Allow ECS tasks to receive traffic from the ALB on the search port
resource "aws_security_group_rule" "ecs_from_alb" {
  type                     = "ingress"
  from_port                = var.search_port
  to_port                  = var.search_port
  protocol                 = "tcp"
  source_security_group_id = module.alb.alb_security_group_id
  security_group_id        = module.network.security_group_id
  description              = "Allow ALB to reach search ECS tasks"
}

# Allow search tasks to reach pricing tasks on the pricing port (same SG)
resource "aws_security_group_rule" "search_to_pricing" {
  type                     = "ingress"
  from_port                = var.pricing_port
  to_port                  = var.pricing_port
  protocol                 = "tcp"
  source_security_group_id = module.network.security_group_id
  security_group_id        = module.network.security_group_id
  description              = "Allow search service to reach pricing service"
}

# --- IAM ---

data "aws_iam_role" "lab_role" {
  name = "LabRole"
}

# --- Internal ALB for pricing service (no public access) ---

module "pricing_alb" {
  source                = "./modules/alb"
  service_name          = "${var.service_name}-pricing"
  vpc_id                = module.network.vpc_id
  subnet_ids            = module.network.subnet_ids
  target_port           = var.pricing_port
  health_check_path     = "/health"
  health_check_interval = var.alb_health_check_interval
  healthy_threshold     = var.alb_healthy_threshold
  internal              = true
}

# Allow pricing ALB to reach pricing ECS tasks on pricing port
resource "aws_security_group_rule" "pricing_ecs_from_pricing_alb" {
  type                     = "ingress"
  from_port                = var.pricing_port
  to_port                  = var.pricing_port
  protocol                 = "tcp"
  source_security_group_id = module.pricing_alb.alb_security_group_id
  security_group_id        = module.network.security_group_id
  description              = "Allow internal pricing ALB to reach pricing ECS tasks"
}

# --- Search ECS service (public, behind ALB) ---

module "search_ecs" {
  source             = "./modules/ecs"
  service_name       = "${var.service_name}-search"
  image              = "${module.search_ecr.repository_url}:latest"
  container_port     = var.search_port
  cpu                = var.ecs_cpu
  memory             = var.ecs_memory
  subnet_ids         = module.network.subnet_ids
  security_group_ids = [module.network.security_group_id]
  execution_role_arn = data.aws_iam_role.lab_role.arn
  task_role_arn      = data.aws_iam_role.lab_role.arn
  log_group_name     = module.logging.log_group_name
  region             = var.aws_region

  # ALB + Auto Scaling
  ecs_count          = var.ecs_min_instances
  target_group_arn   = module.alb.target_group_arn
  container_name     = "${var.service_name}-search-container"
  enable_autoscaling = true
  min_capacity       = var.ecs_min_instances
  max_capacity       = var.ecs_max_instances
  target_cpu_percent = var.ecs_autoscale_target_cpu
  scale_out_cooldown = var.ecs_scale_out_cooldown
  scale_in_cooldown  = var.ecs_scale_in_cooldown

  container_environment = [
    { name = "PRICING_BASE_URL", value = "http://${module.pricing_alb.alb_dns_name}" },
    { name = "USE_CIRCUIT_BREAKER", value = var.use_circuit_breaker },
  ]
}

# --- Pricing ECS service (internal, behind internal ALB) ---

module "pricing_ecs" {
  source             = "./modules/ecs"
  service_name       = "${var.service_name}-pricing"
  image              = "${module.pricing_ecr.repository_url}:latest"
  container_port     = var.pricing_port
  cpu                = var.ecs_cpu
  memory             = var.ecs_memory
  subnet_ids         = module.network.subnet_ids
  security_group_ids = [module.network.security_group_id]
  execution_role_arn = data.aws_iam_role.lab_role.arn
  task_role_arn      = data.aws_iam_role.lab_role.arn
  log_group_name     = module.logging.log_group_name
  region             = var.aws_region

  ecs_count          = 1
  enable_autoscaling = false

  target_group_arn = module.pricing_alb.target_group_arn
  container_name   = "${var.service_name}-pricing-container"

  container_environment = [
    { name = "PRICING_MODE", value = var.pricing_mode },
  ]
}

# --- Build & push the search image into ECR ---

resource "docker_image" "search" {
  name = "${module.search_ecr.repository_url}:latest"

  build {
    context = "../src/search"
  }
}

resource "docker_registry_image" "search" {
  name = docker_image.search.name
}

# --- Build & push the pricing image into ECR ---

resource "docker_image" "pricing" {
  name = "${module.pricing_ecr.repository_url}:latest"

  build {
    context = "../src/pricing"
  }
}

resource "docker_registry_image" "pricing" {
  name = docker_image.pricing.name
}
