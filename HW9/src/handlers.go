package main

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type SetRequest struct {
	Key   string `json:"key" binding:"required"`
	Value string `json:"value"`
}

type ReplicateRequest struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Version int64  `json:"version"`
}

// handleSet processes public write requests.
// In leader-follower mode only the leader accepts writes.
// In leaderless mode any node can accept writes (becomes coordinator).
func (n *Node) handleSet(c *gin.Context) {
	if n.config.Mode == "follower" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "writes must be sent to the leader node"})
		return
	}

	var req SetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if req.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key cannot be empty"})
		return
	}

	version := n.store.SetAndVersion(req.Key, req.Value)

	switch {
	case n.config.W <= 1:
		n.replicateAsync(req.Key, req.Value, version)
	case n.config.W >= len(n.config.Peers)+1:
		n.replicateBlocking(req.Key, req.Value, version)
	default:
		n.replicateQuorum(req.Key, req.Value, version, n.config.W-1)
	}

	c.JSON(http.StatusCreated, gin.H{"key": req.Key, "version": version})
}

// handleGet processes public read requests. If R > 1 it fans out to peers
// and returns the value with the highest version.
func (n *Node) handleGet(c *gin.Context) {
	key := c.Param("key")

	if n.config.R <= 1 {
		v, ok := n.store.Get(key)
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "key not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"key": key, "value": v.Value, "version": v.Version})
		return
	}

	responses := n.fanOutReads(key, n.config.R)
	if localVal, ok := n.store.Get(key); ok {
		responses = append(responses, ReadResponse{Key: key, Value: localVal.Value, Version: localVal.Version})
	}

	best, ok := pickMostRecent(responses)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "key not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": best.Key, "value": best.Value, "version": best.Version})
}

// handleLocalRead returns the value stored on this node only — no fan-out.
// Used during testing to expose the inconsistency window.
func (n *Node) handleLocalRead(c *gin.Context) {
	key := c.Param("key")
	v, ok := n.store.Get(key)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "key not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": key, "value": v.Value, "version": v.Version})
}

// handleInternalReplicate accepts a replicate request from the leader or
// write-coordinator. The follower sleeps 100ms before storing per the spec.
func (n *Node) handleInternalReplicate(c *gin.Context) {
	var req ReplicateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	time.Sleep(100 * time.Millisecond)
	n.store.Set(req.Key, req.Value, req.Version)
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// handleInternalRead serves a peer read request. The follower sleeps 50ms
// before responding per the spec.
func (n *Node) handleInternalRead(c *gin.Context) {
	key := c.Param("key")
	time.Sleep(50 * time.Millisecond)
	v, ok := n.store.Get(key)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "key not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": key, "value": v.Value, "version": v.Version})
}
