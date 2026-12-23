package web

import (
	"context"
	"time"
)

// watch keeps one live stream per connected user and syncs when Memos reports
// a change.
func (s *Server) watch(ctx context.Context) {
	for {
		ids, err := s.store.ConnectedUserIDs(ctx)
		if err != nil {
			s.logger.Error("live users", "err", err)
		}
		for _, id := range ids {
			if _, busy := s.watching.LoadOrStore(id, true); !busy {
				go func() {
					defer s.watching.Delete(id)
					s.watchUser(ctx, id)
				}()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second): // also the reconnect delay
		}
	}
}

func (s *Server) watchUser(parent context.Context, userID int64) {
	user, err := s.store.GetUser(parent, userID)
	if err != nil {
		return
	}
	token, err := s.getToken(parent, user)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.liveCancel.Store(userID, cancel)
	defer s.liveCancel.Delete(userID)
	// Read again now that saving settings can cancel us.
	if u, err := s.store.GetUser(ctx, userID); err != nil || !u.LiveUpdates {
		return
	}

	// A buffer of one merges a burst of events into one sync.
	changed := make(chan struct{}, 1)
	signal := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
			if !pause(ctx, s.debounce) {
				return
			}
			select { // events during the pause are covered by this sync
			case <-changed:
			default:
			}
			// Stop listening once the user disconnects or changes token.
			u, err := s.store.GetUser(ctx, userID)
			if err != nil {
				cancel()
				return
			}
			if now, err := s.getToken(ctx, u); err != nil || now != token {
				cancel()
				return
			}
			_, _, _ = s.syncUser(ctx, userID)
			s.syncList(ctx, userID)
			if !pause(ctx, 3*s.debounce) { // stay well under Memos' rate limit
				return
			}
		}
	}()

	live := false
	err = s.memosFor(user).Events(ctx, token, func() {
		live = true
		s.live.Store(userID, true)
		signal() // catch up on anything missed while disconnected
	}, signal)
	s.live.Delete(userID)
	cancel()
	<-done
	if err != nil && parent.Err() == nil {
		s.logger.Warn("live updates stopped", "user", userID, "was_connected", live, "status", statusOf(err))
	}
}

// stopLive ends a user's live stream, if one is running.
func (s *Server) stopLive(userID int64) {
	if cancel, ok := s.liveCancel.Load(userID); ok {
		cancel.(context.CancelFunc)()
	}
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
