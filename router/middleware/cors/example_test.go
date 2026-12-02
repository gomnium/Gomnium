package cors_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/middleware/cors"
	"github.com/gomnium/gomnium/router/stdlib"
)

func ExampleNew() {
	r, err := router.New(stdlib.Name, stdlib.Options{})
	if err != nil {
		panic(err)
	}
	crossOrigin, err := cors.New(cors.Options{
		AllowedOrigins:   []string{"https://app.example"},
		AllowedMethods:   []string{"GET", "HEAD", "POST"},
		AllowedHeaders:   []string{"Authorization", "Content-Type"},
		ExposedHeaders:   []string{"X-Request-ID"},
		AllowCredentials: true, MaxAge: 10 * time.Minute,
	})
	if err != nil {
		panic(err)
	}
	if err = r.Use(crossOrigin); err != nil {
		panic(err)
	}
	// Demonstration guard always rejects. Replace with trusted application Auth.
	if err = r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
		return router.Identity{}, router.ErrUnauthenticated
	})); err != nil {
		panic(err)
	}
	users, err := r.SecureGroup("/api/v1/users")
	if err != nil {
		panic(err)
	}
	if err = users.GET("", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("must not execute") })); err != nil {
		panic(err)
	}
	h, err := r.Finalize()
	if err != nil {
		panic(err)
	}
	preflight := httptest.NewRequest("OPTIONS", "/api/v1/users", nil)
	preflight.Header.Set("Origin", "https://app.example")
	preflight.Header.Set("Access-Control-Request-Method", "GET")
	preflight.Header.Set("Access-Control-Request-Headers", "Authorization")
	before := httptest.NewRecorder()
	h.ServeHTTP(before, preflight)
	actual := httptest.NewRequest("GET", "/api/v1/users", nil)
	actual.Header.Set("Origin", "https://app.example")
	after := httptest.NewRecorder()
	h.ServeHTTP(after, actual)
	fmt.Println(before.Code, after.Code)

	// Output: 204 401
}
