package main

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"
)

type Product struct {
	ProductId    int32  `json:"product_id"`
	Sku          string `json:"sku"`
	Manufacturer string `json:"manufacturer"`
	CategoryId   int32  `json:"category_id"`
	Weight       int32  `json:"weight"`
	SomeOtherId  int32  `json:"some_other_id"`
}

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Details string `json:"details"`
}

var products sync.Map

func main() {
	fmt.Println("Starting server...")
	var router *gin.Engine = gin.Default()

	router.GET("/products/:productId", getProduct)
	router.POST("/products/:productId/details", addProductDetails)

	router.Run(":8080")
}

func getProduct(c *gin.Context) {
	var productIdStr = c.Param("productId")
	productId64, err := strconv.ParseInt(productIdStr, 10, 32)
	if err != nil || productId64 < 0 {
		c.IndentedJSON(http.StatusInternalServerError,
			ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: "Product ID must be a positive integer",
			})
		return
	}

	product, ok := products.Load(int32(productId64))
	if !ok {
		c.IndentedJSON(http.StatusNotFound,
			ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The product with the given ID was not found",
				Details: "Product ID: " + productIdStr,
			})
		return
	}

	c.IndentedJSON(http.StatusOK, product)

}

func addProductDetails(c *gin.Context) {
	var productIdStr = c.Param("productId")
	productId64, err := strconv.ParseInt(productIdStr, 10, 32)
	if err != nil || productId64 < 0 {
		c.IndentedJSON(http.StatusInternalServerError,
			ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: "Product ID must be a positive integer",
			})
		return
	}
	productId := int32(productId64)

	var newProduct Product
	if err := c.BindJSON(&newProduct); err != nil {
		c.IndentedJSON(http.StatusInternalServerError,
			ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: "Product details must be a valid JSON object",
			})
		return
	}
	var newProductId int32 = int32(newProduct.ProductId)
	if newProductId <= 0 {
		c.IndentedJSON(http.StatusInternalServerError,
			ErrorResponse{
				Error:   "INVALID_INPUT",
				Message: "The provided data is invalid",
				Details: "Product ID must be a positive integer",
			})
		return
	}
	if newProductId == productId {
		products.Store(productId, newProduct)

	} else {
		_, ok := products.Load(newProductId)
		if ok {
			c.IndentedJSON(http.StatusInternalServerError,
				ErrorResponse{
					Error:   "INVALID_INPUT",
					Message: "The provided data is invalid",
					Details: "New product Id already exists, cannot overwrite existing product",
				})
			return
		} else {
			products.Delete(productId)
			products.Store(newProductId, newProduct)
		}
	}
	c.IndentedJSON(http.StatusNoContent, "Product details added successfully")
}
