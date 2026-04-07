locals {
  resource_name  = lower(replace(var.service_name, "_", "-"))
  container_name = "${local.resource_name}-container"
  image          = "${aws_ecr_repository.app.repository_url}:latest"
  photo_bucket   = var.photo_bucket_name != "" ? var.photo_bucket_name : "${local.resource_name}-photos-${data.aws_caller_identity.current.account_id}-${var.aws_region}"
  log_group_name = aws_cloudwatch_log_group.app.name
  awslogs_options = {
    "awslogs-group"         = local.log_group_name
    "awslogs-region"        = var.aws_region
    "awslogs-stream-prefix" = "ecs"
  }
  common_environment = [
    { name = "AWS_REGION", value = var.aws_region },
    { name = "ALBUMS_TABLE", value = aws_dynamodb_table.albums.name },
    { name = "PHOTOS_TABLE", value = aws_dynamodb_table.photos.name },
    { name = "PHOTOS_BUCKET", value = aws_s3_bucket.photos.bucket },
    { name = "PHOTO_QUEUE_URL", value = aws_sqs_queue.photo_processing.url },
    { name = "PRESIGN_TTL_SECONDS", value = tostring(var.presign_ttl_seconds) },
  ]
}

data "aws_caller_identity" "current" {}

data "aws_vpc" "default" {
  default = true
}

data "aws_subnets" "default" {
  filter {
    name   = "vpc-id"
    values = [data.aws_vpc.default.id]
  }
}

data "aws_iam_role" "lab_role" {
  name = var.lab_role_name
}

resource "aws_ecr_repository" "app" {
  name                 = var.ecr_repository_name
  image_tag_mutability = "MUTABLE"
  force_delete         = true
}

resource "docker_image" "app" {
  name = local.image

  build {
    context = "../src"
  }
}

resource "docker_registry_image" "app" {
  name = docker_image.app.name
}

resource "aws_cloudwatch_log_group" "app" {
  name              = "/ecs/${local.resource_name}"
  retention_in_days = var.log_retention_days
}

resource "aws_dynamodb_table" "albums" {
  name         = var.albums_table_name
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "album_id"

  attribute {
    name = "album_id"
    type = "S"
  }
}

resource "aws_dynamodb_table" "photos" {
  name         = var.photos_table_name
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "album_id"
  range_key    = "photo_id"

  attribute {
    name = "album_id"
    type = "S"
  }

  attribute {
    name = "photo_id"
    type = "S"
  }
}

