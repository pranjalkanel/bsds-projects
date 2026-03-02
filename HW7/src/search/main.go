package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// --- Domain types ---

type Product struct {
	ProductId   int32  `json:"id"`
	ProductName string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Brand       string `json:"brand"`
}

type ProductWithPricing struct {
	Product
	Price         *float64 `json:"price"`
	PricingStatus string   `json:"pricing_status"`
}

type ProductSearchResponse struct {
	Products   []ProductWithPricing `json:"products"`
	TotalFound int                  `json:"total_found"`
	SearchTime float64              `json:"search_time"`
}

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Details string `json:"details"`
}

// --- Pricing client ---

type PricingResult struct {
	Price  *float64
	Status string // "ok", "unavailable", "error"
}

type PricingClient interface {
	GetPrice(ctx context.Context, productID int32) PricingResult
}

// NaivePricingClient always calls pricing service directly.
type NaivePricingClient struct {
	baseURL    string
	httpClient *http.Client
}

// CircuitBreaker tracks state for the circuit breaker pattern.
type CircuitBreaker struct {
	mu            sync.Mutex
	state         string
	failureCount  int
	lastFailure   time.Time
	failureThresh int
	openTimeout   time.Duration
	// Atomic counters for /circuit/status metrics
	successCount  int64
	totalFailures int64
	shortCircuits int64
}

// CircuitBreakerPricingClient wraps NaivePricingClient with a circuit breaker.
type CircuitBreakerPricingClient struct {
	naive   *NaivePricingClient
	breaker *CircuitBreaker
}

const (
	stateClosed   = "closed"
	stateOpen     = "open"
	stateHalfOpen = "half_open"
)

var (
	products   sync.Map
	categories = []string{"Electronics", "Clothing", "Home", "Sports", "Books"}
	brands     = []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon"}

	pricingClient PricingClient
	breaker       *CircuitBreaker // nil when circuit breaker is disabled
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	generateProducts()

	pricingBaseURL := os.Getenv("PRICING_BASE_URL")
	if pricingBaseURL == "" {
		pricingBaseURL = "http://pricing-service:8081"
	}

	httpClient := &http.Client{Timeout: 500 * time.Millisecond}

	naive := &NaivePricingClient{
		baseURL:    strings.TrimRight(pricingBaseURL, "/"),
		httpClient: httpClient,
	}

	useCircuit := strings.ToLower(os.Getenv("USE_CIRCUIT_BREAKER")) == "true"

	if useCircuit {
		log.Println("config pricing_client=circuit_breaker")
		breaker = &CircuitBreaker{
			state:         stateClosed,
			failureThresh: 3,
			openTimeout:   5 * time.Second,
		}
		pricingClient = &CircuitBreakerPricingClient{
			naive:   naive,
			breaker: breaker,
		}
	} else {
		log.Println("config pricing_client=naive")
		pricingClient = naive
	}

	router := gin.Default()

	router.GET("/health", healthCheck)
	router.GET("/products/search", productSearch)
	router.GET("/circuit/status", circuitStatus)

	log.Println("listening addr=:8080")
	if err := router.Run(":8080"); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func generateProducts() {
	log.Println("generating products count=100000")
	start := time.Now()
	catIdx, brandIdx := 0, 0
	for i := 1; i <= 100000; i++ {
		products.Store(i, Product{
			ProductId:   int32(i),
			ProductName: fmt.Sprintf("Product %s %d", brands[brandIdx], i),
			Category:    categories[catIdx],
			Description: fmt.Sprintf("Description %d", i),
			Brand:       brands[brandIdx],
		})
		catIdx = (catIdx + 1) % len(categories)
		brandIdx = (brandIdx + 1) % len(brands)
	}
	log.Printf("products generated count=100000 elapsed_ms=%d", time.Since(start).Milliseconds())
}

func healthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func productSearch(c *gin.Context) {
	q := c.Query("q")
	if q == "" {
		c.JSON(http.StatusBadRequest, ErrorResponse{
			Error:   "INVALID_INPUT",
			Message: "The provided data is invalid",
			Details: "Search query is required",
		})
		return
	}

	// Fail-fast: validate optional limit parameter (1-20)
	const maxLimit = 20
	limit := maxLimit
	if limitStr := c.Query("limit"); limitStr != "" {
		parsed, err := strconv.Atoi(limitStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: "limit must be a positive integer between 1 and 20",
			})
			return
		}
		if parsed <= 0 || parsed > maxLimit {
			c.JSON(http.StatusBadRequest, ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: fmt.Sprintf("limit must be between 1 and 20, got %d", parsed),
			})
			return
		}
		limit = parsed
	}

	var results []ProductWithPricing
	var checked int

	qLower := strings.ToLower(q)
	start := time.Now()

	products.Range(func(key, value any) bool {
		checked++
		if checked > 100 {
			return false
		}
		p := value.(Product)
		if strings.Contains(strings.ToLower(p.ProductName), qLower) ||
			strings.Contains(strings.ToLower(p.Category), qLower) {
			pr := pricingClient.GetPrice(c.Request.Context(), p.ProductId)
			results = append(results, ProductWithPricing{
				Product:       p,
				Price:         pr.Price,
				PricingStatus: pr.Status,
			})
		}
		return len(results) < limit
	})

	searchTime := time.Since(start).Seconds()
	log.Printf("search q=%q checked=%d results=%d limit=%d search_time_sec=%.4f",
		q, checked, len(results), limit, searchTime)

	c.JSON(http.StatusOK, ProductSearchResponse{
		Products:   results,
		TotalFound: len(results),
		SearchTime: searchTime,
	})
}

