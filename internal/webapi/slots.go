package webapi

import "net/http"

// acquireStream takes one of the stream slots for a stream of route:
// without a free one it answers 503 ErrBusy, tells StreamRefused and
// returns false. A stream that got one gives it back (releaseStream) as
// its handler returns, which it does as soon as its request's context
// ends: the client or a proxy closing the connection frees the slot
// then, not at the stream's next write.
func (a *API) acquireStream(w http.ResponseWriter, route string) bool {
	if acquire(a.streamSlots) {
		return true
	}
	if a.cfg.StreamRefused != nil {
		a.cfg.StreamRefused(route)
	}
	writeError(w, http.StatusServiceUnavailable, ErrBusy)
	return false
}

// releaseStream gives back the stream slot acquireStream took.
func (a *API) releaseStream() { <-a.streamSlots }
