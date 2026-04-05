package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type Config struct {
	Mode   string   // "leader", "follower", "leaderless"
	NodeID string   // unique identifier for this node
	Peers  []string // URLs of all other nodes in the cluster
	W      int      // write quorum
	R      int      // read quorum
	Port   string
}

type Node struct {
	config Config
	store  *Store
}

func (n *Node) setupRouter() *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery(), gin.Logger())

	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "OK",
			"node_id": n.config.NodeID,
			"mode":    n.config.Mode,
			"w":       n.config.W,
			"r":       n.config.R,
		})
	})

	router.POST("/set", n.handleSet)
	router.GET("/get/:key", n.handleGet)
	router.GET("/local_read/:key", n.handleLocalRead)

	router.POST("/internal/replicate", n.handleInternalReplicate)
	router.GET("/internal/read/:key", n.handleInternalRead)

	return router
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	cfg := loadConfig()
	node := &Node{config: cfg, store: NewStore()}
	router := node.setupRouter()

	addr := ":" + cfg.Port
	log.Printf("starting node=%s mode=%s W=%d R=%d peers=%v addr=%s",
		cfg.NodeID, cfg.Mode, cfg.W, cfg.R, cfg.Peers, addr)

	if err := router.Run(addr); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func loadConfig() Config {
	mode := getenv("MODE", "leaderless")
	nodeID := getenv("NODE_ID", "node0")
	peersStr := os.Getenv("PEERS")
	var peers []string
	if peersStr != "" {
		for _, p := range strings.Split(peersStr, ",") {
			if p = strings.TrimSpace(p); p != "" {
				peers = append(peers, p)
			}
		}
	}
	w, _ := strconv.Atoi(getenv("W", "5"))
	r, _ := strconv.Atoi(getenv("R", "1"))
	port := getenv("PORT", "8080")

	return Config{Mode: mode, NodeID: nodeID, Peers: peers, W: w, R: r, Port: port}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
