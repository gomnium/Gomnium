// Package provider demonstrates registration from a separately imported package.
package provider

import (
	"github.com/gomnium/gomnium/scheduler"
	"github.com/gomnium/gomnium/scheduler/gocron"
)

func init() {
	scheduler.MustRegister("fixture", func(struct{}) (scheduler.Provider, error) { return gocron.New(gocron.Options{}) }, nil)
}
