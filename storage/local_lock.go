// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/golusoris/golusoris/core/retry"
)

const (
	localLockRetryInterval = 10 * time.Millisecond
	maxLocalLockAttempts   = 6000
)

// errLocalLockHeld is the only attempt outcome worth another try.
var errLocalLockHeld = errors.New("storage: local operation lock held")

type localOperationLock struct {
	file   *os.File
	locked bool
}

func acquireLocalOperationLock(
	ctx context.Context, root *os.Root, phase string,
) (*localOperationLock, error) {
	file, err := openLocalLockFile(root)
	if err != nil {
		return nil, err
	}
	lock := &localOperationLock{file: file}
	if err = lock.acquire(ctx, phase); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if err = validateLocalLockIdentity(root, file); err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	return lock, nil
}

func validateLocalLockIdentity(root *os.Root, file *os.File) error {
	pathInfo, err := root.Lstat(localLockName)
	if err != nil {
		return fmt.Errorf("storage: reinspect local operation lock: %w", err)
	}
	openedInfo, err := file.Stat()
	if err != nil {
		return fmt.Errorf("storage: restat local operation lock: %w", err)
	}
	if !pathInfo.Mode().IsRegular() || !openedInfo.Mode().IsRegular() || !os.SameFile(pathInfo, openedInfo) {
		return errors.New("storage: local operation lock replaced during acquisition")
	}
	return nil
}

func openLocalLockFile(root *os.Root) (*os.File, error) {
	for range 2 {
		before, err := root.Lstat(localLockName)
		if errors.Is(err, fs.ErrNotExist) {
			file, createErr := root.OpenFile(localLockName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
			if createErr == nil {
				return file, nil
			}
			if errors.Is(createErr, fs.ErrExist) {
				continue
			}
			return nil, fmt.Errorf("storage: create local operation lock: %w", createErr)
		}
		if err != nil {
			return nil, fmt.Errorf("storage: inspect local operation lock: %w", err)
		}
		return openExistingLocalLock(root, before)
	}
	return nil, errors.New("storage: local operation lock changed during open")
}

func openExistingLocalLock(root *os.Root, before os.FileInfo) (*os.File, error) {
	if !before.Mode().IsRegular() {
		return nil, errors.New("storage: local operation lock must be a regular file")
	}
	file, err := root.OpenFile(localLockName, os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("storage: open local operation lock: %w", err)
	}
	opened, err := file.Stat()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("storage: stat local operation lock: %w", err), file.Close())
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return nil, errors.Join(errors.New("storage: local operation lock changed during open"), file.Close())
	}
	return file, nil
}

// acquire polls for the lock until it is free, ctx ends or the attempt limit is reached.
func (l *localOperationLock) acquire(ctx context.Context, phase string) error {
	var lockErr error
	try := func(context.Context) error {
		acquired, err := tryLocalFileLock(l.file)
		if err != nil {
			lockErr = err
			return err
		}
		if !acquired {
			return errLocalLockHeld
		}
		l.locked = true
		return nil
	}
	err := retry.Do(ctx, try, retry.Policy{
		Initial:     localLockRetryInterval,
		Max:         localLockRetryInterval,
		Multiplier:  1,
		MaxAttempts: maxLocalLockAttempts,
		Retryable:   func(err error) bool { return errors.Is(err, errLocalLockHeld) },
	}, clockwork.NewRealClock())
	switch {
	case err == nil:
		return nil
	// A lock error outranks a context that ended meanwhile.
	case lockErr != nil:
		return fmt.Errorf("storage: acquire local %s lock: %w", phase, lockErr)
	case errors.Is(err, retry.ErrExhausted):
		return fmt.Errorf("storage: acquire local %s lock: retry limit reached", phase)
	case ctx.Err() != nil:
		return fmt.Errorf("storage: local %s lock wait: %w", phase, ctx.Err())
	default:
		return fmt.Errorf("storage: local %s lock wait: %w", phase, err)
	}
}

func (l *localOperationLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	var unlockErr error
	if l.locked {
		unlockErr = unlockLocalFile(l.file)
		l.locked = false
	}
	closeErr := l.file.Close()
	l.file = nil
	return errors.Join(unlockErr, closeErr)
}
