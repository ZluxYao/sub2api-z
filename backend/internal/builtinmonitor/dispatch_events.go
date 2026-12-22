package builtinmonitor

import (
	"context"
	"encoding/json"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// DispatchEvent is one state change shown in the dispatch record.
type DispatchEvent struct {
	At        time.Time `json:"at"`
	AccountID int64     `json:"account_id,omitempty"`
	Name      string    `json:"name,omitempty"`
	Kind      string    `json:"kind"` // move, move_failed, skip, round, cooldown, adopt, human, mode, breaker
	From      string    `json:"from,omitempty"`
	To        string    `json:"to,omitempty"`
	Text      string    `json:"text"`
}

const (
	dispatchEventLimit  = 1000
	dispatchEventMaxAge = 30 * 24 * time.Hour
)

// recordLocked appends an event; s.mu must be held.
func (s *Service) recordLocked(id int64, kind, from, to, text string) {
	d := s.dispatch
	name := ""
	if a, ok := s.currentAccountLocked(id); ok {
		name = a.Name
	}
	d.events = append(d.events, DispatchEvent{At: time.Now().UTC(), AccountID: id, Name: name, Kind: kind, From: from, To: to, Text: clip(text, 300)})
	cutoff := time.Now().Add(-dispatchEventMaxAge)
	drop := 0
	for drop < len(d.events) && (len(d.events)-drop > dispatchEventLimit || d.events[drop].At.Before(cutoff)) {
		drop++
	}
	d.events = append([]DispatchEvent{}, d.events[drop:]...)
	d.eventsDirty = true
}

func (s *Service) loadDispatchEvents(host pluginv1.HostServiceClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: dispatchNamespace, Key: "events"})
	var events []DispatchEvent
	if err != nil || !v.GetFound() || json.Unmarshal(v.Value, &events) != nil {
		events = nil
	}
	s.mu.Lock()
	if !s.dispatch.eventsLoaded {
		// Keep anything recorded before the stored list was read.
		s.dispatch.events = append(events, s.dispatch.events...)
		s.dispatch.eventsLoaded = true
	}
	s.mu.Unlock()
}

func (s *Service) saveDispatchEvents(host pluginv1.HostServiceClient) {
	s.mu.Lock()
	d := s.dispatch
	if !d.eventsLoaded || !d.eventsDirty {
		s.mu.Unlock()
		return
	}
	data, _ := json.Marshal(d.events)
	d.eventsDirty = false
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: dispatchNamespace, Key: "events", Value: data}); err != nil {
		s.mu.Lock()
		d.eventsDirty = true
		s.mu.Unlock()
	}
}

// dispatchEvents returns the newest events first, optionally for one account.
func (s *Service) dispatchEvents(accountID int64, limit int) []DispatchEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []DispatchEvent{}
	for i := len(s.dispatch.events) - 1; i >= 0 && len(out) < limit; i-- {
		if e := s.dispatch.events[i]; accountID == 0 || e.AccountID == accountID {
			out = append(out, e)
		}
	}
	return out
}