func circuitStatus(c *gin.Context) {
	if breaker == nil {
		c.JSON(http.StatusOK, gin.H{"circuit_breaker": "disabled"})
		return
	}

	breaker.mu.Lock()
	state := breaker.state
	failures := breaker.failureCount
	breaker.mu.Unlock()

	c.JSON(http.StatusOK, gin.H{
		"state":           state,
		"failure_count":   failures,
		"total_successes": atomic.LoadInt64(&breaker.successCount),
		"total_failures":  atomic.LoadInt64(&breaker.totalFailures),
		"short_circuits":  atomic.LoadInt64(&breaker.shortCircuits),
	})
}

// --- NaivePricingClient ---

func (n *NaivePricingClient) GetPrice(ctx context.Context, productID int32) PricingResult {
	url := fmt.Sprintf("%s/pricing?id=%d", n.baseURL, productID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("pricing error=build_request id=%d err=%v", productID, err)
		return PricingResult{Price: nil, Status: "unavailable"}
	}

	resp, err := n.httpClient.Do(req)
	if err != nil {
		log.Printf("pricing error=request id=%d err=%v", productID, err)
		return PricingResult{Price: nil, Status: "unavailable"}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("pricing error=bad_status id=%d status=%d", productID, resp.StatusCode)
		return PricingResult{Price: nil, Status: "error"}
	}

	var body struct {
		Price float64 `json:"price"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		log.Printf("pricing error=decode id=%d err=%v", productID, err)
		return PricingResult{Price: nil, Status: "error"}
	}

	return PricingResult{Price: &body.Price, Status: "ok"}
}

// --- CircuitBreaker ---

func (cb *CircuitBreaker) allowRequest() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case stateOpen:
		if time.Since(cb.lastFailure) >= cb.openTimeout {
			log.Printf("circuit transition=open->half_open failures=%d", cb.failureCount)
			cb.state = stateHalfOpen
			cb.failureCount = 0
			return true
		}
		return false
	default:
		return true
	}
}

func (cb *CircuitBreaker) recordSuccess() {
	atomic.AddInt64(&cb.successCount, 1)
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state == stateHalfOpen {
		log.Println("circuit transition=half_open->closed")
	}
	cb.state = stateClosed
	cb.failureCount = 0
}

func (cb *CircuitBreaker) recordFailure() {
	atomic.AddInt64(&cb.totalFailures, 1)
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.failureCount++
	cb.lastFailure = time.Now()

	if cb.state == stateHalfOpen {
		log.Printf("circuit transition=half_open->open failures=%d", cb.failureCount)
		cb.state = stateOpen
	} else if cb.failureCount >= cb.failureThresh {
		log.Printf("circuit transition=closed->open failures=%d threshold=%d",
			cb.failureCount, cb.failureThresh)
		cb.state = stateOpen
	}
}

// --- CircuitBreakerPricingClient ---

func (c *CircuitBreakerPricingClient) GetPrice(ctx context.Context, productID int32) PricingResult {
	if !c.breaker.allowRequest() {
		atomic.AddInt64(&c.breaker.shortCircuits, 1)
		log.Printf("pricing short_circuited=true id=%d", productID)
		return PricingResult{Price: nil, Status: "unavailable"}
	}

	result := c.naive.GetPrice(ctx, productID)
	if result.Status == "ok" {
		c.breaker.recordSuccess()
	} else {
		c.breaker.recordFailure()
	}
	return result
}
