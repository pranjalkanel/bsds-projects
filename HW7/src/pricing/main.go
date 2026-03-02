package main

import (
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var pricingMode string

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	pricingMode = strings.ToLower(os.Getenv("PRICING_MODE"))
	if pricingMode == "" {
		pricingMode = "normal"
	}
	log.Printf("config pricing_mode=%s", pricingMode)

	router := gin.Default()

	router.GET("/health", healthCheck)
	router.GET("/pricing", getPrice)

	log.Println("listening addr=:8081")
	if err := router.Run(":8081"); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func healthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func getPrice(c *gin.Context) {
	idStr := c.Query("id")
	if idStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id query parameter is required"})
		return
	}

	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return
	}

	switch pricingMode {
	case "slow":
		log.Printf("pricing mode=slow id=%d sleeping=3s", id)
		time.Sleep(3 * time.Second)
	case "error":
		log.Printf("pricing mode=error id=%d returning=500", id)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "pricing service unavailable",
			"mode":  "error",
		})
		return
	}

	// Deterministic fake price based on product ID
	price := math.Round((float64(id)*7.99+0.5)*100) / 100
	if price > 999.99 {
		price = math.Mod(price, 1000)
	}

	c.JSON(http.StatusOK, gin.H{
		"product_id": id,
		"price":      price,
		"mode":       pricingMode,
	})
}
