package logger_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/gomnium/gomnium/logger"
	provider "github.com/gomnium/gomnium/logger/slog"
	"github.com/gomnium/gomnium/registry"
)

func ExampleNew() {
	var output bytes.Buffer
	log, err := logger.New("slog", provider.Options{Output: &output, Format: provider.JSON})
	if err != nil {
		panic(err)
	}
	log.Info("Application started", slog.String("application", "gomnium"), slog.Int("port", 8080))
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		panic(err)
	}
	fmt.Println(record["msg"], record["application"], record["port"])
	// Output: Application started gomnium 8080
}

func ExampleNew_structured() {
	var output bytes.Buffer
	log, err := logger.New("slog", provider.Options{Output: &output, Format: provider.JSON})
	if err != nil {
		panic(err)
	}
	workerLog := log.With(slog.String("component", "scheduler"), slog.String("job", "cleanup"))
	workerLog.InfoContext(context.Background(), "Job started")
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		panic(err)
	}
	fmt.Println(record["component"], record["job"], record["msg"])
	// Output: scheduler cleanup Job started
}

func ExampleNew_dynamicLevels() {
	var level slog.LevelVar // Info initially
	log, err := logger.New("slog", provider.Options{LevelVar: &level, Output: io.Discard})
	if err != nil {
		panic(err)
	}
	child := log.With("component", "worker")
	fmt.Println(child.Enabled(context.Background(), slog.LevelDebug))
	level.Set(slog.LevelDebug)
	child.Debug("Debugging enabled")
	fmt.Println(child.Enabled(context.Background(), slog.LevelDebug))
	// Output:
	// false
	// true
}

func ExampleStartTimer() {
	log, err := logger.New("slog", provider.Options{Level: slog.LevelDebug, Output: io.Discard})
	if err != nil {
		panic(err)
	}
	timer := logger.StartTimer()
	// Perform the import here.
	log.Debug("Import completed", slog.Duration("duration", timer.Elapsed()))
	fmt.Println(timer.Elapsed() >= 0)
	// Output: true
}

// A provider can use an existing slog.Handler; no Gomnium logging wrapper needed.
type customOptions struct{ Output io.Writer }

func newCustom(o customOptions) (*slog.Logger, error) {
	if o.Output == nil {
		return nil, registry.ErrInvalidOptions
	}
	return slog.New(slog.NewTextHandler(o.Output, nil)), nil
}

func ExampleRegister() {
	name := "custom-" + unique()
	// Provider packages normally use logger.MustRegister in init instead.
	if err := logger.Register(name, newCustom, nil); err != nil {
		panic(err)
	}
	log, err := logger.New(name, customOptions{Output: io.Discard})
	if err != nil {
		panic(err)
	}
	log.Info("Custom provider ready")
	fmt.Println(log.Enabled(context.Background(), slog.LevelInfo))
	// Output: true
}

// A pipeline is an ordinary provider factory. It uses a shared policy for every
// built-in destination and leaves each writer under application ownership.
type pipelineOptions struct {
	Console, Structured io.Writer
	RedactKeys          []string
}

func newPipeline(o pipelineOptions) (*slog.Logger, error) {
	if o.Console == nil || o.Structured == nil {
		return nil, registry.ErrInvalidOptions
	}
	common := provider.Options{RedactKeys: o.RedactKeys, AddSource: true}
	consoleOptions := common
	consoleOptions.Output = o.Console
	console, err := provider.New(consoleOptions)
	if err != nil {
		return nil, err
	}
	structuredOptions := common
	structuredOptions.Output = o.Structured
	structuredOptions.Format = provider.JSON
	structuredOptions.Level = slog.LevelError
	structured, err := provider.New(structuredOptions)
	if err != nil {
		return nil, err
	}
	return slog.New(slog.NewMultiHandler(console.Handler(), structured.Handler())), nil
}

func ExampleNew_multiDestination() {
	name := "pipeline-" + unique()
	if err := logger.Register(name, newPipeline, nil); err != nil {
		panic(err)
	}
	var console, structured bytes.Buffer
	log, err := logger.New(name, pipelineOptions{Console: &console, Structured: &structured})
	if err != nil {
		panic(err)
	}
	worker := log.With("component", "worker").WithGroup("job")
	worker.Info("Job started") // console only
	worker.Error("Job failed", slog.String("password", "private"),
		slog.Group("error", slog.String("code", "upstream_unavailable"), slog.Bool("retryable", true)))
	var record struct {
		Job struct {
			Password string
			Error    struct {
				Code      string
				Retryable bool
			}
		}
	}
	if err := json.Unmarshal(structured.Bytes(), &record); err != nil {
		panic(err)
	}
	fmt.Println(bytes.Count(console.Bytes(), []byte("\n")), bytes.Count(structured.Bytes(), []byte("\n")))
	fmt.Println(record.Job.Password, record.Job.Error.Code, record.Job.Error.Retryable)
	// Output:
	// 2 1
	// [REDACTED] upstream_unavailable true
}

func ExampleNew_safeError() {
	var output bytes.Buffer
	log, err := logger.New("slog", provider.Options{Output: &output, Format: provider.JSON})
	if err != nil {
		panic(err)
	}
	// Use a controlled classification; never parse or publish arbitrary Error text.
	failure := context.DeadlineExceeded
	code := "operation_failed"
	if errors.Is(failure, context.DeadlineExceeded) {
		code = "deadline_exceeded"
	}
	log.Error("Operation failed", slog.Group("error", slog.String("code", code)))
	var record struct{ Error struct{ Code string } }
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		panic(err)
	}
	fmt.Println(record.Error.Code)
	// Output: deadline_exceeded
}
