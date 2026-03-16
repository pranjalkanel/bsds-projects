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

module "alb" {
  source                = "./modules/alb"
  service_name          = var.service_name
  vpc_id                = module.network.vpc_id
  subnet_ids            = module.network.subnet_ids
  target_port           = var.container_port
  health_check_path     = var.alb_health_check_path
  health_check_interval = var.alb_health_check_interval
  healthy_threshold     = var.alb_healthy_threshold
}

resource "aws_security_group_rule" "ecs_from_alb" {
  type                     = "ingress"
  from_port                = var.container_port
  to_port                  = var.container_port
  protocol                 = "tcp"
  source_security_group_id = module.alb.alb_security_group_id
  security_group_id        = module.network.security_group_id
  description              = "Allow ALB to reach ECS tasks"
}

data "aws_iam_role" "lab_role" {
  name = "LabRole"
}

module "ecs" {
  source             = "./modules/ecs"
  service_name       = var.service_name
  image              = "${module.ecr.repository_url}:latest"
  container_port     = var.container_port
  cpu                = var.ecs_cpu
  memory             = var.ecs_memory
  subnet_ids         = module.network.subnet_ids
  security_group_ids = [module.network.security_group_id]
  execution_role_arn = data.aws_iam_role.lab_role.arn
  task_role_arn      = data.aws_iam_role.lab_role.arn
  log_group_name     = module.logging.log_group_name
  region             = var.aws_region
  ecs_count          = var.ecs_min_instances
  target_group_arn   = module.alb.target_group_arn
  container_name     = "${var.service_name}-container"
  enable_autoscaling = true
  min_capacity       = var.ecs_min_instances
  max_capacity       = var.ecs_max_instances
  target_cpu_percent = var.ecs_autoscale_target_cpu
  scale_out_cooldown = var.ecs_scale_out_cooldown
  scale_in_cooldown  = var.ecs_scale_in_cooldown

  depends_on = [docker_registry_image.app]
}

resource "aws_ecs_task_definition" "order_processor" {
  family                   = "${var.service_name}-processor-task"
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  cpu                      = var.ecs_cpu
  memory                   = var.ecs_memory
  execution_role_arn       = data.aws_iam_role.lab_role.arn
  task_role_arn            = data.aws_iam_role.lab_role.arn

  container_definitions = jsonencode([{
    name      = "${var.service_name}-processor-container"
    image     = "${module.ecr.repository_url}:latest"
    essential = true
    environment = [
      {
        name  = "MODE"
        value = "worker-sqs"
      },
      {
        name  = "SQS_QUEUE_URL"
        value = aws_sqs_queue.order_queue.url
      },
      {
        name  = "PAYMENT_WORKERS"
        value = tostring(var.worker_payment_workers)
      }
    ]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        "awslogs-group"         = module.logging.log_group_name
        "awslogs-region"        = var.aws_region
        "awslogs-stream-prefix" = "ecs-worker"
      }
    }
  }])
}

resource "aws_ecs_service" "order_processor" {
  name            = "${var.service_name}-processor"
  cluster         = module.ecs.cluster_name
  task_definition = aws_ecs_task_definition.order_processor.arn
  desired_count   = var.worker_desired_count
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = module.network.subnet_ids
    security_groups  = [module.network.security_group_id]
    assign_public_ip = true
  }

  depends_on = [docker_registry_image.app]
}

resource "docker_image" "app" {
  name = "${module.ecr.repository_url}:latest"

  build {
    context = "../src"
  }
}

resource "docker_registry_image" "app" {
  name = docker_image.app.name
}
