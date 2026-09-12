package serve

import (
	"encoding/json"
	"math"
	"net/http"

	"reasonix/internal/config"
)

type compactionRatioView struct {
	Ratio        float64 `json:"ratio"`
	DefaultRatio float64 `json:"defaultRatio"`
}

func (s *Server) registerCompactionRatioRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /compaction-ratio", s.compactionRatio)
	mux.HandleFunc("POST /compaction-ratio", s.saveCompactionRatio)
}

func (s *Server) compactionRatio(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadUserConfigReadOnly()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, compactionRatioView{Ratio: cfg.Agent.CompactRatio, DefaultRatio: config.Default().Agent.CompactRatio})
}

func (s *Server) saveCompactionRatio(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ratio *float64 `json:"ratio"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		badBody(w)
		return
	}
	if body.Ratio == nil || !validDesktopCompactionRatio(*body.Ratio) {
		refuse(w, http.StatusBadRequest, "compaction_ratio.invalid", "ratio must be between 0.10 and 0.90 with at most two decimal places", nil)
		return
	}
	ratio := math.Round(*body.Ratio*100) / 100
	if currentModelRef(s.ctl()) != "" {
		var err error
		if s.hub != nil {
			err = s.hub.canRebuildAllInPlace()
		} else if controllerHasActiveRuntimeWork(s.ctl()) {
			err = busyErr("busy.global_rebuild", "cannot change a global runtime setting while a pane has active work")
		}
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}

	unlock := config.LockUserConfigEdits()
	edit := config.LoadForEdit(config.UserConfigPath())
	changed := math.Abs(edit.Agent.CompactRatio-ratio) > 1e-9
	if err := edit.SetCompactRatio(ratio); err != nil {
		unlock()
		refuse(w, http.StatusBadRequest, "compaction_ratio.invalid", err.Error(), nil)
		return
	}
	if err := edit.SaveTo(config.UserConfigPath()); err != nil {
		unlock()
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	unlock()

	if changed && currentModelRef(s.ctl()) != "" {
		if s.hub != nil {
			if err := s.hub.rebuildAllInPlace(r.Context()); err != nil {
				writeErr(w, http.StatusConflict, err)
				return
			}
		} else if err := s.rebuildInPlace(r.Context()); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}
	writeJSON(w, compactionRatioView{Ratio: ratio, DefaultRatio: config.Default().Agent.CompactRatio})
}

func validDesktopCompactionRatio(ratio float64) bool {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0.1 || ratio > 0.9 {
		return false
	}
	return math.Abs(ratio*100-math.Round(ratio*100)) < 1e-9
}
