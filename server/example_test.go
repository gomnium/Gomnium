package server_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/server"
)

func ExampleRenderBanner_customLogo() {
	cfg := server.DefaultConfig().Server.Banner
	cfg.Style = "large"
	cfg.Color = "off"
	cfg.Logo = server.CustomLogo{Text: " /ACME/\n/____/", Color: "gradient"}
	cfg.Subtitle = "Management Platform"
	var output bytes.Buffer
	err := server.RenderBanner(&output, server.BannerInfo{Application: "ACME Management", Version: "1.0.0", Environment: "production", State: server.Initialized}, cfg)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(strings.Contains(strings.Join(strings.Fields(output.String()), " "), "Built with Gomnium · gomnium.dev"))
	// Output: true
}

type greetingController struct{}

func (*greetingController) Hello(c *controller.Context) error {
	return c.JSON(200, map[string]string{"message": "Hello from Gomnium"})
}

// This complete main body is compile-checked; examples without Output are not
// executed by go test (Run intentionally waits for a signal or cancellation).
func ExampleServer_Run() {
	if err := run(context.Background()); err != nil {
		log.Print(err)
	}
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

func ExampleNew() {
	c := server.DefaultConfig()
	c.App.Name = "Example"
	c.Server.Banner.Enabled = false
	app, err := server.New(server.Options{Config: c})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(app.State())
	_ = app.Shutdown(context.Background())
	// Output: created
}
