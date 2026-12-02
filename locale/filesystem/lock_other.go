//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package filesystem

import (
	"context"
	"os"
)

const lockingSupported = false
const noFollow = 0

func (p *Publisher) lock(context.Context) (*os.File, error) { return nil, ErrUnsupported }
