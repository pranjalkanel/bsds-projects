package main

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

/*
Product is searchable by name.
Product is searchable by category.
*/
type Product struct {
	ProductId   int32  `json:"id"`
	ProductName string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Brand       string `json:"brand"`
}

type ProductSearchResponse struct {
	Products   []Product `json:"products"`
	TotalFound int       `json:"total_found"`
	SearchTime float64   `json:"search_time"`
}

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Details string `json:"details"`
}

var products sync.Map
var categories = []string{"Electronics", "Clothing", "Home", "Sports", "Books"}
var brands = []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon"}

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	generateProducts()
	log.Println("server starting", "addr=:8080")

	router := gin.Default()

	router.GET("/health", healthCheck)
	router.GET("/products/search", productSearch)

	log.Println("listening", "addr=:8080")
	if err := router.Run(":8080"); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func generateProducts() {
	log.Println("generating products", "count=100000")
	start := time.Now()
	category_index := 0
	brand_index := 0
	for i := 1; i <= 100000; i++ {
		var p Product = Product{
			ProductId:   int32(i),
			ProductName: fmt.Sprintf("Product %s %d", brands[brand_index], i),
			Category:    categories[category_index],
			Description: fmt.Sprintf("Description %d", i),
			Brand:       fmt.Sprintf("%s", brands[brand_index]),
		}
		products.Store(i, p)
		category_index = (category_index + 1) % len(categories)
		brand_index = (brand_index + 1) % len(brands)
	}
	log.Printf("products generated count=100000 elapsed_ms=%d", time.Since(start).Milliseconds())
}

func healthCheck(c *gin.Context) {
	log.Println("health", "client="+c.ClientIP(), "status=OK")
	c.IndentedJSON(http.StatusOK, "OK")
}

/*
Each search checks exactly 100 products then stops
Search name and category for case-insensitive matches
Return max 20 results with total count
Increment a counter for EVERY product checked, not just matches
*/
func productSearch(c *gin.Context) {
	searchQuery := c.Query("q")
	if searchQuery == "" {
		log.Println("search", "client="+c.ClientIP(), "error=missing_query", "status=400")
		c.IndentedJSON(http.StatusBadRequest,
			ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: "Search query is required",
			})
		return
	}

	var matches []Product
	var checked int

	start := time.Now()
	products.Range(func(key, value any) bool {
		checked++
		if checked > 100 {
			return false // stop after 100 product searches
		}
		p := value.(Product)
		// e.g. check name/category for search query
		if strings.Contains(strings.ToLower(p.ProductName), strings.ToLower(searchQuery)) || strings.Contains(strings.ToLower(p.Category), strings.ToLower(searchQuery)) {
			matches = append(matches, p)
		}
		if len(matches) >= 20 {
			return false // stop after 20 matches
		}
		return true
	})
	searchTime := time.Since(start).Seconds()

	log.Printf("search q=%q client=%s checked=%d matches=%d total_found=%d search_time_sec=%.4f status=200",
		searchQuery, c.ClientIP(), checked, len(matches), len(matches), searchTime)

	response := ProductSearchResponse{
		Products:   matches,
		TotalFound: len(matches),
		SearchTime: searchTime,
	}

	c.IndentedJSON(http.StatusOK, response)
}
