package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/gin-gonic/gin"
)

type Item struct {
	SKU      string  `json:"sku"`
	Quantity int     `json:"quantity"`
	Price    float64 `json:"price"`
}

type Order struct {
	OrderID    string    `json:"order_id"`
	CustomerID int       `json:"customer_id"`
	Status     string    `json:"status"`
	Items      []Item    `json:"items"`
	CreatedAt  time.Time `json:"created_at"`
}

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Details string `json:"details"`
}

const (
	defaultListenAddr     = ":8080"
	defaultPaymentWorkers = 1
	defaultSNSTopicName   = "order-processing-events"
	modeAPI               = "api"
	modeWorkerSQS         = "worker-sqs"
)

// paymentSemaphore is a buffered channel that simulates a slow payment processor.
// Only N concurrent payments can be processed at the same time.
var paymentSemaphore chan struct{}

var snsClient *sns.Client
var snsTopicArn string

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	setupPaymentLimiter()
	mode := getenv("MODE", modeAPI)

	switch mode {
	case modeWorkerSQS:
		startWorkerMode()
	default:
		startAPIMode()
	}
}

func startWorkerMode() {
	queueURL := os.Getenv("SQS_QUEUE_URL")
	if queueURL == "" {
		log.Fatal("MODE=worker-sqs requires SQS_QUEUE_URL")
	}

	log.Printf("starting sqs worker mode queue_url=%s", queueURL)
	if err := startSQSProcessor(context.Background(), queueURL); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("sqs worker failed: %v", err)
	}
}

func startAPIMode() {
	setupAWS()

	router := gin.Default()

	router.GET("/health", healthHandler)
	router.POST("/orders/sync", syncOrderHandler)
	router.POST("/orders/async", asyncOrderHandler)

	addr := getenv("LISTEN_ADDR", defaultListenAddr)
	log.Println("server starting", "addr", addr)
	if err := router.Run(addr); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func setupPaymentLimiter() {
	workersStr := getenv("PAYMENT_WORKERS", strconv.Itoa(defaultPaymentWorkers))
	workers, err := strconv.Atoi(workersStr)
	if err != nil || workers <= 0 {
		workers = defaultPaymentWorkers
	}
	paymentSemaphore = make(chan struct{}, workers)
	log.Printf("payment limiter initialized workers=%d", workers)
}

func setupAWS() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Printf("warning: failed to load AWS config: %v", err)
		return
	}

	snsClient = sns.NewFromConfig(cfg)

	topicArn := os.Getenv("SNS_TOPIC_ARN")
	if topicArn == "" {
		topicName := getenv("SNS_TOPIC_NAME", defaultSNSTopicName)
		resolvedArn, resolveErr := resolveTopicARN(context.Background(), cfg, topicName)
		if resolveErr != nil {
			log.Printf("warning: failed to resolve topic arn for %q: %v", topicName, resolveErr)
			log.Println("warning: async orders will be accepted but not published")
			return
		}
		topicArn = resolvedArn
	}

	snsTopicArn = topicArn
	log.Printf("sns client initialized topic_arn=%s", snsTopicArn)
}

func resolveTopicARN(ctx context.Context, cfg aws.Config, topicName string) (string, error) {
	client := sts.NewFromConfig(cfg)
	out, err := client.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", err
	}
	if out.Account == nil || *out.Account == "" {
		return "", errors.New("missing account id from sts get-caller-identity")
	}

	region := cfg.Region
	if region == "" {
		region = getenv("AWS_REGION", getenv("AWS_DEFAULT_REGION", "us-east-1"))
	}

	return fmt.Sprintf("arn:aws:sns:%s:%s:%s", region, *out.Account, topicName), nil
}

func healthHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func syncOrderHandler(c *gin.Context) {
	var order Order
	if err := c.BindJSON(&order); err != nil {
		log.Printf("sync order invalid json: %v", err)
		c.JSON(http.StatusBadRequest, ErrorResponse{
			Error:   "INVALID_INPUT",
			Message: "The provided data is invalid",
			Details: "Order must be a valid JSON object",
		})
		return
	}

	if order.CustomerID <= 0 || len(order.Items) == 0 {
		c.JSON(http.StatusBadRequest, ErrorResponse{
			Error:   "INVALID_INPUT",
			Message: "The provided data is invalid",
			Details: "Customer ID and at least one item are required",
		})
		return
	}

	order.Status = "processing"
	order.CreatedAt = time.Now().UTC()

	start := time.Now()
	if err := processPayment(c.Request.Context(), &order); err != nil {
		log.Printf("sync order payment failed: %v", err)
		c.JSON(http.StatusInternalServerError, ErrorResponse{
			Error:   "PAYMENT_FAILED",
			Message: "Payment processing failed",
			Details: err.Error(),
		})
		return
	}
	latency := time.Since(start)

	order.Status = "completed"

	log.Printf("sync order completed customer_id=%d latency_ms=%d", order.CustomerID, latency.Milliseconds())

	c.JSON(http.StatusOK, order)
}

func asyncOrderHandler(c *gin.Context) {
	var order Order
	if err := c.BindJSON(&order); err != nil {
		log.Printf("async order invalid json: %v", err)
		c.JSON(http.StatusBadRequest, ErrorResponse{
			Error:   "INVALID_INPUT",
			Message: "The provided data is invalid",
			Details: "Order must be a valid JSON object",
		})
		return
	}

	if order.CustomerID <= 0 || len(order.Items) == 0 {
		c.JSON(http.StatusBadRequest, ErrorResponse{
			Error:   "INVALID_INPUT",
			Message: "The provided data is invalid",
			Details: "Customer ID and at least one item are required",
		})
		return
	}

	order.Status = "pending"
	order.CreatedAt = time.Now().UTC()

	if snsClient != nil && snsTopicArn != "" {
		go publishOrderToSNS(context.Background(), order)
	} else {
		log.Println("sns not configured; skipping publish")
	}

	c.JSON(http.StatusAccepted, gin.H{
		"status":     "accepted",
		"order_id":   order.OrderID,
		"timestamp":  time.Now().UTC(),
		"customerId": order.CustomerID,
	})
}

func processPayment(ctx context.Context, order *Order) error {
	select {
	case paymentSemaphore <- struct{}{}:
		defer func() { <-paymentSemaphore }()
	case <-ctx.Done():
		return ctx.Err()
	}

	// Simulate slow payment processor (3 seconds)
	time.Sleep(3 * time.Second)
	return nil
}

func publishOrderToSNS(ctx context.Context, order Order) {
	if snsClient == nil || snsTopicArn == "" {
		return
	}

	// For this homework, it's fine to send a simple JSON-encoded body via gin's JSON marshal.
	b, err := jsonMarshal(order)
	if err != nil {
		log.Printf("failed to marshal order for sns: %v", err)
		return
	}

	_, err = snsClient.Publish(ctx, &sns.PublishInput{
		TopicArn: aws.String(snsTopicArn),
		Message:  aws.String(string(b)),
	})
	if err != nil {
		log.Printf("failed to publish to sns: %v", err)
		return
	}
	log.Printf("published order to sns order_id=%s customer_id=%d", order.OrderID, order.CustomerID)
}

// jsonMarshal is a small wrapper to avoid pulling the entire gin stack into this file.
func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
