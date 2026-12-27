package web

import (
	"io"
	"net/http"
	"time"
)

const keepAliveInterval = 25 * time.Second

func startStream(w http.ResponseWriter) *http.ResponseController {
	w.Header().Set("Content-Type", "text/event-stream")
	// Sem isto, proxies como o nginx seguram os eventos até encher o buffer.
	w.Header().Set("X-Accel-Buffering", "no")

	stream := http.NewResponseController(w)
	stream.Flush()

	return stream
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	stream := startStream(w)
	changes := s.Containers.Changes(r.Context())

	keepAlive := time.NewTicker(keepAliveInterval)
	defer keepAlive.Stop()

	for {
		message := ": ativo\n\n"

		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
		case _, open := <-changes:
			if !open {
				return
			}

			message = "event: containers\ndata: mudou\n\n"
		}

		if _, err := io.WriteString(w, message); err != nil {
			return
		}

		if err := stream.Flush(); err != nil {
			return
		}
	}
}
