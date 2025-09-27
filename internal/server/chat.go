package server

import (
	"log"

	"github.com/gofiber/contrib/websocket"
	dbPkg "learnfivr/internal/database"
)

type Message struct {
	Type       string      `json:"type"`
	Subtype    string      `json:"subtype,omitempty"`
	Username   string      `json:"username"`
	UserID     int         `json:"user_id"`
	Message    string      `json:"message"`
	RoomID     *int        `json:"room_id,omitempty"`
	ReceiverID *int        `json:"receiver_id,omitempty"`
	CallID     *string     `json:"call_id,omitempty"`
	Offer      interface{} `json:"offer,omitempty"`
	Answer     interface{} `json:"answer,omitempty"`
	Candidate  interface{} `json:"candidate,omitempty"`
}

type Client struct {
	conn     *websocket.Conn
	send     chan Message
	userID   int
	username string
	roomID   *int
	callID   *string
}

type Hub struct {
	clients    map[*Client]bool
	broadcast  chan Message
	register   chan *Client
	unregister chan *Client
	db         dbPkg.Service
	rooms      map[int]map[*Client]bool
	calls      map[string]map[*Client]bool
}

func NewHub(db dbPkg.Service) *Hub {
	return &Hub{
		clients:    make(map[*Client]bool),
		broadcast:  make(chan Message),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		db:         db,
		rooms:      make(map[int]map[*Client]bool),
		calls:      make(map[string]map[*Client]bool),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.clients[client] = true
			log.Printf("Client connected: %s (ID: %d)", client.username, client.userID)

		case client := <-h.unregister:
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)

				if client.roomID != nil {
					if roomClients, exists := h.rooms[*client.roomID]; exists {
						delete(roomClients, client)
						if len(roomClients) == 0 {
							delete(h.rooms, *client.roomID)
						}
					}
				}

				if client.callID != nil {
					h.leaveCall(client)
				}
				close(client.send)
				log.Printf("Client disconnected: %s", client.username)
			}

		case message := <-h.broadcast:
			h.handleMessage(message)
		}
	}
}

func (h *Hub) handleMessage(message Message) {
	switch message.Type {
	case "broadcast":

		err := h.db.SaveMessage(message.Username, message.Message)
		if err != nil {
			log.Println("Error saving broadcast message:", err)
		}

		for client := range h.clients {
			if client.roomID == nil {
				select {
				case client.send <- message:
				default:
					close(client.send)
					delete(h.clients, client)
				}
			}
		}

	case "room":
		if message.RoomID == nil {
			log.Println("Room message missing room ID")
			return
		}

		err := h.db.SaveRoomMessage(message.Username, *message.RoomID, message.Message)
		if err != nil {
			log.Println("Error saving room message:", err)
		}

		if roomClients, exists := h.rooms[*message.RoomID]; exists {
			for client := range roomClients {
				select {
				case client.send <- message:
				default:
					close(client.send)
					delete(h.clients, client)
					delete(roomClients, client)
				}
			}
		}

	case "direct":
		if message.ReceiverID == nil {
			log.Println("Direct message missing receiver ID")
			return
		}

		err := h.db.SaveDirectMessage(message.UserID, *message.ReceiverID, message.Message)
		if err != nil {
			log.Println("Error saving direct message:", err)
		}

		for client := range h.clients {
			if client.userID == *message.ReceiverID {
				select {
				case client.send <- message:
				default:
					close(client.send)
					delete(h.clients, client)
				}
				break
			}
		}

	case "call":
		log.Printf("HANDLE_MESSAGE: Processing call message: type=%s, subtype=%s, callID=%v, userID=%d", message.Type, message.Subtype, message.CallID, message.UserID)
		if message.CallID == nil {
			log.Println("HANDLE_MESSAGE: Call message missing call ID")
			return
		}

		switch message.Subtype {
		case "join":
			log.Printf("HANDLE_MESSAGE: User %d joining call %s", message.UserID, *message.CallID)
			h.JoinCall(message.UserID, *message.CallID)
		case "offer", "answer", "candidate", "ready":
			log.Printf("HANDLE_MESSAGE: Broadcasting %s for call %s from user %d", message.Subtype, *message.CallID, message.UserID)

			if callClients, exists := h.calls[*message.CallID]; exists {
				log.Printf("HANDLE_MESSAGE: Found %d clients in call %s", len(callClients), *message.CallID)
				for client := range callClients {
					if client.userID != message.UserID {
						log.Printf("HANDLE_MESSAGE: Sending %s to user %d", message.Subtype, client.userID)
						select {
						case client.send <- message:
							log.Printf("HANDLE_MESSAGE: Successfully sent %s to user %d", message.Subtype, client.userID)
						default:
							log.Printf("HANDLE_MESSAGE: Failed to send %s to user %d, cleaning up", message.Subtype, client.userID)
							close(client.send)
							delete(h.clients, client)
							delete(callClients, client)
						}
					} else {
						log.Printf("HANDLE_MESSAGE: Skipping sender user %d", client.userID)
					}
				}
			} else {
				log.Printf("HANDLE_MESSAGE: No call found with ID %s", *message.CallID)
			}
		default:
			log.Printf("HANDLE_MESSAGE: Unknown call subtype: %s", message.Subtype)
		}

	default:
		log.Printf("Unknown message type: %s", message.Type)
	}
}

