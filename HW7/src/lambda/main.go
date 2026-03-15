package main

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
)

type Item struct {
	SKU      string  `json:"sku"`
	Quantity int     `json:"quantity"`
	Price    float64 `json:"price"`
}

// LambdaOrder mirrors the Order struct to keep Lambda self-contained if needed.
type LambdaOrder struct {
	OrderID    string    `json:"order_id"`
	CustomerID int       `json:"customer_id"`
	Status     string    `json:"status"`
	Items      []Item    `json:"items"`
	CreatedAt  time.Time `json:"created_at"`
}

// HandleSNSEvent processes orders pushed via SNS directly to Lambda.
func HandleSNSEvent(ctx context.Context, event events.SNSEvent) error {
	for _, record := range event.Records {
		var order LambdaOrder
		if err := json.Unmarshal([]byte(record.SNS.Message), &order); err != nil {
			log.Printf("lambda: failed to unmarshal order: %v", err)
			continue
		}

		// Simulate the same 3-second payment processing delay.
		time.Sleep(3 * time.Second)

		log.Printf("lambda: processed order order_id=%s customer_id=%d", order.OrderID, order.CustomerID)
	}
	return nil
}

// main entrypoint for Lambda runtime.
func main() {
	lambda.Start(HandleSNSEvent)
}

