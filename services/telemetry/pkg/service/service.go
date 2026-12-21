package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cenkalti/backoff/v5"
	"github.com/google/uuid"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/reva/v2/pkg/events"
)

// Service posts a snapshot of the instance every Interval, with the events counted so far today.
// The counters are only touched from Run.
type Service struct {
	Log        log.Logger
	Client     *http.Client
	Endpoint   string
	Interval   time.Duration
	InstanceID string
	Version    string
	Edition    string

	day      int64 // days since the epoch (UTC) of counts
	counts   map[string]uint64
	inflight atomic.Bool
}

// Run counts the events from evts and sends a snapshot every interval until ctx is done.
func (s *Service) Run(ctx context.Context, evts <-chan events.Event) {
	ticker := time.NewTicker(s.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-evts:
			s.count(e.Type)
		case <-ticker.C:
			// posted in the background, so the events keep being consumed while the endpoint is slow
			if !s.inflight.CompareAndSwap(false, true) {
				s.Log.Warn().Msg("the previous telemetry snapshot is still being sent")
				continue
			}
			snap, body, err := s.encode()
			if err != nil {
				s.inflight.Store(false)
				s.Log.Error().Err(err).Msg("could not build the telemetry snapshot")
				continue
			}
			go func() {
				defer s.inflight.Store(false)
				if err := s.deliver(ctx, body); err != nil {
					s.Log.Error().Err(err).Msg("could not send the telemetry snapshot")
					return
				}
				s.Log.Info().Str("instance_id", snap.InstanceID).Msg("telemetry snapshot sent")
			}()
		}
	}
}

// count resets at UTC midnight. The receiver keys snapshots by day, so a later POST replaces an earlier one
// and has to carry the whole day.
func (s *Service) count(eventType string) {
	s.roll()
	s.counts[eventType]++
}

func (s *Service) roll() {
	if d := time.Now().Unix() / 86400; d != s.day || s.counts == nil {
		s.day, s.counts = d, map[string]uint64{}
	}
}

func (s *Service) snapshot() Snapshot {
	s.roll()
	return Snapshot{
		SchemaVersion: SchemaVersion,
		InstanceID:    s.InstanceID,
		TS:            time.Now().UTC().Format(time.RFC3339),
		OcisVersion:   s.Version,
		Edition:       s.Edition,
		Events:        maps.Clone(s.counts),
	}
}

// encode builds the snapshot and its JSON body, so the counters are not read while the body is posted.
func (s *Service) encode() (Snapshot, []byte, error) {
	snap := s.snapshot()
	body, err := json.Marshal(snap)
	return snap, body, err
}

// deliver posts the body; network errors and 5xx are retried with backoff.
func (s *Service) deliver(ctx context.Context, body []byte) error {
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = 2 * time.Second
	_, err := backoff.Retry(ctx, func() (struct{}, error) { return struct{}{}, s.post(ctx, body) },
		backoff.WithBackOff(b), backoff.WithMaxTries(4))
	return err
}

func (s *Service) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	switch {
	case resp.StatusCode >= 500:
		return fmt.Errorf("telemetry endpoint answered %d", resp.StatusCode)
	case resp.StatusCode >= 300:
		return backoff.Permanent(fmt.Errorf("telemetry endpoint answered %d", resp.StatusCode))
	}
	return nil
}

// ResolveInstanceID returns the configured ID. If it is empty, a random ID is generated once and stored in dir.
func ResolveInstanceID(configured, dir string) (string, error) {
	if configured != "" {
		return configured, nil
	}
	file := filepath.Join(dir, "telemetry-instance-id")
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if id := strings.TrimSpace(string(b)); id != "" {
		return id, nil
	}
	id := uuid.NewString()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return id, os.WriteFile(file, []byte(id+"\n"), 0o600)
}