func (h *Hub) HandleConnection(c *websocket.Conn, userID int, username string) {
	client := &Client{
		conn:     c,
		send:     make(chan Message, 256),
		userID:   userID,
		username: username,
		roomID:   nil,
		callID:   nil,
	}

	h.register <- client

	go client.writePump()
	client.readPump(h)
}

func (c *Client) readPump(h *Hub) {
	defer func() {
		h.unregister <- c
		c.conn.Close()
	}()

	for {
		var msg Message
		err := c.conn.ReadJSON(&msg)
		if err != nil {
			log.Println("Read error:", err)
			break
		}

		msg.UserID = c.userID
		msg.Username = c.username

		if msg.Type == "join_room" && msg.RoomID != nil {
			h.joinRoom(c, *msg.RoomID)
			continue
		} else if msg.Type == "leave_room" {
			h.leaveRoom(c)
			continue
		} else if msg.Type == "call" && msg.Subtype == "leave" {
			h.leaveCall(c)
			continue
		}

		if msg.Type == "" {
			msg.Type = "broadcast"
		}

		h.broadcast <- msg
	}
}

func (h *Hub) joinRoom(client *Client, roomID int) {

	if client.roomID != nil {
		h.leaveRoom(client)
	}

	if h.rooms[roomID] == nil {
		h.rooms[roomID] = make(map[*Client]bool)
	}
	h.rooms[roomID][client] = true
	client.roomID = &roomID

	log.Printf("Client %s joined room %d", client.username, roomID)
}

func (h *Hub) leaveRoom(client *Client) {
	if client.roomID != nil {
		if roomClients, exists := h.rooms[*client.roomID]; exists {
			delete(roomClients, client)
			if len(roomClients) == 0 {
				delete(h.rooms, *client.roomID)
			}
		}
		client.roomID = nil
		log.Printf("Client %s left room", client.username)
	}
}

