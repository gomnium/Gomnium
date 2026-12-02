package main

import (
	"context"
	"errors"
	"log"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/server"
)

type greetingController struct{}

func (*greetingController) Hello(c *controller.Context) error {
	return c.JSON(200, map[string]string{"message": "Hello from Gomnium"})
}

func run(ctx context.Context) (result error) {
	app, err := server.NewFromFile("config.yaml")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, app.Shutdown(context.Background())) }()
	if err = app.Init(ctx); err != nil {
		return err
	}
	controllerInstance := &greetingController{}
	if err = app.Router().GET("/api/hello", controller.Action(controllerInstance.Hello)); err != nil {
		return err
	}
	if err = app.SetPublicConfig(map[string]any{"appName": "Example", "features": map[string]bool{"registration": false}}); err != nil {
		return err
	}
	return app.Run(ctx)
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
