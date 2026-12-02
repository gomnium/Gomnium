package gocron_test

import (
	"context"
	"fmt"
	"time"

	"github.com/gomnium/gomnium/scheduler"
	"github.com/gomnium/gomnium/scheduler/gocron"
)

func ExampleNew() {
	location, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		panic(err)
	}
	s, err := gocron.New(gocron.Options{Location: location, MaxConcurrent: 4, ErrorHandler: func(f scheduler.Failure) { fmt.Println("failed job", f.JobID) }})
	if err != nil {
		panic(err)
	}
	fmt.Println(s.Status() == scheduler.Created)
	if err := s.Shutdown(context.Background()); err != nil {
		panic(err)
	}
	// Output: true
}

func ExampleOptions_errorMessage() {
	s, err := gocron.New(gocron.Options{
		// Return an application-approved diagnostic; avoid retaining raw secrets.
		ErrorMessage: func(error) string { return "maintenance operation failed" },
		ErrorHandler: func(f scheduler.Failure) {
			// f.Err retains its original identity, separately from the stored message.
			fmt.Println("failed job", f.JobID)
		},
	})
	if err != nil {
		panic(err)
	}
	if err := s.Shutdown(context.Background()); err != nil {
		panic(err)
	}
	// Output:
}
