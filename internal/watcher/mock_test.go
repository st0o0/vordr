package watcher

import (
	"context"
	"io"
	"log/slog"
	"sync"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

type mockDocker struct {
	containers []container.Summary
	listErr    error
	messages   chan events.Message
	errCh      chan error
	inspectFn  func(id string) (client.ContainerInspectResult, error)

	mu         sync.Mutex
	eventsOpts []client.EventsListOptions
}

func (m *mockDocker) ContainerList(_ context.Context, _ client.ContainerListOptions) (client.ContainerListResult, error) {
	return client.ContainerListResult{Items: m.containers}, m.listErr
}

func (m *mockDocker) Events(_ context.Context, options client.EventsListOptions) client.EventsResult {
	m.mu.Lock()
	m.eventsOpts = append(m.eventsOpts, options)
	m.mu.Unlock()
	return client.EventsResult{Messages: m.messages, Err: m.errCh}
}

func (m *mockDocker) ContainerInspect(_ context.Context, containerID string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if m.inspectFn != nil {
		return m.inspectFn(containerID)
	}
	return client.ContainerInspectResult{}, nil
}

func newMockDocker() *mockDocker {
	return &mockDocker{
		messages: make(chan events.Message, 10),
		errCh:    make(chan error, 1),
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func neverExclude(_ string) bool { return false }

func (m *mockDocker) eventsCalls() []client.EventsListOptions {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]client.EventsListOptions(nil), m.eventsOpts...)
}
