package server

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"strconv"

	"github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func generateCallID() string {
	bytes := make([]byte, 16)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

func (s *FiberServer) RegisterFiberRoutes() {

	s.App.Use(cors.New(cors.Config{
		AllowOrigins:     "*",
		AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS,PATCH",
		AllowHeaders:     "Accept,Authorization,Content-Type",
		AllowCredentials: false,
		MaxAge:           300,
	}))

	auth := s.App.Group("/api/auth")
	auth.Post("/signup", s.SignupHandler)
	auth.Post("/login", s.LoginHandler)
	auth.Post("/logout", s.LogoutHandler)

	api := s.App.Group("/api", JWTMiddleware())
	api.Get("/messages", s.GetMessagesHandler)
	api.Get("/rooms", s.GetRoomsHandler)
	api.Post("/rooms", s.CreateRoomHandler)
	api.Get("/rooms/:roomID/messages", s.GetRoomMessagesHandler)
	api.Get("/users", s.GetUsersHandler)
	api.Get("/direct-messages/:userID", s.GetDirectMessagesHandler)
	api.Post("/direct-messages", s.SendDirectMessageHandler)

	api.Post("/calls", s.CreateCallHandler)
	api.Post("/calls/initiate", s.InitiateCallHandler)
	api.Get("/calls/:callID", s.GetCallHandler)
	api.Post("/calls/:callID/offer", s.SendOfferHandler)
	api.Post("/calls/:callID/answer", s.SendAnswerHandler)
	api.Post("/calls/:callID/candidate", s.SendCandidateHandler)

	s.App.Get("/health", s.healthHandler)

	s.App.Get("/docs", s.DocsHandler)

	s.App.Get("/ws", JWTMiddleware(), websocket.New(s.ChatHandler))

}

func (s *FiberServer) HelloWorldHandler(c *fiber.Ctx) error {
	resp := fiber.Map{
		"message": "Hello World",
	}

	return c.JSON(resp)
}

func (s *FiberServer) healthHandler(c *fiber.Ctx) error {
	return c.JSON(s.db.Health())
}

func (s *FiberServer) ChatHandler(c *websocket.Conn) {
	userID := c.Locals("user_id").(int)
	username := c.Locals("username").(string)
	s.hub.HandleConnection(c, userID, username)
}

func (s *FiberServer) GetMessagesHandler(c *fiber.Ctx) error {
	messages, err := s.db.GetMessages(50)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to retrieve messages"})
	}
	return c.JSON(messages)
}

func (s *FiberServer) SignupHandler(c *fiber.Ctx) error {
	type SignupRequest struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	var req SignupRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	if req.Username == "" || req.Email == "" || req.Password == "" {
		return c.Status(400).JSON(fiber.Map{"error": "Username, email, and password are required"})
	}

	hashedPassword, err := HashPassword(req.Password)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to hash password"})
	}

	user, err := s.db.CreateUser(req.Username, req.Email, hashedPassword)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "User already exists or invalid data"})
	}

	token, err := GenerateJWT(user.ID, user.Username)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to generate token"})
	}

	return c.JSON(fiber.Map{
		"user":  user,
		"token": token,
	})
}

func (s *FiberServer) LoginHandler(c *fiber.Ctx) error {
	type LoginRequest struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	var req LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	user, err := s.db.GetUserByUsername(req.Username)
	if err != nil {
		return c.Status(401).JSON(fiber.Map{"error": "Invalid credentials"})
	}

	if !CheckPasswordHash(req.Password, user.PasswordHash) {
		return c.Status(401).JSON(fiber.Map{"error": "Invalid credentials"})
	}

	token, err := GenerateJWT(user.ID, user.Username)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to generate token"})
	}

	return c.JSON(fiber.Map{
		"user":  user,
		"token": token,
	})
}

func (s *FiberServer) LogoutHandler(c *fiber.Ctx) error {

	return c.JSON(fiber.Map{"message": "Logged out successfully"})
}

func (s *FiberServer) GetRoomsHandler(c *fiber.Ctx) error {
	rooms, err := s.db.GetRooms()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to retrieve rooms"})
	}
	return c.JSON(rooms)
}

