# Lambda function (Go provided.al2) — build bin/lambda.zip before terraform apply
resource "aws_lambda_function" "order_processor" {
  count         = var.enable_lambda_processor ? 1 : 0
  function_name = "order-processing-lambda"
  role          = data.aws_iam_role.lab_role.arn
  runtime       = "provided.al2"
  handler       = "bootstrap"

  filename         = var.enable_lambda_processor ? "${path.module}/../bin/lambda.zip" : null
  source_code_hash = var.enable_lambda_processor ? filebase64sha256("${path.module}/../bin/lambda.zip") : null

  memory_size = 512
  timeout     = 30
}

# Allow SNS to invoke this Lambda
resource "aws_lambda_permission" "allow_sns" {
  count         = var.enable_lambda_processor ? 1 : 0
  statement_id  = "AllowExecutionFromSNS"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.order_processor[0].function_name
  principal     = "sns.amazonaws.com"
  source_arn    = aws_sns_topic.order_events.arn
}

# Subscribe Lambda to the order-events SNS topic
resource "aws_sns_topic_subscription" "order_events_to_lambda" {
  count     = var.enable_lambda_processor ? 1 : 0
  topic_arn = aws_sns_topic.order_events.arn
  protocol  = "lambda"
  endpoint  = aws_lambda_function.order_processor[0].arn
}
