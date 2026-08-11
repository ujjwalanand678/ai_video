// Package websocket implements the Phase 4 real-time job event bridge.
// Each API pod keeps a local subscriber registry keyed by job_id and
// broadcasts events received from the jobs_events Redis Pub/Sub channel.
package websocket

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

// Event is the JSON envelope pushed to clients.
type Event struct {
	Type         string `json:"type"`
	JobID        string `json:"job_id"`
	Progress     *int   `json:"progress,omitempty"`
	ResultURL    string `json:"result_url,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// Client is a connected WebSocket subscriber with a buffered send queue.
type client struct {
	conn *websocket.Conn
	send chan []byte
	job  string
}

// Hub keeps the per-pod subscriber registry: job -> set of conns.
type Hub struct {
	mu    sync.RWMutex
	jobs  map[string]map[*client]struct{}
	close chan struct{}
	once  sync.Once
}

// NewHub builds an empty per-pod registry.
func NewHub() *Hub {
	return &Hub{jobs: make(map[string]map[*client]struct{})}
}

// Subscribe registers c for job updates.
func (h *Hub) Subscribe(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.jobs[c.job] == nil {
		h.jobs[c.job] = make(map[*client]struct{})
	}
	h.jobs[c.job][c] = struct{}{}
}

// Unsubscribe removes c from the registry and closes its send channel.
func (h *Hub) Unsubscribe(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if set := h.jobs[c.job]; set != nil {
		delete(set, c)
		if len(set) == 0 {
			delete(h.jobs, c.job)
		}
	}
	close(c.send)
}

// Broadcast delivers ev to every connection subscribed to job.
func (h *Hub) Broadcast(job string, ev Event) {
	h.mu.RLock()
	set := h.jobs[job]
	conns := make([]*client, 0, len(set))
	for c := range set {
		conns = append(conns, c)
	}
	h.mu.RUnlock()
	raw, err := json.Marshal(ev)
	if err != nil {
		log.Printf("[ws] marshal event: %v", err)
		return
	}
	for _, c := range conns {
		select {
		case c.send <- raw:
		default:
			log.Printf("[ws] dropping event for slow client %s", c.job)
		}
	}
}

// Run bridges the jobs_events Redis Pub/Sub channel into the local hub.
// It blocks until ctx is cancelled; a single goroutine per API pod owns it.
func (h *Hub) Run(ctx context.Context, rdb *redis.Client, channel string) {
	sub := rdb.Subscribe(ctx, channel)
	defer sub.Close()

	ch := sub.Channel()
	log.Printf("[ws] subscribed to redis channel %s", channel)
	for {
		select {
		case <-ctx.Done():
			log.Println("[ws] redis bridge stopped")
			return
		case msg, ok := <-ch:
			if !ok {
				log.Println("[ws] redis channel closed")
				return
			}
			var ev Event
			if err := json.Unmarshal([]byte(msg.Payload), &ev); err != nil {
				log.Printf("[ws] bad event: %v", err)
				continue
			}
			h.Broadcast(ev.JobID, ev)
		}
	}
}

// Handler serves GET /api/v1/jobs/ws. It upgrades the connection, registers
// it for its job, runs read/write pumps, and handles ping/pong keep-alive.
func (h *Hub) Handler(c *gin.Context) {
	// JWT auth is enforced before this handler via the auth middleware.
	job := c.Query("job_id")
	if job == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "job_id query parameter required"})
		return
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin: func(r *http.Request) bool {
			// Allow same-origin browser clients; tighten for production.
			return true
		},
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("[ws] upgrade: %v", err)
		return
	}
	defer conn.Close()

	cl := &client{conn: conn, send: make(chan []byte, 32), job: job}
	h.Subscribe(cl)
	defer h.Unsubscribe(cl)

	// Pumps: one writer, one reader with pong keep-alive.
	go writePump(cl)

	// Configure pong handler to keep the read deadline rolling.
	conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	// Reader loop: ignore client messages (subscribe only) but honor pings.
	for {
		_, _, err := conn.ReadMessage()
		if err != nil {
			return
		}
	}
}

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = 54 * time.Second
)

// writePump sends queued events and periodic pings on a single goroutine so
// concurrent writes to the WebSocket are serialized.
func writePump(c *client) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case raw, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, raw); err != nil {
				return
			}
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// PublishEvent publishes a job event to Redis for cross-pod fan-out.
func PublishEvent(ctx context.Context, rdb *redis.Client, ev Event) error {
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return rdb.Publish(ctx, channelName(), raw).Err()
}

func channelName() string { return "jobs_events" }