func (s *FiberServer) CreateRoomHandler(c *fiber.Ctx) error {
	type CreateRoomRequest struct {
		Name string `json:"name"`
	}

	var req CreateRoomRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	if req.Name == "" {
		return c.Status(400).JSON(fiber.Map{"error": "Room name is required"})
	}

	userID := c.Locals("user_id").(int)
	room, err := s.db.CreateRoom(req.Name, userID)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Room already exists or invalid data"})
	}

	return c.Status(201).JSON(room)
}

func (s *FiberServer) GetDirectMessagesHandler(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(int)
	otherUserID, err := strconv.Atoi(c.Params("userID"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid user ID"})
	}

	messages, err := s.db.GetDirectMessages(userID, otherUserID, 50)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to retrieve messages"})
	}

	return c.JSON(messages)
}

func (s *FiberServer) SendDirectMessageHandler(c *fiber.Ctx) error {
	type SendDMRequest struct {
		ReceiverID int    `json:"receiver_id"`
		Message    string `json:"message"`
	}

	var req SendDMRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	if req.ReceiverID == 0 || req.Message == "" {
		return c.Status(400).JSON(fiber.Map{"error": "Receiver ID and message are required"})
	}

	senderID := c.Locals("user_id").(int)
	err := s.db.SaveDirectMessage(senderID, req.ReceiverID, req.Message)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to send message"})
	}

	return c.JSON(fiber.Map{"message": "Message sent successfully"})
}

func (s *FiberServer) GetRoomMessagesHandler(c *fiber.Ctx) error {
	roomID, err := strconv.Atoi(c.Params("roomID"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid room ID"})
	}

	messages, err := s.db.GetRoomMessages(roomID, 50)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to retrieve messages"})
	}
	return c.JSON(messages)
}

func (s *FiberServer) GetUsersHandler(c *fiber.Ctx) error {
	users, err := s.db.GetUsers()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to retrieve users"})
	}
	return c.JSON(users)
}

func (s *FiberServer) CreateCallHandler(c *fiber.Ctx) error {
	callID := c.FormValue("call_id")
	if callID == "" {
		return c.Status(400).JSON(fiber.Map{"error": "Call ID is required"})
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.calls[callID]; exists {
		return c.Status(400).JSON(fiber.Map{"error": "Call already exists"})
	}

	s.calls[callID] = &CallSession{
		Candidates: make([]string, 0),
	}

	return c.JSON(fiber.Map{"message": "Call created", "call_id": callID})
}

func (s *FiberServer) GetCallHandler(c *fiber.Ctx) error {
	callID := c.Params("callID")

	s.mu.RLock()
	call, exists := s.calls[callID]
	s.mu.RUnlock()

	if !exists {
		return c.Status(404).JSON(fiber.Map{"error": "Call not found"})
	}

	call.mu.RLock()
	defer call.mu.RUnlock()

	return c.JSON(fiber.Map{
		"offer":      call.Offer,
		"answer":     call.Answer,
		"candidates": call.Candidates,
	})
}

func (s *FiberServer) SendOfferHandler(c *fiber.Ctx) error {
	callID := c.Params("callID")
	type OfferRequest struct {
		Offer string `json:"offer"`
	}

	var req OfferRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	s.mu.RLock()
	call, exists := s.calls[callID]
	s.mu.RUnlock()

	if !exists {
		return c.Status(404).JSON(fiber.Map{"error": "Call not found"})
	}

	call.mu.Lock()
	call.Offer = req.Offer
	call.mu.Unlock()

	offerMsg := Message{
		Type:    "call",
		Subtype: "offer",
		CallID:  &callID,
		Offer:   req.Offer,
	}
	s.hub.BroadcastToCall(callID, offerMsg)

	return c.JSON(fiber.Map{"message": "Offer sent"})
}

func (s *FiberServer) SendAnswerHandler(c *fiber.Ctx) error {
	callID := c.Params("callID")
	type AnswerRequest struct {
		Answer string `json:"answer"`
	}

	var req AnswerRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	s.mu.RLock()
	call, exists := s.calls[callID]
	s.mu.RUnlock()

	if !exists {
		return c.Status(404).JSON(fiber.Map{"error": "Call not found"})
	}

	call.mu.Lock()
	call.Answer = req.Answer
	call.mu.Unlock()

	answerMsg := Message{
		Type:    "call",
		Subtype: "answer",
		CallID:  &callID,
		Answer:  req.Answer,
	}
	s.hub.BroadcastToCall(callID, answerMsg)

	return c.JSON(fiber.Map{"message": "Answer sent"})
}

func (s *FiberServer) SendCandidateHandler(c *fiber.Ctx) error {
	callID := c.Params("callID")
	type CandidateRequest struct {
		Candidate string `json:"candidate"`
	}

	var req CandidateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}

	s.mu.RLock()
	call, exists := s.calls[callID]
	s.mu.RUnlock()

	if !exists {
		return c.Status(404).JSON(fiber.Map{"error": "Call not found"})
	}

	call.mu.Lock()
	call.Candidates = append(call.Candidates, req.Candidate)
	call.mu.Unlock()

	return c.JSON(fiber.Map{"message": "Candidate sent"})
}

