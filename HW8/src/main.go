package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/gin-gonic/gin"
)

const (
	defaultPort         = "8080"
	maxCreateIDAttempts = 8
)

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Details string `json:"details"`
}

type CreateCartRequest struct {
	CustomerID int64 `json:"customer_id"`
}

type CreateCartResponse struct {
	ShoppingCartID int64 `json:"shopping_cart_id"`
}

type AddItemRequest struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

type CartItem struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

type ShoppingCartResponse struct {
	ShoppingCartID int64      `json:"shopping_cart_id"`
	CustomerID     int64      `json:"customer_id"`
	Items          []CartItem `json:"items"`
	CreatedAt      string     `json:"created_at"`
	UpdatedAt      string     `json:"updated_at"`
}

var (
	ddbClient *dynamodb.Client
	tableName string
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	tableName = os.Getenv("DDB_CARTS_TABLE")
	if tableName == "" {
		log.Fatal("DDB_CARTS_TABLE must be set")
	}

	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("failed to load AWS config: %v", err)
	}
	ddbClient = dynamodb.NewFromConfig(cfg)

	router := gin.Default()
	router.GET("/health", healthHandler)
	router.POST("/shopping-carts", createShoppingCart)
	router.GET("/shopping-carts/:id", getShoppingCart)
	router.POST("/shopping-carts/:id/items", addShoppingCartItem)

	port := getenv("PORT", defaultPort)
	addr := ":" + port
	if strings.HasPrefix(port, ":") {
		addr = port
	}

	log.Printf("shopping cart service starting addr=%s table=%s", addr, tableName)
	if err := router.Run(addr); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func healthHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func createShoppingCart(c *gin.Context) {
	var req CreateCartRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.CustomerID <= 0 {
		writeInvalidInput(c, http.StatusBadRequest, "customer_id must be a positive integer")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for attempt := 0; attempt < maxCreateIDAttempts; attempt++ {
		cartID, err := generatePositiveCartID()
		if err != nil {
			log.Printf("failed to generate cart id: %v", err)
			writeServerError(c, "Unable to generate shopping cart ID")
			return
		}

		_, err = ddbClient.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"cart_id":     &types.AttributeValueMemberN{Value: strconv.FormatInt(cartID, 10)},
				"customer_id": &types.AttributeValueMemberN{Value: strconv.FormatInt(req.CustomerID, 10)},
				"items":       &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{}},
				"created_at":  &types.AttributeValueMemberS{Value: now},
				"updated_at":  &types.AttributeValueMemberS{Value: now},
			},
			ConditionExpression: aws.String("attribute_not_exists(cart_id)"),
		})
		if err == nil {
			c.JSON(http.StatusCreated, CreateCartResponse{ShoppingCartID: cartID})
			return
		}

		var conditionalErr *types.ConditionalCheckFailedException
		if errors.As(err, &conditionalErr) {
			continue
		}

		log.Printf("create cart put item failed: %v", err)
		writeServerError(c, "Failed to create shopping cart")
		return
	}

	writeServerError(c, "Failed to create shopping cart after ID retries")
}

func getShoppingCart(c *gin.Context) {
	cartID, err := parsePositiveInt(c.Param("id"))
	if err != nil {
		writeInvalidInput(c, http.StatusBadRequest, "Shopping cart ID must be a positive integer")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	out, err := ddbClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(tableName),
		ConsistentRead: aws.Bool(false),
		Key: map[string]types.AttributeValue{
			"cart_id": &types.AttributeValueMemberN{Value: strconv.FormatInt(cartID, 10)},
		},
	})
	if err != nil {
		log.Printf("get cart failed id=%d err=%v", cartID, err)
		writeServerError(c, "Failed to retrieve shopping cart")
		return
	}

	if len(out.Item) == 0 {
		c.JSON(http.StatusNotFound, ErrorResponse{
			Error:   "INVALID_INPUT",
			Message: "The shopping cart with the given ID was not found",
			Details: "Shopping cart ID: " + strconv.FormatInt(cartID, 10),
		})
		return
	}

	resp, err := shoppingCartFromDynamoItem(out.Item)
	if err != nil {
		log.Printf("decode cart failed id=%d err=%v", cartID, err)
		writeServerError(c, "Failed to decode shopping cart")
		return
	}

	c.JSON(http.StatusOK, resp)
}

