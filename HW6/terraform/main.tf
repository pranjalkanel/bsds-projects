# Wire together modules: network, ecr, logging, alb, ecs.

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

# Application Load Balancer (Part 3): distributes traffic across ECS tasks
module "alb" {
  source             = "./modules/alb"
  service_name       = var.service_name
  vpc_id             = module.network.vpc_id
  subnet_ids         = module.network.subnet_ids
  target_port        = var.container_port
  health_check_path  = var.alb_health_check_path
  health_check_interval = var.alb_health_check_interval
  healthy_threshold  = var.alb_healthy_threshold
}

# Allow ECS tasks to receive traffic from the ALB on the container port
resource "aws_security_group_rule" "ecs_from_alb" {
  type                     = "ingress"
  from_port                = var.container_port
  to_port                  = var.container_port
  protocol                 = "tcp"
  source_security_group_id  = module.alb.alb_security_group_id
  security_group_id        = module.network.security_group_id
  description              = "Allow ALB to reach ECS tasks"
}

# Reuse an existing IAM role for ECS tasks
data "aws_iam_role" "lab_role" {
  name = "LabRole"
}

module "ecs" {
  source               = "./modules/ecs"
  service_name         = var.service_name
  image                = "${module.ecr.repository_url}:latest"
  container_port       = var.container_port
  cpu                  = var.ecs_cpu
  memory               = var.ecs_memory
  subnet_ids           = module.network.subnet_ids
  security_group_ids   = [module.network.security_group_id]
  execution_role_arn   = data.aws_iam_role.lab_role.arn
  task_role_arn        = data.aws_iam_role.lab_role.arn
  log_group_name      = module.logging.log_group_name
  region               = var.aws_region
  # Part 3: ALB + Auto Scaling
  ecs_count            = var.ecs_min_instances
  target_group_arn     = module.alb.target_group_arn
  container_name      = "${var.service_name}-container"
  enable_autoscaling   = true
  min_capacity        = var.ecs_min_instances
  max_capacity        = var.ecs_max_instances
  target_cpu_percent   = var.ecs_autoscale_target_cpu
  scale_out_cooldown  = var.ecs_scale_out_cooldown
  scale_in_cooldown   = var.ecs_scale_in_cooldown
}


// Build & push the Go app image into ECR
resource "docker_image" "app" {
  # Use the URL from the ecr module, and tag it "latest"
  name = "${module.ecr.repository_url}:latest"

  build {
    # relative path from terraform/ → src/
    context = "../src"
    # Dockerfile defaults to "Dockerfile" in that context
  }
}

resource "docker_registry_image" "app" {
  # this will push :latest → ECR
  name = docker_image.app.name
}