func (s *FiberServer) InitiateCallHandler(c *fiber.Ctx) error {
	log.Printf("INITIATE_CALL_HANDLER: Starting call initiation")
	type InitiateCallRequest struct {
		TargetUserID int  `json:"target_user_id"`
		Video        bool `json:"video"`
	}

	var req InitiateCallRequest
	if err := c.BodyParser(&req); err != nil {
		log.Printf("INITIATE_CALL_HANDLER: Error parsing request body: %v", err)
		return c.Status(400).JSON(fiber.Map{"error": "Invalid request body"})
	}
	log.Printf("INITIATE_CALL_HANDLER: Parsed request: targetUserID=%d, video=%v", req.TargetUserID, req.Video)

	if req.TargetUserID == 0 {
		log.Printf("INITIATE_CALL_HANDLER: Target user ID is required")
		return c.Status(400).JSON(fiber.Map{"error": "Target user ID is required"})
	}

	callerID := c.Locals("user_id").(int)
	log.Printf("INITIATE_CALL_HANDLER: Caller ID: %d, Target ID: %d", callerID, req.TargetUserID)

	callID := generateCallID()
	log.Printf("INITIATE_CALL_HANDLER: Generated call ID: %s", callID)

	s.mu.Lock()
	s.calls[callID] = &CallSession{
		Candidates: make([]string, 0),
	}
	s.mu.Unlock()
	log.Printf("INITIATE_CALL_HANDLER: Created call session for ID: %s", callID)

	log.Printf("INITIATE_CALL_HANDLER: Sending call notification")
	s.hub.SendCallNotification(callerID, req.TargetUserID, callID, req.Video)

	log.Printf("INITIATE_CALL_HANDLER: Call initiation completed successfully")
	return c.JSON(fiber.Map{
		"call_id": callID,
		"message": "Call initiated",
	})
}