func addShoppingCartItem(c *gin.Context) {
	cartID, err := parsePositiveInt(c.Param("id"))
	if err != nil {
		writeInvalidInput(c, http.StatusBadRequest, "Shopping cart ID must be a positive integer")
		return
	}

	var req AddItemRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ProductID <= 0 || req.Quantity <= 0 {
		writeInvalidInput(c, http.StatusBadRequest, "product_id and quantity must be positive integers")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = ddbClient.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"cart_id": &types.AttributeValueMemberN{Value: strconv.FormatInt(cartID, 10)},
		},
		UpdateExpression:    aws.String("SET #items.#pid = :quantity, #updated_at = :updated_at"),
		ConditionExpression: aws.String("attribute_exists(cart_id)"),
		ExpressionAttributeNames: map[string]string{
			"#items":      "items",
			"#pid":        strconv.FormatInt(req.ProductID, 10),
			"#updated_at": "updated_at",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":quantity":   &types.AttributeValueMemberN{Value: strconv.FormatInt(req.Quantity, 10)},
			":updated_at": &types.AttributeValueMemberS{Value: now},
		},
	})
	if err != nil {
		var conditionalErr *types.ConditionalCheckFailedException
		if errors.As(err, &conditionalErr) {
			c.JSON(http.StatusNotFound, ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The shopping cart with the given ID was not found",
				Details: "Shopping cart ID: " + strconv.FormatInt(cartID, 10),
			})
			return
		}

		log.Printf("add item failed cart_id=%d product_id=%d err=%v", cartID, req.ProductID, err)
		writeServerError(c, "Failed to update shopping cart item")
		return
	}

	c.Status(http.StatusNoContent)
}

func shoppingCartFromDynamoItem(item map[string]types.AttributeValue) (ShoppingCartResponse, error) {
	cartIDAV, ok := item["cart_id"].(*types.AttributeValueMemberN)
	if !ok {
		return ShoppingCartResponse{}, errors.New("missing cart_id")
	}
	cartID, err := parsePositiveInt(cartIDAV.Value)
	if err != nil {
		return ShoppingCartResponse{}, fmt.Errorf("invalid cart_id: %w", err)
	}

	customerIDAV, ok := item["customer_id"].(*types.AttributeValueMemberN)
	if !ok {
		return ShoppingCartResponse{}, errors.New("missing customer_id")
	}
	customerID, err := parsePositiveInt(customerIDAV.Value)
	if err != nil {
		return ShoppingCartResponse{}, fmt.Errorf("invalid customer_id: %w", err)
	}

	createdAt, _ := item["created_at"].(*types.AttributeValueMemberS)
	updatedAt, _ := item["updated_at"].(*types.AttributeValueMemberS)

	items := make([]CartItem, 0)
	if itemMapAV, ok := item["items"].(*types.AttributeValueMemberM); ok {
		for productIDStr, quantityAV := range itemMapAV.Value {
			quantityN, ok := quantityAV.(*types.AttributeValueMemberN)
			if !ok {
				continue
			}

			productID, err := parsePositiveInt(productIDStr)
			if err != nil {
				continue
			}
			quantity, err := parsePositiveInt(quantityN.Value)
			if err != nil {
				continue
			}

			items = append(items, CartItem{ProductID: productID, Quantity: quantity})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].ProductID < items[j].ProductID
	})

	response := ShoppingCartResponse{
		ShoppingCartID: cartID,
		CustomerID:     customerID,
		Items:          items,
	}
	if createdAt != nil {
		response.CreatedAt = createdAt.Value
	}
	if updatedAt != nil {
		response.UpdatedAt = updatedAt.Value
	}

	return response, nil
}

func writeInvalidInput(c *gin.Context, status int, details string) {
	c.JSON(status, ErrorResponse{
		Error:   "INVALID_INPUT",
		Message: "The provided data is invalid",
		Details: details,
	})
}

func writeServerError(c *gin.Context, details string) {
	c.JSON(http.StatusInternalServerError, ErrorResponse{
		Error:   "INTERNAL_ERROR",
		Message: "Internal server error",
		Details: details,
	})
}

func parsePositiveInt(raw string) (int64, error) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0, errors.New("must be a positive integer")
	}
	return value, nil
}

func generatePositiveCartID() (int64, error) {
	var bytes [8]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return 0, err
	}

	value := int64(binary.BigEndian.Uint64(bytes[:]) & 0x7fffffff)
	if value == 0 {
		value = 1
	}
	return value, nil
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
