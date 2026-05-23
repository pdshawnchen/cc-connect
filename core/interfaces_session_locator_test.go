package core

import (
	"context"
	"errors"
	"testing"
)

type fakeLocator struct {
	dir string
	err error
}

func (f *fakeLocator) LocateSession(_ context.Context, _ string) (string, error) {
	return f.dir, f.err
}

func TestSessionLocator_InterfaceShape(t *testing.T) {
	var _ SessionLocator = (*fakeLocator)(nil)
}

func TestErrSessionNotFound_IsSentinel(t *testing.T) {
	wrapped := errors.New("wrap: " + ErrSessionNotFound.Error())
	if errors.Is(wrapped, ErrSessionNotFound) {
		t.Fatal("plain string wrap should not match sentinel via errors.Is")
	}
	wrapped2 := errors.Join(errors.New("foo"), ErrSessionNotFound)
	if !errors.Is(wrapped2, ErrSessionNotFound) {
		t.Fatal("errors.Join should preserve sentinel match")
	}
}
