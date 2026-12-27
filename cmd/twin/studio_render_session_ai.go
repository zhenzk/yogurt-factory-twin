package main

import (
	"context"
	"encoding/binary"
	"net/http"
	"sync"
	"time"
)

// The teaching account is shared, but credentials and candidate state are never
// keyed by account name: each authenticated HttpOnly cookie has its own AI state.
func (s *Server) studioAIForRequest(r *http.Request) *studioAI {
	if !isRender() {
		return s.ai
	}
	g, ok := r.Context().Value(studioAccountGuardKey{}).(studioAccountGuard)
	if !ok || g.Context.Err() != nil {
		return nil
	}
	g.State.mu.Lock()
	defer g.State.mu.Unlock()
	session, ok := g.State.sessions[g.Digest]
	if !ok || session.Ctx.Err() != nil || !time.Now().Before(session.Expires) {
		return nil
	}
	if session.AI == nil {
		a := newStudioAI(s.root)
		a.sessionScoped = true
		a.generation = binary.BigEndian.Uint64(g.Digest[:8])
		session.AI = a
		g.State.sessions[g.Digest] = session
		// Context is canceled on logout/reset and has a deadline even without traffic.
		// close executes outside the account lock; provider requests observe cancellation.
		context.AfterFunc(session.Ctx, func() { a.close() })
	}
	return session.AI
}

var renderAISlots = make(chan struct{}, 2)
var renderAISupply struct {
	mu         sync.Mutex
	timestamps []time.Time
}

// Public service-wide caps supplement each session's own per-provider/plan limits.
func renderAIProviderPermit(w http.ResponseWriter) (func(), bool) {
	if !isRender() {
		return func() {}, true
	}
	select {
	case renderAISlots <- struct{}{}:
	default:
		errJSON(w, 429, "公开演示 AI 服务正忙，请稍后重试")
		return func() {}, false
	}
	release := func() { <-renderAISlots }
	renderAISupply.mu.Lock()
	defer renderAISupply.mu.Unlock()
	now := time.Now()
	i := 0
	for i < len(renderAISupply.timestamps) && now.Sub(renderAISupply.timestamps[i]) >= time.Minute {
		i++
	}
	renderAISupply.timestamps = append([]time.Time(nil), renderAISupply.timestamps[i:]...)
	if len(renderAISupply.timestamps) >= 12 {
		release()
		errJSON(w, 429, "公开演示 AI 调用频率达到上限，请一分钟后重试")
		return func() {}, false
	}
	renderAISupply.timestamps = append(renderAISupply.timestamps, now)
	return release, true
}
