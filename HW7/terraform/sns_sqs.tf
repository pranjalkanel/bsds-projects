resource "aws_sns_topic" "order_events" {
  name = "order-processing-events"
}

resource "aws_sqs_queue" "order_queue" {
  name                        = "order-processing-queue"
  visibility_timeout_seconds  = 30
  message_retention_seconds   = 345600
  receive_wait_time_seconds   = 20
}

resource "aws_sns_topic_subscription" "order_events_to_queue" {
  topic_arn = aws_sns_topic.order_events.arn
  protocol  = "sqs"
  endpoint  = aws_sqs_queue.order_queue.arn
}

