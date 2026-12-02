//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package filesystem

import (
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/gomnium/gomnium/locale"
)

const lockingSupported = true
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func (p *Publisher) lock(ctx context.Context) (*os.File, error) {
	// Elect a single creator when several processes publish to a new directory.
	f, err := p.regular(lockName, os.O_RDWR|os.O_CREATE|os.O_EXCL)
	if errors.Is(err, os.ErrExist) {
		f, err = p.regular(lockName, os.O_RDWR)
	}
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
	info, err := p.root.Lstat(lockName)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) || !info.Mode().IsRegular() {
		return nil, locale.ErrConflict
	}
	data := make([]byte, len(lockContent)+1)
	n, err := f.ReadAt(data, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if n == 0 {
		if _, err = f.WriteAt([]byte(lockContent), 0); err != nil {
			return nil, err
		}
		if err = f.Sync(); err != nil {
			return nil, err
		}
	} else if string(data[:n]) != lockContent {
		return nil, locale.ErrConflict
	}
	ok = true
	return f, nil
}
