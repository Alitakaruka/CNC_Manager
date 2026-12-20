package Server

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Client struct {
	hub  *Hub
	mut  sync.Mutex
	conn *websocket.Conn
	send chan []byte
}

func (c *Client) WriteMessage(message []byte) {
	c.mut.Lock()
	c.conn.WriteMessage(websocket.TextMessage, message)
	c.mut.Unlock()
}

func (c *Client) ReadPump(callback func(client *Client, message []byte)) {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()

	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("error: %v", err)
			}
			break
		}
		message = bytes.TrimSpace(bytes.ReplaceAll(message, []byte{'\n'}, []byte{' '}))
		callback(c, message)
	}
}

func (c *Client) WritePump() {
	ticker := time.NewTicker(10 * time.Second)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			c.WriteMessage(message)
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func ServeWs(hub *Hub, readCallback func(client *Client, message []byte), w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println(err)
		return
	}

	client := &Client{hub: hub, conn: conn, send: make(chan []byte, 1024)}
	client.hub.register <- client

	go client.WritePump()
	go client.ReadPump(readCallback)
}

type Hub struct {
	ActiveUsers int
	ramBuffer   [][]byte
	clients     map[*Client]bool
	broadcast   chan []byte
	register    chan *Client
	unregister  chan *Client
	memLen      int
}

func NewHub(memoryLength int) *Hub {
	return &Hub{
		memLen:     memoryLength,
		ramBuffer:  make([][]byte, 0),
		broadcast:  make(chan []byte),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		clients:    make(map[*Client]bool),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.clients[client] = true
			h.ActiveUsers++
			for _, val := range h.ramBuffer {
				select {
				case client.send <- val:
				default:
					close(client.send)
					delete(h.clients, client)
				}
			}
		case client := <-h.unregister:
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.send)
			}
		case message := <-h.broadcast:
			for client := range h.clients {
				select {
				case client.send <- message:
				default:
					h.ActiveUsers--
					close(client.send)
					delete(h.clients, client)
				}
			}
		}
	}
}

func (h *Hub) Send(msg []byte, saveInMemory bool) {
	if saveInMemory {
		h.ramBuffer = append(h.ramBuffer, msg)
		if len(h.ramBuffer) > h.memLen {
			h.ramBuffer = h.ramBuffer[1:]
		}
	}
	h.broadcast <- msg
}

type WSMessage struct {
	Type  string          `json:"type"`
	ReqId string          `json:"reqId"`
	Data  json.RawMessage `json:"data"`
}

type WSAnswer struct {
	Type  string `json:"type"`
	ReqId string `json:"reqId"`
	Data  any    `json:"data"`
}

func wsAck(reqId string, ok bool) []byte {
	responseAck := struct {
		Type  string `json:"type"`
		ReqId string `json:"reqId"`
		Data  struct {
			Ok bool `json:"ok"`
		} `json:"data"`
	}{Type: "ack", ReqId: reqId}
	responseAck.Data.Ok = ok

	js, err := json.Marshal(responseAck)
	if err != nil {
		return []byte{}
	}
	return js
}

func wsError(reqId, msg string) []byte {
	responseError := struct {
		Type    string `json:"type"`
		ReqId   string `json:"reqId"`
		Message string `json:"message"`
	}{Type: "error", ReqId: reqId, Message: msg}

	js, err := json.Marshal(responseError)
	if err != nil {
		return []byte{}
	}
	return js
}

func wsLog(id, timestamp uint32, level, msg string) []byte {
	payload := struct {
		Type string `json:"type"`
		Data struct {
			Id        uint32 `json:"id"`
			Timestamp uint32 `json:"timestamp"`
			Level     string `json:"level"`
			Message   string `json:"message"`
		} `json:"data"`
	}{Type: "log"}
	payload.Data.Id = id
	payload.Data.Level = level
	payload.Data.Timestamp = timestamp
	payload.Data.Message = msg

	js, err := json.Marshal(payload)
	if err != nil {
		return []byte{}
	}
	return js
}
