package serve

import (
	"errors"
	"net/http"

	"reasonix/internal/tool"
)

func (s *Server) registerScheduleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /schedules", s.schedules)
	mux.HandleFunc("DELETE /schedules", s.deleteAllSchedules)
	mux.HandleFunc("DELETE /schedules/{id}", s.deleteSchedule)
}

func (s *Server) schedules(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.ctl().ScheduleSnapshot())
}

func (s *Server) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	if err := s.ctl().DeleteSchedule(r.PathValue("id")); err != nil {
		if errors.Is(err, tool.ErrScheduleNotFound) {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"status": "stopped"})
}

func (s *Server) deleteAllSchedules(w http.ResponseWriter, _ *http.Request) {
	if err := s.ctl().DeleteAllSchedules(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"status": "stopped", "all": true})
}
