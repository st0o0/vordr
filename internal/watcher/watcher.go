package watcher

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/st0o0/vordr/internal/scanner"
	"github.com/st0o0/vordr/internal/store"
)

type DockerClient interface {
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
	Events(ctx context.Context, options client.EventsListOptions) client.EventsResult
	ContainerInspect(ctx context.Context, containerID string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
}

type Watcher struct {
	docker  DockerClient
	store   *store.Store
	scanCh  chan<- scanner.ImageRef
	stagger time.Duration
	exclude func(string) bool
	logger  *slog.Logger
}

func New(docker DockerClient, s *store.Store, scanCh chan<- scanner.ImageRef, stagger time.Duration, exclude func(string) bool, logger *slog.Logger) *Watcher {
	return &Watcher{
		docker:  docker,
		store:   s,
		scanCh:  scanCh,
		stagger: stagger,
		exclude: exclude,
		logger:  logger,
	}
}

// Run lists the running containers, queues their images for scanning with
// the configured stagger and then follows container events until ctx ends.
//
// The event subscription starts right after the listing, not after the
// staggered queueing, so containers that start or die while the initial
// images are still being queued are not missed. The subscription asks
// Docker to replay events since just before the listing, which closes the
// gap between listing and subscribing. Replayed events are harmless:
// store.Add and store.Remove are idempotent per container name.
func (w *Watcher) Run(ctx context.Context) error {
	since := formatSince(time.Now())
	result, err := w.docker.ContainerList(ctx, client.ContainerListOptions{})
	if err != nil {
		return err
	}

	var initial []scanner.ImageRef
	for _, c := range result.Items {
		ref := ParseImageRef(c.Image)
		ref.ImageID = c.ImageID
		if w.exclude(ref.String()) {
			w.logger.Debug("image excluded", "event", "image_excluded", "image", ref.String())
			continue
		}
		name := containerName(c.Names)
		if w.store.Add(ref, name) {
			initial = append(initial, ref)
		}
	}

	w.logger.Info("initial container listing", "event", "initial_listing", "containers", len(result.Items), "unique_images", len(initial))

	queueCtx, cancelQueue := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.queueInitial(queueCtx, initial)
	}()
	// Stop the queueing goroutine and wait for it, also when watch fails.
	defer func() {
		cancelQueue()
		<-done
	}()

	return w.watch(ctx, since)
}

// queueInitial sends the initial images to the scan channel, one per stagger
// interval, so a cold start does not hit Trivy with every image at once.
func (w *Watcher) queueInitial(ctx context.Context, initial []scanner.ImageRef) {
	for i, ref := range initial {
		if i > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.stagger):
			}
		}
		select {
		case <-ctx.Done():
			return
		case w.scanCh <- ref:
		}
	}
}

// formatSince renders t the way the Docker events API expects the since
// option: unix seconds with a nanosecond fraction.
func formatSince(t time.Time) string {
	return fmt.Sprintf("%d.%09d", t.Unix(), t.Nanosecond())
}

func (w *Watcher) watch(ctx context.Context, since string) error {
	f := client.Filters{}
	f.Add("type", string(events.ContainerEventType))
	f.Add("event", "start")
	f.Add("event", "die")

	evResult := w.docker.Events(ctx, client.EventsListOptions{Since: since, Filters: f})

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-evResult.Err:
			if ctx.Err() != nil {
				return nil
			}
			return err
		case msg := <-evResult.Messages:
			w.handleEvent(ctx, msg)
		}
	}
}

func (w *Watcher) handleEvent(ctx context.Context, msg events.Message) {
	name := msg.Actor.Attributes["name"]
	image := msg.Actor.Attributes["image"]
	if name == "" || image == "" {
		return
	}

	ref := ParseImageRef(image)

	switch msg.Action {
	case events.ActionStart:
		if w.exclude(ref.String()) {
			w.logger.Debug("image excluded", "event", "image_excluded", "image", ref.String())
			return
		}
		if imageID := w.inspectImageID(ctx, msg.Actor.ID); imageID != "" {
			ref.ImageID = imageID
		}

		if w.store.Add(ref, name) {
			w.logger.Info("new image discovered", "event", "image_discovered", "image", ref.String(), "container", name)
			select {
			case <-ctx.Done():
			case w.scanCh <- ref:
			}
		} else {
			w.logger.Debug("container started with known image", "event", "container_started", "image", ref.String(), "container", name)
		}

	case events.ActionDie:
		w.store.Remove(name)
		w.logger.Debug("container stopped", "event", "container_stopped", "container", name)
	}
}

func (w *Watcher) inspectImageID(ctx context.Context, containerID string) string {
	info, err := w.docker.ContainerInspect(ctx, containerID, client.ContainerInspectOptions{})
	if err != nil {
		w.logger.Debug("failed to inspect container for ImageID", "event", "inspect_failed", "container", containerID, "error", err)
		return ""
	}
	return info.Container.Image
}

func ParseImageRef(image string) scanner.ImageRef {
	if idx := strings.Index(image, "@sha256:"); idx >= 0 {
		image = image[:idx]
	}

	lastSlash := strings.LastIndex(image, "/")
	tagPart := image
	if lastSlash >= 0 {
		tagPart = image[lastSlash:]
	}

	if idx := strings.LastIndex(tagPart, ":"); idx >= 0 {
		absIdx := len(image) - len(tagPart) + idx
		return scanner.ImageRef{
			Image: image[:absIdx],
			Tag:   image[absIdx+1:],
		}
	}

	return scanner.ImageRef{
		Image: image,
		Tag:   "latest",
	}
}

func containerName(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.TrimPrefix(names[0], "/")
}