func (s *FiberServer) DocsHandler(c *fiber.Ctx) error {
	docs := fiber.Map{
		"api": fiber.Map{
			"description": "Real-time Chat API with video calling features",
			"version":     "1.0.0",
			"base_url":    "https://your-deployed-domain.com",
			"auth": fiber.Map{
				"description": "Authentication endpoints - no JWT required",
				"endpoints": []fiber.Map{
					{
						"method":      "POST",
						"path":        "/api/auth/signup",
						"description": "Register a new user",
						"request": fiber.Map{
							"username": "string (required)",
							"email":    "string (required)",
							"password": "string (required)",
						},
						"response": fiber.Map{
							"user":  "User object with id, username, email",
							"token": "JWT token string",
						},
						"auth_required": false,
					},
					{
						"method":      "POST",
						"path":        "/api/auth/login",
						"description": "Login existing user",
						"request": fiber.Map{
							"username": "string (required)",
							"password": "string (required)",
						},
						"response": fiber.Map{
							"user":  "User object",
							"token": "JWT token string",
						},
						"auth_required": false,
					},
					{
						"method":      "POST",
						"path":        "/api/auth/logout",
						"description": "Logout user (client-side token invalidation)",
						"request":     nil,
						"response": fiber.Map{
							"message": "Logged out successfully",
						},
						"auth_required": false,
					},
				},
			},
			"messages": fiber.Map{
				"description": "Message endpoints - JWT required",
				"endpoints": []fiber.Map{
					{
						"method":        "GET",
						"path":          "/api/messages",
						"description":   "Get last 50 global messages",
						"request":       nil,
						"response":      "Array of message objects",
						"auth_required": true,
					},
				},
			},
			"rooms": fiber.Map{
				"description": "Room management endpoints - JWT required",
				"endpoints": []fiber.Map{
					{
						"method":        "GET",
						"path":          "/api/rooms",
						"description":   "Get all rooms",
						"request":       nil,
						"response":      "Array of room objects",
						"auth_required": true,
					},
					{
						"method":      "POST",
						"path":        "/api/rooms",
						"description": "Create a new room",
						"request": fiber.Map{
							"name": "string (required)",
						},
						"response": fiber.Map{
							"id":   "int",
							"name": "string",
						},
						"auth_required": true,
					},
					{
						"method":        "GET",
						"path":          "/api/rooms/:roomID/messages",
						"description":   "Get last 50 messages for a specific room",
						"request":       nil,
						"response":      "Array of message objects",
						"auth_required": true,
					},
				},
			},
			"users": fiber.Map{
				"description": "User management endpoints - JWT required",
				"endpoints": []fiber.Map{
					{
						"method":        "GET",
						"path":          "/api/users",
						"description":   "Get all users",
						"request":       nil,
						"response":      "Array of user objects",
						"auth_required": true,
					},
				},
			},
			"direct_messages": fiber.Map{
				"description": "Direct messaging endpoints - JWT required",
				"endpoints": []fiber.Map{
					{
						"method":        "GET",
						"path":          "/api/direct-messages/:userID",
						"description":   "Get direct messages with another user (last 50)",
						"request":       nil,
						"response":      "Array of message objects",
						"auth_required": true,
					},
					{
						"method":      "POST",
						"path":        "/api/direct-messages",
						"description": "Send a direct message",
						"request": fiber.Map{
							"receiver_id": "int (required)",
							"message":     "string (required)",
						},
						"response": fiber.Map{
							"message": "Message sent successfully",
						},
						"auth_required": true,
					},
				},
			},
			"calls": fiber.Map{
				"description": "Video/audio call endpoints - JWT required",
				"endpoints": []fiber.Map{
					{
						"method":      "POST",
						"path":        "/api/calls/initiate",
						"description": "Initiate a call to another user",
						"request": fiber.Map{
							"target_user_id": "int (required)",
							"video":          "boolean (true for video, false for audio)",
						},
						"response": fiber.Map{
							"call_id": "string",
							"message": "Call initiated",
						},
						"auth_required": true,
					},
					{
						"method":      "GET",
						"path":        "/api/calls/:callID",
						"description": "Get call session data",
						"request":     nil,
						"response": fiber.Map{
							"offer":      "SDP offer string",
							"answer":     "SDP answer string",
							"candidates": "Array of ICE candidates",
						},
						"auth_required": true,
					},
					{
						"method":      "POST",
						"path":        "/api/calls/:callID/offer",
						"description": "Send SDP offer",
						"request": fiber.Map{
							"offer": "string (required)",
						},
						"response": fiber.Map{
							"message": "Offer sent",
						},
						"auth_required": true,
					},
					{
						"method":      "POST",
						"path":        "/api/calls/:callID/answer",
						"description": "Send SDP answer",
						"request": fiber.Map{
							"answer": "string (required)",
						},
						"response": fiber.Map{
							"message": "Answer sent",
						},
						"auth_required": true,
					},
					{
						"method":      "POST",
						"path":        "/api/calls/:callID/candidate",
						"description": "Send ICE candidate",
						"request": fiber.Map{
							"candidate": "string (required)",
						},
						"response": fiber.Map{
							"message": "Candidate sent",
						},
						"auth_required": true,
					},
				},
			},
			"websocket": fiber.Map{
				"description": "WebSocket connection for real-time messaging and calls",
				"url":         "/ws?token=<jwt_token>",
				"auth":        "JWT token required as query parameter",
				"events": fiber.Map{
					"outgoing": []fiber.Map{
						{
							"type":        "broadcast",
							"description": "Send global message",
							"fields": fiber.Map{
								"message": "string (required)",
							},
						},
						{
							"type":        "room",
							"description": "Send message to a room",
							"fields": fiber.Map{
								"message": "string (required)",
								"room_id": "int (required)",
							},
						},
						{
							"type":        "direct",
							"description": "Send direct message",
							"fields": fiber.Map{
								"message":     "string (required)",
								"receiver_id": "int (required)",
							},
						},
						{
							"type":        "call",
							"description": "Send call signaling messages",
							"subtypes": []fiber.Map{
								{
									"subtype":     "join",
									"description": "Join a call",
									"fields": fiber.Map{
										"call_id": "string (required)",
									},
								},
								{
									"subtype":     "offer",
									"description": "Send SDP offer",
									"fields": fiber.Map{
										"call_id": "string (required)",
										"offer":   "SDP offer object (required)",
									},
								},
								{
									"subtype":     "answer",
									"description": "Send SDP answer",
									"fields": fiber.Map{
										"call_id": "string (required)",
										"answer":  "SDP answer object (required)",
									},
								},
								{
									"subtype":     "candidate",
									"description": "Send ICE candidate",
									"fields": fiber.Map{
										"call_id":   "string (required)",
										"candidate": "ICE candidate object (required)",
									},
								},
								{
									"subtype":     "leave",
									"description": "Leave a call",
									"fields": fiber.Map{
										"call_id": "string (required)",
									},
								},
							},
						},
					},
					"incoming": []fiber.Map{
						{
							"type":        "broadcast",
							"description": "Receive global message",
							"fields": fiber.Map{
								"username": "string",
								"message":  "string",
								"type":     "broadcast",
							},
						},
						{
							"type":        "room",
							"description": "Receive room message",
							"fields": fiber.Map{
								"username": "string",
								"message":  "string",
								"type":     "room",
								"room_id":  "int",
							},
						},
						{
							"type":        "direct",
							"description": "Receive direct message",
							"fields": fiber.Map{
								"username": "string",
								"message":  "string",
								"type":     "direct",
							},
						},
						{
							"type":        "call",
							"description": "Receive call signaling",
							"subtypes": []fiber.Map{
								{
									"subtype":     "offer",
									"description": "Receive SDP offer",
									"fields": fiber.Map{
										"type":    "call",
										"subtype": "offer",
										"call_id": "string",
										"offer":   "SDP offer object",
									},
								},
								{
									"subtype":     "answer",
									"description": "Receive SDP answer",
									"fields": fiber.Map{
										"type":    "call",
										"subtype": "answer",
										"call_id": "string",
										"answer":  "SDP answer object",
									},
								},
								{
									"subtype":     "candidate",
									"description": "Receive ICE candidate",
									"fields": fiber.Map{
										"type":      "call",
										"subtype":   "candidate",
										"call_id":   "string",
										"candidate": "ICE candidate object",
									},
								},
								{
									"subtype":     "joined",
									"description": "User joined call",
									"fields": fiber.Map{
										"type":     "call",
										"subtype":  "joined",
										"call_id":  "string",
										"username": "string",
									},
								},
								{
									"subtype":     "left",
									"description": "User left call",
									"fields": fiber.Map{
										"type":     "call",
										"subtype":  "left",
										"call_id":  "string",
										"username": "string",
									},
								},
							},
						},
						{
							"type":        "call_notification",
							"description": "Incoming call notification",
							"fields": fiber.Map{
								"type":    "call_notification",
								"subtype": "incoming",
								"call_id": "string",
								"user_id": "int (caller)",
								"message": "string (call type)",
							},
						},
					},
				},
			},
			"health": fiber.Map{
				"description": "Health check endpoint",
				"endpoints": []fiber.Map{
					{
						"method":        "GET",
						"path":          "/health",
						"description":   "Check server health",
						"request":       nil,
						"response":      "Database health status",
						"auth_required": false,
					},
				},
			},
			"docs": fiber.Map{
				"description": "API documentation endpoint",
				"endpoints": []fiber.Map{
					{
						"method":        "GET",
						"path":          "/docs",
						"description":   "Get API documentation",
						"request":       nil,
						"response":      "This JSON documentation",
						"auth_required": false,
					},
				},
			},
		},
		"deployment": fiber.Map{
			"platform":  "Google Cloud",
			"container": "Docker",
			"notes":     "Replace base_url with your actual deployed domain. Ensure CORS allows your React frontend origin.",
		},
	}

	return c.JSON(docs)
}