resource "aws_s3_bucket" "photos" {
  bucket        = local.photo_bucket
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "photos" {
  bucket = aws_s3_bucket.photos.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "photos" {
  bucket = aws_s3_bucket.photos.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "photos" {
  bucket = aws_s3_bucket.photos.id

  rule {
    id     = "abort-incomplete-multipart-uploads"
    status = "Enabled"

    filter {
      prefix = ""
    }

    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

resource "aws_sqs_queue" "photo_processing" {
  name                       = var.photo_queue_name
  visibility_timeout_seconds = 60
  message_retention_seconds  = 345600
  receive_wait_time_seconds  = var.worker_wait_seconds
}

resource "aws_security_group" "alb" {
  name        = "${local.resource_name}-alb-sg"
  description = "Allow public HTTP traffic to the album store ALB"
  vpc_id      = data.aws_vpc.default.id

  ingress {
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
    description = "Allow public HTTP"
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
    description = "Allow all outbound"
  }
}

resource "aws_security_group" "ecs" {
  name        = "${local.resource_name}-ecs-sg"
  description = "Allow ALB traffic to ECS API tasks and outbound AWS service calls"
  vpc_id      = data.aws_vpc.default.id

  ingress {
    from_port       = var.container_port
    to_port         = var.container_port
    protocol        = "tcp"
    security_groups = [aws_security_group.alb.id]
    description     = "Allow ALB to reach API tasks"
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
    description = "Allow all outbound"
  }
}

resource "aws_lb" "api" {
  name               = substr("${local.resource_name}-alb", 0, 32)
  internal           = false
  load_balancer_type = "application"
  security_groups    = [aws_security_group.alb.id]
  subnets            = data.aws_subnets.default.ids
}

resource "aws_lb_target_group" "api" {
  name        = substr("${local.resource_name}-tg", 0, 32)
  port        = var.container_port
  protocol    = "HTTP"
  vpc_id      = data.aws_vpc.default.id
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
  load_balancer_arn = aws_lb.api.arn
  port              = 80
  protocol          = "HTTP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.api.arn
  }
}

resource "aws_ecs_cluster" "this" {
  name = "${local.resource_name}-cluster"

  setting {
    name  = "containerInsights"
    value = "enabled"
  }
}

resource "aws_ecs_task_definition" "api" {
  family                   = "${local.resource_name}-api"
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  cpu                      = var.ecs_cpu
  memory                   = var.ecs_memory
  execution_role_arn       = data.aws_iam_role.lab_role.arn
  task_role_arn            = data.aws_iam_role.lab_role.arn

  container_definitions = jsonencode([{
    name      = local.container_name
    image     = local.image
    essential = true

    portMappings = [{
      containerPort = var.container_port
      protocol      = "tcp"
    }]

    environment = concat(local.common_environment, [
      { name = "MODE", value = "api" },
      { name = "PORT", value = tostring(var.container_port) },
    ])

    logConfiguration = {
      logDriver = "awslogs"
      options   = local.awslogs_options
    }
  }])
}

resource "aws_ecs_service" "api" {
  name                              = "${local.resource_name}-api"
  cluster                           = aws_ecs_cluster.this.id
  task_definition                   = aws_ecs_task_definition.api.arn
  desired_count                     = var.api_min_tasks
  launch_type                       = "FARGATE"
  health_check_grace_period_seconds = 30

  load_balancer {
    target_group_arn = aws_lb_target_group.api.arn
    container_name   = local.container_name
    container_port   = var.container_port
  }

  network_configuration {
    subnets          = data.aws_subnets.default.ids
    security_groups  = [aws_security_group.ecs.id]
    assign_public_ip = true
  }

  depends_on = [
    aws_lb_listener.http,
    docker_registry_image.app,
  ]
}

resource "aws_ecs_task_definition" "worker" {
  family                   = "${local.resource_name}-worker"
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  cpu                      = var.ecs_cpu
  memory                   = var.ecs_memory
  execution_role_arn       = data.aws_iam_role.lab_role.arn
  task_role_arn            = data.aws_iam_role.lab_role.arn

  container_definitions = jsonencode([{
    name      = local.container_name
    image     = local.image
    essential = true

    environment = concat(local.common_environment, [
      { name = "MODE", value = "worker" },
      { name = "WORKER_BATCH_SIZE", value = tostring(var.worker_batch_size) },
      { name = "WORKER_WAIT_SECONDS", value = tostring(var.worker_wait_seconds) },
    ])

    logConfiguration = {
      logDriver = "awslogs"
      options   = merge(local.awslogs_options, { "awslogs-stream-prefix" = "ecs-worker" })
    }
  }])
}

resource "aws_ecs_service" "worker" {
  name            = "${local.resource_name}-worker"
  cluster         = aws_ecs_cluster.this.id
  task_definition = aws_ecs_task_definition.worker.arn
  desired_count   = var.worker_min_tasks
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = data.aws_subnets.default.ids
    security_groups  = [aws_security_group.ecs.id]
    assign_public_ip = true
  }

  depends_on = [docker_registry_image.app]
}

resource "aws_appautoscaling_target" "api" {
  max_capacity       = var.api_max_tasks
  min_capacity       = var.api_min_tasks
  resource_id        = "service/${aws_ecs_cluster.this.name}/${aws_ecs_service.api.name}"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"
}

resource "aws_appautoscaling_policy" "api_cpu" {
  name               = "${local.resource_name}-api-cpu"
  policy_type        = "TargetTrackingScaling"
  resource_id        = aws_appautoscaling_target.api.resource_id
  scalable_dimension = aws_appautoscaling_target.api.scalable_dimension
  service_namespace  = aws_appautoscaling_target.api.service_namespace

  target_tracking_scaling_policy_configuration {
    target_value       = var.api_target_cpu_percent
    scale_in_cooldown  = var.scale_in_cooldown
    scale_out_cooldown = var.scale_out_cooldown

    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
  }
}

resource "aws_appautoscaling_target" "worker" {
  max_capacity       = var.worker_max_tasks
  min_capacity       = var.worker_min_tasks
  resource_id        = "service/${aws_ecs_cluster.this.name}/${aws_ecs_service.worker.name}"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"
}

resource "aws_appautoscaling_policy" "worker_sqs_backlog" {
  name               = "${local.resource_name}-worker-sqs-backlog"
  policy_type        = "TargetTrackingScaling"
  resource_id        = aws_appautoscaling_target.worker.resource_id
  scalable_dimension = aws_appautoscaling_target.worker.scalable_dimension
  service_namespace  = aws_appautoscaling_target.worker.service_namespace

  target_tracking_scaling_policy_configuration {
    target_value       = var.worker_sqs_backlog_target
    scale_in_cooldown  = var.scale_in_cooldown
    scale_out_cooldown = var.scale_out_cooldown

    customized_metric_specification {
      metric_name = "ApproximateNumberOfMessagesVisible"
      namespace   = "AWS/SQS"
      statistic   = "Average"

      dimensions {
        name  = "QueueName"
        value = aws_sqs_queue.photo_processing.name
      }
    }
  }
}
