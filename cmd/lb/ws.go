package main

import (
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// Allow all origins for demo purposes
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// WSMessage defines the structure of messages sent over WebSocket
type WSMessage struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// Hub maintains the set of active clients and broadcasts messages to the clients.
type Hub struct {
	clients    map[*websocket.Conn]bool
	broadcast  chan WSMessage
	register   chan *websocket.Conn
	unregister chan *websocket.Conn
	mu         sync.RWMutex
}

func NewHub() *Hub {
	return &Hub{
		broadcast:  make(chan WSMessage, 256),
		register:   make(chan *websocket.Conn),
		unregister: make(chan *websocket.Conn),
		clients:    make(map[*websocket.Conn]bool),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()
		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				client.Close()
			}
			h.mu.Unlock()
		case message := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				err := client.WriteJSON(message)
				if err != nil {
					log.Printf("Websocket error: %v", err)
					client.Close()
					delete(h.clients, client)
				}
			}
			h.mu.RUnlock()
		}
	}
}

func (h *Hub) Broadcast(msg WSMessage) {
	select {
	case h.broadcast <- msg:
	default:
	}
}

// serveWs handles websocket requests from the peer.
func serveWs(hub *Hub, w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println(err)
		return
	}
	hub.register <- conn

	// Handle pings/pongs and close
	go func() {
		defer func() {
			hub.unregister <- conn
		}()
		for {
			// ReadMessage is required to process control messages (ping/pong/close)
			// even if we don't expect client messages
			_, _, err := conn.ReadMessage()
			if err != nil {
				break
			}
		}
	}()
}

// LogBroadcaster wraps io.Writer to broadcast logs via WebSocket
type LogBroadcaster struct {
	Hub *Hub
}

func (l *LogBroadcaster) Write(p []byte) (n int, err error) {
	// Send log to WS
	l.Hub.Broadcast(WSMessage{
		Type:    "log",
		Payload: string(p),
	})
	// Also write to stdout (handled by log.SetOutput usually, but here we might just return len(p)
	// if we use MultiWriter in main)
	return len(p), nil
}
