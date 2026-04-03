package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) }

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

type testCluster struct {
	nodes   []*Node
	servers []*httptest.Server
}

func newCluster(mode string, w, r, count int) *testCluster {
	tc := &testCluster{}

	for i := 0; i < count; i++ {
		nodeMode := mode
		nodeID := fmt.Sprintf("node%d", i)
		if mode == "leader-follower" {
			if i == 0 {
				nodeMode = "leader"
				nodeID = "leader"
			} else {
				nodeMode = "follower"
				nodeID = fmt.Sprintf("follower%d", i)
			}
		} else {
			nodeMode = "leaderless"
		}
		tc.nodes = append(tc.nodes, &Node{
			config: Config{Mode: nodeMode, NodeID: nodeID, W: w, R: r},
			store:  NewStore(),
		})
	}

	for _, n := range tc.nodes {
		tc.servers = append(tc.servers, httptest.NewServer(n.setupRouter()))
	}

	for i, n := range tc.nodes {
		for j, s := range tc.servers {
			if i != j {
				n.config.Peers = append(n.config.Peers, s.URL)
			}
		}
	}
	return tc
}

func (tc *testCluster) close() {
	for _, s := range tc.servers {
		s.Close()
	}
}

func postSet(url, key, value string) (*http.Response, error) {
	return http.Post(url+"/set", "application/json",
		strings.NewReader(fmt.Sprintf(`{"key":"%s","value":"%s"}`, key, value)))
}

func getKey(url, key string) (int, map[string]interface{}) {
	resp, err := http.Get(url + "/get/" + key)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	var data map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&data)
	return resp.StatusCode, data
}

func localRead(url, key string) (int, map[string]interface{}) {
	resp, err := http.Get(url + "/local_read/" + key)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	var data map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&data)
	return resp.StatusCode, data
}

// ---------------------------------------------------------------------------
// Leader-Follower consistency tests (instructions §Testing Consistency)
// ---------------------------------------------------------------------------

// After W=5 write completes, leader read returns consistent data.
func TestLeaderFollower_W5R1_LeaderReadConsistent(t *testing.T) {
	tc := newCluster("leader-follower", 5, 1, 5)
	defer tc.close()

	resp, err := postSet(tc.servers[0].URL, "k1", "v1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("set: want 201, got %d", resp.StatusCode)
	}

	code, data := getKey(tc.servers[0].URL, "k1")
	if code != 200 {
		t.Fatalf("get leader: want 200, got %d", code)
	}
	if data["value"] != "v1" {
		t.Fatalf("get leader: want v1, got %v", data["value"])
	}
}

