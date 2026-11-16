package serve

import (
	"errors"
	"net/http"

	"reasonix/internal/control"
)

func (s *Server) continueResponse(w http.ResponseWriter, r *http.Request) {
	s.bindMu.Lock()
	err := s.ctl().ContinueResponse()
	s.bindMu.Unlock()
	switch {
	case errors.Is(err, control.ErrNoInterruptedResponse):
		refuse(w, http.StatusConflict, "turn.no_interrupted_response", err.Error(), nil)
	case err != nil:
		sessionBusy(w, err.Error())
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}
