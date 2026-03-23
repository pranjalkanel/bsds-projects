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

# Reuse an existing IAM role for ECS task execution.
data "aws_iam_role" "lab_role" {
  name = "LabRole"
}

data "aws_iam_role" "existing_task_role" {
  name = var.existing_task_role_name
}

data "aws_iam_policy_document" "ecs_task_assume_role" {
  count = var.create_least_privilege_task_role ? 1 : 0

  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "ecs_task_role" {
  count = var.create_least_privilege_task_role ? 1 : 0

  name               = "${var.service_name}-task-role"
  assume_role_policy = data.aws_iam_policy_document.ecs_task_assume_role[0].json
}

data "aws_iam_policy_document" "ecs_task_dynamodb_access" {
  count = var.create_least_privilege_task_role ? 1 : 0

  statement {
    effect = "Allow"
    actions = [
      "dynamodb:DescribeTable",
      "dynamodb:GetItem",
      "dynamodb:PutItem",
      "dynamodb:UpdateItem"
    ]
    resources = [aws_dynamodb_table.shopping_carts.arn]
  }
}

resource "aws_iam_role_policy" "ecs_task_dynamodb_access" {
  count = var.create_least_privilege_task_role ? 1 : 0

  name   = "${var.service_name}-dynamodb-access"
  role   = aws_iam_role.ecs_task_role[0].id
  policy = data.aws_iam_policy_document.ecs_task_dynamodb_access[0].json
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
  task_role_arn      = var.create_least_privilege_task_role ? aws_iam_role.ecs_task_role[0].arn : data.aws_iam_role.existing_task_role.arn
  log_group_name     = module.logging.log_group_name
  ecs_count          = var.ecs_count
  region             = var.aws_region
  target_group_arn   = module.alb.target_group_arn
  container_name     = "${var.service_name}-container"
  environment = {
    AWS_REGION      = var.aws_region
    DDB_CARTS_TABLE = aws_dynamodb_table.shopping_carts.name
    PORT            = tostring(var.container_port)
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
