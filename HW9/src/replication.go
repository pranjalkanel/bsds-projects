package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"time"
)

type ReadResponse struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Version int64  `json:"version"`
}

// replicateBlocking sends a replicate request to every peer sequentially.
// The caller (leader/coordinator) sleeps 200ms after each message per the
// assignment spec. Blocks until all peers have been contacted.
func (n *Node) replicateBlocking(key, value string, version int64) {
	for _, peer := range n.config.Peers {
		sendReplicate(peer, key, value, version)
		time.Sleep(200 * time.Millisecond)
	}
}

// replicateAsync replicates to all peers in the background.
func (n *Node) replicateAsync(key, value string, version int64) {
	go n.replicateBlocking(key, value, version)
}

// replicateQuorum sends to peers sequentially with a 200ms sleep after each.
// Returns once `needed` acks are received; remaining peers are updated in
// the background so all nodes eventually converge.
func (n *Node) replicateQuorum(key, value string, version int64, needed int) {
	acks := 0
	for i, peer := range n.config.Peers {
		if sendReplicate(peer, key, value, version) {
			acks++
		}
		time.Sleep(200 * time.Millisecond)
		if acks >= needed {
			if remaining := n.config.Peers[i+1:]; len(remaining) > 0 {
				go func(peers []string) {
					for _, p := range peers {
						sendReplicate(p, key, value, version)
						time.Sleep(200 * time.Millisecond)
					}
				}(remaining)
			}
			return
		}
	}
}

func sendReplicate(peer, key, value string, version int64) bool {
	body, _ := json.Marshal(ReplicateRequest{Key: key, Value: value, Version: version})
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(peer+"/internal/replicate", "application/json", bytes.NewReader(body))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// fanOutReads reads from up to count-1 peers in parallel. The caller adds
// its own local read result separately.
func (n *Node) fanOutReads(key string, count int) []ReadResponse {
	peersToRead := n.config.Peers
	if need := count - 1; need < len(peersToRead) {
		peersToRead = peersToRead[:need]
	}

	type result struct {
		resp ReadResponse
		ok   bool
	}
	ch := make(chan result, len(peersToRead))
	for _, peer := range peersToRead {
		go func(p string) {
			rr, ok := sendRead(p, key)
			ch <- result{resp: rr, ok: ok}
		}(peer)
	}

	var responses []ReadResponse
	for range peersToRead {
		if r := <-ch; r.ok {
			responses = append(responses, r.resp)
		}
	}
	return responses
}

func sendRead(peer, key string) (ReadResponse, bool) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(peer + "/internal/read/" + key)
	if err != nil {
		return ReadResponse{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ReadResponse{}, false
	}
	data, _ := io.ReadAll(resp.Body)
	var rr ReadResponse
	if json.Unmarshal(data, &rr) != nil {
		return ReadResponse{}, false
	}
	return rr, true
}

func pickMostRecent(responses []ReadResponse) (ReadResponse, bool) {
	if len(responses) == 0 {
		return ReadResponse{}, false
	}
	sort.Slice(responses, func(i, j int) bool {
		return responses[i].Version > responses[j].Version
	})
	return responses[0], true
}