// After W=5 write completes, follower read returns consistent data.
func TestLeaderFollower_W5R1_FollowerReadConsistent(t *testing.T) {
	tc := newCluster("leader-follower", 5, 1, 5)
	defer tc.close()

	resp, err := postSet(tc.servers[0].URL, "k1", "v1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	code, data := getKey(tc.servers[1].URL, "k1")
	if code != 200 {
		t.Fatalf("get follower: want 200, got %d", code)
	}
	if data["value"] != "v1" {
		t.Fatalf("get follower: want v1, got %v", data["value"])
	}
}

// W=1: leader responds immediately; local_read on a follower during the
// replication window should expose the inconsistency.
func TestLeaderFollower_W1_LocalReadInconsistency(t *testing.T) {
	tc := newCluster("leader-follower", 1, 5, 5)
	defer tc.close()

	resp, err := postSet(tc.servers[0].URL, "k1", "v1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	staleCount := 0
	for i := 1; i < len(tc.servers); i++ {
		code, _ := localRead(tc.servers[i].URL, "k1")
		if code == http.StatusNotFound {
			staleCount++
		}
	}
	if staleCount == 0 {
		t.Log("no inconsistency observed on first attempt (timing-dependent)")
	} else {
		t.Logf("inconsistency detected: %d/%d followers returned 404", staleCount, len(tc.servers)-1)
	}

	time.Sleep(2 * time.Second)

	for i := 1; i < len(tc.servers); i++ {
		code, data := localRead(tc.servers[i].URL, "k1")
		if code != 200 {
			t.Errorf("follower%d still stale after replication window", i)
		}
		if code == 200 && data["value"] != "v1" {
			t.Errorf("follower%d wrong value: %v", i, data["value"])
		}
	}
}

// High-load local_read inconsistency: send many writes (W=1) and
// concurrently send local_reads to followers to trigger stale reads.
func TestLeaderFollower_W1_HighLoadInconsistency(t *testing.T) {
	tc := newCluster("leader-follower", 1, 5, 5)
	defer tc.close()

	var stale int64
	var mu sync.Mutex
	var wg sync.WaitGroup

	for round := 0; round < 20; round++ {
		key := fmt.Sprintf("k%d", round)
		value := fmt.Sprintf("v%d", round)

		resp, _ := postSet(tc.servers[0].URL, key, value)
		if resp != nil {
			resp.Body.Close()
		}

		for i := 1; i < len(tc.servers); i++ {
			wg.Add(1)
			go func(url, k string) {
				defer wg.Done()
				code, _ := localRead(url, k)
				if code == http.StatusNotFound {
					mu.Lock()
					stale++
					mu.Unlock()
				}
			}(tc.servers[i].URL, key)
		}
	}
	wg.Wait()

	if stale > 0 {
		t.Logf("high-load inconsistency confirmed: %d stale local_reads", stale)
	} else {
		t.Log("no stale reads detected (timing-dependent, may pass on fast systems)")
	}
}

// ---------------------------------------------------------------------------
// Leaderless consistency tests (instructions §Testing Consistency)
// ---------------------------------------------------------------------------

// During the write coordinator's replication window, reads on other nodes
// should expose the inconsistency.
func TestLeaderless_InconsistencyWindow(t *testing.T) {
	tc := newCluster("leaderless", 5, 1, 5)
	defer tc.close()

	coordinatorIdx := 0
	coordinatorURL := tc.servers[coordinatorIdx].URL

	done := make(chan struct{})
	go func() {
		resp, _ := postSet(coordinatorURL, "k1", "v1")
		if resp != nil {
			resp.Body.Close()
		}
		close(done)
	}()

	// The coordinator stores locally before replicating, so give just enough
	// time for the local store but not for peer replication to finish.
	time.Sleep(30 * time.Millisecond)

	staleCount := 0
	for i, s := range tc.servers {
		if i == coordinatorIdx {
			continue
		}
		code, _ := getKey(s.URL, "k1")
		if code == http.StatusNotFound {
			staleCount++
		}
	}
	if staleCount > 0 {
		t.Logf("inconsistency window confirmed: %d/%d peers returned 404", staleCount, len(tc.servers)-1)
	} else {
		t.Log("no inconsistency observed (timing-dependent)")
	}

	<-done

	code, data := getKey(coordinatorURL, "k1")
	if code != 200 || data["value"] != "v1" {
		t.Fatal("coordinator should be consistent after write ack")
	}

	for i, s := range tc.servers {
		if i == coordinatorIdx {
			continue
		}
		code, data := getKey(s.URL, "k1")
		if code != 200 {
			t.Errorf("peer %d not consistent after write ack", i)
		}
		if code == 200 && data["value"] != "v1" {
			t.Errorf("peer %d wrong value: %v", i, data["value"])
		}
	}
}

// After the coordinator acknowledges the write, all nodes must be consistent
// because W=N.
func TestLeaderless_ConsistentAfterAck(t *testing.T) {
	tc := newCluster("leaderless", 5, 1, 5)
	defer tc.close()

	resp, err := postSet(tc.servers[2].URL, "k1", "hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	for i, s := range tc.servers {
		code, data := getKey(s.URL, "k1")
		if code != 200 {
			t.Errorf("node%d: want 200, got %d", i, code)
		}
		if code == 200 && data["value"] != "hello" {
			t.Errorf("node%d: want hello, got %v", i, data["value"])
		}
	}
}

// ---------------------------------------------------------------------------
// Quorum tests (W=3, R=3)
// ---------------------------------------------------------------------------

func TestLeaderFollower_W3R3_ReadReturnsLatest(t *testing.T) {
	tc := newCluster("leader-follower", 3, 3, 5)
	defer tc.close()

	resp, _ := postSet(tc.servers[0].URL, "k1", "v1")
	if resp != nil {
		resp.Body.Close()
	}

	code, data := getKey(tc.servers[0].URL, "k1")
	if code != 200 {
		t.Fatalf("get: want 200, got %d", code)
	}
	if data["value"] != "v1" {
		t.Fatalf("get: want v1, got %v", data["value"])
	}

	resp, _ = postSet(tc.servers[0].URL, "k1", "v2")
	if resp != nil {
		resp.Body.Close()
	}

	time.Sleep(500 * time.Millisecond)

	code, data = getKey(tc.servers[0].URL, "k1")
	if code != 200 {
		t.Fatalf("get: want 200, got %d", code)
	}
	if data["value"] != "v2" {
		t.Fatalf("get: want v2, got %v", data["value"])
	}
}

// W=1, R=5: read fans out to all nodes and returns the most recent version.
func TestLeaderFollower_W1R5_ReadFanoutReturnsLatest(t *testing.T) {
	tc := newCluster("leader-follower", 1, 5, 5)
	defer tc.close()

	resp, _ := postSet(tc.servers[0].URL, "k1", "v1")
	if resp != nil {
		resp.Body.Close()
	}

	time.Sleep(2 * time.Second)

	code, data := getKey(tc.servers[0].URL, "k1")
	if code != 200 {
		t.Fatalf("get: want 200, got %d", code)
	}
	if data["value"] != "v1" {
		t.Fatalf("get: want v1, got %v", data["value"])
	}
}
