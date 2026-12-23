package network

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	hubListener = iota
	hubDevice
	hubMaxPerRole  = 256
	hubMaxPerRoute = 16
)

type hubRoute struct {
	team, capability string
}

type hubListenerOffer struct {
	w    http.ResponseWriter
	r    *http.Request
	done chan struct{}
}

type hubSlot struct {
	offers chan hubListenerOffer
	count  [2]int
}

type teamHub struct {
	memberIdentity func(*http.Request) (string, error)
	mu             sync.Mutex
	slots          map[hubRoute]*hubSlot
	count          [2]int
}

// RegisterTeamRelay pairs an enrolled instance with a device for one inner TLS
// session. A device certificate grants no access to the relay membership APIs.
func RegisterTeamRelay(mux *http.ServeMux, memberIdentity func(*http.Request) (string, error)) {
	hub := &teamHub{memberIdentity: memberIdentity, slots: make(map[hubRoute]*hubSlot)}
	mux.HandleFunc("POST /v1/team/listen", hub.handle(hubListener))
	mux.HandleFunc("POST /v1/team/connect", hub.handle(hubDevice))
}

func teamHubRoute(r *http.Request) (hubRoute, bool) {
	key := hubRoute{r.Header.Get("X-Vaibe-Team"), r.Header.Get("X-Vaibe-Route")}
	if r.ProtoMajor != 1 || r.ProtoMinor != 1 || r.ContentLength != 0 || len(r.TransferEncoding) != 0 ||
		len(r.Header.Values("Connection")) != 1 || !strings.EqualFold(r.Header.Get("Connection"), "Upgrade") ||
		len(r.Header.Values("Upgrade")) != 1 || r.Header.Get("Upgrade") != "vaibe-team/1" ||
		len(r.Header.Values("X-Vaibe-Team")) != 1 || !ValidID(key.team) ||
		len(r.Header.Values("X-Vaibe-Route")) != 1 || len(key.capability) != base64.RawURLEncoding.EncodedLen(32) {
		return hubRoute{}, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(key.capability)
	return key, err == nil && len(raw) == 32
}

// Reserve capacity separately for each side so waiting devices cannot occupy
// all listener slots. Keep both reservations until the upgraded session ends.
func (h *teamHub) reserve(key hubRoute, role int) *hubSlot {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.count[role] >= hubMaxPerRole {
		return nil
	}
	slot := h.slots[key]
	if slot == nil {
		slot = &hubSlot{offers: make(chan hubListenerOffer)}
		h.slots[key] = slot
	}
	if slot.count[role] >= hubMaxPerRoute {
		return nil
	}
	slot.count[role]++
	h.count[role]++
	return slot
}

func (h *teamHub) release(key hubRoute, role int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	slot := h.slots[key]
	slot.count[role]--
	h.count[role]--
	if slot.count == [2]int{} {
		delete(h.slots, key)
	}
}

// A transient storage failure (including shutdown) must not permanently
// unregister the listener. Only a confirmed access denial is terminal.
func (h *teamHub) authorize(w http.ResponseWriter, r *http.Request, team string) bool {
	id, err := h.memberIdentity(r)
	if err != nil {
		http.Error(w, "relay storage unavailable", http.StatusServiceUnavailable)
		return false
	}
	if id != team {
		http.Error(w, "unknown team", http.StatusForbidden)
		return false
	}
	return true
}

func (h *teamHub) handle(role int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := teamHubRoute(r)
		if !ok {
			http.Error(w, "invalid team upgrade", http.StatusBadRequest)
			return
		}
		if role == hubListener {
			if !h.authorize(w, r, key.team) {
				return
			}
		} else if id, cert := RequestCertificate(r); id == "" || !TrustedCertificate(r, nil, Fingerprint(cert)) {
			http.Error(w, "invalid device certificate", http.StatusForbidden)
			return
		}
		slot := h.reserve(key, role)
		if slot == nil {
			http.Error(w, "team relay busy", http.StatusTooManyRequests)
			return
		}
		defer h.release(key, role)

		if role == hubListener {
			offer := hubListenerOffer{w, r, make(chan struct{})}
			select {
			case slot.offers <- offer:
				// The peer now owns this writer. Keep its handler alive.
				<-offer.done
			case <-r.Context().Done():
				w.WriteHeader(http.StatusServiceUnavailable)
			case <-time.After(6 * time.Second):
				w.WriteHeader(http.StatusNoContent)
			}
			return
		}
		select {
		case offer := <-slot.offers:
			defer close(offer.done)
			if offer.r.Context().Err() != nil || r.Context().Err() != nil {
				offer.w.WriteHeader(http.StatusNoContent)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if !h.authorize(offer.w, offer.r, key.team) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			bridgeTeamPeers(offer, w, r)
		case <-r.Context().Done():
			w.WriteHeader(http.StatusServiceUnavailable)
		case <-time.After(time.Second):
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}
}

func bridgeTeamPeers(offer hubListenerOffer, w http.ResponseWriter, r *http.Request) {
	server, srw, err := http.NewResponseController(offer.w).Hijack()
	if err != nil {
		offer.w.WriteHeader(http.StatusServiceUnavailable)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer server.Close()
	device, drw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer device.Close()

	expire := func() {
		_ = server.SetDeadline(time.Now())
		_ = device.SetDeadline(time.Now())
	}
	deadline := time.Now().Add(30 * time.Second)
	if server.SetDeadline(deadline) != nil || device.SetDeadline(deadline) != nil {
		return
	}
	defer context.AfterFunc(offer.r.Context(), expire)()
	defer context.AfterFunc(r.Context(), expire)()
	for _, rw := range []*bufio.ReadWriter{srw, drw} {
		if _, err := rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: vaibe-team/1\r\n\r\n"); err != nil || rw.Flush() != nil {
			return
		}
	}

	// Preserve bytes already buffered by HTTP. On the first EOF or error,
	// unblock the opposite direction and wait for both copies before closing.
	done := make(chan struct{})
	copyStream := func(dst net.Conn, src *bufio.Reader) {
		_, _ = io.Copy(dst, src)
		done <- struct{}{}
	}
	go copyStream(server, drw.Reader)
	go copyStream(device, srw.Reader)
	<-done
	expire()
	<-done
}
