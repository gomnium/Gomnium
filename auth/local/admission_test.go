package local

import (
	"context"
	"errors"
	"testing"

	"github.com/gomnium/gomnium/auth"
)

type unavailable struct{}

func (unavailable) Credential(context.Context, string) (auth.User, string, error) {
	return auth.User{}, "", errors.New("sensitive store details")
}
func TestAdmissionAndStoreErrors(t *testing.T) {
	p := &Provider{store: unavailable{}, slots: make(chan struct{}, 1)}
	p.slots <- struct{}{}
	if _, e := p.Verify(context.Background(), auth.Credentials{Identifier: "user", Password: "password"}); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal("admission", e)
	}
	<-p.slots
	if _, e := p.Verify(context.Background(), auth.Credentials{Identifier: "user", Password: "password"}); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal("store", e)
	}
}