func (h *Hub) JoinCall(userID int, callID string) {
	log.Printf("JOIN_CALL: Starting join for userID %d, callID %s", userID, callID)

	var joiningClient *Client
	for client := range h.clients {
		if client.userID == userID {
			joiningClient = client
			log.Printf("JOIN_CALL: Found client %s for userID %d", client.username, userID)
			break
		}
	}
	if joiningClient == nil {
		log.Printf("JOIN_CALL: No client found for userID %d", userID)
		return
	}

	if joiningClient.callID != nil {
		log.Printf("JOIN_CALL: Client %s leaving current call %s", joiningClient.username, *joiningClient.callID)
		h.leaveCall(joiningClient)
	}

	if h.calls[callID] == nil {
		log.Printf("JOIN_CALL: Creating new call session %s", callID)
		h.calls[callID] = make(map[*Client]bool)
	}
	h.calls[callID][joiningClient] = true
	joiningClient.callID = &callID

	log.Printf("JOIN_CALL: Client %s successfully joined call %s", joiningClient.username, callID)

	notifyMsg := Message{
		Type:     "call",
		Subtype:  "joined",
		Username: "System",
		UserID:   0,
		Message:  joiningClient.username + " joined the call",
		CallID:   &callID,
	}
	log.Printf("JOIN_CALL: Notifying %d other clients in call %s", len(h.calls[callID])-1, callID)
	for client := range h.calls[callID] {
		if client.userID != userID {
			log.Printf("JOIN_CALL: Sending joined notification to user %d", client.userID)
			select {
			case client.send <- notifyMsg:
				log.Printf("JOIN_CALL: Successfully sent joined notification to user %d", client.userID)
			default:
				log.Printf("JOIN_CALL: Failed to send joined notification to user %d, cleaning up", client.userID)
				close(client.send)
				delete(h.clients, client)
				delete(h.calls[callID], client)
			}
		}
	}
}

func (h *Hub) leaveCall(client *Client) {
	if client.callID != nil {
		callID := *client.callID
		if callClients, exists := h.calls[callID]; exists {
			delete(callClients, client)
			if len(callClients) == 0 {
				delete(h.calls, callID)
			} else {

				notifyMsg := Message{
					Type:     "call",
					Subtype:  "left",
					Username: "System",
					UserID:   0,
					Message:  client.username + " left the call",
					CallID:   &callID,
				}
				for otherClient := range callClients {
					select {
					case otherClient.send <- notifyMsg:
					default:
						close(otherClient.send)
						delete(h.clients, otherClient)
						delete(callClients, otherClient)
					}
				}
			}
		}
		client.callID = nil
		log.Printf("Client %s left call", client.username)
	}
}

func (c *Client) writePump() {
	defer c.conn.Close()

	for {
		select {
		case message, ok := <-c.send:
			if !ok {
				return
			}

			if err := c.conn.WriteJSON(message); err != nil {
				log.Println("Write error:", err)
				return
			}
		}
	}
}

func (h *Hub) SendCallNotification(callerID, targetUserID int, callID string, video bool) {
	log.Printf("SEND_CALL_NOTIFICATION: Sending notification from %d to %d for call %s, video: %v", callerID, targetUserID, callID, video)
	callType := "audio"
	if video {
		callType = "video"
	}

	notificationMsg := Message{
		Type:     "call_notification",
		Subtype:  "incoming",
		Username: "System",
		UserID:   callerID,
		Message:  "Incoming " + callType + " call",
		CallID:   &callID,
	}
	log.Printf("SEND_CALL_NOTIFICATION: Created notification message: %+v", notificationMsg)

	found := false
	for client := range h.clients {
		if client.userID == targetUserID {
			log.Printf("SEND_CALL_NOTIFICATION: Found target client %s, sending notification", client.username)
			select {
			case client.send <- notificationMsg:
				log.Printf("SEND_CALL_NOTIFICATION: Successfully sent notification to %s", client.username)
			default:
				log.Printf("SEND_CALL_NOTIFICATION: Failed to send notification to %s, cleaning up", client.username)
				close(client.send)
				delete(h.clients, client)
			}
			found = true
			break
		}
	}
	if !found {
		log.Printf("SEND_CALL_NOTIFICATION: Target user %d not found online", targetUserID)
	}
}

func (h *Hub) BroadcastToCall(callID string, message Message) {
	if callClients, exists := h.calls[callID]; exists {
		for client := range callClients {
			select {
			case client.send <- message:
			default:
				close(client.send)
				delete(h.clients, client)
				delete(callClients, client)
			}
		}
	}
}
