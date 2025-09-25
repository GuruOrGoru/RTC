package server

import (
	"github.com/gofiber/fiber/v2"

	"learnfivr/internal/database"
)

type FiberServer struct {
	*fiber.App

	db database.Service
}

func New() *FiberServer {
	server := &FiberServer{
		App: fiber.New(fiber.Config{
			ServerHeader: "learnfivr",
			AppName:      "learnfivr",
		}),

		db: database.New(),
	}

	return server
}
