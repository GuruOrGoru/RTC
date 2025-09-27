package server

import (
	"sync"

	"github.com/gofiber/fiber/v2"

	"learnfivr/internal/database"
)

type CallSession struct {
	Offer      string   `json:"offer,omitempty"`
	Answer     string   `json:"answer,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
	mu         sync.RWMutex
}

type FiberServer struct {
	*fiber.App

	db    database.Service
	hub   *Hub
	calls map[string]*CallSession
	mu    sync.RWMutex
}

func New() *FiberServer {
	db := database.New()
	hub := NewHub(db)
	go hub.Run()

	server := &FiberServer{
		App: fiber.New(fiber.Config{
			ServerHeader: "learnfivr",
			AppName:      "learnfivr",
		}),

		db:    db,
		hub:   hub,
		calls: make(map[string]*CallSession),
	}

	return server
}
